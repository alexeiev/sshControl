package cmd

import (
	"bytes"
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"encoding/pem"
	"errors"
	"io"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/alexeiev/sshControl/config"
	"golang.org/x/crypto/ssh"
	"golang.org/x/crypto/ssh/knownhosts"
)

func TestActionSSHCommandPreservesArguments(t *testing.T) {
	executable := filepath.Join(t.TempDir(), "programa de teste'")
	if err := os.WriteFile(executable, []byte("#!/bin/sh\nprintf '%s\\000' \"$@\"\n"), 0700); err != nil {
		t.Fatal(err)
	}
	args := []string{"com espaço", "d'água", "", "-n", "$HOME", "$(printf alterado)", "*", "linha\nnova", "\\barra"}
	command, err := actionSSHCommand(append([]string{executable}, args...))
	if err != nil {
		t.Fatal(err)
	}
	output, err := exec.Command("/bin/sh", "-c", command).Output()
	if err != nil {
		t.Fatal(err)
	}
	if want := strings.Join(args, "\x00") + "\x00"; string(output) != want {
		t.Fatalf("argumentos = %q; esperado %q", output, want)
	}
}

func TestActionSSHRejectsInvalidArgumentsBeforeDial(t *testing.T) {
	// Uma configuração ausente falharia se a validação passasse à próxima etapa.
	connection := &SSHConnection{HostKeyOptions: HostKeyOptions{KnownHostsFile: filepath.Join(t.TempDir(), "ausente")}}
	for _, tc := range []struct {
		argv []string
		want string
	}{
		{nil, "executável"},
		{[]string{""}, "executável"},
		{[]string{"oc\x00"}, "NUL"},
		{[]string{"oc", "a\x00b"}, "NUL"},
	} {
		code, err := runActionSSH(context.Background(), connection, tc.argv, io.Discard, io.Discard)
		if code != nil || err == nil || !strings.Contains(err.Error(), tc.want) {
			t.Fatalf("argv %q: código = %v, erro = %v", tc.argv, code, err)
		}
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	code, err := runActionSSH(ctx, connection, []string{"oc"}, io.Discard, io.Discard)
	if code != nil || !errors.Is(err, context.Canceled) {
		t.Fatalf("contexto cancelado: código = %v, erro = %v", code, err)
	}
}

func TestActionSSHExec(t *testing.T) {
	for _, tc := range []struct {
		name string
		jump bool
		code uint32
	}{
		{name: "direto"},
		{name: "bastion", jump: true, code: 7},
	} {
		t.Run(tc.name, func(t *testing.T) {
			serverConfig, keyPath := newActionTestSSHConfig(t, "deploy")
			if err := os.WriteFile(keyPath+".pub", []byte(ssh.MarshalAuthorizedKey(testHostKey(t))), 0600); err != nil {
				t.Fatal(err)
			}
			type observation struct {
				request string
				command string
				stdin   string
			}
			observations := make(chan observation, 8)
			serverAddress, serverKey, serverClosed := startActionTestSSHServer(t, serverConfig, func(incoming ssh.NewChannel) {
				if incoming.ChannelType() != "session" {
					observations <- observation{request: incoming.ChannelType()}
					_ = incoming.Reject(ssh.UnknownChannelType, "sessão esperada")
					return
				}
				channel, requests, err := incoming.Accept()
				if err != nil {
					t.Error(err)
					return
				}
				defer func() { _ = channel.Close() }()
				request, open := <-requests
				if !open {
					return
				}
				var payload struct{ Command string }
				if request.Type != "exec" || ssh.Unmarshal(request.Payload, &payload) != nil {
					observations <- observation{request: request.Type}
					_ = request.Reply(false, nil)
					return
				}
				_ = request.Reply(true, nil)
				stdin, err := io.ReadAll(channel)
				if err != nil {
					t.Error(err)
				}
				observations <- observation{request: request.Type, command: payload.Command, stdin: string(stdin)}
				_, _ = io.WriteString(channel, "saída\n")
				_, _ = io.WriteString(channel.Stderr(), "aviso\n")
				_, _ = channel.SendRequest("exit-status", false, ssh.Marshal(struct{ Status uint32 }{tc.code}))
			})
			connection := actionTestConnection(t, serverAddress, keyPath)
			keys := map[string]ssh.PublicKey{serverAddress: serverKey}
			var jumpClosed <-chan struct{}
			if tc.jump {
				var jumpAddress string
				var jumpKey ssh.PublicKey
				jumpAddress, jumpKey, jumpClosed = configureActionTestJump(t, connection)
				keys[jumpAddress] = jumpKey
			}
			connection.HostKeyOptions.KnownHostsFile = trustedTestHostKeys(t, keys)
			// Campos das sessões interativas não fazem parte do modo de actions.
			connection.Command = "comando legado"
			connection.Password = "senha legada"
			connection.InteractivePasswordAllowed = true
			connection.ProxyEnabled = true

			var stdout, stderr bytes.Buffer
			ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
			defer cancel()
			code, err := runActionSSH(ctx, connection, []string{"oc", "a b", "d'água"}, &stdout, &stderr)
			var remoteExit *ssh.ExitError
			if code == nil || *code != int(tc.code) ||
				(tc.code == 0 && err != nil) || (tc.code != 0 && !errors.As(err, &remoteExit)) {
				t.Fatalf("código = %v, erro = %v; esperado %d", code, err, tc.code)
			}
			if stdout.String() != "saída\n" || stderr.String() != "aviso\n" {
				t.Fatalf("stdout = %q, stderr = %q", &stdout, &stderr)
			}
			waitForActionTestClose(t, serverClosed)
			if tc.jump {
				waitForActionTestClose(t, jumpClosed)
			}
			want := observation{request: "exec", command: "'oc' 'a b' 'd'\\''água'"}
			if len(observations) != 1 {
				t.Fatalf("pedidos observados = %d; esperado apenas exec", len(observations))
			}
			if got := <-observations; got != want {
				t.Fatalf("pedido = %+v; esperado %+v", got, want)
			}
		})
	}
}

func TestActionSSHStrictHostKeys(t *testing.T) {
	for _, tc := range []struct {
		name     string
		bastion  bool
		mismatch bool
	}{
		{name: "destino desconhecido"},
		{name: "destino divergente", mismatch: true},
		{name: "bastion desconhecido", bastion: true},
		{name: "bastion divergente", bastion: true, mismatch: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			serverConfig, keyPath := newActionTestSSHConfig(t, "deploy")
			address, key, closed := startActionTestSSHServer(t, serverConfig, func(incoming ssh.NewChannel) {
				_ = incoming.Reject(ssh.Prohibited, "nenhum canal esperado")
			})
			connection := actionTestConnection(t, address, keyPath)
			keys := map[string]ssh.PublicKey{address: key}
			rejectedAddress := address
			if tc.bastion {
				rejectedAddress, _, closed = configureActionTestJump(t, connection)
			}
			delete(keys, rejectedAddress)
			if tc.mismatch {
				keys[rejectedAddress] = testHostKey(t)
			}
			filename := filepath.Join(t.TempDir(), "known_hosts")
			before := []byte("# chaves confiáveis\n")
			for address, key := range keys {
				before = append(before, []byte(knownhosts.Line([]string{address}, key)+"\n")...)
			}
			if err := os.WriteFile(filename, before, 0600); err != nil {
				t.Fatal(err)
			}
			connection.HostKeyOptions = HostKeyOptions{KnownHostsFile: filename, IgnoreMismatch: true}
			ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
			defer cancel()
			code, err := runActionSSH(ctx, connection, []string{"oc"}, io.Discard, io.Discard)
			var keyErr *knownhosts.KeyError
			if code != nil || !errors.As(err, &keyErr) || (len(keyErr.Want) > 0) != tc.mismatch {
				t.Fatalf("código = %v, erro = %v; esperado erro de identidade SSH", code, err)
			}
			waitForActionTestClose(t, closed)
			after, err := os.ReadFile(filename)
			if err != nil || !bytes.Equal(after, before) {
				t.Fatalf("known_hosts alterado: %q, erro = %v", after, err)
			}
		})
	}
}

