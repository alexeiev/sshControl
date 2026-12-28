package main

import (
	"fmt"
	"os"
	"os/exec"
	"strings"
	"time"

	"github.com/alexeiev/sshControl/cmd"
	"github.com/alexeiev/sshControl/config"
	"github.com/alexeiev/sshControl/updater"
	"github.com/spf13/cobra"
)

var (
	// Informações de versão (injetadas durante o build via ldflags)
	version   = "dev"
	buildDate = "unknown"
	gitCommit = "unknown"

	// Flags do CLI
	username      string
	jumpHost      string
	command       string
	multipleHosts bool
	showServers   bool
	showVersion   bool
	proxyEnabled  bool
	askPassword   bool
	envPassword   bool
	verbose       bool
	ignoreHostKey bool

	// Flags do comando cp
	cpRecursive bool

	// Flag do comando port-forward
	portForwardBind string

	// Flag do comando tunnel
	tunnelPort int
)

var rootCmd = &cobra.Command{
	Use:   "sc [flags] [host]",
	Short: "sshControl - Gerenciador de conexões SSH",
	Long: `sshControl (sc) é um gerenciador de conexões SSH que oferece modos
interativo (TUI) e CLI direto para gerenciar conexões SSH.

Suporta conexões através de jump hosts, execução de comandos remotos,
gerenciamento de múltiplos hosts em paralelo e organização por tags.

Para ver exemplos de uso e manual completo, execute: sc man`,
	Example: `  sc                           # Abre menu interativo (TUI)
  sc <host>                    # Conecta diretamente ao host
  sc -c "comando" <host>       # Executa comando remoto
  sc -c "comando" -l <hosts>   # Executa em múltiplos hosts
  sc -c "comando" -l lista.txt # Lê hosts de um arquivo texto
  sc -s                        # Lista usuários, jump hosts e servidores
  sc -s @tag                   # Lista servidores filtrados por tag
  sc -s @tag1 @tag2            # Lista servidores que possuem todas as tags
  sc -s @users                 # Lista apenas os usuários com seus índices
  sc -u1 <host>                # Usa o usuário de índice 1 do config
  sc ai                        # Exibe os comandos de integração com IA
  sc man                       # Exibe manual completo com exemplos`,
	Args: cobra.ArbitraryArgs,
	Run:  runCommand,
}

var updateCmd = &cobra.Command{
	Use:   "update",
	Short: "Atualiza o sshControl para a versão mais recente",
	Long: `Verifica se há uma nova versão disponível no GitHub e
atualiza automaticamente o binário para a versão mais recente.`,
	Example: `  # Verifica e atualiza para a versão mais recente
  sc update`,
	Run: runUpdate,
}

var manCmd = &cobra.Command{
	Use:   "man",
	Short: "Exibe o manual completo do sshControl",
	Long:  "Exibe o manual completo com exemplos de uso detalhados.",
	Run:   runMan,
}

var cpCmd = &cobra.Command{
	Use:   "cp",
	Short: "Copia arquivos entre local e remoto via SFTP",
	Long: `Copia arquivos e diretórios entre a máquina local e servidores remotos.

Suporta download (down) e upload (up), com opção recursiva para diretórios.`,
}

var pfCmd = &cobra.Command{
	Use:   "port-forward [flags] <host> <local_port:remote_port>",
	Short: "Encaminha uma porta local para uma porta remota via SSH",
	Long: `Cria um túnel SSH para encaminhar conexões de uma porta local para uma porta remota.

Similar ao comando 'kubectl port-forward' ou 'ssh -L', permite acessar serviços
remotos através de uma porta local. Escuta em 127.0.0.1 por padrão.
Use --bind com um endereço IP para escolher a interface de escuta.

O terminal permanece ativo mostrando logs das conexões até que Ctrl+C seja pressionado.`,
	Example: `  # Encaminha porta local 8080 para porta remota 80
  sc port-forward webserver 8080:80

  # Encaminha MySQL local 3307 para MySQL remoto 3306
  sc port-forward db-server 3307:3306

  # Via jump host
  sc port-forward -j production-jump db-prod 5433:5432

  # Com usuário específico
  sc port-forward -u deploy app-server 9000:8080`,
	Args: cobra.ExactArgs(2),
	Run:  runPortForward,
}

var tunnelCmd = &cobra.Command{
	Use:   "tunnel -j <jump_host> [flags]",
	Short: "Abre um tunnel SSH com proxy SOCKS5 local via jump host",
	Long: `Abre um tunnel SSH com o jump host informado e disponibiliza um proxy SOCKS5
local (padrão: localhost:4000) para clientes com autenticação por usuário e senha.
Use o usuário sc e a senha no arquivo privado indicado na abertura do tunnel.

O tunnel roda em background. Use -v para rodar em foreground exibindo o tráfego.

Porta local do proxy (em ordem de prioridade):
  1. Flag --port
  2. Campo local_port_socks do jump host no config.yaml
  3. Padrão: 4000

A resolução de nomes (DNS) é feita no jump host, permitindo acessar
hosts internos da rede remota pelo nome.

Se o jump host tiver routes (gateway + networks) no config.yaml, as rotas
são criadas antes do tunnel (via sudo) e removidas pelo 'sc tunnel stop'.`,
	Example: `  # Abre tunnel via jump host de índice 1 (background)
  sc tunnel -j 1

  # Abre tunnel via jump host por nome, em porta específica
  sc tunnel -j production-jump --port 5000

  # Roda em foreground mostrando o tráfego (Ctrl+C encerra)
  sc tunnel -j 1 -v

  # Solicita senha antes de conectar
  sc tunnel -j 1 -a

  # Lista e encerra tunnels em background
  sc tunnel status
  sc tunnel stop -j 1
  sc tunnel stop`,
	Args: cobra.NoArgs,
	Run:  runTunnel,
}

var tunnelStopCmd = &cobra.Command{
	Use:   "stop [-j <jump_host>]",
	Short: "Encerra tunnels em background (todos, se -j não for informado)",
	Args:  cobra.NoArgs,
	Run:   runTunnelStop,
}

var tunnelStatusCmd = &cobra.Command{
	Use:   "status",
	Short: "Lista os tunnels ativos em background",
	Args:  cobra.NoArgs,
	Run:   runTunnelStatus,
}

var cpDownCmd = &cobra.Command{
	Use:   "down [flags] <host> <caminho_remoto> [destino_local]",
	Short: "Download de arquivo/diretório remoto",
	Long: `Baixa um arquivo ou diretório do servidor remoto para a máquina local.

Se o destino local não for especificado, usa o diretório configurado em dir_cp_default.
Use -r para copiar diretórios recursivamente.`,
	Example: `  sc cp down webserver /var/log/app.log ./
  sc cp down webserver /etc/nginx/nginx.conf /tmp/
  sc cp down -r webserver /etc/nginx/ ./nginx-backup/
  sc cp down -j 1 db-prod /backup/dump.sql ./`,
	Args: cobra.RangeArgs(2, 3),
	Run:  runCpDown,
}

var cpUpCmd = &cobra.Command{
	Use:   "up [flags] <arquivo_local> [destino_remoto] <host>  OU  up -l [flags] <hosts...|arquivo.txt> <arquivo_local> [destino_remoto]",
	Short: "Upload de arquivo/diretório para servidor(es)",
	Long: `Envia um arquivo ou diretório local para servidor(es) remoto(s).

Se o destino remoto não for especificado, usa o diretório home do usuário (~).
Use -l para enviar para múltiplos hosts em paralelo.
Use -r para copiar diretórios recursivamente. Links simbólicos interrompem o envio de diretórios.

Ordem dos argumentos:
  - Host único:      sc cp up <arquivo_local> [destino_remoto] <host>
  - Múltiplos hosts: sc cp up -l <hosts...|arquivo.txt> <arquivo_local> [destino_remoto]`,
	Example: `  sc cp up ./config.yaml webserver              # Envia para ~/config.yaml
  sc cp up ./config.yaml /etc/app/ webserver    # Envia para /etc/app/config.yaml
  sc cp up -l web1 web2 web3 ./script.sh /opt/scripts/
  sc cp up -l lista.txt ./script.sh /opt/scripts/
  sc cp up -r ./dist/ /var/www/html/ webserver
  sc cp up -l app1 app2 -j prod-jump ./app.jar /opt/app/`,
	Args: cobra.MinimumNArgs(2),
	Run:  runCpUp,
}

