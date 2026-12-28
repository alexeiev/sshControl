package actions

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"os"
	"path/filepath"

	"github.com/alexeiev/sshControl/config"
	"github.com/alexeiev/sshControl/internal/profilefile"
	"gopkg.in/yaml.v3"
)

const approvalsName = ".approvals.yaml"

type Approval struct {
	Fingerprint string `yaml:"fingerprint"`
	Scope       string `yaml:"scope"`
}

func (a Approval) Allows(action ResolvedAction, mcp bool) bool {
	return a.Fingerprint == action.Fingerprint && (a.Scope == "mcp" || (!mcp && a.Scope == "cli"))
}

type approvalFile struct {
	SchemaVersion int                 `yaml:"schema_version"`
	Approvals     map[string]Approval `yaml:"approvals"`
}

func approvalPath(profileDir string) string {
	return filepath.Join(profileDir, config.MCPRolesDirName, approvalsName)
}

func ReadApprovals(profileDir string) (map[string]Approval, error) {
	path := approvalPath(profileDir)
	info, err := os.Lstat(path)
	if errors.Is(err, os.ErrNotExist) {
		return make(map[string]Approval), nil
	}
	if err != nil {
		return nil, err
	}
	if !info.Mode().IsRegular() {
		return nil, fmt.Errorf("%s deve ser um arquivo regular", path)
	}
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	return decodeApprovals(data, path)
}

func decodeApprovals(data []byte, path string) (map[string]Approval, error) {
	if _, err := readYAMLMapping(bytes.NewReader(data)); err != nil {
		return nil, fmt.Errorf("aprovações inválidas em %s: %w", path, err)
	}
	decoder := yaml.NewDecoder(bytes.NewReader(data))
	decoder.KnownFields(true)
	state := approvalFile{Approvals: make(map[string]Approval)}
	if err := decoder.Decode(&state); err != nil {
		return nil, fmt.Errorf("aprovações inválidas em %s: %w", path, err)
	}
	if state.SchemaVersion != 1 || state.Approvals == nil {
		return nil, fmt.Errorf("formato de aprovações inválido em %s", path)
	}
	for id, approval := range state.Approvals {
		digest, err := hex.DecodeString(approval.Fingerprint)
		if !actionIDPattern.MatchString(id) || err != nil || len(digest) != sha256.Size ||
			(approval.Scope != "cli" && approval.Scope != "mcp") {
			return nil, fmt.Errorf("aprovação inválida de %q em %s", id, path)
		}
	}
	return state.Approvals, nil
}

func writeApprovals(profileDir string, approvals map[string]Approval) error {
	data, err := yaml.Marshal(approvalFile{SchemaVersion: 1, Approvals: approvals})
	if err != nil {
		return err
	}
	return profilefile.WriteAtomic(approvalPath(profileDir), data, 0600)
}

// Enable reabre o perfil sob trava e grava exatamente a revisão confirmada.
func Enable(profileDir string, approved ResolvedAction, mcp bool) error {
	id := approved.Definition.ID
	return profilefile.WithLock(approvalPath(profileDir), func() error {
		catalog, err := Discover(profileDir)
		if err != nil {
			return err
		}
		entry, err := catalog.Find(id)
		if err != nil {
			return err
		}
		cfg, err := config.LoadConfig(filepath.Join(profileDir, config.ConfigFileName))
		if err != nil {
			return err
		}
		current, err := entry.Resolve(profileDir, cfg)
		if err != nil {
			return err
		}
		if current.Fingerprint != approved.Fingerprint {
			return fmt.Errorf("o plano de %q mudou. Revise e confirme a nova versão", id)
		}
		approvals, err := ReadApprovals(profileDir)
		if err != nil {
			return err
		}
		scope := "cli"
		if mcp {
			scope = "mcp"
		}
		approvals[id] = Approval{Fingerprint: approved.Fingerprint, Scope: scope}
		return writeApprovals(profileDir, approvals)
	})
}

// Disable revoga um ID, inclusive após a definição ter sido removida.
func Disable(profileDir, id string) (bool, error) {
	if !actionIDPattern.MatchString(id) {
		return false, fmt.Errorf("ID de action inválido %q", id)
	}
	if _, err := os.Lstat(approvalPath(profileDir)); errors.Is(err, os.ErrNotExist) {
		return false, nil
	} else if err != nil {
		return false, err
	}
	var removed bool
	err := profilefile.WithLock(approvalPath(profileDir), func() error {
		approvals, err := ReadApprovals(profileDir)
		if err != nil {
			return err
		}
		if _, ok := approvals[id]; !ok {
			return nil
		}
		delete(approvals, id)
		if err := writeApprovals(profileDir, approvals); err != nil {
			return err
		}
		removed = true
		return nil
	})
	return removed, err
}