func TestActionSSHReportsRemoteCommandRestriction(t *testing.T) {
	for _, test := range []struct {
		name string
		args []string
		exit int
	}{
		{name: "consulta permitida", args: []string{"uptime"}},
		{name: "escrita negada", args: []string{"touch", "marcador-de-teste"}, exit: 126},
	} {
		t.Run(test.name, func(t *testing.T) {
			serverConfig, keyPath := newActionTestSSHConfig(t, "deploy")
			address, key, closed := startActionTestSSHServer(t, serverConfig, func(incoming ssh.NewChannel) {
				channel, requests, err := incoming.Accept()
				if err != nil {
					return
				}
				defer func() { _ = channel.Close() }()
				request, open := <-requests
				if !open {
					return
				}
				var payload struct{ Command string }
				if request.Type != "exec" || ssh.Unmarshal(request.Payload, &payload) != nil {
					_ = request.Reply(false, nil)
					return
				}
				_ = request.Reply(true, nil)
				// O destino só concede a operação de consulta.
				status := struct{ Status uint32 }{126}
				if payload.Command == "'uptime'" {
					status.Status = 0
					_, _ = io.WriteString(channel, "uptime de teste\n")
				} else {
					_, _ = io.WriteString(channel.Stderr(), "comando bloqueado no destino\n")
				}
				_, _ = channel.SendRequest("exit-status", false, ssh.Marshal(status))
			})
			connection := actionTestConnection(t, address, keyPath)
			connection.HostKeyOptions.KnownHostsFile = trustedTestHostKeys(t, map[string]ssh.PublicKey{address: key})
			var stdout, stderr bytes.Buffer
			ctx, cancel := context.WithTimeout(t.Context(), 3*time.Second)
			defer cancel()
			exit, err := runActionSSH(ctx, connection, test.args, &stdout, &stderr)
			var remoteExit *ssh.ExitError
			if exit == nil || *exit != test.exit || (test.exit != 0 && !errors.As(err, &remoteExit)) {
				t.Fatalf("código = %v, erro = %v, esperado = %d", exit, err, test.exit)
			}
			if test.exit == 0 && (err != nil || stdout.String() != "uptime de teste\n") {
				t.Fatalf("consulta não retornou dados: %q, %v", &stdout, err)
			}
			if test.exit != 0 && (stdout.Len() != 0 || !strings.Contains(stderr.String(), "bloqueado no destino")) {
				t.Fatalf("escrita deveria ser bloqueada: stdout = %q, stderr = %q", &stdout, &stderr)
			}
			waitForActionTestClose(t, closed)
		})
	}
}