// showWithPager exibe o conteúdo usando um paginador (less, more) ou saída direta
func showWithPager(content string) {
	// Tenta usar less primeiro (melhor experiência)
	if pagerPath, err := exec.LookPath("less"); err == nil {
		pagerCmd := exec.Command(pagerPath, "-R") // -R para suportar cores/formatação
		pagerCmd.Stdin = strings.NewReader(content)
		pagerCmd.Stdout = os.Stdout
		pagerCmd.Stderr = os.Stderr
		if err := pagerCmd.Run(); err == nil {
			return
		}
	}

	// Fallback para more
	if pagerPath, err := exec.LookPath("more"); err == nil {
		pagerCmd := exec.Command(pagerPath)
		pagerCmd.Stdin = strings.NewReader(content)
		pagerCmd.Stdout = os.Stdout
		pagerCmd.Stderr = os.Stderr
		if err := pagerCmd.Run(); err == nil {
			return
		}
	}

	// Fallback final: saída direta
	fmt.Print(content)
}

func runMan(cobraCmd *cobra.Command, args []string) {
	manual := `
╔══════════════════════════════════════════════════════════════════════════════╗
║                        sshControl (sc) - Manual de Uso                       ║
╚══════════════════════════════════════════════════════════════════════════════╝

DESCRIÇÃO
  sshControl (sc) é um gerenciador de conexões SSH que oferece modo interativo
  (TUI) e CLI direto para gerenciar conexões SSH de forma eficiente.

AUTOR
  Alexeiev Araújo
  @alexeiev

CONFIGURAÇÃO
  O perfil padrão fica em ~/.sshControl/ e contém config.yaml, mcp/ e mcp_roles/.
  Para usar outro perfil, defina: export SCCONFIG=/diretorio-local
  Se usava SCCONFIG com um caminho terminado em config.yaml, informe o diretório pai.
  O sc cria a estrutura do perfil quando necessário e migra configurações antigas
  sem schema_version, preservando uma cópia antes da gravação.
  As actions ficam em mcp/ e os vínculos locais em mcp_roles/.
  Use host, hosts ou tags no vínculo para selecionar alvos. O bloco exclude
  retira destinos dessa seleção. O campo access controla o effect da action.
  Use sc ai action validate <arquivo> para validar uma action sem carregar o perfil.
  Use sc ai action run <id> --host <alias> para limitar uma action de leitura
  aos aliases informados. Repita --host para cada alias do plano aprovado.
  Com config.mcp.enabled: true, sc ai mcp expõe via stdio as actions aprovadas
  com sc ai action enable <id> --mcp. O cliente MCP inicia esse comando.
  Reaprove um vínculo alterado com --mcp para usá-lo na próxima chamada.
  Reconecte o cliente ao adicionar uma action ou mudar sua definição YAML.
  O cliente pode chamar sc ai mcp start --instance <nome>.
  Use sc ai mcp status, sc ai mcp logs --pid <pid> e sc ai mcp stop --pid <pid>.
  Salve a saída de sc ai skill no arquivo SKILL.md de seu agente de IA.
  Use sc ai catalog list, show <id> e install <id> para obter actions
  do catálogo público. Revise o vínculo e aprove a action no perfil local.
  Use sc ai catalog para abrir a lista interativa no terminal.
  Use sc ai catalog list --refresh para atualizar o índice em cache.
  Use sc ai catalog update <id> para revisar novidades e atualizar com backup.
  Os logs MCP ficam em logs/mcp/ dentro do perfil.
  Os logs dos tunnels ficam em ~/.sshControl/logs/tunnels/ e o estado
  dos tunnels fica em ~/.sshControl/tunnels/.

━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━

MODO INTERATIVO (TUI)
  sc                        Abre menu interativo para selecionar host
  sc -u <usuario>           Menu com usuário específico (nome ou índice, ex: -u1)
  sc -j <jump>              Menu via jump host
  sc -p                     Menu com proxy reverso habilitado

━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━

CONEXÃO DIRETA
  sc <host>                        Conecta a host do config.yaml
  sc 192.168.1.50                  Conecta diretamente a IP
  sc ubuntu@192.168.1.50           Especifica usuário
  sc ubuntu@192.168.1.50:2222      Especifica usuário e porta
  sc -j production-jump <host>     Conecta via jump host (por nome)
  sc -j 1 <host>                   Conecta via jump host (por índice)
  sc -p <host>                     Conecta com proxy reverso

━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━

EXECUÇÃO DE COMANDOS REMOTOS (Host Único)
  sc -c "uptime" <host>                   Executa comando no host
  sc -c "df -h" 192.168.1.50              Executa em IP direto
  sc -u deploy -c "systemctl status nginx" <host>
                                          Com usuário específico
  sc -j 1 -c "cat /var/log/app.log" <host>
                                          Via jump host
  sc -a -c "comando" <host>               Solicita senha antes

━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━

EXECUÇÃO EM MÚLTIPLOS HOSTS
  sc -c "uptime" -l web1 web2 web3        Em vários hosts do config
  sc -c "free -h" -l 192.168.1.10 192.168.1.11
                                          Em múltiplos IPs
  sc -c "hostname" -l web1 192.168.1.50   Combina hosts e IPs
  sc -c "uptime" -l lista.txt             Lê hosts de arquivo texto
  sc -j 1 -c "df -h" -l db1 db2 db3       Via jump host
  sc -a -c "uptime" -l web1 web2 web3     Solicita senha uma vez antes

━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━

TAGS (Agrupamento de Hosts)
  Hosts podem ter tags no config.yaml para agrupamento:

  hosts:
    - name: web1
      host: 192.168.1.10
      port: 22
      tags: [web, production]

  Use @tag para executar em todos os hosts de uma tag:
  sc -c "uptime" -l @web                  Todos os hosts com tag "web"
  sc -c "df -h" -l @web @production      Hosts com AMBAS as tags (interseção)
  sc -c "hostname" -l @production server1 Combina tag e host

  Ao informar mais de uma tag, apenas os hosts que possuem TODAS as tags
  são selecionados. Hosts informados diretamente são sempre incluídos.

  Também é possível informar um arquivo texto em -l:
  sc -c "uptime" -l lista.txt             Um host por linha, ou separados por , e ;
  sc -c "uptime" -l @web lista.txt        Combina tags, hosts e arquivo

  Na TUI, digite "/" e busque pelo nome da tag para filtrar.
  Vários termos combinam entre si (ex: "@web @production").

━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━

AUTO-CRIAÇÃO DE HOSTS
  Com auto_create: true no config.yaml, hosts não cadastrados são salvos
  automaticamente após conexão bem-sucedida com a tag "autocreated".

  Hosts com tag "autocreated" não aparecem na TUI, mas podem ser usados:
  sc -c "uptime" -l @autocreated          Executa nos hosts auto-criados
  sc -s                                   Lista inclui hosts autocreated

━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━

CÓPIA DE ARQUIVOS (SFTP)
  Download de arquivos do servidor remoto:
  sc cp down [flags] <host> <remoto> [local]
                                         Baixa arquivo para local
                                         (default: dir_cp_default do config)

  Upload de arquivos para servidor(es):
  sc cp up [flags] <local> [remoto] <host>
                                         Envia arquivo para um host
  sc cp up -l [flags] <hosts...|arquivo.txt> <local> [remoto]
                                         Envia para múltiplos hosts
                                         (default remoto: ~ home do usuário)

  Flags do cp:
  -r, --recursive     Copia diretórios recursivamente
  -l, --list          Envia para múltiplos hosts (apenas up)
  -j, --jump <jump>   Usa jump host
  -u, --user <user>   Usa usuário específico
  -a, --ask-password  Solicita senha antes
  -P, --env-password  Usa a senha da variável de ambiente SCPW

  Exemplos:
  sc cp down webserver /var/log/app.log ./
  sc cp down -r webserver /etc/nginx/ ./nginx-backup/
  sc cp down -j 1 db-prod /backup/dump.sql ./
  sc cp up ./config.yaml webserver
  sc cp up ./config.yaml /etc/app/ webserver
  sc cp up -l web1 web2 web3 ./script.sh /opt/
  sc cp up -l lista.txt ./script.sh /opt/
  sc cp up -l @web ./deploy.sh /opt/
  sc cp up -r ./dist/ /var/www/html/ webserver

━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━

PROXY REVERSO
  Compartilha proxy HTTP/HTTPS/FTP da máquina local com hosts remotos.
  Configure no config.yaml:
    config:
      proxy: "192.168.0.1:3128"
      proxy_port: 9999

  sc -p <host>                            Conecta com proxy habilitado

  No host remoto, configure:
  export {https,http,ftp}_proxy=http://127.0.0.1:9999

━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━

PORT FORWARD (Túnel SSH)
  Encaminha uma porta local para uma porta remota via SSH tunnel.
  Similar ao 'kubectl port-forward' ou 'ssh -L'.

  Sintaxe: sc port-forward [flags] <host> <local_port:remote_port>

  Exemplos:
  sc port-forward webserver 8080:80        Acessa porta 80 remota via localhost:8080
  sc port-forward db-server 3307:3306      Encaminha MySQL
  sc port-forward -j 1 db-prod 5433:5432   Via jump host
  sc port-forward -u deploy app 9000:8080  Com usuário específico

  Por padrão escuta em 127.0.0.1. Use --bind <IP> para escolher outro endereço.
  O terminal permanece ativo mostrando logs das conexões.
  Pressione Ctrl+C para encerrar o túnel.

━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━

TUNNEL SOCKS5 (Proxy via Jump Host)
  Abre um tunnel SSH com um jump host e disponibiliza um proxy SOCKS5 local
  (padrão: localhost:4000). Roda em background. O cliente SOCKS5 precisa
  oferecer autenticação por usuário e senha. Ao abrir o tunnel, o sc indica
  um arquivo privado com as credenciais da sessão, compatível com curl --config.

  Sintaxe: sc tunnel -j <jump_host> [flags]

  Exemplos:
  sc tunnel -j 1                          Abre tunnel em background (localhost:4000)
  sc tunnel -j production-jump --port 5000
                                          Usa a porta local 5000
  sc tunnel -j 1 -v                       Foreground exibindo o tráfego (Ctrl+C encerra)
  sc tunnel -j 1 -a                       Solicita senha antes de conectar
  sc tunnel status                        Lista tunnels ativos
  sc tunnel stop -j 1                     Encerra o tunnel do jump host 1
  sc tunnel stop                          Encerra todos os tunnels

  Porta local: --port > local_port_socks do jump host > 4000
  Configure o cliente para resolver DNS pelo proxy, no jump host.

  Rotas: se o jump host só é alcançável por outro equipamento (ex: VPN em
  outra máquina), configure routes no jump host. As rotas são criadas (via
  sudo) antes do tunnel e removidas pelo 'sc tunnel stop':

  jump_hosts:
    - name: main-jump
      host: 10.177.165.25
      routes:
        gateway: 192.168.1.36
        networks: [10.0.0.0/8]

━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━

COMANDOS ÚTEIS
  sc -s                     Lista usuários, jump hosts e servidores cadastrados
  sc -s @tag                Lista servidores filtrados por tag
  sc -s @tag1 @tag2         Lista servidores que possuem todas as tags
  sc -s @users              Lista apenas os usuários com seus índices
  sc -V, sc --version       Exibe versão do sshControl
  sc update                 Atualiza para versão mais recente
  sc cp                     Copia arquivos via SFTP (veja sc cp --help)
  sc port-forward           Encaminha porta local para remota (veja sc port-forward --help)
  sc tunnel                 Proxy SOCKS5 local via jump host (veja sc tunnel --help)
  sc man                    Exibe este manual
  sc --help                 Exibe ajuda rápida

━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━

FLAGS DISPONÍVEIS
  -u, --user <usuario>      Usuário SSH a ser usado (nome ou índice, ex: ubuntu ou 1)
  -j, --jump <jump>         Jump host (nome ou índice)
  -c, --command <comando>   Comando a executar remotamente
  -l, --list                Modo múltiplos hosts (requer -c)
  -s, --servers             Lista usuários, jump hosts e servidores (use @tag ou @users)
  -p, --proxy               Habilita proxy reverso
  -a, --ask-password        Solicita senha antes de conectar
  -P, --env-password        Usa a senha da variável de ambiente SCPW
  -i, --ignore-host-key     Ignora chave SSH divergente somente nesta execução
  -v, --verbose             Modo debug (informações detalhadas da conexão)
  -V, --version             Exibe versão
  -h, --help                Exibe ajuda

━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━

AUTENTICAÇÃO
  As chaves dos servidores e jump hosts são validadas em ~/.ssh/known_hosts.
  Servidor desconhecido: aceita e salva a chave automaticamente, inclusive
  sem terminal, em lotes e em tunnels em background.
  Chave diferente: recusa a conexão. Após verificar a identidade do servidor,
  -i, --ignore-host-key permite ignorar a divergência somente nesta execução,
  com aviso e sem alterar known_hosts. Outra opção é verificar a identidade
  e remover a entrada antiga do arquivo. Chaves revogadas continuam bloqueadas.

  Ordem de tentativa:
  1. Chave SSH (configurada no config.yaml)
  2. SSH Agent (se disponível)
  3. Senha (interativa ou via -a)

  A flag -a solicita senha antes de tentar conectar, útil para:
  - Primeira conexão (antes de instalar chave)
  - Automações em múltiplos hosts
  - Servidores sem chave configurada

  A flag -P usa a senha da variável de ambiente SCPW, sem prompt.
  Útil para automações não interativas (CI/CD, scripts):
    export SCPW='minha-senha'
    sc -P -c "uptime" webserver
    sc -P -c "df -h" -l @web
  Tem precedência sobre -a. Se SCPW não estiver definida (ou vazia),
  a execução é interrompida com erro.

  Com um salto SSH, -a e -P fornecem a senha do destino final. O salto usa
  suas próprias chaves ou, em modo interativo, pede uma senha separada.
  Em lote e com -P não há prompt do salto. No sc tunnel, o jump host é o
  próprio destino, então -a e -P fornecem a senha dele.

━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━

MAIS INFORMAÇÕES
  Repositório: https://github.com/alexeiev/sshControl
  Issues:      https://github.com/alexeiev/sshControl/issues

`
	showWithPager(manual)
}

