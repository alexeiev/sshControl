package cmd

import (
	"bytes"
	"crypto/ed25519"
	"crypto/rand"
	"encoding/binary"
	"encoding/pem"
	"errors"
	"fmt"
	"io"
	"net"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"golang.org/x/crypto/ssh"
)

func TestTunnelStateDirIgnoresSCCONFIG(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	for _, configPath := range []string{"", filepath.Join(t.TempDir(), "producao.yaml")} {
		t.Setenv("SCCONFIG", configPath)
		got, err := TunnelStateDir()
		want := filepath.Join(home, ".sshControl", "tunnels")
		if err != nil || got != want {
			t.Fatalf("TunnelStateDir() = %q, %v; esperado %q", got, err, want)
		}
	}
}

const testTunnelLogDaemonEnv = "SC_TEST_TUNNEL_LOG_DAEMON"

func TestTunnelLogDaemonHelper(t *testing.T) {
	if os.Getenv(testTunnelLogDaemonEnv) != "1" {
		return
	}
	_, _ = fmt.Fprintln(os.Stdout, "stdout do tunnel")
	_, _ = fmt.Fprintln(os.Stderr, "stderr do tunnel")
	ready := os.NewFile(tunnelReadyFD, "tunnel-ready")
	if _, err := fmt.Fprintln(ready, "OK "+strconv.Quote("proxy.conf")); err != nil {
		t.Fatal(err)
	}
	if err := ready.Close(); err != nil {
		t.Fatal(err)
	}
}

func TestTunnelBackgroundLogUsesPrivateHomeDirectory(t *testing.T) {
	home := t.TempDir()
	customProfile := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("SCCONFIG", customProfile)
	t.Setenv(testTunnelLogDaemonEnv, "1")
	stateDir, err := TunnelStateDir()
	if err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(stateDir, 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(filepath.Dir(stateDir), 0755); err != nil {
		t.Fatal(err)
	}
	logName := "prod_jump_1.log"
	legacyPath := filepath.Join(stateDir, logName)
	legacyLog, err := os.OpenFile(legacyPath, os.O_CREATE|os.O_WRONLY, 0600)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = legacyLog.Close() }()
	_, _ = fmt.Fprintln(legacyLog, "log histórico")

	session := NewTunnelSession(&SSHConnection{User: "teste", Host: "localhost", Port: 22}, "prod jump/1", 4000)
	out := captureCommandOutput(t, func() {
		err = session.StartBackground(stateDir, []string{"-test.run=^TestTunnelLogDaemonHelper$"})
	})
	if err != nil {
		t.Fatal(err)
	}
	logsDir := filepath.Join(home, ".sshControl", "logs")
	tunnelLogsDir := filepath.Join(logsDir, "tunnels")
	logPath := filepath.Join(tunnelLogsDir, logName)
	if !strings.Contains(out, logPath) {
		t.Fatalf("caminho novo ausente da saída: %q", out)
	}
	for path, want := range map[string]os.FileMode{logsDir: 0700, tunnelLogsDir: 0700, logPath: 0600} {
		info, err := os.Stat(path)
		if err != nil {
			t.Fatal(err)
		}
		if info.Mode().Perm() != want {
			t.Errorf("%s: permissões = %o; esperado %o", path, info.Mode().Perm(), want)
		}
	}
	logged, err := os.ReadFile(logPath)
	if err != nil || !bytes.Contains(logged, []byte("stdout do tunnel")) || !bytes.Contains(logged, []byte("stderr do tunnel")) {
		t.Fatalf("log do tunnel = %q, erro = %v", logged, err)
	}

	// Um descritor de um processo anterior continua gravando no mesmo log.
	_, _ = fmt.Fprintln(legacyLog, "log da sessão anterior ainda aberta")
	historical, err := os.ReadFile(legacyPath)
	if err != nil || string(historical) != "log histórico\nlog da sessão anterior ainda aberta\n" {
		t.Fatalf("log legado = %q, erro = %v", historical, err)
	}
	if _, err := os.Lstat(filepath.Join(customProfile, "logs")); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("diretório de logs apareceu no perfil: %v", err)
	}
}