func TestActionSSHTimeoutClosesTransports(t *testing.T) {
	for _, tc := range []struct {
		name      string
		bastion   bool
		handshake bool
		earlyExit bool
	}{
		{name: "handshake direto", handshake: true},
		{name: "handshake do destino via bastion", bastion: true, handshake: true},
		{name: "sessão via bastion", bastion: true},
		{name: "sessão com status antes da saída completa", earlyExit: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			serverConfig, keyPath := newActionTestSSHConfig(t, "deploy")
			blocked := make(chan struct{})
			var address string
			var key ssh.PublicKey
			var serverClosed <-chan struct{}
			if tc.handshake {
				address, serverClosed = startActionTestListener(t, func(conn net.Conn) {
					close(blocked)
					_, _ = io.Copy(io.Discard, conn)
				})
				key = testHostKey(t)
			} else {
				address, key, serverClosed = startActionTestSSHServer(t, serverConfig, func(incoming ssh.NewChannel) {
					channel, requests, err := incoming.Accept()
					if err != nil {
						return
					}
					defer func() { _ = channel.Close() }()
					request, open := <-requests
					if !open {
						return
					}
					_ = request.Reply(true, nil)
					_, _ = io.WriteString(channel, "saída parcial")
					if tc.earlyExit {
						_, _ = channel.SendRequest("exit-status", false, ssh.Marshal(struct{ Status uint32 }{0}))
					}
					close(blocked)
					// O servidor mantém o canal aberto até o transporte fechar.
					ssh.DiscardRequests(requests)
				})
			}
			connection := actionTestConnection(t, address, keyPath)
			keys := map[string]ssh.PublicKey{address: key}
			var jumpClosed <-chan struct{}
			if tc.bastion {
				var jumpAddress string
				var jumpKey ssh.PublicKey
				jumpAddress, jumpKey, jumpClosed = configureActionTestJump(t, connection)
				keys[jumpAddress] = jumpKey
			}
			connection.HostKeyOptions.KnownHostsFile = trustedTestHostKeys(t, keys)
			var stdout bytes.Buffer
			ctx, cancel := context.WithTimeout(context.Background(), time.Second)
			defer cancel()
			code, err := runActionSSH(ctx, connection, []string{"oc"}, &stdout, io.Discard)
			if (!tc.earlyExit && code != nil) || !errors.Is(err, context.DeadlineExceeded) {
				t.Fatalf("código = %v, erro = %v; esperava timeout", code, err)
			}
			waitForActionTestClose(t, blocked)
			waitForActionTestClose(t, serverClosed)
			if tc.bastion {
				waitForActionTestClose(t, jumpClosed)
			}
			if !tc.handshake && stdout.String() != "saída parcial" {
				t.Fatalf("stdout = %q; esperava saída parcial", &stdout)
			}
		})
	}
}