func init() {
	rootCmd.PersistentFlags().BoolVarP(&ignoreHostKey, "ignore-host-key", "i", false, "Ignora chave SSH divergente nesta execução, mantendo known_hosts")
	rootCmd.AddCommand(updateCmd)
	rootCmd.AddCommand(manCmd)
	rootCmd.AddCommand(cpCmd)
	rootCmd.AddCommand(pfCmd)
	rootCmd.AddCommand(tunnelCmd)
	rootCmd.AddCommand(cmd.NewAICommand(version, buildDate, gitCommit, writeAgentSkill))
	legacyAction := cmd.NewActionCommand()
	legacyAction.Hidden = true
	legacyMCP := cmd.NewMCPCommand(version, buildDate, gitCommit)
	legacyMCP.Hidden = true
	rootCmd.AddCommand(legacyAction, legacyMCP)
	tunnelCmd.AddCommand(tunnelStopCmd)
	tunnelCmd.AddCommand(tunnelStatusCmd)
	cpCmd.AddCommand(cpDownCmd)
	cpCmd.AddCommand(cpUpCmd)

	rootCmd.Flags().StringVarP(&username, "user", "u", "", "Usuário da configuração a ser usado (nome ou índice, ex: ubuntu ou 1)")
	rootCmd.Flags().StringVarP(&jumpHost, "jump", "j", "", "Jump host a usar (nome ou índice, ex: production-jump ou 1)")
	rootCmd.Flags().StringVarP(&command, "command", "c", "", "Comando a ser executado remotamente")
	rootCmd.Flags().BoolVarP(&multipleHosts, "list", "l", false, "Executa comando em múltiplos hosts (aceita hosts, tags e arquivo texto)")
	rootCmd.Flags().BoolVarP(&showServers, "servers", "s", false, "Lista usuários, jump hosts e servidores (use '@tag' para filtrar ou '@users' para só usuários)")
	rootCmd.Flags().BoolVarP(&showVersion, "version", "V", false, "Exibe a versão do sshControl")
	rootCmd.Flags().BoolVarP(&proxyEnabled, "proxy", "p", false, "Habilita tunnel SSH reverso para compartilhar proxy")
	rootCmd.Flags().BoolVarP(&askPassword, "ask-password", "a", false, "Solicita senha antes de tentar autenticação (útil para automações)")
	rootCmd.Flags().BoolVarP(&envPassword, "env-password", "P", false, "Usa a senha da variável de ambiente SCPW (sem prompt)")
	rootCmd.Flags().BoolVarP(&verbose, "verbose", "v", false, "Modo debug: exibe informações detalhadas da conexão")

	// Flags do comando cp (persistentes para down e up)
	cpCmd.PersistentFlags().BoolVarP(&cpRecursive, "recursive", "r", false, "Copia diretórios recursivamente")
	cpCmd.PersistentFlags().StringVarP(&username, "user", "u", "", "Usuário da configuração a ser usado (nome ou índice)")
	cpCmd.PersistentFlags().StringVarP(&jumpHost, "jump", "j", "", "Jump host a usar (nome ou índice)")
	cpCmd.PersistentFlags().BoolVarP(&askPassword, "ask-password", "a", false, "Solicita senha antes de tentar autenticação")
	cpCmd.PersistentFlags().BoolVarP(&envPassword, "env-password", "P", false, "Usa a senha da variável de ambiente SCPW (sem prompt)")
	cpCmd.PersistentFlags().BoolVarP(&verbose, "verbose", "v", false, "Modo debug: exibe informações detalhadas da conexão")

	// Flag específica do upload para múltiplos hosts
	cpUpCmd.Flags().BoolVarP(&multipleHosts, "list", "l", false, "Envia para múltiplos hosts em paralelo (aceita arquivo texto)")

	// Flags do comando port-forward
	pfCmd.Flags().StringVar(&portForwardBind, "bind", cmd.DefaultPortForwardBind, "Endereço IP local para escutar")
	pfCmd.Flags().StringVarP(&username, "user", "u", "", "Usuário da configuração a ser usado (nome ou índice)")
	pfCmd.Flags().StringVarP(&jumpHost, "jump", "j", "", "Jump host a usar (nome ou índice)")
	pfCmd.Flags().BoolVarP(&askPassword, "ask-password", "a", false, "Solicita senha antes de tentar autenticação")
	pfCmd.Flags().BoolVarP(&envPassword, "env-password", "P", false, "Usa a senha da variável de ambiente SCPW (sem prompt)")
	pfCmd.Flags().BoolVarP(&verbose, "verbose", "v", false, "Modo debug: exibe informações detalhadas da conexão")

	// Flags do comando tunnel
	tunnelCmd.Flags().StringVarP(&jumpHost, "jump", "j", "", "Jump host a usar no tunnel (nome ou índice) - obrigatório")
	tunnelCmd.Flags().StringVarP(&username, "user", "u", "", "Usuário da configuração a ser usado (nome ou índice). Padrão: usuário do jump host")
	tunnelCmd.Flags().IntVar(&tunnelPort, "port", cmd.DefaultSOCKSPort, "Porta local do proxy SOCKS5 (sobrepõe local_port_socks do jump host)")
	tunnelCmd.Flags().BoolVarP(&askPassword, "ask-password", "a", false, "Solicita senha antes de tentar autenticação")
	tunnelCmd.Flags().BoolVarP(&envPassword, "env-password", "P", false, "Usa a senha da variável de ambiente SCPW (sem prompt)")
	tunnelCmd.Flags().BoolVarP(&verbose, "verbose", "v", false, "Roda em foreground exibindo o tráfego e detalhes da conexão")
	tunnelStopCmd.Flags().StringVarP(&jumpHost, "jump", "j", "", "Jump host do tunnel a encerrar (nome ou índice)")
}

