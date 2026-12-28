package actions

import (
	"bytes"
	"crypto/rand"
	"crypto/sha256"
	"errors"
	"fmt"
	"os"
	"path/filepath"

	"golang.org/x/sys/unix"
)

const actionBackupsDir = "mcp_backups"

// UpdateDefinition substitui uma revisão confirmada e guarda seu YAML anterior.
// Se a operação falhar depois do backup, o caminho do backup continua disponível.
func UpdateDefinition(profileDir string, data []byte, expectedRevision [sha256.Size]byte, version string) (path, backup string, err error) {
	definition, err := ReadDefinition(bytes.NewReader(data))
	if err != nil {
		return "", "", fmt.Errorf("nova definição inválida: %w", err)
	}
	if err := validateCatalogVersion(version); err != nil {
		return "", "", err
	}
	revision := sha256.Sum256(data)

	err = withCatalogApprovalLock(profileDir, true, func(profile, definitions, roles *os.File) error {
		name, previous, err := findDefinitionForUpdate(definitions, definition.ID)
		if err != nil {
			return err
		}
		if sha256.Sum256(previous) != expectedRevision {
			return fmt.Errorf("a definição local de %q mudou. Inspecione novamente antes de atualizar", definition.ID)
		}
		if err := checkDefinitionForReplacement(definitions, name, expectedRevision); err != nil {
			return err
		}
		oldVersion, err := definitionVersion(definitions, expectedRevision)
		if err != nil {
			return err
		}
		sameBytes := revision == expectedRevision
		if sameBytes && !IsNewerCatalogVersion(version, oldVersion) {
			return fmt.Errorf("a definição de %q já tem os mesmos bytes da publicação e a versão do catálogo não é maior que uma versão local conhecida", definition.ID)
		}
		approvals, err := readCatalogApprovals(roles)
		if err != nil {
			return err
		}
		parent := int(definitions.Fd())
		var temporary string
		if !sameBytes {
			temporary, err = stageActionFile(definitions, data)
			if err != nil {
				return fmt.Errorf("erro ao preparar a nova versão da action: %w", err)
			}
			defer func() { _ = unix.Unlinkat(parent, temporary, 0) }()
		}

		backup, err = backupDefinition(profile, definition.ID, oldVersion, previous)
		if err != nil {
			return fmt.Errorf("erro ao criar backup da action: %w", err)
		}
		if !sameBytes {
			if err := registerDefinitionVersion(definitions, revision, version); err != nil {
				return err
			}
		}
		if err := checkDefinitionForReplacement(definitions, name, expectedRevision); err != nil {
			return err
		}
		// Revogar antes de publicar impede que uma aprovação antiga volte a valer
		// quando a revisão atualizada for idêntica a uma revisão mais antiga.
		_, approvalExisted := approvals[definition.ID]
		if err := revokeCatalogApproval(roles, definition.ID, approvals); err != nil {
			return fmt.Errorf("erro ao revogar a aprovação de %q: %w", definition.ID, err)
		}
		if approvalExisted {
			err = roles.Sync()
		}
		if err == nil {
			err = checkDefinitionForReplacement(definitions, name, expectedRevision)
		}
		if err == nil {
			if sameBytes {
				// Com YAML idêntico, o registro é a última etapa da atualização.
				err = registerDefinitionVersion(definitions, revision, version)
			} else if renameErr := unix.Renameat(parent, temporary, parent, name); renameErr != nil {
				err = fmt.Errorf("erro ao publicar a nova versão de %q: %w", definition.ID, renameErr)
			}
		}
		if err != nil {
			if approvalExisted {
				return fmt.Errorf("a aprovação de %q foi revogada antes da falha: %w", definition.ID, err)
			}
			return err
		}

		path = filepath.Join(definitions.Name(), name)
		return nil
	})
	return path, backup, err
}

func findDefinitionForUpdate(dir *os.File, id string) (string, []byte, error) {
	var name string
	var local []byte
	err := scanInstalledDefinitions(dir, func(candidate, declared string, data []byte) error {
		if declared != id {
			return nil
		}
		if name != "" {
			return fmt.Errorf("ID de action %q ambíguo em %q e %q", id, name, candidate)
		}
		name, local = candidate, data
		return nil
	})
	if err != nil {
		return "", nil, err
	}
	if name == "" {
		return "", nil, fmt.Errorf("definição local regular de %q não encontrada", id)
	}
	if _, err := ReadDefinition(bytes.NewReader(local)); err != nil {
		return "", nil, fmt.Errorf("definição local de %q inválida: %w", id, err)
	}
	return name, local, nil
}

func checkDefinitionForReplacement(dir *os.File, name string, revision [sha256.Size]byte) error {
	var info unix.Stat_t
	if err := unix.Fstatat(int(dir.Fd()), name, &info, unix.AT_SYMLINK_NOFOLLOW); err != nil {
		return fmt.Errorf("erro ao verificar a definição local %q: %w", name, err)
	}
	if info.Mode&unix.S_IFMT != unix.S_IFREG || info.Nlink != 1 {
		return fmt.Errorf("a definição local %q deve ser um arquivo regular sem links", name)
	}
	current, err := readInstallCandidate(dir, name)
	if err != nil {
		return fmt.Errorf("erro ao reler a definição local %q: %w", name, err)
	}
	if sha256.Sum256(current) != revision {
		return fmt.Errorf("a definição local %q mudou. Inspecione novamente antes de atualizar", name)
	}
	return nil
}

func backupDefinition(profile *os.File, id, version string, data []byte) (string, error) {
	dir, err := openCatalogDirectory(profile, actionBackupsDir, true)
	if err != nil {
		return "", err
	}
	defer func() { _ = dir.Close() }()
	temporary, err := stageActionFile(dir, data)
	if err != nil {
		return "", err
	}
	parent := int(dir.Fd())
	defer func() { _ = unix.Unlinkat(parent, temporary, 0) }()

	stem := id + "_local"
	if version != "" {
		stem = id + "_v" + version
	}
	name := stem + ".yaml"
	for {
		err := unix.Linkat(parent, temporary, parent, name, 0)
		if err == nil {
			// Sincronize o backup e sua entrada no perfil antes de substituir a action.
			return filepath.Join(dir.Name(), name), errors.Join(dir.Sync(), profile.Sync())
		}
		if !errors.Is(err, os.ErrExist) {
			return "", err
		}
		name = stem + "_" + rand.Text()[:backupSuffixLength] + ".yaml"
	}
}
