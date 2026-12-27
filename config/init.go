package config

import (
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
)

// Constantes do sistema
const (
	// ConfigDirName é o nome do diretório de configuração no home
	ConfigDirName = ".sshControl"

	// ConfigFileName é o nome do arquivo de configuração
	ConfigFileName = "config.yaml"
	// MCPDirName e MCPRolesDirName separam actions de vínculos locais.
	MCPDirName      = "mcp"
	MCPRolesDirName = "mcp_roles"
)

// defaultConfigTemplate é o template do arquivo de configuração padrão
const defaultConfigTemplate = `---
schema_version: 1
config:
  mcp:
    enabled: false
  default_user: ubuntu
  auto_create: false            # Se true, salva hosts não cadastrados automaticamente com tag "autocreated"
  dir_cp_default: ~/sshControl  # Diretório padrão para downloads via 'sc cp down'
  proxy: "192.168.0.1:3128"     # IP:PORT do proxy HTTP/HTTPS/FTP na máquina local
  proxy_port: 9999              # Porta local no host remoto para acessar o proxy
  users:
    - name: ubuntu
      ssh_keys:
        - ~/.ssh/ubuntu_id_rsa
        - ~/.ssh/ubuntu_id_ed25519
    - name: devops
      ssh_keys:
        - ~/.ssh/devops_id_rsa
  jump_hosts:
    - name: production-jump
      host: jump.production.example.com
      user: ubuntu
      port: 22
      local_port_socks: 4000  # Porta local do proxy SOCKS5 usada pelo 'sc tunnel' (opcional, padrão: 4000)
      routes:                 # Rotas criadas pelo 'sc tunnel' para alcançar o jump host (opcional, requer sudo)
        gateway: ""           # Equipamento que alcança a rede do jump host (ex: 192.168.1.36)
        networks: []          # Redes em CIDR (ex: [10.0.0.0/8]). Só aplica com gateway e networks preenchidos
    - name: staging-jump
      host: jump.staging.example.com
      user: ubuntu
      port: 22

hosts:
  - name: dns
    host: 192.168.1.31
    port: 22
    tags: 
      - network
      - infra
  - name: traefik
    host: 192.168.1.32
    port: 22
    tags: 
      - web
      - proxy
      - infra
...
`

// InitializeConfigDir prepara o perfil e retorna o caminho de config.yaml.
func InitializeConfigDir() (string, error) {
	return PrepareConfigDir(os.Stdout)
}

// PrepareConfigDir encaminha a apresentação da preparação ao chamador.
func PrepareConfigDir(messages io.Writer) (string, error) {
	configFile, err := GetConfigPath()
	if err != nil {
		return "", err
	}

	configDir := filepath.Dir(configFile)
	if err := os.MkdirAll(configDir, 0700); err != nil {
		return "", fmt.Errorf("erro ao criar diretório %s: %w", configDir, err)
	}
	created, backup, err := prepareConfigFile(configFile, true)
	if err != nil {
		return "", fmt.Errorf("erro ao preparar %s: %w", configFile, err)
	}
	if created {
		_, _ = fmt.Fprintf(messages, "✓ Arquivo de configuração de exemplo criado: %s\n", configFile)
	}
	if backup != "" {
		_, _ = fmt.Fprintf(messages, "✓ Configuração migrada para a versão %d. Backup: %s\n", CurrentSchemaVersion, backup)
	}
	for _, name := range []string{MCPDirName, MCPRolesDirName} {
		path := filepath.Join(configDir, name)
		if err := os.MkdirAll(path, 0700); err != nil {
			return "", fmt.Errorf("erro ao criar diretório %s: %w", path, err)
		}
	}
	return configFile, nil
}

// GetConfigDir resolve o diretório selecionado por SCCONFIG sem criar arquivos.
func GetConfigDir() (string, error) {
	dir := os.Getenv("SCCONFIG")
	if dir == "" || dir == "~" || strings.HasPrefix(dir, "~/") {
		home, err := os.UserHomeDir()
		if err != nil {
			return "", fmt.Errorf("erro ao obter diretório home: %w", err)
		}
		switch dir {
		case "":
			dir = filepath.Join(home, ConfigDirName)
		case "~":
			dir = home
		default:
			dir = filepath.Join(home, dir[2:])
		}
	}
	dir, err := filepath.Abs(dir)
	if err != nil {
		return "", fmt.Errorf("erro ao resolver diretório do perfil: %w", err)
	}
	info, err := os.Stat(dir)
	if os.IsNotExist(err) {
		return dir, nil
	}
	if err != nil {
		return "", fmt.Errorf("erro ao acessar diretório do perfil %s: %w", dir, err)
	}
	if !info.IsDir() {
		if filepath.Base(dir) == ConfigFileName {
			return "", fmt.Errorf("SCCONFIG agora seleciona um diretório. Use SCCONFIG=%q", filepath.Dir(dir))
		}
		return "", fmt.Errorf("SCCONFIG agora seleciona um diretório. Copie %q como config.yaml no diretório do perfil e aponte SCCONFIG para ele", dir)
	}
	return filepath.EvalSymlinks(dir)
}

// GetConfigPath retorna o config.yaml do perfil selecionado.
func GetConfigPath() (string, error) {
	dir, err := GetConfigDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(dir, ConfigFileName), nil
}

// ConfigExists verifica se o arquivo de configuração existe
func ConfigExists() bool {
	configPath, err := GetConfigPath()
	if err != nil {
		return false
	}
	info, err := os.Stat(configPath)
	return err == nil && info.Mode().IsRegular()
}
