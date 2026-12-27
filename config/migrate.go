package config

import (
	"bytes"
	"errors"
	"fmt"
	"io"
	"os"
	"strconv"

	"github.com/alexeiev/sshControl/internal/profilefile"
	"gopkg.in/yaml.v3"
)

// CurrentSchemaVersion é a versão do config.yaml aceita por este binário.
const CurrentSchemaVersion = len(configMigrations)

// Cada posição corresponde à versão de origem da migração.
var configMigrations = [...]func(*yaml.Node) error{migrateV0ToV1}

type configDocument struct {
	node    yaml.Node
	version int
	data    []byte
	mode    os.FileMode
}

func readConfigDocument(path string) (*configDocument, error) {
	info, err := os.Stat(path)
	if err != nil {
		return nil, err
	}
	if !info.Mode().IsRegular() {
		return nil, fmt.Errorf("%q deve ser um arquivo de configuração regular", path)
	}
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	doc, err := parseConfigDocument(data)
	if err != nil {
		return nil, err
	}
	doc.mode = info.Mode()
	return doc, nil
}

func parseConfigDocument(data []byte) (*configDocument, error) {
	doc := &configDocument{data: data}
	decoder := yaml.NewDecoder(bytes.NewReader(data))
	if err := decoder.Decode(&doc.node); err != nil {
		return nil, fmt.Errorf("erro ao ler YAML: %w", err)
	}
	var extra yaml.Node
	if err := decoder.Decode(&extra); !errors.Is(err, io.EOF) {
		if err != nil {
			return nil, fmt.Errorf("erro ao ler YAML: %w", err)
		}
		return nil, errors.New("config.yaml deve conter um único documento YAML")
	}
	if len(doc.node.Content) != 1 || doc.root().Kind != yaml.MappingNode {
		return nil, errors.New("config.yaml deve conter um mapa YAML na raiz")
	}

	// Decodifica inclusive as extensões desconhecidas para detectar chaves
	// duplicadas e resolver aliases e valores herdados antes de verificar a versão.
	var values map[string]any
	if err := doc.root().Decode(&values); err != nil {
		return nil, fmt.Errorf("config.yaml inválido: %w", err)
	}
	if value, exists := values["schema_version"]; exists {
		version, ok := value.(int)
		if !ok || version < 1 {
			return nil, errors.New("schema_version deve ser um inteiro positivo")
		}
		if version > CurrentSchemaVersion {
			return nil, fmt.Errorf("schema_version %d é maior que a versão suportada (%d). Atualize o sc para usar este perfil", version, CurrentSchemaVersion)
		}
		doc.version = version
	}
	settings := configField(doc.root(), "config")
	if mcp := dereference(configField(settings, "mcp")); mcp != nil {
		if mcp.Kind != yaml.MappingNode {
			return nil, errors.New("config.mcp deve ser um mapa YAML")
		}
		if enabled := dereference(configField(mcp, "enabled")); enabled != nil && enabled.ShortTag() != "!!bool" {
			return nil, errors.New("config.mcp.enabled deve ser um booleano")
		}
	}
	return doc, nil
}

func (doc *configDocument) root() *yaml.Node {
	return doc.node.Content[0]
}

func (doc *configDocument) decode() (*ConfigFile, error) {
	var cfg ConfigFile
	if err := doc.root().Decode(&cfg); err != nil {
		return nil, fmt.Errorf("config.yaml inválido: %w", err)
	}
	cfg.applyDefaults()
	return &cfg, nil
}

func readCurrentConfig(path string) (*configDocument, *ConfigFile, error) {
	doc, err := readConfigDocument(path)
	if err != nil {
		return nil, nil, err
	}
	if doc.version != CurrentSchemaVersion {
		return nil, nil, errors.New("migração do config.yaml é necessária antes de gravá-lo")
	}
	cfg, err := doc.decode()
	return doc, cfg, err
}

func marshalConfig(value any) ([]byte, error) {
	data, err := yaml.Marshal(value)
	if err != nil {
		return nil, fmt.Errorf("erro ao serializar configuração: %w", err)
	}
	data = []byte("---\n" + string(data) + "...\n")
	doc, err := parseConfigDocument(data)
	if err != nil {
		return nil, err
	}
	_, err = doc.decode()
	return data, err
}

// MigrateConfig atualiza um config.yaml existente para a versão atual.
func MigrateConfig(filename string) error {
	_, _, err := prepareConfigFile(filename, false)
	return err
}

