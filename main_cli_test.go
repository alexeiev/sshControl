package main

import (
	"bytes"
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"encoding/pem"
	"fmt"
	"io"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/alexeiev/sshControl/config"
	"golang.org/x/crypto/ssh"
)

// Os handlers usam os.Exit em falhas; o subprocesso permite testar a CLI real
// sem encerrar o runner de testes nem acessar servidores externos.
func TestCLIHelperProcess(t *testing.T) {
	if os.Getenv("SSHCONTROL_TEST_CLI_PROCESS") != "1" {
		return
	}
	separator := slices.Index(os.Args, "--")
	if separator < 0 {
		t.Fatal("argumentos da CLI ausentes")
	}
	rootCmd.SetArgs(os.Args[separator+1:])
	main()
	os.Exit(0)
}

func TestActionValidateWorksWithoutConfig(t *testing.T) {
	dir := t.TempDir()
	profile := filepath.Join(dir, "perfil-ainda-ausente")
	file := filepath.Join(dir, "linux.health.yaml")
	const action = `schema_version: 1
id: linux.health
description: Mostra a carga média dos hosts Linux.
target: linux-fleet
command: ["uptime"]
`
	if err := os.WriteFile(file, []byte(action), 0600); err != nil {
		t.Fatal(err)
	}
	for _, test := range []struct {
		name string
		args []string
		want string
		fail bool
	}{
		{"action válida", []string{file}, "Action válida: linux.health", false},
		{"flag de SSH", []string{"--ignore-host-key", file}, "--ignore-host-key não é aceito", true},
	} {
		t.Run(test.name, func(t *testing.T) {
			for _, prefix := range [][]string{{"ai", "action", "validate"}, {"action", "validate"}} {
				process := mcpCLIProcess(t.Context(), profile, append(prefix, test.args...)...)
				output, err := process.CombinedOutput()
				if (err != nil) != test.fail || !strings.Contains(string(output), test.want) {
					t.Fatalf("sc %v: %v\n%s", prefix, err, output)
				}
			}
		})
	}
	if _, err := os.Stat(profile); !os.IsNotExist(err) {
		t.Fatalf("o perfil ausente não deveria ser criado; Stat: %v", err)
	}
}

func TestAIMenuAndSkillWithoutProfile(t *testing.T) {
	dir := t.TempDir()
	profile := filepath.Join(dir, "perfil-ainda-ausente")
	run := func(args ...string) string {
		t.Helper()
		process := mcpCLIProcess(t.Context(), profile, args...)
		process.Dir = dir
		var diagnostics bytes.Buffer
		process.Stderr = &diagnostics
		output, err := process.Output()
		if err != nil || diagnostics.Len() != 0 {
			t.Fatalf("sc %v: %v, stderr %q", args, err, diagnostics.String())
		}
		return string(output)
	}
	rootHelp := run("--help")
	if !strings.Contains(rootHelp, "\n  ai ") || strings.Contains(rootHelp, "\n  ia ") ||
		strings.Contains(rootHelp, "\n  action ") || strings.Contains(rootHelp, "\n  mcp ") {
		t.Fatalf("menu principal inesperado:\n%s", rootHelp)
	}
	submenu := run("ai")
	for _, name := range []string{"action", "catalog", "mcp", "skill"} {
		if !strings.Contains(submenu, "\n  "+name+" ") {
			t.Fatalf("sc ai sem %s:\n%s", name, submenu)
		}
	}
	catalogHelp := run("ai", "catalog")
	for _, name := range []string{"list", "show", "install", "update"} {
		if !strings.Contains(catalogHelp, "\n  "+name+" ") {
			t.Fatalf("ajuda do catálogo sem %s na saída não interativa:\n%s", name, catalogHelp)
		}
	}
	skill := run("ai", "skill")
	if !strings.HasPrefix(skill, "---\nname: sshcontrol\n") || !strings.Contains(skill, "sc ai action validate") ||
		!strings.Contains(skill, "id: openshift.node_usage") || !strings.Contains(skill, "host: ocp-admin-exemplo") ||
		strings.Contains(skill, "](references/") || strings.Contains(skill, "](assets/") || strings.Contains(skill, "](../") {
		t.Fatal("sc ai skill não gerou um SKILL.md autônomo")
	}
	if legacy := run("ia", "skill"); legacy != skill {
		t.Fatal("o alias ia deve exportar a mesma skill")
	}
	entries, err := os.ReadDir(dir)
	if err != nil || len(entries) != 0 {
		t.Fatalf("sc ai criou arquivos no diretório de trabalho ou no perfil: %v, %v", entries, err)
	}
}