func TestTunnelLogAcceptsSymlinkAsHomeRoot(t *testing.T) {
	target := t.TempDir()
	home := filepath.Join(t.TempDir(), "home")
	if err := os.Symlink(target, home); err != nil {
		t.Fatal(err)
	}
	t.Setenv("HOME", home)
	file, err := openTunnelLog("jump")
	if err != nil {
		t.Fatal(err)
	}
	if err := file.Close(); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(target, ".sshControl", "logs", "tunnels", "jump.log")); err != nil {
		t.Fatal(err)
	}
}

func TestTunnelLogRejectsSymlinks(t *testing.T) {
	for _, path := range []string{
		".sshControl",
		".sshControl/logs",
		".sshControl/logs/tunnels",
		".sshControl/logs/tunnels/jump.log",
	} {
		t.Run(path, func(t *testing.T) {
			home := t.TempDir()
			t.Setenv("HOME", home)
			link := filepath.Join(home, path)
			target := t.TempDir()
			if filepath.Base(link) == "jump.log" {
				target = filepath.Join(target, "original")
				if err := os.WriteFile(target, []byte("preservar"), 0600); err != nil {
					t.Fatal(err)
				}
			}
			if err := os.MkdirAll(filepath.Dir(link), 0700); err != nil {
				t.Fatal(err)
			}
			if err := os.Symlink(target, link); err != nil {
				t.Fatal(err)
			}

			file, err := openTunnelLog("jump")
			if err == nil {
				_ = file.Close()
				t.Fatal("abriu o log através de um link simbólico")
			}
			if filepath.Base(link) == "jump.log" {
				data, err := os.ReadFile(target)
				if err != nil || string(data) != "preservar" {
					t.Fatalf("destino alterado: %q, erro = %v", data, err)
				}
			} else {
				contents, err := os.ReadDir(target)
				if err != nil || len(contents) != 0 {
					t.Fatalf("diretório de destino alterado: %v, erro = %v", contents, err)
				}
			}
		})
	}
}

func TestTunnelLogRejectsUnsafeExistingFilesAndDirectories(t *testing.T) {
	for _, reason := range []string{"diretório público", "arquivo público", "hard link"} {
		t.Run(reason, func(t *testing.T) {
			home := t.TempDir()
			t.Setenv("HOME", home)
			dir := filepath.Join(home, ".sshControl", "logs", "tunnels")
			if err := os.MkdirAll(dir, 0700); err != nil {
				t.Fatal(err)
			}
			path := filepath.Join(dir, "jump.log")
			target := path
			if reason == "hard link" {
				target = filepath.Join(home, "original")
			}
			if err := os.WriteFile(target, []byte("preservar"), 0600); err != nil {
				t.Fatal(err)
			}
			var err error
			switch reason {
			case "diretório público":
				err = os.Chmod(dir, 0755)
			case "arquivo público":
				err = os.Chmod(path, 0644)
			case "hard link":
				err = os.Link(target, path)
			}
			if err != nil {
				t.Fatal(err)
			}

			file, err := openTunnelLog("jump")
			if err == nil {
				_ = file.Close()
				t.Fatal("abriu o log com o caminho inseguro")
			}
			data, err := os.ReadFile(target)
			if err != nil || string(data) != "preservar" {
				t.Fatalf("destino alterado: %q, erro = %v", data, err)
			}
		})
	}
}

func TestTunnelLogSanitizesDotNamesBeforeJoining(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	for _, name := range []string{".", ".."} {
		file, err := openTunnelLog(name)
		if err != nil {
			t.Fatal(err)
		}
		_ = file.Close()
		if want := filepath.Join(home, ".sshControl", "logs", "tunnels", name+".log"); file.Name() != want {
			t.Fatalf("nome %q resolveu para %q; esperado %q", name, file.Name(), want)
		}
	}
}

const testSocksPassword = "senha-do-proxy-de-teste"

