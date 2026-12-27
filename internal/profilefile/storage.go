package profilefile

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"golang.org/x/sys/unix"
)

// WithLock serializa alterações ao mesmo arquivo do perfil entre processos.
func WithLock(path string, update func() error) error {
	lockName := "." + strings.TrimPrefix(filepath.Base(path), ".") + ".lock"
	lockPath := filepath.Join(filepath.Dir(path), lockName)
	fd, err := unix.Open(lockPath, unix.O_CREAT|unix.O_RDWR|unix.O_CLOEXEC|unix.O_NOFOLLOW, 0600)
	if err != nil {
		return fmt.Errorf("erro ao abrir trava de %s: %w", path, err)
	}
	defer func() { _ = unix.Close(fd) }()
	for {
		err := unix.Flock(fd, unix.LOCK_EX)
		if err == nil {
			return update()
		}
		if !errors.Is(err, unix.EINTR) {
			return fmt.Errorf("erro ao bloquear %s: %w", path, err)
		}
	}
}

// WriteAtomic publica um arquivo completo no mesmo diretório.
func WriteAtomic(path string, data []byte, mode os.FileMode) error {
	file, err := os.CreateTemp(filepath.Dir(path), ".sc-*.tmp")
	if err != nil {
		return fmt.Errorf("erro ao preparar gravação de %s: %w", path, err)
	}
	defer func() { _ = os.Remove(file.Name()) }()
	if err := WriteAndClose(file, data, mode.Perm()); err != nil {
		return fmt.Errorf("erro ao gravar %s: %w", path, err)
	}
	if err := os.Rename(file.Name(), path); err != nil {
		return fmt.Errorf("erro ao substituir %s: %w", path, err)
	}
	return nil
}

// WriteAndClose grava, sincroniza e fecha um arquivo aberto pelo chamador.
func WriteAndClose(file *os.File, data []byte, mode os.FileMode) error {
	_, err := file.Write(data)
	if err == nil {
		err = file.Chmod(mode)
	}
	if err == nil {
		err = file.Sync()
	}
	return errors.Join(err, file.Close())
}