func TestCLIHelpUsesPortuguese(t *testing.T) {
	profile := filepath.Join(t.TempDir(), "perfil-ainda-ausente")
	for _, test := range []struct {
		args []string
		want []string
	}{
		{[]string{"--help"}, []string{"Uso:", "sc [opções] [host]", "Exemplos:", "Comandos disponíveis:", "Opções:", "Use o sc com seu agente de IA",
			"Gera o script de autocompletar para o shell escolhido", "Exibe a ajuda de um comando", "Exibe a ajuda deste comando"}},
		{[]string{"help", "ai"}, []string{"sc ai [comando]", "Use o sc com seu agente de IA", "Apelidos:", "Opções globais:"}},
		{[]string{"port-forward", "--help"}, []string{`(padrão "127.0.0.1")`, "[opções]"}},
		{[]string{"completion", "--help"}, []string{"Consulte a ajuda de cada shell", "bash", "zsh", "fish", "powershell"}},
		{[]string{"completion", "bash", "--help"}, []string{"O script depende do pacote bash-completion", "--no-descriptions", "Omite as descrições das sugestões"}},
		{[]string{"completion", "zsh", "--help"}, []string{"Para carregar o script na sessão atual", "source <(sc completion zsh)"}},
		{[]string{"completion", "fish", "--help"}, []string{"Para carregar o script em novas sessões", "sc completion fish | source"}},
		{[]string{"completion", "powershell", "--help"}, []string{"Para carregar o script na sessão atual", "Out-String | Invoke-Expression"}},
	} {
		t.Run(strings.Join(test.args, " "), func(t *testing.T) {
			output, err := mcpCLIProcess(t.Context(), profile, test.args...).CombinedOutput()
			if err != nil {
				t.Fatalf("ajuda: %v\n%s", err, output)
			}
			for _, text := range test.want {
				if !strings.Contains(string(output), text) {
					t.Errorf("ajuda sem %q:\n%s", text, output)
				}
			}
			for _, english := range []string{"Usage:", "Available Commands:", "Global Flags:", "[flags]", "(default ", "help for ", "Generate the autocompletion script"} {
				if strings.Contains(string(output), english) {
					t.Errorf("ajuda contém %q em inglês:\n%s", english, output)
				}
			}
		})
	}
}

func TestCLIListsMigratedProfile(t *testing.T) {
	profile := t.TempDir()
	configFile := filepath.Join(profile, config.ConfigFileName)
	const legacy = "config: {default_user: deploy, users: [{name: deploy}]}\nhosts: [{name: web-live, host: web.example.org, port: 22}]\n"
	if err := os.WriteFile(configFile, []byte(legacy), 0600); err != nil {
		t.Fatal(err)
	}
	process := exec.CommandContext(t.Context(), os.Args[0], "-test.run=^TestCLIHelperProcess$", "--", "-s")
	process.Env = append(os.Environ(), "SSHCONTROL_TEST_CLI_PROCESS=1", "SCCONFIG="+profile, "HTTPS_PROXY=http://127.0.0.1:1", "NO_PROXY=")
	output, err := process.CombinedOutput()
	if err != nil || !strings.Contains(string(output), "web-live") || !strings.Contains(string(output), "config.yaml.v0.bak") {
		t.Fatalf("sc -s não migrou e listou o perfil: %v\n%s", err, output)
	}
	backup, err := os.ReadFile(configFile + ".v0.bak")
	if err != nil || string(backup) != legacy {
		t.Fatalf("backup do perfil = %q, %v", backup, err)
	}
	for _, name := range []string{config.MCPDirName, config.MCPRolesDirName} {
		if info, err := os.Stat(filepath.Join(profile, name)); err != nil || !info.IsDir() {
			t.Fatalf("diretório %q ausente: %v", name, err)
		}
	}
}

