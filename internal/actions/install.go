package actions

import (
	"bytes"
	"crypto/rand"
	"crypto/sha256"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"

	"github.com/alexeiev/sshControl/config"
	"github.com/alexeiev/sshControl/internal/profilefile"
	"golang.org/x/sys/unix"
)

// InstallDefinition grava somente o YAML de uma action que ainda não existe no perfil.
func InstallDefinition(profileDir string, data []byte) (string, error) {
	return installDefinition(profileDir, data, "")
}

// InstallVersionedDefinition registra a versão associada aos bytes exatos da action instalada.
func InstallVersionedDefinition(profileDir string, data []byte, version string) (string, error) {
	if err := validateCatalogVersion(version); err != nil {
		return "", err
	}
	return installDefinition(profileDir, data, version)
}

func installDefinition(profileDir string, data []byte, version string) (string, error) {
	definition, err := ReadDefinition(bytes.NewReader(data))
	if err != nil {
		return "", fmt.Errorf("definição da action inválida: %w", err)
	}
	id := definition.ID
	name := id + ".yaml"
	installed := filepath.Join(profileDir, config.MCPDirName, name)

	err = withCatalogApprovalLock(profileDir, false, func(_ *os.File, dir, roles *os.File) error {
		approvals, err := readCatalogApprovals(roles)
		if err != nil {
			return err
		}
		if _, exists := approvals[id]; exists {
			return fmt.Errorf("a action %q ainda tem uma aprovação local. Revogue-a com sc ai action disable %s e guarde qualquer YAML local da action fora de %s/", id, id, config.MCPDirName)
		}
		if err := checkInstalledID(dir, id); err != nil {
			return err
		}
		if err := ensureNewDefinitionPath(dir, name); err != nil {
			return err
		}
		temporary, err := stageActionFile(dir, data)
		if err != nil {
			return fmt.Errorf("erro ao preparar a instalação de %s: %w", name, err)
		}
		defer func() { _ = unix.Unlinkat(int(dir.Fd()), temporary, 0) }()
		if version != "" {
			if err := registerDefinitionVersion(dir, sha256.Sum256(data), version); err != nil {
				return err
			}
		}
		return publishNewDefinition(dir, temporary, name)
	})
	if err != nil {
		return "", err
	}
	return installed, nil
}

func checkInstalledID(dir *os.File, id string) error {
	return scanInstalledDefinitions(dir, func(name, declaredID string, _ []byte) error {
		if declaredID == id {
			return fmt.Errorf("ID de action %q já presente em %q. Para instalar outra definição, guarde o YAML local fora de %s/", id, name, config.MCPDirName)
		}
		return nil
	})
}

func scanInstalledDefinitions(dir *os.File, visit func(name, id string, data []byte) error) error {
	entries, err := dir.ReadDir(-1)
	if err != nil {
		return fmt.Errorf("erro ao listar as actions instaladas: %w", err)
	}
	for _, entry := range entries {
		extension := filepath.Ext(entry.Name())
		if !entry.Type().IsRegular() || (extension != ".yaml" && extension != ".yml") {
			continue
		}
		data, err := readInstallCandidate(dir, entry.Name())
		if err != nil {
			return fmt.Errorf("erro ao verificar a action local %q: %w", entry.Name(), err)
		}
		// Um arquivo inválido ainda pode declarar o mesmo ID que a nova action.
		root, _ := readYAMLMapping(bytes.NewReader(data))
		if err := visit(entry.Name(), declaredActionID(root), data); err != nil {
			return err
		}
	}
	return nil
}

func readInstallCandidate(dir *os.File, name string) ([]byte, error) {
	fd, err := unix.Openat(int(dir.Fd()), name, unix.O_RDONLY|unix.O_NOFOLLOW|unix.O_NONBLOCK|unix.O_CLOEXEC, 0)
	if err != nil {
		return nil, err
	}
	file := os.NewFile(uintptr(fd), name)
	defer func() { _ = file.Close() }()
	info, err := file.Stat()
	if err != nil {
		return nil, err
	}
	if !info.Mode().IsRegular() {
		return nil, errors.New("a definição local deve ser um arquivo regular")
	}
	return io.ReadAll(file)
}

func ensureNewDefinitionPath(dir *os.File, name string) error {
	var info unix.Stat_t
	err := unix.Fstatat(int(dir.Fd()), name, &info, unix.AT_SYMLINK_NOFOLLOW)
	switch {
	case err == nil:
		return fmt.Errorf("o caminho %q já existe no perfil", name)
	case os.IsNotExist(err):
		return nil
	default:
		return fmt.Errorf("erro ao verificar o caminho %q: %w", name, err)
	}
}

func stageActionFile(dir *os.File, data []byte) (string, error) {
	parent := int(dir.Fd())
	temporary := ".sc-action-" + rand.Text() + ".tmp"
	fd, err := unix.Openat(parent, temporary, unix.O_WRONLY|unix.O_CREAT|unix.O_EXCL|unix.O_CLOEXEC, 0600)
	if err != nil {
		return "", err
	}
	file := os.NewFile(uintptr(fd), temporary)
	if err := profilefile.WriteAndClose(file, data, 0600); err != nil {
		_ = unix.Unlinkat(parent, temporary, 0)
		return "", err
	}
	return temporary, nil
}

func publishNewDefinition(dir *os.File, temporary, name string) error {
	parent := int(dir.Fd())
	// Linkat publica o arquivo completo e falha caso o destino já exista.
	if err := unix.Linkat(parent, temporary, parent, name, 0); err != nil {
		if errors.Is(err, os.ErrExist) {
			return fmt.Errorf("o caminho %q já existe no perfil", name)
		}
		return fmt.Errorf("erro ao instalar %s: %w", name, err)
	}
	return nil
}
