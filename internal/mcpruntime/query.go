package mcpruntime

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"slices"
	"strings"
	"time"
)

// List retorna as sessões deste perfil, da mais recente à mais antiga.
func List(profileDir string) ([]Info, error) {
	runtime, err := openRuntime(profileDir, false)
	if errors.Is(err, os.ErrNotExist) {
		return []Info{}, nil
	}
	if err != nil {
		return nil, err
	}
	defer func() { _ = runtime.Close() }()
	return listRecords(runtime)
}

// OpenLog abre o log registrado dentro dos diretórios privados do perfil.
func (info Info) OpenLog() (*os.File, error) {
	if info.sessionName == "" {
		return nil, errors.New("sessão MCP sem registro de log")
	}
	runtime, err := openRuntime(info.profileDir, false)
	if err != nil {
		return nil, err
	}
	defer func() { _ = runtime.Close() }()
	dir, err := openPrivateRoot(runtime, info.sessionName)
	if err != nil {
		return nil, err
	}
	defer func() { _ = dir.Close() }()
	return openPrivateFile(dir, logFile, os.O_RDONLY)
}

func listRecords(runtime *os.Root) ([]Info, error) {
	entries, err := fs.ReadDir(runtime.FS(), ".")
	if err != nil {
		return nil, err
	}
	records := make([]Info, 0)
	for _, entry := range entries {
		if !strings.HasPrefix(entry.Name(), sessionPrefix) {
			continue
		}
		dir, err := openPrivateRoot(runtime, entry.Name())
		if errors.Is(err, os.ErrNotExist) {
			continue
		}
		if err != nil {
			return nil, err
		}
		info, published, err := inspect(dir)
		_ = dir.Close()
		if err != nil {
			return nil, fmt.Errorf("erro ao ler sessão MCP: %w", err)
		}
		if published {
			records = append(records, info)
		}
	}
	slices.SortFunc(records, func(a, b Info) int {
		if order := b.Started.Compare(a.Started); order != 0 {
			return order
		}
		return strings.Compare(a.sessionName, b.sessionName)
	})
	return records, nil
}

func inspect(dir *os.Root) (Info, bool, error) {
	info, err := readRecord(dir)
	if errors.Is(err, os.ErrNotExist) {
		return Info{}, false, nil
	}
	if err != nil {
		return Info{}, false, err
	}
	lock, err := openPrivateFile(dir, lockFile, os.O_RDONLY)
	if err != nil {
		return Info{}, false, err
	}
	defer func() { _ = lock.Close() }()
	info.Active, err = isActive(lock)
	if err != nil {
		return Info{}, false, err
	}
	info.Ready, err = presentMarker(dir, readyFile)
	if err != nil {
		return Info{}, false, err
	}
	return info, true, nil
}

// Stop solicita o encerramento somente da sessão ativa identificada no perfil.
func Stop(ctx context.Context, profileDir string, pid int) (Info, error) {
	if pid <= 0 {
		return Info{}, errors.New("informe um PID positivo")
	}
	if err := ctx.Err(); err != nil {
		return Info{}, err
	}
	runtime, err := openRuntime(profileDir, false)
	if errors.Is(err, os.ErrNotExist) {
		return Info{}, noActiveSession(pid)
	}
	if err != nil {
		return Info{}, err
	}
	defer func() { _ = runtime.Close() }()
	records, err := listRecords(runtime)
	if err != nil {
		return Info{}, err
	}
	var selected Info
	for _, candidate := range records {
		if candidate.PID != pid || !candidate.Active {
			continue
		}
		if selected.sessionName != "" {
			return Info{}, fmt.Errorf("há mais de uma sessão MCP ativa com PID %d neste perfil", pid)
		}
		selected = candidate
	}
	if selected.sessionName == "" {
		return Info{}, noActiveSession(pid)
	}

	dir, err := openPrivateRoot(runtime, selected.sessionName)
	if err != nil {
		return Info{}, err
	}
	defer func() { _ = dir.Close() }()
	lock, err := openPrivateFile(dir, lockFile, os.O_RDONLY)
	if err != nil {
		return Info{}, err
	}
	defer func() { _ = lock.Close() }()
	if err := ctx.Err(); err != nil {
		return selected, err
	}
	active, err := isActive(lock)
	if err != nil {
		return selected, err
	}
	if !active {
		return Info{}, noActiveSession(pid)
	}
	if err := writeMarker(dir, stopFile); err != nil {
		return selected, err
	}
	return waitForStop(ctx, selected, dir, lock)
}

func waitForStop(ctx context.Context, info Info, dir *os.Root, lock *os.File) (Info, error) {
	ticker := time.NewTicker(pollInterval)
	defer ticker.Stop()
	for {
		active, err := isActive(lock)
		if err != nil {
			return info, err
		}
		if !active {
			info.Active = false
			ready, err := presentMarker(dir, readyFile)
			info.Ready = ready
			return info, err
		}
		select {
		case <-ctx.Done():
			return info, ctx.Err()
		case <-ticker.C:
		}
	}
}

func noActiveSession(pid int) error {
	return fmt.Errorf("nenhuma sessão MCP ativa com PID %d neste perfil", pid)
}
