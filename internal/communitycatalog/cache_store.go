package communitycatalog

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"syscall"
	"time"

	"github.com/alexeiev/sshControl/internal/profilefile"
	"golang.org/x/sys/unix"
)

const (
	catalogCacheDir  = "sshControl"
	catalogCacheFile = "catalog.json"
	catalogCacheLock = ".catalog.json.lock"
	// O documento inclui o índice, IDs pendentes e textos escapados pelo encoder JSON.
	maxCacheBytes = 7 * maxIndexBytes
)

func (c *Client) openCache(create bool) (*os.Root, error) {
	base, err := c.cacheDir()
	if err != nil {
		return nil, fmt.Errorf("erro ao resolver o diretório de cache: %w", err)
	}
	if create {
		if err := os.MkdirAll(base, 0700); err != nil {
			return nil, err
		}
	}
	parent, err := os.OpenRoot(base)
	if err != nil {
		return nil, err
	}
	defer func() { _ = parent.Close() }()
	if create {
		if err := parent.Mkdir(catalogCacheDir, 0700); err != nil && !errors.Is(err, os.ErrExist) {
			return nil, err
		}
	}
	before, err := parent.Lstat(catalogCacheDir)
	if err != nil {
		return nil, err
	}
	if !before.IsDir() || !privateCacheEntry(before) {
		return nil, errors.New("o diretório do cache deve ser privado e sem link simbólico")
	}
	cache, err := parent.OpenRoot(catalogCacheDir)
	if err != nil {
		return nil, err
	}
	current, err := cache.Stat(".")
	if err == nil && (!os.SameFile(before, current) || !privateCacheEntry(current)) {
		err = errors.New("o diretório do cache foi alterado")
	}
	if err != nil {
		_ = cache.Close()
		return nil, err
	}
	return cache, nil
}

func privateCacheEntry(info os.FileInfo) bool {
	stat, ok := info.Sys().(*syscall.Stat_t)
	return ok && int(stat.Uid) == os.Geteuid() && info.Mode().Perm()&0077 == 0 &&
		(!info.Mode().IsRegular() || stat.Nlink == 1)
}

func openCacheFile(cache *os.Root, name string, flags int) (*os.File, error) {
	parent, err := cache.Open(".")
	if err != nil {
		return nil, err
	}
	defer func() { _ = parent.Close() }()
	fd, err := unix.Openat(int(parent.Fd()), name, flags|unix.O_NOFOLLOW|unix.O_NONBLOCK|unix.O_CLOEXEC, 0600)
	if err != nil {
		return nil, err
	}
	file := os.NewFile(uintptr(fd), name)
	info, err := file.Stat()
	if err == nil && (!info.Mode().IsRegular() || !privateCacheEntry(info)) {
		err = fmt.Errorf("%s deve ser um arquivo privado e regular", name)
	}
	if err != nil {
		_ = file.Close()
		return nil, err
	}
	return file, nil
}

func withCacheLock(ctx context.Context, cache *os.Root, update func() error) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	lock, err := openCacheFile(cache, catalogCacheLock, os.O_CREATE|os.O_RDWR)
	if err != nil {
		return fmt.Errorf("erro ao abrir a trava do cache: %w", err)
	}
	defer func() { _ = lock.Close() }()
	retry := time.NewTicker(10 * time.Millisecond)
	defer retry.Stop()
	for {
		if err := ctx.Err(); err != nil {
			return err
		}
		err := unix.Flock(int(lock.Fd()), unix.LOCK_EX|unix.LOCK_NB)
		switch {
		case err == nil:
			return update()
		case errors.Is(err, unix.EINTR):
			continue
		case !errors.Is(err, unix.EWOULDBLOCK) && !errors.Is(err, unix.EAGAIN):
			return fmt.Errorf("erro ao bloquear o cache: %w", err)
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-retry.C:
		}
	}
}

func readCacheState(cache *os.Root) (cacheState, error) {
	file, err := openCacheFile(cache, catalogCacheFile, os.O_RDONLY)
	if err != nil {
		return cacheState{}, err
	}
	defer func() { _ = file.Close() }()
	data, err := io.ReadAll(io.LimitReader(file, maxCacheBytes+1))
	if err != nil {
		return cacheState{}, err
	}
	if len(data) > maxCacheBytes {
		return cacheState{}, errors.New("o cache do catálogo excede o limite de tamanho")
	}
	decoder := json.NewDecoder(bytes.NewReader(data))
	decoder.DisallowUnknownFields()
	var state cacheState
	if err := decoder.Decode(&state); err != nil {
		return cacheState{}, fmt.Errorf("cache do catálogo inválido: %w", err)
	}
	if err := decoder.Decode(new(json.RawMessage)); !errors.Is(err, io.EOF) ||
		state.SchemaVersion != 1 || state.FetchedAt.IsZero() {
		return cacheState{}, errors.New("cache do catálogo inválido")
	}
	state.Index, err = validateIndex(state.Index)
	if err != nil {
		return cacheState{}, err
	}
	available := make(map[string]bool, len(state.Index.Actions))
	for _, entry := range state.Index.Actions {
		available[entry.ID] = true
	}
	for _, id := range state.News.IDs {
		if !available[id] {
			return cacheState{}, errors.New("ID pendente ausente ou duplicado no cache do catálogo")
		}
		delete(available, id)
	}
	return state, nil
}

func writeCacheState(ctx context.Context, cache *os.Root, state cacheState) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	info, err := cache.Lstat(catalogCacheFile)
	if err == nil && (!info.Mode().IsRegular() || !privateCacheEntry(info)) {
		return errors.New("o cache do catálogo deve ser um arquivo privado, sem link simbólico")
	}
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		return err
	}

	data, err := json.Marshal(state)
	if err != nil {
		return err
	}
	if len(data) > maxCacheBytes {
		return errors.New("o cache do catálogo excede o limite de tamanho")
	}
	temporary := ".catalog-" + rand.Text() + ".tmp"
	file, err := openCacheFile(cache, temporary, os.O_WRONLY|os.O_CREATE|os.O_EXCL)
	if err != nil {
		return err
	}
	defer func() { _ = cache.Remove(temporary) }()
	if err := profilefile.WriteAndClose(file, data, 0600); err != nil {
		return err
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	return cache.Rename(temporary, catalogCacheFile)
}
