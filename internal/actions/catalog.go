package actions

import (
	"bytes"
	"crypto/sha256"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"

	"github.com/alexeiev/sshControl/config"
)

var actionIDPattern = regexp.MustCompile(`^[a-z][a-z0-9_]{0,31}\.[a-z][a-z0-9_]{0,31}$`)

type Entry struct {
	Definition Definition
	revision   [sha256.Size]byte
}

// DefinitionRevision identifica os bytes exatos da definição lida do catálogo.
func (entry Entry) DefinitionRevision() [sha256.Size]byte {
	return entry.revision
}

type Catalog struct {
	Entries  []Entry
	Warnings []error
	invalid  map[string]error
}

// Discover lê as definições regulares do perfil em ordem estável de ID.
func Discover(profileDir string) (Catalog, error) {
	catalog := Catalog{invalid: make(map[string]error)}
	dir := filepath.Join(profileDir, config.MCPDirName)
	files, err := os.ReadDir(dir)
	if errors.Is(err, os.ErrNotExist) {
		return catalog, nil
	}
	if err != nil {
		return catalog, fmt.Errorf("erro ao listar actions: %w", err)
	}
	seen := make(map[string]string)
	for _, file := range files {
		extension := filepath.Ext(file.Name())
		if !file.Type().IsRegular() || (extension != ".yaml" && extension != ".yml") {
			continue
		}
		path := filepath.Join(dir, file.Name())
		data, err := os.ReadFile(path)
		if err != nil {
			catalog.Warnings = append(catalog.Warnings, err)
			continue
		}
		definition, err := ReadDefinition(bytes.NewReader(data))
		id := definition.ID
		if err != nil {
			err = fmt.Errorf("%s: %w", path, err)
			catalog.Warnings = append(catalog.Warnings, err)
			if actionIDPattern.MatchString(id) {
				catalog.invalid[id] = err
			}
		}
		if previous, exists := seen[id]; exists {
			duplicate := fmt.Errorf("ID de action duplicado %q em %s e %s", id, previous, path)
			catalog.invalid[id] = duplicate
			catalog.Warnings = append(catalog.Warnings, duplicate)
		} else if actionIDPattern.MatchString(id) {
			seen[id] = path
		}
		if err == nil {
			catalog.Entries = append(catalog.Entries, Entry{Definition: definition, revision: sha256.Sum256(data)})
		}
	}
	catalog.Entries = slices.DeleteFunc(catalog.Entries, func(entry Entry) bool {
		return catalog.invalid[entry.Definition.ID] != nil
	})
	slices.SortFunc(catalog.Entries, func(a, b Entry) int { return strings.Compare(a.Definition.ID, b.Definition.ID) })
	return catalog, nil
}

func (c Catalog) Find(id string) (Entry, error) {
	if !actionIDPattern.MatchString(id) {
		return Entry{}, fmt.Errorf("ID de action inválido %q", id)
	}
	if err := c.invalid[id]; err != nil {
		return Entry{}, err
	}
	for _, entry := range c.Entries {
		if entry.Definition.ID == id {
			return entry, nil
		}
	}
	return Entry{}, fmt.Errorf("action %q não encontrada em %s/", id, config.MCPDirName)
}
