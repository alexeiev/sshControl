package config

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strconv"

	"github.com/alexeiev/sshControl/internal/profilefile"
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
		if err := profilefile.WriteAndClose(file, data, mode.Perm()&0600); err != nil {
			return "", errors.Join(fmt.Errorf("erro ao gravar backup da configuração: %w", err), os.Remove(backup))
		}
		return backup, nil
	}
}