func runCommand(cobraCmd *cobra.Command, args []string) {
	// Inicia verificação de atualizações em background (não bloqueante)
	updateResultChan := checkForUpdatesBackground(version)

	// Se a flag -V foi usada, exibe a versão e sai
	if showVersion {
		fmt.Printf("sshControl (sc) versão %s\n", version)
		fmt.Printf("Build: %s\n", buildDate)
		fmt.Printf("Commit: %s\n", gitCommit)
		return
	}

	// Inicializa o diretório de configuração e obtém o caminho do arquivo
	configPath, err := config.InitializeConfigDir()
	if err != nil {
		fmt.Fprintf(os.Stderr, "Erro ao inicializar configuração: %v\n", err)
		os.Exit(1)
	}

	// Carrega o arquivo de configuração
	cfg, err := config.LoadConfig(configPath)
	if err != nil {
		fmt.Fprintf(os.Stderr, "Erro ao carregar %s: %v\n", configPath, err)
		fmt.Fprintf(os.Stderr, "Verifique se o arquivo está no formato correto.\n")
		os.Exit(1)
	}

	// Se a flag -s foi usada, lista os servidores e sai
	// Se houver um argumento adicional com @tag, usa como filtro de tag
	// Múltiplas tags (ex: sc -s @web @prod) filtram hosts que possuem TODAS as tags
	if showServers {
		var tagFilters []string
		for _, arg := range args {
			if !strings.HasPrefix(arg, "@") || len(arg) == 1 {
				fmt.Fprintf(os.Stderr, "Erro: Use @tag para filtrar por tag (ex: sc -s @%s)\n", strings.TrimPrefix(arg, "@"))
				os.Exit(1)
			}
			tagFilters = append(tagFilters, strings.TrimPrefix(arg, "@"))
		}
		// Filtro especial: @users / @user lista apenas os usuários com seus índices
		if len(tagFilters) == 1 && (tagFilters[0] == "users" || tagFilters[0] == "user") {
			cmd.ListUsers(cfg)
			return
		}
		cmd.ListServers(cfg, tagFilters)
		return
	}

	// Resolve o Jump Host se solicitado
	var selectedJumpHost *config.JumpHost
	if jumpHost != "" {
		if len(cfg.Config.JumpHosts) == 0 {
			fmt.Fprintf(os.Stderr, "Erro: Nenhum jump host configurado no config.yaml\n")
			os.Exit(1)
		}

		selectedJumpHost = cfg.ResolveJumpHost(jumpHost)
		if selectedJumpHost == nil {
			fmt.Fprintf(os.Stderr, "Erro: Jump host '%s' não encontrado\n", jumpHost)
			if len(cfg.Config.JumpHosts) > 0 {
				fmt.Fprintf(os.Stderr, "Jump hosts disponíveis:\n")
				for i, jh := range cfg.Config.JumpHosts {
					fmt.Fprintf(os.Stderr, "  %d. %s (%s@%s:%d)\n", i+1, jh.Name, jh.User, jh.Host, jh.Port)
				}
			}
			os.Exit(1)
		}
	}

	// Valida e aplica o usuário se especificado
	var selectedUser *config.User
	if username != "" {
		selectedUser = cfg.ResolveUser(username)
		if selectedUser == nil {
			fmt.Fprintf(os.Stderr, "Erro: Usuário '%s' não encontrado no config.yaml\n", username)
			if len(cfg.Config.User) > 0 {
				fmt.Fprintf(os.Stderr, "Usuários disponíveis (use nome ou índice):\n")
				for i, u := range cfg.Config.User {
					fmt.Fprintf(os.Stderr, "  %d. %s\n", i+1, u.Name)
				}
			}
			os.Exit(1)
		}
	}

	// Validação: -l requer -c
	if multipleHosts && command == "" {
		fmt.Fprintf(os.Stderr, "Erro: A opção -l requer especificar um comando com -c\n")
		fmt.Fprintf(os.Stderr, "Uso: sc -c \"comando\" -l <host1> <host2> ... | arquivo.txt\n")
		os.Exit(1)
	}

	// Modo múltiplos hosts
	if multipleHosts {
		if len(args) == 0 {
			fmt.Fprintf(os.Stderr, "Erro: A opção -l requer especificar pelo menos um host\n")
			fmt.Fprintf(os.Stderr, "Uso: sc -c \"comando\" -l <host1> <host2> ... | arquivo.txt\n")
			os.Exit(1)
		}
		cmd.ConnectMultiple(cfg, configPath, args, selectedUser, selectedJumpHost, command, proxyEnabled, askPassword, envPassword, verbose, cmd.HostKeyOptions{IgnoreMismatch: ignoreHostKey})
		showUpdateNotification(updateResultChan, version)
		return
	}

	// Verifica se há argumentos (modo direto)
	if len(args) > 0 {
		hostArg := args[0]
		cmd.Connect(cfg, configPath, hostArg, selectedUser, selectedJumpHost, command, proxyEnabled, askPassword, envPassword, verbose, cmd.HostKeyOptions{IgnoreMismatch: ignoreHostKey})
		showUpdateNotification(updateResultChan, version)
		return
	}

	// Modo interativo não suporta execução de comando remoto
	if command != "" {
		fmt.Fprintf(os.Stderr, "Erro: A opção -c requer especificar um host\n")
		fmt.Fprintf(os.Stderr, "Uso: sc -c \"comando\" <host>\n")
		os.Exit(1)
	}

	// Modo interativo (menu)
	cmd.ShowInteractive(cfg, selectedUser, selectedJumpHost, version, proxyEnabled, verbose, cmd.HostKeyOptions{IgnoreMismatch: ignoreHostKey})
	showUpdateNotification(updateResultChan, version)
}