func TestSubcommandUserSelectionReachesSSH(t *testing.T) {
	public, private, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	jumpKey, err := ssh.NewPublicKey(public)
	if err != nil {
		t.Fatal(err)
	}
	privateKey, err := ssh.MarshalPrivateKey(private, "teste do salto")
	if err != nil {
		t.Fatal(err)
	}
	jumpKeyPath := filepath.Join(t.TempDir(), "jump_key")
	if err := os.WriteFile(jumpKeyPath, pem.EncodeToMemory(privateKey), 0600); err != nil {
		t.Fatal(err)
	}
	for _, flow := range []string{"cp up", "cp down", "port-forward", "tunnel"} {
		for _, selection := range []struct {
			name, want               string
			flags                    []string
			explicit, alias, viaJump bool
		}{
			{name: "índice curto antes do comando", want: "selected-user", flags: []string{"-u1"}},
			{name: "índice curto com jump do exemplo", want: "selected-user", flags: []string{"-j2", "-u1"}, viaJump: true},
			{name: "nome longo antes do comando", want: "selected-user", flags: []string{"--user", "selected-user"}},
			{name: "alias do YAML", want: "selected-user", flags: []string{"-u", "1"}, alias: true},
			{name: "default_user preservado", want: "default-user"},
			{name: "usuário explícito preservado", want: "explicit-user", flags: []string{"-u1"}, explicit: true},
		} {
			if flow == "tunnel" && (selection.alias || selection.explicit) {
				continue
			}
			t.Run(flow+"/"+selection.name, func(t *testing.T) {
				var authorizedJumpKey ssh.PublicKey
				if selection.viaJump && flow != "tunnel" {
					authorizedJumpKey = jumpKey
				}
				address, attempts := startCLIAuthRecorder(t, authorizedJumpKey)
				host, portText, err := net.SplitHostPort(address)
				if err != nil {
					t.Fatal(err)
				}
				port, err := strconv.Atoi(portText)
				if err != nil {
					t.Fatal(err)
				}
				home := t.TempDir()
				cfg := &config.ConfigFile{Config: config.Config{
					DefaultUser: "default-user",
					User:        []config.User{{Name: "selected-user"}, {Name: "default-user"}, {Name: "explicit-user"}},
					JumpHosts:   []config.JumpHost{{Name: "unused", Host: "127.0.0.1", Port: 1, User: "unused"}, {Name: "jump", Host: host, Port: port, User: "jump-user"}},
				}, Hosts: []config.Host{{Name: "configured-server", Host: host, Port: port}}}
				if authorizedJumpKey != nil {
					cfg.Config.User = append(cfg.Config.User, config.User{Name: "jump-user", SSHKeys: []string{jumpKeyPath}})
				}
				configFile := filepath.Join(home, "config.yaml")
				if err := cfg.SaveConfig(configFile); err != nil {
					t.Fatal(err)
				}
				local := filepath.Join(home, "test.up")
				if err := os.WriteFile(local, []byte("teste"), 0600); err != nil {
					t.Fatal(err)
				}
				destination := address
				if selection.explicit {
					destination = "explicit-user@" + address
				}
				if selection.alias {
					destination = "configured-server"
				}
				args := append([]string{}, selection.flags...)
				args = append(args, "-P")
				want := selection.want
				switch flow {
				case "cp up":
					args = append(args, "cp", "up", local, destination)
				case "cp down":
					args = append(args, "cp", "down", destination, "/unused", home)
				case "port-forward":
					args = append(args, "port-forward", destination, "8080:80")
				case "tunnel":
					args = append(args, "-j2", "tunnel", "-v")
					if len(selection.flags) == 0 {
						want = "jump-user"
					}
				}
				ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
				defer cancel()
				process := exec.CommandContext(ctx, os.Args[0], append([]string{"-test.run=^TestCLIHelperProcess$", "--"}, args...)...)
				process.Env = append(os.Environ(), "SSHCONTROL_TEST_CLI_PROCESS=1", "SCCONFIG="+filepath.Dir(configFile), "HOME="+home, "SSH_AUTH_SOCK=", "SCPW=test-password", "GORACE=atexit_sleep_ms=0")
				output, err := process.CombinedOutput()
				if ctx.Err() != nil {
					t.Fatalf("CLI não encerrou: %s", output)
				}
				if err == nil {
					t.Fatal("o servidor de teste deveria recusar a autenticação após registrá-la")
				}
				select {
				case attempt := <-attempts:
					if attempt.user != want || attempt.password != "test-password" || (flow != "tunnel" && attempt.viaJump != selection.viaJump) {
						t.Fatalf("autenticação = %+v; esperado usuário %s e senha de SCPW; saída: %s", attempt, want, output)
					}
				default:
					t.Fatalf("CLI não chegou ao SSH: %s", output)
				}
				if strings.HasPrefix(flow, "cp ") && !strings.Contains(string(output), "❌ User: "+want+" Host:") {
					t.Fatalf("resultado não informa o usuário remoto utilizado: %s", output)
				}
				if flow == "tunnel" && !strings.Contains(string(output), "[DEBUG]") {
					t.Fatalf("-v sem efeito: %s", output)
				}
			})
		}
	}
}