func socks5ClientMethod(t *testing.T, conn net.Conn, method byte) byte {
	t.Helper()

	if err := conn.SetDeadline(time.Now().Add(5 * time.Second)); err != nil {
		t.Fatal(err)
	}
	if _, err := conn.Write([]byte{socks5Version, 1, method}); err != nil {
		t.Fatalf("erro ao enviar saudação: %v", err)
	}
	greeting := make([]byte, 2)
	if _, err := io.ReadFull(conn, greeting); err != nil {
		t.Fatalf("erro ao ler resposta da saudação: %v", err)
	}
	if greeting[0] != socks5Version {
		t.Fatalf("versão da resposta = %d, esperada %d", greeting[0], socks5Version)
	}
	return greeting[1]
}

func socks5ClientAuthentication(t *testing.T, conn net.Conn, username, password string) byte {
	t.Helper()
	req := []byte{socks5AuthVersion, byte(len(username))}
	req = append(req, username...)
	req = append(req, byte(len(password)))
	req = append(req, password...)
	if _, err := conn.Write(req); err != nil {
		t.Fatalf("erro ao enviar credenciais: %v", err)
	}
	var reply [2]byte
	if _, err := io.ReadFull(conn, reply[:]); err != nil {
		t.Fatalf("erro ao ler resposta da autenticação: %v", err)
	}
	if reply[0] != socks5AuthVersion {
		t.Fatalf("versão da autenticação = %d, esperada %d", reply[0], socks5AuthVersion)
	}
	return reply[1]
}

// socks5Connect autentica o cliente SOCKS5 e solicita CONNECT por domínio.
func socks5Connect(t *testing.T, conn net.Conn, password, host string, port int) byte {
	t.Helper()
	if method := socks5ClientMethod(t, conn, socks5AuthUserPassword); method != socks5AuthUserPassword {
		t.Fatalf("método de autenticação = %d, esperado %d", method, socks5AuthUserPassword)
	}
	if status := socks5ClientAuthentication(t, conn, socks5Username, password); status != socks5AuthSuccess {
		t.Fatalf("resposta de autenticação = %d, esperado sucesso", status)
	}

	req := []byte{socks5Version, socks5CmdConnect, 0x00, socks5AtypDomain, byte(len(host))}
	req = append(req, host...)
	req = binary.BigEndian.AppendUint16(req, uint16(port))
	if _, err := conn.Write(req); err != nil {
		t.Fatalf("erro ao enviar requisição: %v", err)
	}

	reply := make([]byte, 10)
	if _, err := io.ReadFull(conn, reply); err != nil {
		t.Fatalf("erro ao ler resposta da requisição: %v", err)
	}
	return reply[1]
}

func TestSocks5HandshakeConnect(t *testing.T) {
	t.Parallel()

	client, server := net.Pipe()
	defer client.Close()
	defer server.Close()

	var dialed string
	remoteSide, remoteOther := net.Pipe()
	defer remoteOther.Close()
	dial := func(network, address string) (net.Conn, error) {
		dialed = address
		return remoteSide, nil
	}

	type result struct {
		target string
		remote net.Conn
		err    error
	}
	done := make(chan result, 1)
	go func() {
		target, remote, err := socks5Handshake(server, testSocksPassword, dial)
		done <- result{target, remote, err}
	}()

	if rep := socks5Connect(t, client, testSocksPassword, "intranet.local", 8080); rep != socks5RepSuccess {
		t.Fatalf("resposta SOCKS = %d, want sucesso", rep)
	}

	res := <-done
	if res.err != nil {
		t.Fatalf("socks5Handshake retornou erro: %v", res.err)
	}
	if res.target != "intranet.local:8080" || dialed != "intranet.local:8080" {
		t.Fatalf("destino = %q (dial %q), want intranet.local:8080", res.target, dialed)
	}
	if res.remote != remoteSide {
		t.Fatalf("conexão remota incorreta")
	}
}

func TestSocks5HandshakeDialFailure(t *testing.T) {
	t.Parallel()

	client, server := net.Pipe()
	defer client.Close()
	defer server.Close()

	dial := func(network, address string) (net.Conn, error) {
		return nil, errors.New("connection refused")
	}

	done := make(chan error, 1)
	go func() {
		_, _, err := socks5Handshake(server, testSocksPassword, dial)
		done <- err
	}()

	if rep := socks5Connect(t, client, testSocksPassword, "10.0.0.1", 22); rep != socks5RepGeneralFailure {
		t.Fatalf("resposta SOCKS = %d, want falha geral", rep)
	}
	if err := <-done; err == nil {
		t.Fatalf("socks5Handshake deveria retornar erro")
	}
}