func runUpdate(cobraCmd *cobra.Command, args []string) {
	fmt.Println()
	fmt.Println("🔍 Verificando atualizações...")
	fmt.Printf("Versão atual: %s\n", version)
	fmt.Println()

	u := updater.New(version)

	release, hasUpdate, err := u.CheckForUpdates()
	if err != nil {
		fmt.Fprintf(os.Stderr, "❌ Erro ao verificar atualizações: %v\n", err)
		os.Exit(1)
	}

	if !hasUpdate {
		fmt.Println("✅ Você já está usando a versão mais recente!")
		return
	}

	fmt.Printf("📦 Nova versão disponível: %s\n", release.TagName)
	fmt.Println()

	// Exibe as release notes se disponíveis
	if release.Body != "" {
		fmt.Println("📝 O que há de novo:")
		fmt.Println("━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━")
		fmt.Println(release.Body)
		fmt.Println("━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━")
		fmt.Println()
	}

	fmt.Print("Deseja atualizar agora? [s/N]: ")

	var response string
	fmt.Scanln(&response)

	if response != "s" && response != "S" {
		fmt.Println("Atualização cancelada.")
		return
	}

	fmt.Println()
	fmt.Println("🚀 Iniciando atualização...")

	if err := u.Update(release); err != nil {
		fmt.Fprintf(os.Stderr, "\n❌ Erro ao atualizar: %v\n", err)
		os.Exit(1)
	}

	fmt.Println()
	fmt.Println("Execute 'sc --version' para confirmar a nova versão.")
}

// updateCheckResult armazena o resultado da verificação de atualização
type updateCheckResult struct {
	release   *updater.Release
	hasUpdate bool
}

// checkForUpdatesBackground inicia verificação de atualizações em background
// Retorna um canal que receberá o resultado (ou nil após timeout)
func checkForUpdatesBackground(currentVersion string) <-chan *updateCheckResult {
	resultChan := make(chan *updateCheckResult, 1)

	go func() {
		u := updater.New(currentVersion)
		release, hasUpdate, err := u.CheckForUpdates()

		// Ignora erros silenciosamente (network issues, etc)
		if err != nil {
			resultChan <- nil
			return
		}

		if hasUpdate {
			resultChan <- &updateCheckResult{release: release, hasUpdate: true}
		} else {
			resultChan <- nil
		}
	}()

	// Retorna canal com timeout embutido
	timeoutChan := make(chan *updateCheckResult, 1)
	go func() {
		select {
		case result := <-resultChan:
			timeoutChan <- result
		case <-time.After(2 * time.Second):
			timeoutChan <- nil
		}
	}()

	return timeoutChan
}

// showUpdateNotification exibe a notificação de atualização se disponível
func showUpdateNotification(resultChan <-chan *updateCheckResult, currentVersion string) {
	// Tenta obter o resultado (não bloqueia se ainda não estiver pronto)
	select {
	case result := <-resultChan:
		if result != nil && result.hasUpdate {
			fmt.Fprintf(os.Stderr, "\n")
			fmt.Fprintf(os.Stderr, "┌─────────────────────────────────────────────────────────────┐\n")
			fmt.Fprintf(os.Stderr, "│  🔔 Nova versão disponível: %-30s  │\n", result.release.TagName)
			fmt.Fprintf(os.Stderr, "│  Versão atual: %-44s │\n", currentVersion)
			fmt.Fprintf(os.Stderr, "│                                                             │\n")
			fmt.Fprintf(os.Stderr, "│  Para atualizar e ver as novidades, execute:                │\n")
			fmt.Fprintf(os.Stderr, "│    sc update                                                │\n")
			fmt.Fprintf(os.Stderr, "│    (ou 'sudo sc update' se necessário)                      │\n")
			fmt.Fprintf(os.Stderr, "└─────────────────────────────────────────────────────────────┘\n")
			fmt.Fprintf(os.Stderr, "\n")
		}
	default:
		// Resultado ainda não disponível, ignora
	}
}

