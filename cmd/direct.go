package cmd

import (
	"fmt"
	"os"
	"os/user"
	"regexp"
	"strconv"
	"strings"

	"github.com/alexeiev/sshControl/config"
)

// Connect processa a conexão direta com um host
// Aceita vários formatos:
// 1. Nome do host do config.yaml: "dns", "traefik"
// 2. user@host:port: "ubuntu@192.168.1.50:22"
// 3. user@host: "ubuntu@192.168.1.50" (porta 22 por padrão)
// 4. host:port: "192.168.1.50:22" (usa usuário especificado ou default)
// 5. host: "192.168.1.50" (usa usuário especificado ou default e porta 22)
func Connect(cfg *config.ConfigFile, configPath string, hostArg string, selectedUser *config.User, jumpHost *config.JumpHost, command string, proxyEnabled bool, askPassword bool, envPassword bool, verbose bool, hostKeys ...HostKeyOptions) {
	var hostname string
	var port int
	var sshKeys []string
	var shouldAutoCreate bool // Flag para indicar se deve criar o host automaticamente

	// Determina o usuário efetivo (flag -u tem precedência sobre default_user)
	effectiveUser := cfg.GetEffectiveUser(selectedUser)
	if effectiveUser == nil {
		fmt.Fprintf(os.Stderr, "Erro: Nenhum usuário configurado\n")
		os.Exit(1)
	}

	// Valida chaves SSH apenas do usuário efetivo
	config.ValidateEffectiveUserSSHKeys(effectiveUser)

	username := effectiveUser.Name
	for _, key := range effectiveUser.SSHKeys {
		sshKeys = append(sshKeys, config.ExpandHomePath(key))
	}

	// Primeiro tenta encontrar no config.yaml
	if host := cfg.FindHost(hostArg); host != nil {
		hostname = host.Host
		port = host.Port
	} else {
		// Se não encontrar, tenta parsear como conexão direta
		host, err := parseDirectConnection(hostArg, effectiveUser)
		if err != nil {
			fmt.Fprintf(os.Stderr, "Erro: %v\n", err)
			fmt.Fprintf(os.Stderr, "Use o formato: user@host:port ou user@host ou host\n")
			os.Exit(1)
		}

		// Se a string incluir um usuário explícito (user@host), usa ele
		if host.parsedUser != "" && host.parsedUser != effectiveUser.Name {
			username = host.parsedUser
			// Tenta obter as chaves SSH desse usuário específico
			if userFromConfig := cfg.FindUser(username); userFromConfig != nil {
				sshKeys = nil // Limpa chaves anteriores
				for _, key := range userFromConfig.SSHKeys {
					sshKeys = append(sshKeys, config.ExpandHomePath(key))
				}
			} else {
				// Usuário não está no config, não usa chave SSH
				sshKeys = nil
			}
		}

		hostname = host.hostname
		port = host.port

		// Verifica se auto_create está habilitado e se o host não existe pelo endereço
		if cfg.Config.AutoCreate && cfg.FindHostByAddress(hostname) == nil {
			shouldAutoCreate = true
		}
	}

	// Busca as chaves SSH do jump host se estiver usando jump host
	var jumpHostSSHKeys []string
	if jumpHost != nil {
		jumpHostSSHKeys = cfg.GetJumpHostSSHKeys(jumpHost)
	}

	// Obtém configuração de proxy
	proxyAddress, proxyPort, proxyConfigured := cfg.Config.GetProxyConfig()
	proxyActive := proxyEnabled && proxyConfigured

	if !proxyActive && proxyEnabled {
		fmt.Fprintf(os.Stderr, "⚠️  Aviso: Proxy solicitado mas não configurado no config.yaml\n")
	}

	// Resolve a senha: -P lê da variável SCPW, -a solicita interativamente
	password, err := ResolvePassword(askPassword, envPassword, fmt.Sprintf("Password for %s@%s: ", username, hostname))
	if err != nil {
		fmt.Fprintf(os.Stderr, "Erro: %v\n", err)
		os.Exit(1)
	}

	// Cria e executa a conexão SSH
	sshConn := NewSSHConnection(
		username,
		hostname,
		port,
		sshKeys,
		password, // Senha (vazia se -a não for especificado, ou fornecida pelo usuário)
		jumpHost,
		jumpHostSSHKeys,
		command,
		proxyActive,
		proxyAddress,
		proxyPort,
		verbose,
		hostKeys...,
	)
	sshConn.InteractivePasswordAllowed = !envPassword

	// Decide se executa comando remoto ou inicia sessão interativa
	if command != "" {
		err = sshConn.ExecuteCommand()
	} else {
		err = sshConn.Connect()
	}

	if err != nil {
		if command == "" {
			fmt.Fprintf(os.Stderr, "\n❌ Erro na conexão SSH: %v\n", err)
		}
		os.Exit(1)
	}

	// Auto-criação do host após conexão bem-sucedida
	if shouldAutoCreate {
		autoCreateHost(configPath, hostArg, hostname, port)
	}
}