type cliAuthAttempt struct {
	user, password string
	viaJump        bool
}

func startCLIAuthRecorder(t *testing.T, authorizedJumpKey ssh.PublicKey) (string, <-chan cliAuthAttempt) {
	t.Helper()
	attempts := make(chan cliAuthAttempt, 8)
	var jumpAccepted atomic.Bool
	_, private, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	signer, err := ssh.NewSignerFromKey(private)
	if err != nil {
		t.Fatal(err)
	}
	cfg := &ssh.ServerConfig{
		PasswordCallback: func(c ssh.ConnMetadata, password []byte) (*ssh.Permissions, error) {
			attempts <- cliAuthAttempt{c.User(), string(password), jumpAccepted.Load()}
			return nil, fmt.Errorf("autenticação recusada intencionalmente pelo teste")
		},
	}
	if authorizedJumpKey != nil {
		cfg.PublicKeyCallback = func(c ssh.ConnMetadata, key ssh.PublicKey) (*ssh.Permissions, error) {
			if c.User() != "jump-user" || !bytes.Equal(key.Marshal(), authorizedJumpKey.Marshal()) {
				return nil, fmt.Errorf("chave do salto incorreta")
			}
			return nil, nil
		}
	}
	cfg.AddHostKey(signer)
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = listener.Close() })
	go func() {
		for {
			conn, err := listener.Accept()
			if err != nil {
				return
			}
			go func() {
				defer func() { _ = conn.Close() }()
				_ = conn.SetDeadline(time.Now().Add(5 * time.Second))
				client, channels, requests, err := ssh.NewServerConn(conn, cfg)
				if err != nil {
					return
				}
				defer func() { _ = client.Close() }()
				jumpAccepted.Store(true)
				go ssh.DiscardRequests(requests)
				for request := range channels {
					var destination struct {
						Host       string
						Port       uint32
						Origin     string
						OriginPort uint32
					}
					if request.ChannelType() != "direct-tcpip" || ssh.Unmarshal(request.ExtraData(), &destination) != nil {
						_ = request.Reject(ssh.UnknownChannelType, "apenas encaminhamento de teste")
						continue
					}
					remote, err := net.DialTimeout("tcp", net.JoinHostPort(destination.Host, strconv.Itoa(int(destination.Port))), 5*time.Second)
					if err != nil {
						_ = request.Reject(ssh.ConnectionFailed, err.Error())
						continue
					}
					stream, requests, err := request.Accept()
					if err != nil {
						_ = remote.Close()
						continue
					}
					go ssh.DiscardRequests(requests)
					go func() { _, _ = io.Copy(remote, stream); _ = remote.Close() }()
					go func() { _, _ = io.Copy(stream, remote); _ = stream.Close() }()
				}
			}()
		}
	}()
	return listener.Addr().String(), attempts
}
