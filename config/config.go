package config

import (
	"errors"
	"fmt"
	"os"
	"strconv"
	"strings"

	"github.com/alexeiev/sshControl/internal/profilefile"
	"gopkg.in/yaml.v3"
)

// User representa um usuário com suas chaves SSH
type User struct {
	Name    string   `yaml:"name"`
	SSHKeys []string `yaml:"ssh_keys"`
}

// JumpHost representa um jump host configurado
type JumpHost struct {
	Name           string          `yaml:"name"`
	Host           string          `yaml:"host"`
	User           string          `yaml:"user"`
	Port           int             `yaml:"port"`
	LocalPortSOCKS int             `yaml:"local_port_socks,omitempty"` // Porta local do proxy SOCKS5 usada pelo 'sc tunnel' (padrão: 4000)
	Routes         *JumpHostRoutes `yaml:"routes,omitempty"`           // Rotas criadas antes do 'sc tunnel' para alcançar o jump host
}

func (j *JumpHost) UnmarshalYAML(node *yaml.Node) error {
	type fields JumpHost
	if err := node.Decode((*fields)(j)); err != nil {
		return err
	}
	if configField(node, "port") == nil {
		j.Port = 22
	}
	return nil
}

// JumpHostRoutes define rotas estáticas necessárias para alcançar o jump host
// (ex: quando a VPN está em outro equipamento da rede local)
type JumpHostRoutes struct {
	Gateway  string   `yaml:"gateway,omitempty"`  // Gateway das rotas (ex: 192.168.1.36)
	Networks []string `yaml:"networks,omitempty"` // Redes em notação CIDR (ex: 10.0.0.0/8)
}

// MCPConfig controla a publicação de actions no servidor MCP do perfil.
type MCPConfig struct {
	Enabled bool `yaml:"enabled"`
}

// HasRoutes indica se o jump host possui gateway e redes configurados
func (j *JumpHost) HasRoutes() bool {
	return j.Routes != nil && j.Routes.Gateway != "" && len(j.Routes.Networks) > 0
}

// Config representa a seção de configuração global
type Config struct {
	MCP          MCPConfig  `yaml:"mcp"`
	DefaultUser  string     `yaml:"default_user"`
	AutoCreate   bool       `yaml:"auto_create"`    // Se true, salva hosts não cadastrados automaticamente
	DirCpDefault string     `yaml:"dir_cp_default"` // Diretório padrão para downloads (ex: ~/sshControl)
	User         []User     `yaml:"users"`
	JumpHosts    []JumpHost `yaml:"jump_hosts"`
	Proxy        string     `yaml:"proxy"`      // IP:PORT do proxy (ex: 10.0.230.100:8080)
	ProxyPort    int        `yaml:"proxy_port"` // Porta local no host remoto (ex: 9999)
}

// Host representa um host SSH
type Host struct {
	Name string   `yaml:"name"`
	Host string   `yaml:"host"`
	Port int      `yaml:"port"`
	Tags []string `yaml:"tags"`
}

func (h *Host) UnmarshalYAML(node *yaml.Node) error {
	type fields Host
	if err := node.Decode((*fields)(h)); err != nil {
		return err
	}
	if configField(node, "port") == nil {
		h.Port = 22
	}
	return nil
}

// ConfigFile representa a estrutura completa do arquivo YAML
type ConfigFile struct {
	SchemaVersion int    `yaml:"schema_version"`
	Config        Config `yaml:"config"`
	Hosts         []Host `yaml:"hosts"`
}

// LoadConfig valida e carrega o arquivo de configuração sem gravá-lo.
func LoadConfig(filename string) (*ConfigFile, error) {
	doc, err := readConfigDocument(filename)
	if err != nil {
		return nil, fmt.Errorf("erro ao ler %s: %w", filename, err)
	}
	return doc.decode()
}

// ValidateEffectiveUserSSHKeys valida as chaves SSH apenas do usuário efetivo
// Deve ser chamada após determinar qual usuário será usado na conexão
func ValidateEffectiveUserSSHKeys(user *User) {
	if user == nil {
		return
	}
	warnings := ValidateSSHKeyPairs(user)
	for _, warning := range warnings {
		fmt.Fprintf(os.Stderr, "⚠️  Aviso: %s\n", warning)
	}
}