// autoCreateHost adiciona um host não cadastrado ao arquivo de configuração
func autoCreateHost(configPath string, name string, hostname string, port int) {
	newHost := config.Host{
		Name: name,
		Host: hostname,
		Port: port,
		Tags: []string{"autocreated"},
	}

	added, err := config.SaveDiscoveredHosts(configPath, []config.Host{newHost})
	if err != nil {
		fmt.Fprintf(os.Stderr, "\n⚠️  Aviso: Não foi possível salvar o host no config.yaml: %v\n", err)
		return
	}
	if len(added) == 0 {
		return
	}

	fmt.Println()
	fmt.Println("━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━")
	fmt.Printf("✅ Host adicionado automaticamente ao config.yaml:\n")
	fmt.Printf("   name: %s\n", name)
	fmt.Printf("   host: %s\n", hostname)
	fmt.Printf("   port: %d\n", port)
	fmt.Printf("   tags: [autocreated]\n")
	fmt.Println()
	fmt.Println("📝 Finalize a configuração do host editando o arquivo:")
	fmt.Printf("   %s\n", configPath)
	fmt.Println("━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━")
}

// parsedHost representa um host parseado de uma string de conexão
type parsedHost struct {
	parsedUser string
	hostname   string
	port       int
}

// parseDirectConnection aplica os defaults ao destino após o parsing.
func parseDirectConnection(input string, effectiveUser *config.User) (*parsedHost, error) {
	parsedUser, hostname, port, err := ParseConnectionString(input)
	if err != nil {
		return nil, err
	}

	// Usuário explícito > usuário efetivo (-u/default_user) > usuário local.
	if parsedUser == "" {
		if effectiveUser != nil {
			parsedUser = effectiveUser.Name
		} else {
			currentUser, err := user.Current()
			if err != nil {
				parsedUser = "root"
			} else {
				parsedUser = currentUser.Username
			}
		}
	}
	return &parsedHost{parsedUser: parsedUser, hostname: hostname, port: port}, nil
}

// ValidateHostFormat valida se o formato da string é válido.
func ValidateHostFormat(input string) bool {
	_, _, _, err := ParseConnectionString(input)
	return err == nil
}

// ParseConnectionString extrai [user@]host[:port] sem escolher um usuário.
// Quando não há user@, retorna usuário vazio para preservar -u e os defaults
// já resolvidos pelo chamador (cp up, cp down e port-forward).
func ParseConnectionString(input string) (username, host string, port int, err error) {
	re := regexp.MustCompile(`^(?:([^@]+)@)?([^:]+)(?::(\d+))?$`)
	matches := re.FindStringSubmatch(input)
	if matches == nil {
		return "", "", 0, fmt.Errorf("formato inválido: '%s'", input)
	}
	username, host, portText := matches[1], matches[2], matches[3]
	port = 22
	if portText != "" {
		port, err = strconv.Atoi(portText)
		if err != nil || port < 1 || port > 65535 {
			return "", "", 0, fmt.Errorf("porta inválida: '%s'", portText)
		}
	}
	if host == "" {
		return "", "", 0, fmt.Errorf("hostname não pode ser vazio")
	}
	return username, host, port, nil
}