func runCpDown(cobraCmd *cobra.Command, args []string) {
	hostArg := args[0]
	remotePath := args[1]

	// Inicializa configuração
	configPath, err := config.InitializeConfigDir()
	if err != nil {
		fmt.Fprintf(os.Stderr, "Erro ao inicializar configuração: %v\n", err)
		os.Exit(1)
	}

	cfg, err := config.LoadConfig(configPath)
	if err != nil {
		fmt.Fprintf(os.Stderr, "Erro ao carregar %s: %v\n", configPath, err)
		os.Exit(1)
	}

	// Determina o diretório de destino
	var localPath string
	if len(args) >= 3 {
		localPath = args[2]
	} else {
		// Usa o diretório padrão do config
		localPath = cfg.Config.GetDownloadDir()
		// Cria o diretório se não existir
		if err := os.MkdirAll(localPath, 0755); err != nil {
			fmt.Fprintf(os.Stderr, "Erro ao criar diretório de download '%s': %v\n", localPath, err)
			os.Exit(1)
		}
	}

	// Resolve o Jump Host se solicitado
	var selectedJumpHost *config.JumpHost
	if jumpHost != "" {
		selectedJumpHost = cfg.ResolveJumpHost(jumpHost)
		if selectedJumpHost == nil {
			fmt.Fprintf(os.Stderr, "Erro: Jump host '%s' não encontrado\n", jumpHost)
			os.Exit(1)
		}
	}

	// Valida e aplica o usuário
	var selectedUser *config.User
	if username != "" {
		selectedUser = cfg.ResolveUser(username)
		if selectedUser == nil {
			fmt.Fprintf(os.Stderr, "Erro: Usuário '%s' não encontrado no config.yaml\n", username)
			os.Exit(1)
		}
	}

	effectiveUser := cfg.GetEffectiveUser(selectedUser)
	if effectiveUser == nil {
		fmt.Fprintf(os.Stderr, "Erro: Nenhum usuário configurado\n")
		os.Exit(1)
	}

	// Valida chaves SSH apenas do usuário efetivo
	config.ValidateEffectiveUserSSHKeys(effectiveUser)

	// Resolve o host
	var hostname string
	var port int
	var sshKeys []string

	usernameToUse := effectiveUser.Name
	for _, key := range effectiveUser.SSHKeys {
		sshKeys = append(sshKeys, config.ExpandHomePath(key))
	}

	if host := cfg.FindHost(hostArg); host != nil {
		hostname = host.Host
		port = host.Port
	} else {
		u, h, p, err := cmd.ParseConnectionString(hostArg)
		if err != nil {
			fmt.Fprintf(os.Stderr, "Erro: %v\n", err)
			os.Exit(1)
		}
		if u != "" && u != effectiveUser.Name {
			usernameToUse = u
			if userFromConfig := cfg.FindUser(usernameToUse); userFromConfig != nil {
				sshKeys = nil // Limpa chaves anteriores
				for _, key := range userFromConfig.SSHKeys {
					sshKeys = append(sshKeys, config.ExpandHomePath(key))
				}
			} else {
				sshKeys = nil
			}
		}
		hostname = h
		port = p
	}

	// Busca as chaves SSH do jump host
	var jumpHostSSHKeys []string
	if selectedJumpHost != nil {
		jumpHostSSHKeys = cfg.GetJumpHostSSHKeys(selectedJumpHost)
	}

	// Resolve a senha: -P lê da variável SCPW, -a solicita interativamente
	password, err := cmd.ResolvePassword(askPassword, envPassword, fmt.Sprintf("Password for %s@%s: ", usernameToUse, hostname))
	if err != nil {
		fmt.Fprintf(os.Stderr, "Erro: %v\n", err)
		os.Exit(1)
	}

	// Cria conexão SSH
	sshConn := cmd.NewSSHConnection(
		usernameToUse,
		hostname,
		port,
		sshKeys,
		password,
		selectedJumpHost,
		jumpHostSSHKeys,
		"",
		false,
		"",
		0,
		verbose,
		cmd.HostKeyOptions{IgnoreMismatch: ignoreHostKey},
	)
	sshConn.InteractivePasswordAllowed = !envPassword

	// Cria transferência
	ft := &cmd.FileTransfer{
		LocalPath:      localPath,
		RemotePath:     remotePath,
		Recursive:      cpRecursive,
		Verbose:        verbose,
		HostKeyOptions: cmd.HostKeyOptions{IgnoreMismatch: ignoreHostKey},
		QuietProgress:  true,
	}

	cmd.PrintOperationHeader(fmt.Sprintf("Baixando %s de %s@%s", remotePath, usernameToUse, hostname), selectedJumpHost)
	startTime := time.Now()
	err = ft.Download(sshConn)
	displaySingleTransferResult(usernameToUse, hostArg, localPath, time.Since(startTime), err)
	if err != nil {
		os.Exit(1)
	}
}

func runCpUp(cobraCmd *cobra.Command, args []string) {
	// Inicializa configuração
	configPath, err := config.InitializeConfigDir()
	if err != nil {
		fmt.Fprintf(os.Stderr, "Erro ao inicializar configuração: %v\n", err)
		os.Exit(1)
	}

	cfg, err := config.LoadConfig(configPath)
	if err != nil {
		fmt.Fprintf(os.Stderr, "Erro ao carregar %s: %v\n", configPath, err)
		os.Exit(1)
	}

	var localPath string
	var remotePath string
	var hostArgs []string

	// Ordem dos argumentos depende do modo:
	// - Múltiplos hosts (-l): sc cp up -l <hosts...|arquivo.txt> <arquivo_local> [destino_remoto]
	// - Host único:           sc cp up <arquivo_local> [destino_remoto] <host>
	if multipleHosts {
		hostArgs, localPath, remotePath, err = cmd.ParseMultipleUploadArgs(cfg, args)
		if err != nil {
			fmt.Fprintf(os.Stderr, "Erro: %v\n", err)
			fmt.Fprintf(os.Stderr, "Uso: sc cp up -l <hosts...|arquivo.txt> <arquivo_local> [destino_remoto]\n")
			os.Exit(1)
		}
	} else {
		// Modo host único: arquivo local primeiro
		localPath = args[0]

		if len(args) == 2 {
			// Sem destino remoto especificado, usa home do usuário
			remotePath = "~"
			hostArgs = args[1:]
		} else {
			remotePath = args[1]
			hostArgs = args[2:]
		}

		// Verifica se arquivo local existe
		if _, err := os.Stat(localPath); err != nil {
			fmt.Fprintf(os.Stderr, "Erro: Arquivo local '%s' não encontrado\n", localPath)
			os.Exit(1)
		}
	}

	// Resolve o Jump Host se solicitado
	var selectedJumpHost *config.JumpHost
	if jumpHost != "" {
		selectedJumpHost = cfg.ResolveJumpHost(jumpHost)
		if selectedJumpHost == nil {
			fmt.Fprintf(os.Stderr, "Erro: Jump host '%s' não encontrado\n", jumpHost)
			os.Exit(1)
		}
	}

	// Valida e aplica o usuário
	var selectedUser *config.User
	if username != "" {
		selectedUser = cfg.ResolveUser(username)
		if selectedUser == nil {
			fmt.Fprintf(os.Stderr, "Erro: Usuário '%s' não encontrado no config.yaml\n", username)
			os.Exit(1)
		}
	}

	effectiveUser := cfg.GetEffectiveUser(selectedUser)
	if effectiveUser == nil {
		fmt.Fprintf(os.Stderr, "Erro: Nenhum usuário configurado\n")
		os.Exit(1)
	}

	// Valida chaves SSH apenas do usuário efetivo
	config.ValidateEffectiveUserSSHKeys(effectiveUser)

	// Cria transferência
	ft := &cmd.FileTransfer{
		LocalPath:      localPath,
		RemotePath:     remotePath,
		Recursive:      cpRecursive,
		Verbose:        verbose,
		HostKeyOptions: cmd.HostKeyOptions{IgnoreMismatch: ignoreHostKey},
		QuietProgress:  true,
	}

	// Modo múltiplos hosts
	if multipleHosts || len(hostArgs) > 1 {
		// Resolve a senha: -P lê da variável SCPW, -a solicita interativamente
		password, err := cmd.ResolvePassword(askPassword, envPassword, fmt.Sprintf("Password for %s (será usada para todos os hosts): ", effectiveUser.Name))
		if err != nil {
			fmt.Fprintf(os.Stderr, "Erro: %v\n", err)
			os.Exit(1)
		}

		startTime := time.Now()
		results := ft.UploadMultiple(cfg, hostArgs, effectiveUser, selectedJumpHost, password, askPassword)
		duration := time.Since(startTime)

		cmd.DisplayTransferResults(results, duration)
		return
	}

	// Modo host único
	hostArg := hostArgs[0]

	var hostname string
	var port int
	var sshKeys []string

	usernameToUse := effectiveUser.Name
	for _, key := range effectiveUser.SSHKeys {
		sshKeys = append(sshKeys, config.ExpandHomePath(key))
	}

	if host := cfg.FindHost(hostArg); host != nil {
		hostname = host.Host
		port = host.Port
	} else {
		u, h, p, err := cmd.ParseConnectionString(hostArg)
		if err != nil {
			fmt.Fprintf(os.Stderr, "Erro: %v\n", err)
			os.Exit(1)
		}
		if u != "" && u != effectiveUser.Name {
			usernameToUse = u
			if userFromConfig := cfg.FindUser(usernameToUse); userFromConfig != nil {
				sshKeys = nil // Limpa chaves anteriores
				for _, key := range userFromConfig.SSHKeys {
					sshKeys = append(sshKeys, config.ExpandHomePath(key))
				}
			} else {
				sshKeys = nil
			}
		}
		hostname = h
		port = p
	}

	// Busca as chaves SSH do jump host
	var jumpHostSSHKeys []string
	if selectedJumpHost != nil {
		jumpHostSSHKeys = cfg.GetJumpHostSSHKeys(selectedJumpHost)
	}

	// Resolve a senha: -P lê da variável SCPW, -a solicita interativamente
	password, err := cmd.ResolvePassword(askPassword, envPassword, fmt.Sprintf("Password for %s@%s: ", usernameToUse, hostname))
	if err != nil {
		fmt.Fprintf(os.Stderr, "Erro: %v\n", err)
		os.Exit(1)
	}

	// Cria conexão SSH
	sshConn := cmd.NewSSHConnection(
		usernameToUse,
		hostname,
		port,
		sshKeys,
		password,
		selectedJumpHost,
		jumpHostSSHKeys,
		"",
		false,
		"",
		0,
		verbose,
		cmd.HostKeyOptions{IgnoreMismatch: ignoreHostKey},
	)
	sshConn.InteractivePasswordAllowed = !envPassword

	cmd.PrintOperationHeader(fmt.Sprintf("Enviando %s para %s@%s:%s", localPath, usernameToUse, hostname, remotePath), selectedJumpHost)
	startTime := time.Now()
	err = ft.Upload(sshConn)
	displaySingleTransferResult(usernameToUse, hostArg, localPath, time.Since(startTime), err)
	if err != nil {
		os.Exit(1)
	}
}