func TestSocks5HandshakeRequiresAuthentication(t *testing.T) {
	t.Parallel()

	for _, tt := range []struct {
		name        string
		method      byte
		credentials bool
		username    string
		password    string
	}{
		{name: "sem método de autenticação", method: 0x00},
		{name: "usuário incorreto", method: socks5AuthUserPassword, credentials: true, username: "outro", password: testSocksPassword},
		{name: "senha incorreta", method: socks5AuthUserPassword, credentials: true, username: socks5Username, password: "outra-senha"},
		{name: "senha vazia", method: socks5AuthUserPassword, credentials: true, username: socks5Username},
	} {
		t.Run(tt.name, func(t *testing.T) {
			client, server := net.Pipe()
			defer func() { _ = client.Close() }()
			defer func() { _ = server.Close() }()

			dialCalled := false
			dial := func(network, address string) (net.Conn, error) {
				dialCalled = true
				return nil, errors.New("conexão inesperada")
			}
			done := make(chan error, 1)
			go func() {
				_, _, err := socks5Handshake(server, testSocksPassword, dial)
				done <- err
			}()

			method := socks5ClientMethod(t, client, tt.method)
			if tt.credentials {
				if method != socks5AuthUserPassword {
					t.Fatalf("método selecionado = %d, esperado usuário e senha", method)
				}
				if status := socks5ClientAuthentication(t, client, tt.username, tt.password); status != socks5AuthFailure {
					t.Fatalf("resposta da autenticação = %d, esperado falha", status)
				}
			} else if method != socks5AuthNoAcceptable {
				t.Fatalf("método selecionado = %d, esperado rejeição", method)
			}

			select {
			case err := <-done:
				if err == nil || dialCalled {
					t.Fatalf("cliente sem autorização deveria ser recusado antes de conectar (err = %v, dial = %t)", err, dialCalled)
				}
			case <-time.After(5 * time.Second):
				t.Fatal("proxy não encerrou o handshake recusado")
			}
		})
	}
}

func TestTunnelPidFileRoundTrip(t *testing.T) {
	t.Parallel()

	stateDir := t.TempDir()
	path := tunnelPidPath(stateDir, "prod jump/1")
	if filepath.Dir(path) != stateDir || filepath.Base(path) != "prod_jump_1.pid" {
		t.Fatalf("caminho do PID inesperado: %s", path)
	}

	want := TunnelInfo{Name: "prod jump/1", PID: 4242, Port: 4000}
	if err := writeTunnelPidFile(path, want); err != nil {
		t.Fatalf("writeTunnelPidFile retornou erro: %v", err)
	}
	got, err := readTunnelPidFile(path)
	if err != nil {
		t.Fatalf("readTunnelPidFile retornou erro: %v", err)
	}
	if got != want {
		t.Fatalf("readTunnelPidFile = %+v, want %+v", got, want)
	}
}

func TestListRunningTunnelsRemovesStale(t *testing.T) {
	t.Parallel()

	stateDir := t.TempDir()

	// PID do próprio teste com porta sem listener: deve ser tratado como órfão
	stale := tunnelPidPath(stateDir, "stale")
	writeTunnelPidFile(stale, TunnelInfo{Name: "stale", PID: os.Getpid(), Port: freePort(t)})

	// PID do próprio teste com listener ativo: deve ser listado
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("erro ao criar listener: %v", err)
	}
	defer ln.Close()
	activePort := ln.Addr().(*net.TCPAddr).Port
	writeTunnelPidFile(tunnelPidPath(stateDir, "active"), TunnelInfo{Name: "active", PID: os.Getpid(), Port: activePort})

	tunnels := ListRunningTunnels(stateDir)
	if len(tunnels) != 1 || tunnels[0].Name != "active" || tunnels[0].Port != activePort {
		t.Fatalf("ListRunningTunnels = %+v, want apenas 'active'", tunnels)
	}
	if _, err := os.Stat(stale); !os.IsNotExist(err) {
		t.Fatalf("arquivo de PID órfão não foi removido")
	}
}

