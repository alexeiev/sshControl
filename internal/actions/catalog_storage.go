package actions

import (
	"cmp"
	"crypto/sha256"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"strings"

	"github.com/alexeiev/sshControl/config"
	"golang.org/x/sys/unix"
	"gopkg.in/yaml.v3"
)

const (
	catalogVersionsDir = ".catalog-versions"
	backupSuffixLength = 12
	// O nome do backup inclui o ID (dois segmentos de até 32 bytes) e um sufixo.
	maxCatalogVersionBytes = unix.NAME_MAX - (32 + 1 + 32) - len("_v_.yaml") - backupSuffixLength
)

var catalogVersionPattern = regexp.MustCompile(`^(0|[1-9][0-9]*)\.(0|[1-9][0-9]*)\.(0|[1-9][0-9]*)$`)

func validateCatalogVersion(version string) error {
	if len(version) > maxCatalogVersionBytes || !catalogVersionPattern.MatchString(version) {
		return fmt.Errorf("versão do catálogo inválida %q", version)
	}
	return nil
}

// IsNewerCatalogVersion compara versões X.Y.Z válidas sem converter os números para inteiros.
func IsNewerCatalogVersion(version, previous string) bool {
	if validateCatalogVersion(version) != nil || validateCatalogVersion(previous) != nil {
		return false
	}
	currentParts := strings.Split(version, ".")
	previousParts := strings.Split(previous, ".")
	for i, current := range currentParts {
		if lengthOrder := cmp.Compare(len(current), len(previousParts[i])); lengthOrder != 0 {
			return lengthOrder > 0
		}
		if current != previousParts[i] {
			return current > previousParts[i]
		}
	}
	return false
}

func openCatalogProfile(profileDir string) (*os.File, error) {
	fd, err := unix.Open(profileDir, unix.O_RDONLY|unix.O_DIRECTORY|unix.O_CLOEXEC, 0)
	if err != nil {
		return nil, fmt.Errorf("erro ao abrir o perfil %s: %w", profileDir, err)
	}
	return os.NewFile(uintptr(fd), profileDir), nil
}

func openCatalogDirectory(parent *os.File, name string, create bool) (*os.File, error) {
	path := filepath.Join(parent.Name(), name)
	if create {
		if err := unix.Mkdirat(int(parent.Fd()), name, 0700); err != nil && !errors.Is(err, os.ErrExist) {
			return nil, fmt.Errorf("erro ao criar %s: %w", path, err)
		}
	}
	fd, err := unix.Openat(int(parent.Fd()), name, unix.O_RDONLY|unix.O_DIRECTORY|unix.O_NOFOLLOW|unix.O_CLOEXEC, 0)
	if err != nil {
		return nil, fmt.Errorf("erro ao abrir %s como diretório sem link simbólico: %w", path, err)
	}
	return os.NewFile(uintptr(fd), path), nil
}

func withCatalogApprovalLock(profileDir string, createRoles bool, update func(profile, definitions, roles *os.File) error) error {
	profile, err := openCatalogProfile(profileDir)
	if err != nil {
		return err
	}
	defer func() { _ = profile.Close() }()
	definitions, err := openCatalogDirectory(profile, config.MCPDirName, false)
	if err != nil {
		return err
	}
	defer func() { _ = definitions.Close() }()
	roles, err := openCatalogDirectory(profile, config.MCPRolesDirName, createRoles)
	if err != nil {
		return err
	}
	defer func() { _ = roles.Close() }()

	// Mesmo arquivo de trava usado por profilefile.WithLock em Enable e Disable.
	lockName := approvalsName + ".lock"
	parent := int(roles.Fd())
	const flags = unix.O_RDWR | unix.O_NOFOLLOW | unix.O_CLOEXEC | unix.O_NONBLOCK
	fd, err := unix.Openat(parent, lockName, flags, 0)
	if errors.Is(err, os.ErrNotExist) {
		fd, err = unix.Openat(parent, lockName, flags|unix.O_CREAT|unix.O_EXCL, 0600)
		if errors.Is(err, os.ErrExist) {
			fd, err = unix.Openat(parent, lockName, flags, 0)
		}
	}
	if err != nil {
		return fmt.Errorf("erro ao abrir a trava de aprovação: %w", err)
	}
	defer func() { _ = unix.Close(fd) }()
	var info unix.Stat_t
	if err := unix.Fstat(fd, &info); err != nil {
		return err
	}
	if info.Mode&unix.S_IFMT != unix.S_IFREG || info.Nlink != 1 {
		return errors.New("a trava de aprovação deve ser um arquivo regular sem links")
	}
	for {
		err := unix.Flock(fd, unix.LOCK_EX)
		if err == nil {
			return update(profile, definitions, roles)
		}
		if !errors.Is(err, unix.EINTR) {
			return fmt.Errorf("erro ao bloquear as aprovações: %w", err)
		}
	}
}