// applyDefaults aplica valores padrão para campos não definidos na configuração
func (c *ConfigFile) applyDefaults() {
	// Define valor padrão para dir_cp_default se não estiver configurado
	if c.Config.DirCpDefault == "" {
		c.Config.DirCpDefault = "~/sshControl"
	}
}

// FindUser procura um usuário pelo nome
func (c *ConfigFile) FindUser(name string) *User {
	for i := range c.Config.User {
		if c.Config.User[i].Name == name {
			return &c.Config.User[i]
		}
	}
	return nil
}

// GetUserByIndex retorna um usuário pelo índice (1-based)
func (c *ConfigFile) GetUserByIndex(index int) *User {
	if index < 1 || index > len(c.Config.User) {
		return nil
	}
	return &c.Config.User[index-1]
}

// ResolveUser resolve um usuário por nome ou índice
// Aceita: "ubuntu" ou "1", "2", etc.
// Só trata como índice se a string for inteiramente numérica; caso contrário, busca por nome
func (c *ConfigFile) ResolveUser(identifier string) *User {
	if identifier == "" {
		return nil
	}

	// Só é índice se a string inteira for um número
	if index, err := strconv.Atoi(identifier); err == nil {
		return c.GetUserByIndex(index)
	}

	// Não é número, busca por nome
	return c.FindUser(identifier)
}

// GetProxyConfig retorna a configuração de proxy validada
func (c *Config) GetProxyConfig() (address string, port int, configured bool) {
	if c.Proxy == "" {
		return "", 0, false
	}

	port = c.ProxyPort
	if port == 0 {
		port = 9999 // porta padrão
	}

	return c.Proxy, port, true
}

// GetDownloadDir retorna o diretório padrão para downloads
// Se não configurado, retorna ~/sshControl como padrão
func (c *Config) GetDownloadDir() string {
	if c.DirCpDefault != "" {
		return ExpandHomePath(c.DirCpDefault)
	}
	// Padrão: ~/sshControl
	home, _ := os.UserHomeDir()
	return home + "/sshControl"
}

// GetDefaultUser retorna o primeiro usuário da configuração
func (c *ConfigFile) GetDefaultUser() *User {
	// Primeiro tenta usar o default_user configurado
	if c.Config.DefaultUser != "" {
		if user := c.FindUser(c.Config.DefaultUser); user != nil {
			return user
		}
	}

	// Fallback: retorna o primeiro usuário da lista
	if len(c.Config.User) > 0 {
		return &c.Config.User[0]
	}

	return nil
}

// GetEffectiveUser determina qual usuário usar baseado na precedência
// Prioridade: 1. selectedUser (via flag -u), 2. default_user, 3. primeiro da lista
func (c *ConfigFile) GetEffectiveUser(selectedUser *User) *User {
	if selectedUser != nil {
		return selectedUser
	}
	return c.GetDefaultUser()
}

// GetSSHKey retorna a primeira chave SSH disponível para o usuário
// Deprecated: Use GetSSHKeys para obter todas as chaves
func (c *ConfigFile) GetSSHKey(username string) string {
	for _, user := range c.Config.User {
		if user.Name == username && len(user.SSHKeys) > 0 {
			return ExpandHomePath(user.SSHKeys[0])
		}
	}
	return ""
}

// GetSSHKeys retorna todas as chaves SSH disponíveis para o usuário
func (c *ConfigFile) GetSSHKeys(username string) []string {
	for _, user := range c.Config.User {
		if user.Name == username && len(user.SSHKeys) > 0 {
			keys := make([]string, len(user.SSHKeys))
			for i, key := range user.SSHKeys {
				keys[i] = ExpandHomePath(key)
			}
			return keys
		}
	}
	return nil
}

// FindHost procura um host pelo nome
func (c *ConfigFile) FindHost(name string) *Host {
	for i := range c.Hosts {
		if c.Hosts[i].Name == name {
			return &c.Hosts[i]
		}
	}
	return nil
}

// FindHostByAddress procura um host pelo endereço (campo host)
func (c *ConfigFile) FindHostByAddress(address string) *Host {
	for i := range c.Hosts {
		if c.Hosts[i].Host == address {
			return &c.Hosts[i]
		}
	}
	return nil
}