// displaySingleTransferResult aplica o mesmo relatório do envio em lote.
func displaySingleTransferResult(user, host, path string, duration time.Duration, transferErr error) {
	result := cmd.TransferResult{User: user, Host: host, FilePath: path, Duration: duration, Success: transferErr == nil}
	if transferErr != nil {
		result.Error = transferErr.Error()
	} else if info, err := os.Stat(path); err == nil && !info.IsDir() {
		result.BytesSent = info.Size()
	}
	cmd.DisplayTransferResults([]cmd.TransferResult{result}, duration)
}

func runPortForward(cobraCmd *cobra.Command, args []string) {
	hostArg := args[0]
	portMapping := args[1]

	// Parse do mapeamento de portas (local_port:remote_port)
	var localPort, remotePort int
	n, err := fmt.Sscanf(portMapping, "%d:%d", &localPort, &remotePort)
	if err != nil || n != 2 {
		fmt.Fprintf(os.Stderr, "Erro: Formato de porta inválido '%s'\n", portMapping)
		fmt.Fprintf(os.Stderr, "Use o formato: local_port:remote_port (ex: 8080:80)\n")
		os.Exit(1)
	}

	if localPort < 1 || localPort > 65535 {
		fmt.Fprintf(os.Stderr, "Erro: Porta local inválida: %d (deve ser entre 1 e 65535)\n", localPort)
		os.Exit(1)
	}

	if remotePort < 1 || remotePort > 65535 {
		fmt.Fprintf(os.Stderr, "Erro: Porta remota inválida: %d (deve ser entre 1 e 65535)\n", remotePort)
		os.Exit(1)
	}

	// Inicializa configuração
	configPath, err := config.InitializeConfigDir()
	if err != nil {
		fmt.Fprintf(os.Stderr, "Erro ao inicializar configuração: %v\n", err)
		os.Exit(1)
	}

	cfg, err := config.LoadConfig(configPath)
	if err != nil {
		fmt.Fprintf(os.Stderr, "Erro ao carregar %s: %v\n", configPath, err)
		os.Exit(1)
	}

	// Resolve o Jump Host se solicitado
	var selectedJumpHost *config.JumpHost
	if jumpHost != "" {
		selectedJumpHost = cfg.ResolveJumpHost(jumpHost)
		if selectedJumpHost == nil {
			fmt.Fprintf(os.Stderr, "Erro: Jump host '%s' não encontrado\n", jumpHost)
			os.Exit(1)
		}
	}

	// Valida e aplica o usuário
	var selectedUser *config.User
	if username != "" {
		selectedUser = cfg.ResolveUser(username)
		if selectedUser == nil {
			fmt.Fprintf(os.Stderr, "Erro: Usuário '%s' não encontrado no config.yaml\n", username)
			os.Exit(1)
		}
	}

	effectiveUser := cfg.GetEffectiveUser(selectedUser)
	if effectiveUser == nil {
		fmt.Fprintf(os.Stderr, "Erro: Nenhum usuário configurado\n")
		os.Exit(1)
	}

	// Valida chaves SSH apenas do usuário efetivo
	config.ValidateEffectiveUserSSHKeys(effectiveUser)

	// Resolve o host
	var hostname string
	var port int
	var sshKeys []string

	usernameToUse := effectiveUser.Name
	for _, key := range effectiveUser.SSHKeys {
		sshKeys = append(sshKeys, config.ExpandHomePath(key))
	}

	if host := cfg.FindHost(hostArg); host != nil {
		hostname = host.Host
		port = host.Port
	} else {
		u, h, p, err := cmd.ParseConnectionString(hostArg)
		if err != nil {
			fmt.Fprintf(os.Stderr, "Erro: %v\n", err)
			os.Exit(1)
		}
		if u != "" && u != effectiveUser.Name {
			usernameToUse = u
			if userFromConfig := cfg.FindUser(usernameToUse); userFromConfig != nil {
				sshKeys = nil // Limpa chaves anteriores
				for _, key := range userFromConfig.SSHKeys {
					sshKeys = append(sshKeys, config.ExpandHomePath(key))
				}
			} else {
				sshKeys = nil
			}
		}
		hostname = h
		port = p
	}

	// Busca as chaves SSH do jump host
	var jumpHostSSHKeys []string
	if selectedJumpHost != nil {
		jumpHostSSHKeys = cfg.GetJumpHostSSHKeys(selectedJumpHost)
	}

	// Resolve a senha: -P lê da variável SCPW, -a solicita interativamente
	password, err := cmd.ResolvePassword(askPassword, envPassword, fmt.Sprintf("Password for %s@%s: ", usernameToUse, hostname))
	if err != nil {
		fmt.Fprintf(os.Stderr, "Erro: %v\n", err)
		os.Exit(1)
	}

	// Cria conexão SSH
	sshConn := cmd.NewSSHConnection(
		usernameToUse,
		hostname,
		port,
		sshKeys,
		password,
		selectedJumpHost,
		jumpHostSSHKeys,
		"",
		false,
		"",
		0,
		verbose,
		cmd.HostKeyOptions{IgnoreMismatch: ignoreHostKey},
	)
	sshConn.InteractivePasswordAllowed = !envPassword

	// Cria sessão de port forward
	pf := cmd.NewPortForwardSession(sshConn, cmd.PortForward{
		LocalBind:  portForwardBind,
		LocalPort:  localPort,
		RemoteHost: "127.0.0.1",
		RemotePort: remotePort,
	})

	// Inicia o port forwarding (bloqueia até Ctrl+C)
	if err := pf.Start(); err != nil {
		fmt.Fprintf(os.Stderr, "\nErro: %v\n", err)
		os.Exit(1)
	}
}