// printUsers exibe os usuários cadastrados com seus índices (1-based)
func printUsers(cfg *config.ConfigFile) {
	if len(cfg.Config.User) == 0 {
		fmt.Println("ℹ️  Nenhum usuário cadastrado no config.yaml")
		fmt.Println()
		return
	}

	fmt.Println("👤 Usuários cadastrados:")
	fmt.Println("━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━")
	fmt.Printf("%-5s %-20s %s\n", "Idx", "Nome", "Chaves SSH")
	fmt.Println("━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━")

	for i, u := range cfg.Config.User {
		keys := "-"
		if len(u.SSHKeys) > 0 {
			keys = strings.Join(u.SSHKeys, ", ")
		}
		fmt.Printf("%-5d %-20s %s\n", i+1, u.Name, keys)
	}

	fmt.Println("━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━")
	fmt.Printf("Total: %d usuário(s)\n", len(cfg.Config.User))
	fmt.Println()
}

// ListUsers exibe apenas os usuários cadastrados com seus índices
// Usado pelo filtro especial 'sc -s @users' / 'sc -s @user'
func ListUsers(cfg *config.ConfigFile) {
	fmt.Println()
	printUsers(cfg)
}

// ListServers exibe todos os servidores e jump hosts cadastrados no config
// Se tagFilters não estiver vazio, exibe apenas os servidores que possuem TODAS as tags
func ListServers(cfg *config.ConfigFile, tagFilters []string) {
	fmt.Println()

	// Sem filtro de tag: exibe também os usuários cadastrados
	if len(tagFilters) == 0 {
		printUsers(cfg)
	}

	// Exibe Jump Hosts se houver algum (sempre mostra, independente do filtro)
	if len(cfg.Config.JumpHosts) > 0 {
		fmt.Println("🔗 Jump Hosts cadastrados:")
		fmt.Println("━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━")
		fmt.Printf("%-5s %-20s %-15s %s\n", "Idx", "Nome", "Usuário", "Host:Porta")
		fmt.Println("━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━")

		for i, jh := range cfg.Config.JumpHosts {
			hostPort := fmt.Sprintf("%s:%d", jh.Host, jh.Port)
			fmt.Printf("%-5d %-20s %-15s %s\n", i+1, jh.Name, jh.User, hostPort)
		}

		fmt.Println("━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━")
		fmt.Printf("Total: %d jump host(s)\n", len(cfg.Config.JumpHosts))
		fmt.Println()
	} else {
		fmt.Println("ℹ️  Nenhum jump host cadastrado no config.yaml")
		fmt.Println()
	}

	// Filtra servidores por tag se especificado
	var hostsToShow []config.Host
	if len(tagFilters) > 0 {
		hostsToShow = cfg.FindHostsByTags(tagFilters)
	} else {
		hostsToShow = cfg.Hosts
	}

	// Exibe Servidores
	if len(hostsToShow) == 0 {
		if len(tagFilters) > 0 {
			fmt.Printf("ℹ️  %s\n", noHostsForTagsMessage(tagFilters))
		} else {
			fmt.Println("ℹ️  Nenhum servidor cadastrado no config.yaml")
		}
		fmt.Println()
		return
	}

	if len(tagFilters) == 1 {
		fmt.Printf("📋 Servidores com tag '%s':\n", tagFilters[0])
	} else if len(tagFilters) > 1 {
		fmt.Printf("📋 Servidores com as tags '%s':\n", strings.Join(tagFilters, "' + '"))
	} else {
		fmt.Println("📋 Servidores cadastrados:")
	}
	fmt.Println("━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━")
	fmt.Printf("%-20s %-25s %s\n", "Nome", "Host:Porta", "Tags")
	fmt.Println("━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━")

	for _, host := range hostsToShow {
		hostPort := fmt.Sprintf("%s:%d", host.Host, host.Port)
		tags := "-"
		if len(host.Tags) > 0 {
			tags = strings.Join(host.Tags, ", ")
		}
		fmt.Printf("%-20s %-25s %s\n", host.Name, hostPort, tags)
	}

	fmt.Println("━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━")
	fmt.Printf("Total: %d servidor(es)\n", len(hostsToShow))
	fmt.Println()
}