// HasTag verifica se um host possui uma tag específica
func (h *Host) HasTag(tag string) bool {
	tagLower := strings.ToLower(tag)
	for _, t := range h.Tags {
		if strings.ToLower(t) == tagLower {
			return true
		}
	}
	return false
}

// IsAutoCreated verifica se o host foi criado automaticamente
func (h *Host) IsAutoCreated() bool {
	return h.HasTag("autocreated")
}

// AddHost adiciona um novo host à configuração (em memória)
func (c *ConfigFile) AddHost(host Host) {
	c.Hosts = append(c.Hosts, host)
}

// SaveConfig grava uma definição completa. Para auto_create use SaveDiscoveredHosts.
func (c *ConfigFile) SaveConfig(filename string) error {
	snapshot := *c
	if snapshot.SchemaVersion == 0 {
		snapshot.SchemaVersion = CurrentSchemaVersion
	}
	if snapshot.SchemaVersion != CurrentSchemaVersion {
		return fmt.Errorf("schema_version %d não pode ser gravada por este sc", snapshot.SchemaVersion)
	}
	data, err := marshalConfig(&snapshot)
	if err != nil {
		return err
	}
	path, err := configTarget(filename)
	if err != nil {
		return err
	}
	if _, _, err := readCurrentConfig(path); err != nil && !errors.Is(err, os.ErrNotExist) {
		return err
	}
	return profilefile.WithLock(path, func() error {
		doc, _, err := readCurrentConfig(path)
		if errors.Is(err, os.ErrNotExist) {
			return profilefile.WriteAtomic(path, data, 0600)
		}
		if err != nil {
			return err
		}
		return profilefile.WriteAtomic(path, data, doc.mode)
	})
}

// SaveDiscoveredHosts acrescenta hosts à versão mais recente do arquivo.
func SaveDiscoveredHosts(filename string, hosts []Host) ([]Host, error) {
	if len(hosts) == 0 {
		return nil, nil
	}
	path, err := configTarget(filename)
	if err != nil {
		return nil, err
	}
	if _, cfg, err := readCurrentConfig(path); err != nil || !cfg.Config.AutoCreate {
		return nil, err
	}
	var added []Host
	err = profilefile.WithLock(path, func() error {
		doc, cfg, err := readCurrentConfig(path)
		if err != nil || !cfg.Config.AutoCreate {
			return err
		}
		for _, host := range hosts {
			if cfg.FindHost(host.Name) != nil || cfg.FindHostByAddress(host.Host) != nil {
				continue
			}
			cfg.AddHost(host)
			added = append(added, host)
		}
		if len(added) == 0 {
			return nil
		}
		list, err := editConfigContainer(doc.root(), "hosts", yaml.SequenceNode)
		if err != nil {
			return err
		}
		for _, host := range added {
			var entry yaml.Node
			if err := entry.Encode(host); err != nil {
				return err
			}
			list.Content = append(list.Content, &entry)
		}
		data, err := marshalConfig(&doc.node)
		if err != nil {
			return err
		}
		return profilefile.WriteAtomic(path, data, doc.mode)
	})
	if err != nil {
		return nil, err
	}
	return added, nil
}

// FindHostsByTag retorna todos os hosts que possuem a tag especificada
func (c *ConfigFile) FindHostsByTag(tag string) []Host {
	return c.FindHostsByTags([]string{tag})
}

// FindHostsByTags retorna os hosts que possuem TODAS as tags especificadas (interseção)
func (c *ConfigFile) FindHostsByTags(tags []string) []Host {
	if len(tags) == 0 {
		return nil
	}

	var hosts []Host
	for i := range c.Hosts {
		if c.Hosts[i].HasAllTags(tags) {
			hosts = append(hosts, c.Hosts[i])
		}
	}
	return hosts
}

// HasAllTags verifica se o host possui todas as tags informadas
func (h *Host) HasAllTags(tags []string) bool {
	for _, tag := range tags {
		if !h.HasTag(tag) {
			return false
		}
	}
	return true
}

// GetAllTags retorna todas as tags únicas cadastradas nos hosts
func (c *ConfigFile) GetAllTags() []string {
	tagSet := make(map[string]bool)
	for _, host := range c.Hosts {
		for _, tag := range host.Tags {
			tagSet[tag] = true
		}
	}

	var tags []string
	for tag := range tagSet {
		tags = append(tags, tag)
	}
	return tags
}