func prepareConfigFile(filename string, allowCreate bool) (bool, string, error) {
	path, err := configTarget(filename)
	if err != nil {
		return false, "", err
	}
	doc, err := readConfigDocument(path)
	if err == nil && doc.version == CurrentSchemaVersion {
		_, err := doc.decode()
		return false, "", err
	}
	if err != nil && (!allowCreate || !errors.Is(err, os.ErrNotExist)) {
		return false, "", err
	}

	var created bool
	var backup string
	err = profilefile.WithLock(path, func() error {
		doc, err := readConfigDocument(path)
		if allowCreate && errors.Is(err, os.ErrNotExist) {
			if err := profilefile.WriteAtomic(path, []byte(defaultConfigTemplate), 0600); err != nil {
				return err
			}
			created = true
			return nil
		}
		if err != nil {
			return err
		}
		if doc.version == CurrentSchemaVersion {
			_, err := doc.decode()
			return err
		}
		for version := doc.version; version < CurrentSchemaVersion; version++ {
			if err := configMigrations[version](doc.root()); err != nil {
				return err
			}
			setConfigField(doc.root(), "schema_version", scalar("!!int", strconv.Itoa(version+1)))
		}
		data, err := marshalConfig(&doc.node)
		if err != nil {
			return err
		}
		backup, err = backupConfig(path, doc.version, doc.data, doc.mode)
		if err != nil {
			return err
		}
		return profilefile.WriteAtomic(path, data, doc.mode)
	})
	return created, backup, err
}

func migrateV0ToV1(root *yaml.Node) error {
	settings, err := editConfigContainer(root, "config", yaml.MappingNode)
	if err != nil {
		return err
	}
	mcp, err := editConfigContainer(settings, "mcp", yaml.MappingNode)
	if err != nil {
		return err
	}
	if configField(mcp, "enabled") == nil {
		setConfigField(mcp, "enabled", scalar("!!bool", "false"))
	}
	if configField(settings, "proxy_port") == nil {
		setConfigField(settings, "proxy_port", scalar("!!int", "9999"))
	}

	var template yaml.Node
	if err := yaml.Unmarshal([]byte(defaultConfigTemplate), &template); err != nil {
		return err
	}
	templateRoot := template.Content[0]
	templateSettings := configField(templateRoot, "config")
	for _, key := range []string{"users", "jump_hosts"} {
		repairLegacyItems(settings, key, configField(templateSettings, key))
	}
	repairLegacyItems(root, "hosts", configField(templateRoot, "hosts"))
	return nil
}

// repairLegacyItems reaplica os reparos antigos apenas nos registros presentes.
func repairLegacyItems(parent *yaml.Node, key string, template *yaml.Node) {
	value := dereference(configField(parent, key))
	if value == nil || value.Kind != yaml.SequenceNode {
		return
	}
	items, err := editConfigContainer(parent, key, yaml.SequenceNode)
	if err != nil {
		return // A leitura tipada indica inconsistências no documento candidato.
	}
	for i, item := range items.Content {
		effective := dereference(item)
		if effective.Kind != yaml.MappingNode {
			continue
		}
		if effective != item {
			effective = copyContainer(item)
			items.Content[i] = effective
		}
		repairLegacyFields(effective, template.Content[0], true)
	}
}

func repairLegacyFields(item, template *yaml.Node, repairScalars bool) {
	for i := 0; i < len(template.Content); i += 2 {
		name := template.Content[i].Value
		defaultValue := template.Content[i+1]
		value := dereference(configField(item, name))
		if value == nil || (repairScalars && isLegacyEmptyNumber(value, defaultValue)) {
			setConfigField(item, name, emptyTemplateValue(defaultValue))
		} else if value.Kind == yaml.MappingNode && defaultValue.Kind == yaml.MappingNode {
			child, err := editConfigContainer(item, name, yaml.MappingNode)
			if err == nil {
				repairLegacyFields(child, defaultValue, false)
			}
		}
	}
}

func isLegacyEmptyNumber(value, template *yaml.Node) bool {
	return value.ShortTag() == "!!str" && value.Value == "" && isTypedScalar(template)
}

func isTypedScalar(node *yaml.Node) bool {
	switch node.ShortTag() {
	case "!!int", "!!float", "!!bool":
		return true
	default:
		return false
	}
}

func emptyTemplateValue(template *yaml.Node) *yaml.Node {
	switch template.Kind {
	case yaml.MappingNode:
		node := &yaml.Node{Kind: yaml.MappingNode, Tag: "!!map"}
		repairLegacyFields(node, template, false)
		return node
	case yaml.SequenceNode:
		return &yaml.Node{Kind: yaml.SequenceNode, Tag: "!!seq", Style: yaml.FlowStyle}
	}
	if isTypedScalar(template) {
		return scalar(template.ShortTag(), template.Value)
	}
	return scalar("!!str", "")
}