// loadConfigOrExit inicializa e carrega o config.yaml, encerrando em caso de erro
func loadConfigOrExit() (string, *config.ConfigFile) {
	configPath, err := config.InitializeConfigDir()
	if err != nil {
		fmt.Fprintf(os.Stderr, "Erro ao inicializar configuração: %v\n", err)
		os.Exit(1)
	}

	cfg, err := config.LoadConfig(configPath)
	if err != nil {
		fmt.Fprintf(os.Stderr, "Erro ao carregar %s: %v\n", configPath, err)
		os.Exit(1)
	}
	return configPath, cfg
}

func runTunnel(cobraCmd *cobra.Command, args []string) {
	_, cfg := loadConfigOrExit()

	if jumpHost == "" {
		fmt.Fprintf(os.Stderr, "Erro: Informe o jump host do tunnel com -j (nome ou índice)\n")
		printJumpHostOptions(cfg)
		os.Exit(1)
	}

	selectedJumpHost := cfg.ResolveJumpHost(jumpHost)
	if selectedJumpHost == nil {
		fmt.Fprintf(os.Stderr, "Erro: Jump host '%s' não encontrado\n", jumpHost)
		printJumpHostOptions(cfg)
		os.Exit(1)
	}

	// Porta local: --port > local_port_socks do jump host > padrão
	localPort := cmd.DefaultSOCKSPort
	if selectedJumpHost.LocalPortSOCKS > 0 {
		localPort = selectedJumpHost.LocalPortSOCKS
	}
	if cobraCmd.Flags().Changed("port") {
		localPort = tunnelPort
	}
	if localPort < 1 || localPort > 65535 {
		fmt.Fprintf(os.Stderr, "Erro: Porta local inválida: %d (deve ser entre 1 e 65535)\n", localPort)
		os.Exit(1)
	}

	// Usuário: -u sobrepõe o usuário configurado no jump host
	usernameToUse := selectedJumpHost.User
	sshKeys := cfg.GetJumpHostSSHKeys(selectedJumpHost)
	if username != "" || usernameToUse == "" {
		var selectedUser *config.User
		if username != "" {
			selectedUser = cfg.ResolveUser(username)
			if selectedUser == nil {
				fmt.Fprintf(os.Stderr, "Erro: Usuário '%s' não encontrado no config.yaml\n", username)
				os.Exit(1)
			}
		}
		effectiveUser := cfg.GetEffectiveUser(selectedUser)
		if effectiveUser == nil {
			fmt.Fprintf(os.Stderr, "Erro: Nenhum usuário configurado\n")
			os.Exit(1)
		}
		config.ValidateEffectiveUserSSHKeys(effectiveUser)
		usernameToUse = effectiveUser.Name
		sshKeys = nil
		for _, key := range effectiveUser.SSHKeys {
			sshKeys = append(sshKeys, config.ExpandHomePath(key))
		}
	}

	port := selectedJumpHost.Port
	if port == 0 {
		port = 22
	}

	// No processo em background, a senha chega pelo stdin enviada pelo processo pai
	isDaemon := os.Getenv(cmd.TunnelDaemonEnv) == "1"
	var password string
	var err error
	if isDaemon {
		password, err = cmd.ReadDaemonPassword()
	} else {
		password, err = cmd.ResolvePassword(askPassword, envPassword, fmt.Sprintf("Password for %s@%s: ", usernameToUse, selectedJumpHost.Host))
	}
	if err != nil {
		fmt.Fprintf(os.Stderr, "Erro: %v\n", err)
		os.Exit(1)
	}

	sshConn := cmd.NewSSHConnection(
		usernameToUse,
		selectedJumpHost.Host,
		port,
		sshKeys,
		password,
		nil, // O próprio jump host é o destino do tunnel
		nil,
		"",
		false,
		"",
		0,
		verbose,
		cmd.HostKeyOptions{IgnoreMismatch: ignoreHostKey},
	)
	session := cmd.NewTunnelSession(sshConn, selectedJumpHost.Name, localPort)
	stateDir := tunnelStateDirOrExit()

	// Rotas para alcançar o jump host (criadas antes do tunnel; o processo em background não as cria)
	if !isDaemon {
		routes, err := cmd.ParseTunnelRoutes(selectedJumpHost)
		if err != nil {
			fmt.Fprintf(os.Stderr, "Erro: %v\n", err)
			os.Exit(1)
		}
		session.Routes = routes
	}

	switch {
	case isDaemon:
		// Em background não há terminal para solicitar senha
		sshConn.InteractivePasswordAllowed = false
		if err := session.RunDaemon(stateDir); err != nil {
			os.Exit(1)
		}
	case verbose:
		if err := session.RunForeground(stateDir); err != nil {
			fmt.Fprintf(os.Stderr, "\n❌ Erro: %v\n", err)
			printTunnelAuthHint(err, usernameToUse, password)
			os.Exit(1)
		}
	default:
		if err := session.StartBackground(stateDir, os.Args[1:]); err != nil {
			fmt.Fprintf(os.Stderr, "\n❌ Erro: %v\n", err)
			printTunnelAuthHint(err, usernameToUse, password)
			os.Exit(1)
		}
	}
}

// printTunnelAuthHint exibe dica quando a autenticação do tunnel falha sem senha informada
func printTunnelAuthHint(err error, user, password string) {
	if password != "" || !strings.Contains(err.Error(), "unable to authenticate") {
		return
	}
	fmt.Fprintf(os.Stderr, "   DICA: Usuário utilizado: '%s'. Se o usuário estiver incorreto, use -u para escolher outro; se a chave SSH não estiver instalada, use -a para fornecer senha\n", user)
}

// printJumpHostOptions lista os jump hosts disponíveis para uso com -j
func printJumpHostOptions(cfg *config.ConfigFile) {
	if len(cfg.Config.JumpHosts) == 0 {
		fmt.Fprintf(os.Stderr, "Nenhum jump host cadastrado no config.yaml\n")
		return
	}
	fmt.Fprintf(os.Stderr, "Jump hosts disponíveis:\n")
	for i, jh := range cfg.Config.JumpHosts {
		fmt.Fprintf(os.Stderr, "  %d. %s (%s@%s:%d)\n", i+1, jh.Name, jh.User, jh.Host, jh.Port)
	}
}

func runTunnelStop(cobraCmd *cobra.Command, args []string) {
	_, cfg := loadConfigOrExit()

	// Aceita nome ou índice; se o jump host não existir mais no config, usa o nome informado
	name := jumpHost
	if jumpHost != "" {
		if jh := cfg.ResolveJumpHost(jumpHost); jh != nil {
			name = jh.Name
		}
	}

	fmt.Println()
	if err := cmd.StopTunnels(tunnelStateDirOrExit(), name); err != nil {
		fmt.Fprintf(os.Stderr, "ℹ️  %v\n", err)
		os.Exit(1)
	}
	fmt.Println()
}

func runTunnelStatus(cobraCmd *cobra.Command, args []string) {
	loadConfigOrExit()
	cmd.PrintTunnelStatus(tunnelStateDirOrExit())
}

func tunnelStateDirOrExit() string {
	stateDir, err := cmd.TunnelStateDir()
	if err != nil {
		fmt.Fprintf(os.Stderr, "Erro ao obter diretório dos tunnels: %v\n", err)
		os.Exit(1)
	}
	return stateDir
}

func main() {
	localizeCLIHelp(rootCmd)
	if err := rootCmd.Execute(); err != nil {
		os.Exit(1)
	}
}