func newActionTestSSHConfig(t *testing.T, user string) (*ssh.ServerConfig, string) {
	t.Helper()
	public, private, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	key, err := ssh.NewPublicKey(public)
	if err != nil {
		t.Fatal(err)
	}
	privateKey, err := ssh.MarshalPrivateKey(private, "teste da action")
	if err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(t.TempDir(), "id_action")
	if err := os.WriteFile(path, pem.EncodeToMemory(privateKey), 0600); err != nil {
		t.Fatal(err)
	}
	return &ssh.ServerConfig{
		PublicKeyCallback: func(meta ssh.ConnMetadata, presented ssh.PublicKey) (*ssh.Permissions, error) {
			if meta.User() != user || !bytes.Equal(presented.Marshal(), key.Marshal()) {
				return nil, errors.New("perfil SSH incorreto")
			}
			return nil, nil
		},
	}, path
}

func addActionTestHostKey(t *testing.T, config *ssh.ServerConfig) ssh.PublicKey {
	t.Helper()
	_, private, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	signer, err := ssh.NewSignerFromKey(private)
	if err != nil {
		t.Fatal(err)
	}
	config.AddHostKey(signer)
	return signer.PublicKey()
}

func startActionTestSSHServer(t *testing.T, config *ssh.ServerConfig, handle func(ssh.NewChannel)) (string, ssh.PublicKey, <-chan struct{}) {
	t.Helper()
	key := addActionTestHostKey(t, config)
	address, closed := startActionTestListener(t, func(conn net.Conn) {
		_, channels, requests, err := ssh.NewServerConn(conn, config)
		if err != nil {
			return
		}
		go ssh.DiscardRequests(requests)
		for channel := range channels {
			handle(channel)
		}
	})
	return address, key, closed
}

func startActionTestListener(t *testing.T, handle func(net.Conn)) (string, <-chan struct{}) {
	t.Helper()
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = listener.Close() })
	closed := make(chan struct{})
	go func() {
		defer close(closed)
		conn, err := listener.Accept()
		if err != nil {
			return
		}
		defer func() { _ = conn.Close() }()
		_ = conn.SetDeadline(time.Now().Add(5 * time.Second))
		handle(conn)
	}()
	return listener.Addr().String(), closed
}

func actionTestConnection(t *testing.T, address, keyPath string) *SSHConnection {
	t.Helper()
	host, port := splitActionTestAddress(t, address)
	return &SSHConnection{
		User:    "deploy",
		Host:    host,
		Port:    port,
		SSHKeys: []string{filepath.Join(t.TempDir(), "inexistente"), keyPath},
	}
}

func configureActionTestJump(t *testing.T, connection *SSHConnection) (string, ssh.PublicKey, <-chan struct{}) {
	t.Helper()
	serverConfig, keyPath := newActionTestSSHConfig(t, "jump")
	key := addActionTestHostKey(t, serverConfig)
	address, closed := startActionTestListener(t, func(conn net.Conn) {
		serveTestSSHConn(conn, serverConfig)
	})
	host, port := splitActionTestAddress(t, address)
	connection.JumpHost = &config.JumpHost{Name: "bastion", User: "jump", Host: host, Port: port}
	connection.JumpHostSSHKeys = []string{keyPath}
	return address, key, closed
}

func splitActionTestAddress(t *testing.T, address string) (string, int) {
	t.Helper()
	host, portText, err := net.SplitHostPort(address)
	if err != nil {
		t.Fatal(err)
	}
	port, err := strconv.Atoi(portText)
	if err != nil {
		t.Fatal(err)
	}
	return host, port
}

func waitForActionTestClose(t *testing.T, closed <-chan struct{}) {
	t.Helper()
	select {
	case <-closed:
	case <-time.After(2 * time.Second):
		t.Fatal("esperava que a etapa SSH tivesse terminado")
	}
}