func readCatalogApprovals(roles *os.File) (map[string]Approval, error) {
	data, err := readInstallCandidate(roles, approvalsName)
	if errors.Is(err, os.ErrNotExist) {
		return make(map[string]Approval), nil
	}
	if err != nil {
		return nil, fmt.Errorf("erro ao ler as aprovações: %w", err)
	}
	return decodeApprovals(data, filepath.Join(roles.Name(), approvalsName))
}

func revokeCatalogApproval(roles *os.File, id string, approvals map[string]Approval) error {
	if _, exists := approvals[id]; !exists {
		return nil
	}
	delete(approvals, id)
	data, err := yaml.Marshal(approvalFile{SchemaVersion: 1, Approvals: approvals})
	if err != nil {
		return err
	}
	return replaceCatalogFile(roles, approvalsName, data)
}

func replaceCatalogFile(dir *os.File, name string, data []byte) error {
	temporary, err := stageActionFile(dir, data)
	if err != nil {
		return err
	}
	parent := int(dir.Fd())
	defer func() { _ = unix.Unlinkat(parent, temporary, 0) }()
	return unix.Renameat(parent, temporary, parent, name)
}

// InstalledDefinitionVersion informa a versão registrada para a revisão exata do YAML.
// Uma revisão sem registro pertence ao perfil local e retorna uma versão vazia.
func InstalledDefinitionVersion(profileDir string, revision [sha256.Size]byte) (string, error) {
	profile, err := openCatalogProfile(profileDir)
	if errors.Is(err, os.ErrNotExist) {
		return "", nil
	}
	if err != nil {
		return "", err
	}
	defer func() { _ = profile.Close() }()
	definitions, err := openCatalogDirectory(profile, config.MCPDirName, false)
	if errors.Is(err, os.ErrNotExist) {
		return "", nil
	}
	if err != nil {
		return "", err
	}
	defer func() { _ = definitions.Close() }()
	return definitionVersion(definitions, revision)
}

func definitionVersion(definitions *os.File, revision [sha256.Size]byte) (string, error) {
	versions, err := openCatalogDirectory(definitions, catalogVersionsDir, false)
	if errors.Is(err, os.ErrNotExist) {
		return "", nil
	}
	if err != nil {
		return "", err
	}
	defer func() { _ = versions.Close() }()
	return readDefinitionVersion(versions, revision)
}

func readDefinitionVersion(dir *os.File, revision [sha256.Size]byte) (string, error) {
	name := versionRecordName(revision)
	fd, err := unix.Openat(int(dir.Fd()), name, unix.O_RDONLY|unix.O_NOFOLLOW|unix.O_CLOEXEC|unix.O_NONBLOCK, 0)
	if errors.Is(err, os.ErrNotExist) {
		return "", nil
	}
	if err != nil {
		return "", fmt.Errorf("erro ao abrir o registro de versão da action: %w", err)
	}
	file := os.NewFile(uintptr(fd), name)
	defer func() { _ = file.Close() }()
	var info unix.Stat_t
	if err := unix.Fstat(fd, &info); err != nil {
		return "", err
	}
	if info.Mode&unix.S_IFMT != unix.S_IFREG || info.Mode&0077 != 0 || info.Nlink != 1 {
		return "", errors.New("o registro de versão deve ser um arquivo privado sem links")
	}
	// Um byte para a quebra de linha e outro para detectar tamanho excessivo.
	data, err := io.ReadAll(io.LimitReader(file, int64(maxCatalogVersionBytes+2)))
	if err != nil {
		return "", err
	}
	version, ok := strings.CutSuffix(string(data), "\n")
	if !ok {
		return "", errors.New("registro de versão inválido")
	}
	if err := validateCatalogVersion(version); err != nil {
		return "", err
	}
	return version, nil
}

func registerDefinitionVersion(definitions *os.File, revision [sha256.Size]byte, version string) error {
	versions, err := openCatalogDirectory(definitions, catalogVersionsDir, true)
	if err != nil {
		return err
	}
	defer func() { _ = versions.Close() }()
	current, err := readDefinitionVersion(versions, revision)
	if err != nil {
		return err
	}
	if current == version {
		return nil
	}
	if err := replaceCatalogFile(versions, versionRecordName(revision), []byte(version+"\n")); err != nil {
		return fmt.Errorf("erro ao registrar a versão da action: %w", err)
	}
	return nil
}

func versionRecordName(revision [sha256.Size]byte) string {
	return fmt.Sprintf("%x.txt", revision)
}