func TestTunnelSessionEndToEnd(t *testing.T) {
	t.Parallel()

	// Servidor TCP de destino (echo) acessível apenas "pelo lado remoto"
	echo, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("erro ao criar servidor echo: %v", err)
	}
	defer echo.Close()
	go func() {
		for {
			c, err := echo.Accept()
			if err != nil {
				return
			}
			go func() { io.Copy(c, c); c.Close() }()
		}
	}()

	sshAddr, _ := startTestSSHServer(t, "tunnel", "secret")
	host, portStr, _ := net.SplitHostPort(sshAddr)
	sshPort, _ := strconv.Atoi(portStr)

	sshConn := NewSSHConnection("tunnel", host, sshPort, nil, "secret", nil, nil, "", false, "", 0, false)
	sshConn.HostKeyOptions.KnownHostsFile = filepath.Join(t.TempDir(), "known_hosts")
	sshConn.InteractivePasswordAllowed = false
	session := NewTunnelSession(sshConn, "test-jump", freePort(t))

	stateDir := t.TempDir()
	proxyConfigPath, err := session.open(stateDir)
	if err != nil {
		t.Fatalf("open retornou erro: %v", err)
	}
	if filepath.Dir(proxyConfigPath) != stateDir {
		t.Fatal("configuração SOCKS5 criada fora do diretório de estado")
	}
	info, err := os.Stat(proxyConfigPath)
	if err != nil {
		t.Fatal(err)
	}
	if !info.Mode().IsRegular() || info.Mode().Perm() != 0600 {
		t.Fatalf("modo da configuração SOCKS5 = %v, esperado arquivo privado", info.Mode())
	}
	contents, err := os.ReadFile(proxyConfigPath)
	if err != nil {
		t.Fatal(err)
	}
	want := "socks5-hostname = \"" + session.listener.Addr().String() + "\"\nproxy-user = \"" + socks5Username + ":" + session.socksPassword + "\"\n"
	if string(contents) != want || session.socksPassword == "" {
		t.Fatal("configuração SOCKS5 não corresponde à sessão ativa")
	}
	served := make(chan string, 1)
	go func() {
		reason, _ := session.serve()
		served <- reason
	}()

	conn, err := net.Dial("tcp", fmt.Sprintf("127.0.0.1:%d", session.LocalPort))
	if err != nil {
		t.Fatalf("erro ao conectar no proxy SOCKS5: %v", err)
	}
	echoPort := echo.Addr().(*net.TCPAddr).Port
	if rep := socks5Connect(t, conn, session.socksPassword, "127.0.0.1", echoPort); rep != socks5RepSuccess {
		t.Fatalf("resposta SOCKS = %d, want sucesso", rep)
	}

	conn.SetDeadline(time.Now().Add(5 * time.Second))
	if _, err := conn.Write([]byte("ping")); err != nil {
		t.Fatalf("erro ao enviar dados pelo tunnel: %v", err)
	}
	buf := make([]byte, 4)
	if _, err := io.ReadFull(conn, buf); err != nil || string(buf) != "ping" {
		t.Fatalf("resposta pelo tunnel = %q (%v), want ping", buf, err)
	}
	conn.Close()

	// Encerrar a conexão SSH deve finalizar o serve
	session.client.Close()
	select {
	case reason := <-served:
		if reason == "" {
			t.Fatalf("serve retornou sem motivo")
		}
	case <-time.After(5 * time.Second):
		t.Fatalf("serve não encerrou após perda da conexão SSH")
	}
}

// freePort retorna uma porta TCP livre em localhost
func freePort(t *testing.T) int {
	t.Helper()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("erro ao obter porta livre: %v", err)
	}
	defer ln.Close()
	return ln.Addr().(*net.TCPAddr).Port
}