// GetHostsForTUI retorna hosts filtrados para exibição na TUI
// Exclui hosts com a tag "autocreated"
func (c *ConfigFile) GetHostsForTUI() []Host {
	var hosts []Host
	for _, host := range c.Hosts {
		if !host.IsAutoCreated() {
			hosts = append(hosts, host)
		}
	}
	return hosts
}

// FindJumpHost procura um jump host pelo nome
func (c *ConfigFile) FindJumpHost(name string) *JumpHost {
	for i := range c.Config.JumpHosts {
		if c.Config.JumpHosts[i].Name == name {
			return &c.Config.JumpHosts[i]
		}
	}
	return nil
}

// GetJumpHostByIndex retorna um jump host pelo índice (1-based)
func (c *ConfigFile) GetJumpHostByIndex(index int) *JumpHost {
	if index < 1 || index > len(c.Config.JumpHosts) {
		return nil
	}
	return &c.Config.JumpHosts[index-1]
}

// ResolveJumpHost resolve um jump host por nome ou índice
// Aceita: "jumpname" ou "1", "2", etc.
// Só trata como índice se a string for inteiramente numérica; caso contrário, busca por nome
func (c *ConfigFile) ResolveJumpHost(identifier string) *JumpHost {
	if identifier == "" {
		return nil
	}

	// Só é índice se a string inteira for um número
	if index, err := strconv.Atoi(identifier); err == nil {
		return c.GetJumpHostByIndex(index)
	}

	// Não é número, busca por nome
	return c.FindJumpHost(identifier)
}

// GetJumpHostSSHKey retorna a chave SSH do usuário configurado no jump host
// Deprecated: Use GetJumpHostSSHKeys para obter todas as chaves
func (c *ConfigFile) GetJumpHostSSHKey(jumpHost *JumpHost) string {
	if jumpHost == nil {
		return ""
	}

	// Busca o usuário do jump host no config
	user := c.FindUser(jumpHost.User)
	if user == nil || len(user.SSHKeys) == 0 {
		return ""
	}

	return ExpandHomePath(user.SSHKeys[0])
}

// GetJumpHostSSHKeys retorna todas as chaves SSH do usuário configurado no jump host
func (c *ConfigFile) GetJumpHostSSHKeys(jumpHost *JumpHost) []string {
	if jumpHost == nil {
		return nil
	}

	// Busca o usuário do jump host no config
	user := c.FindUser(jumpHost.User)
	if user == nil || len(user.SSHKeys) == 0 {
		return nil
	}

	keys := make([]string, len(user.SSHKeys))
	for i, key := range user.SSHKeys {
		keys[i] = ExpandHomePath(key)
	}
	return keys
}

// FormatConnection formata a string de conexão SSH
func FormatConnection(user, host string, port int, sshKey string) string {
	conn := fmt.Sprintf("conexao - %s@%s:%d", user, host, port)
	if sshKey != "" {
		conn += fmt.Sprintf(" -i %s", sshKey)
	}
	return conn
}

func ExpandHomePath(path string) string {
	if strings.HasPrefix(path, "~/") {
		home, _ := os.UserHomeDir()
		return home + path[1:]
	}
	return path
}

// fileExists verifica se um arquivo existe
func fileExists(path string) bool {
	_, err := os.Stat(path)
	return err == nil
}

// ValidateSSHKeyPairs valida se existem arquivos .pub correspondentes às chaves privadas
// Retorna uma lista de avisos para chaves sem par público
func ValidateSSHKeyPairs(user *User) []string {
	var warnings []string

	for _, keyPath := range user.SSHKeys {
		expandedKeyPath := ExpandHomePath(keyPath)

		// Verifica se a chave privada existe
		if !fileExists(expandedKeyPath) {
			warnings = append(warnings, fmt.Sprintf("Chave privada não encontrada para usuário '%s': %s", user.Name, keyPath))
			continue
		}

		// Verifica se o arquivo .pub correspondente existe
		pubKeyPath := expandedKeyPath + ".pub"
		if !fileExists(pubKeyPath) {
			warnings = append(warnings, fmt.Sprintf("Chave pública não encontrada para usuário '%s': %s.pub (auto-instalação desabilitada)", user.Name, keyPath))
		}
	}

	return warnings
}
