package config

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strconv"

	"golang.org/x/sys/unix"
)

// configTarget resolve o destino real para preservar links na troca atômica
// e usar a mesma trava quando dois caminhos apontam para o mesmo arquivo.
func configTarget(filename string) (string, error) {
	path, err := filepath.EvalSymlinks(filename)
	if err == nil {
		return path, nil
	}
	if !errors.Is(err, os.ErrNotExist) {
		return "", err
	}
	if _, err := os.Lstat(filename); err == nil {
		return "", fmt.Errorf("o destino do link de configuração %q não existe", filename)
	} else if !errors.Is(err, os.ErrNotExist) {
		return "", err
	}
	dir, err := filepath.EvalSymlinks(filepath.Dir(filename))
	if err != nil {
		return "", err
	}
	return filepath.Join(dir, filepath.Base(filename)), nil
}

func withConfigLock(path string, update func() error) error {
	lockPath := filepath.Join(filepath.Dir(path), "."+filepath.Base(path)+".lock")
	file, err := os.OpenFile(lockPath, os.O_CREATE|os.O_RDWR, 0600)
	if err != nil {
		return fmt.Errorf("erro ao abrir trava de configuração: %w", err)
	}
	defer file.Close()
	for {
		err := unix.Flock(int(file.Fd()), unix.LOCK_EX)
		if err == nil {
			return update()
		}
		if !errors.Is(err, unix.EINTR) {
			return fmt.Errorf("erro ao bloquear configuração: %w", err)
		}
	}
}

func writeConfigAtomically(path string, data []byte, mode os.FileMode) error {
	file, err := os.CreateTemp(filepath.Dir(path), ".config-*.yaml")
	if err != nil {
		return fmt.Errorf("erro ao preparar gravação da configuração: %w", err)
	}
	defer os.Remove(file.Name())
	if err := writeConfigFile(file, data, mode.Perm()); err != nil {
		return fmt.Errorf("erro ao gravar configuração: %w", err)
	}
	if err := os.Rename(file.Name(), path); err != nil {
		return fmt.Errorf("erro ao substituir configuração: %w", err)
	}
	return nil
}

func writeConfigFile(file *os.File, data []byte, mode os.FileMode) error {
	_, err := file.Write(data)
	if err == nil {
		err = file.Chmod(mode)
	}
	if err == nil {
		err = file.Sync()
	}
	return errors.Join(err, file.Close())
}

func backupConfig(path string, version int, data []byte, mode os.FileMode) (string, error) {
	base := fmt.Sprintf("%s.v%d.bak", path, version)
	for suffix := 0; ; suffix++ {
		backup := base
		if suffix > 0 {
			backup += "." + strconv.Itoa(suffix)
		}
		file, err := os.OpenFile(backup, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0600)
		if errors.Is(err, os.ErrExist) {
			continue
		}
		if err != nil {
			return "", fmt.Errorf("erro ao criar backup da configuração: %w", err)
		}
		if err := writeConfigFile(file, data, mode.Perm()&0600); err != nil {
			return "", errors.Join(fmt.Errorf("erro ao gravar backup da configuração: %w", err), os.Remove(backup))
		}
		return backup, nil
	}
}