// startTestSSHServer inicia um servidor SSH mínimo com suporte a direct-tcpip.
func startTestSSHServer(t *testing.T, user, password string, signers ...ssh.Signer) (string, ssh.PublicKey) {
	t.Helper()
	cfg := &ssh.ServerConfig{
		PasswordCallback: func(c ssh.ConnMetadata, pass []byte) (*ssh.Permissions, error) {
			if c.User() == user && string(pass) == password {
				return nil, nil
			}
			return nil, errors.New("senha incorreta")
		},
	}
	return startTestSSHServerWithConfig(t, cfg, signers...)
}

func startTestJumpSSHServer(t *testing.T, user string, signers ...ssh.Signer) (address string, hostKey ssh.PublicKey, keyPath string) {
	t.Helper()
	public, private, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	publicKey, err := ssh.NewPublicKey(public)
	if err != nil {
		t.Fatal(err)
	}
	privateKey, err := ssh.MarshalPrivateKey(private, "teste do salto")
	if err != nil {
		t.Fatal(err)
	}
	keyPath = filepath.Join(t.TempDir(), "jump_key")
	if err := os.WriteFile(keyPath, pem.EncodeToMemory(privateKey), 0600); err != nil {
		t.Fatal(err)
	}
	cfg := &ssh.ServerConfig{
		PublicKeyCallback: func(c ssh.ConnMetadata, key ssh.PublicKey) (*ssh.Permissions, error) {
			if c.User() == user && bytes.Equal(key.Marshal(), publicKey.Marshal()) {
				return nil, nil
			}
			return nil, errors.New("chave incorreta")
		},
	}
	address, hostKey = startTestSSHServerWithConfig(t, cfg, signers...)
	return address, hostKey, keyPath
}

func startTestSSHServerWithConfig(t *testing.T, cfg *ssh.ServerConfig, signers ...ssh.Signer) (string, ssh.PublicKey) {
	t.Helper()
	if len(signers) == 0 {
		_, priv, err := ed25519.GenerateKey(rand.Reader)
		if err != nil {
			t.Fatalf("erro ao gerar chave do servidor: %v", err)
		}
		signer, err := ssh.NewSignerFromKey(priv)
		if err != nil {
			t.Fatalf("erro ao criar signer: %v", err)
		}
		signers = append(signers, signer)
	}

	for _, signer := range signers {
		cfg.AddHostKey(signer)
	}

	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("erro ao criar listener SSH: %v", err)
	}
	t.Cleanup(func() { ln.Close() })

	go func() {
		for {
			nConn, err := ln.Accept()
			if err != nil {
				return
			}
			go serveTestSSHConn(nConn, cfg)
		}
	}()

	return ln.Addr().String(), signers[0].PublicKey()
}

func serveTestSSHConn(nConn net.Conn, cfg *ssh.ServerConfig) {
	_, chans, reqs, err := ssh.NewServerConn(nConn, cfg)
	if err != nil {
		nConn.Close()
		return
	}
	go ssh.DiscardRequests(reqs)

	for newChan := range chans {
		if newChan.ChannelType() == "session" {
			channel, requests, err := newChan.Accept()
			if err != nil {
				continue
			}
			go serveTestCommandSession(channel, requests)
			continue
		}
		if newChan.ChannelType() != "direct-tcpip" {
			newChan.Reject(ssh.UnknownChannelType, "apenas direct-tcpip")
			continue
		}

		var payload struct {
			Host       string
			Port       uint32
			OriginHost string
			OriginPort uint32
		}
		if err := ssh.Unmarshal(newChan.ExtraData(), &payload); err != nil {
			newChan.Reject(ssh.ConnectionFailed, "payload inválido")
			continue
		}

		target, err := net.Dial("tcp", net.JoinHostPort(payload.Host, strconv.Itoa(int(payload.Port))))
		if err != nil {
			newChan.Reject(ssh.ConnectionFailed, err.Error())
			continue
		}

		ch, chReqs, err := newChan.Accept()
		if err != nil {
			target.Close()
			continue
		}
		go ssh.DiscardRequests(chReqs)
		go func() {
			go func() { io.Copy(ch, target); ch.CloseWrite() }()
			io.Copy(target, ch)
			target.Close()
			ch.Close()
		}()
	}
}
