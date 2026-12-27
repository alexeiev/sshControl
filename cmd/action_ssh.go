package cmd

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net"
	"os"
	"strconv"
	"strings"

	"golang.org/x/crypto/ssh"
	"golang.org/x/crypto/ssh/knownhosts"
)

func runActionSSH(ctx context.Context, connection *SSHConnection, argv []string, stdout, stderr io.Writer) (exitCode *int, err error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	defer func() {
		if ctx.Err() != nil {
			err = ctx.Err()
		}
	}()

	command, err := actionSSHCommand(argv)
	if err != nil {
		return nil, err
	}
	knownHostsFile, err := connection.hostKeyFile()
	if err != nil {
		return nil, err
	}
	if info, err := os.Stat(knownHostsFile); err != nil || !info.Mode().IsRegular() {
		if err != nil {
			return nil, fmt.Errorf("erro ao acessar %s: %w", knownHostsFile, err)
		}
		return nil, fmt.Errorf("%s deve ser um arquivo regular", knownHostsFile)
	}
	checkHostKey, err := knownhosts.New(knownHostsFile)
	if err != nil {
		return nil, fmt.Errorf("erro ao ler %s: %w", knownHostsFile, err)
	}

	address := net.JoinHostPort(connection.Host, strconv.Itoa(connection.Port))
	targetConfig, err := actionSSHConfig(connection, connection.User, address, connection.SSHKeys, checkHostKey)
	if err != nil {
		return nil, err
	}
	dialAddress := address
	var jumpConfig *ssh.ClientConfig
	if jump := connection.JumpHost; jump != nil {
		dialAddress = net.JoinHostPort(jump.Host, strconv.Itoa(jump.Port))
		jumpConfig, err = actionSSHConfig(connection, jump.User, dialAddress, connection.JumpHostSSHKeys, checkHostKey)
		if err != nil {
			return nil, err
		}
	}

	transport, err := (&net.Dialer{}).DialContext(ctx, "tcp", dialAddress)
	if err != nil {
		return nil, fmt.Errorf("erro ao conectar a %s: %w", dialAddress, err)
	}
	// Pelo bastion, o canal SSH do destino usa este mesmo transporte TCP.
	// Fechá-lo desbloqueia a abertura de canais, os handshakes e a sessão.
	stop := context.AfterFunc(ctx, func() { _ = transport.Close() })
	defer func() {
		stop()
		_ = transport.Close()
	}()

	targetTransport := transport
	if jumpConfig != nil {
		jump, err := newActionSSHClient(transport, dialAddress, jumpConfig)
		if err != nil {
			return nil, fmt.Errorf("erro na conexão SSH com o bastion %s: %w", dialAddress, err)
		}
		targetTransport, err = jump.DialContext(ctx, "tcp", address)
		if err != nil {
			return nil, fmt.Errorf("erro ao abrir canal para %s pelo bastion: %w", address, err)
		}
	}
	client, err := newActionSSHClient(targetTransport, address, targetConfig)
	if err != nil {
		return nil, fmt.Errorf("erro na conexão SSH com %s: %w", address, err)
	}
	session, err := client.NewSession()
	if err != nil {
		return nil, fmt.Errorf("erro ao abrir sessão SSH: %w", err)
	}
	session.Stdout = stdout
	session.Stderr = stderr
	if err := ctx.Err(); err != nil {
		return nil, err
	}

	err = session.Run(command)
	if err == nil {
		code := 0
		return &code, nil
	}
	var remoteExit *ssh.ExitError
	if errors.As(err, &remoteExit) {
		code := remoteExit.ExitStatus()
		return &code, err
	}
	return nil, fmt.Errorf("erro ao executar action por SSH: %w", err)
}

func actionSSHCommand(argv []string) (string, error) {
	if len(argv) == 0 || argv[0] == "" {
		return "", errors.New("executável da action ausente")
	}

	// O pedido exec do SSH recebe uma string interpretada pelo shell do destino.
	quoted := make([]string, len(argv))
	for i, arg := range argv {
		if strings.ContainsRune(arg, '\x00') {
			return "", fmt.Errorf("argumento %d contém NUL", i)
		}
		quoted[i] = "'" + strings.ReplaceAll(arg, "'", "'\\''") + "'"
	}
	return strings.Join(quoted, " "), nil
}

func actionSSHConfig(connection *SSHConnection, user, address string, keys []string, checkHostKey ssh.HostKeyCallback) (*ssh.ClientConfig, error) {
	var signers []ssh.Signer
	for _, path := range keys {
		if info, err := os.Stat(path); err != nil || !info.Mode().IsRegular() {
			continue
		}
		key, err := os.ReadFile(path)
		if err != nil {
			continue
		}
		signer, err := ssh.ParsePrivateKey(key)
		if err == nil {
			signers = append(signers, signer)
		}
	}
	if len(signers) == 0 {
		return nil, fmt.Errorf("nenhuma chave SSH privada utilizável para %s@%s", user, address)
	}

	algorithms, err := connection.hostKeyAlgorithms(address)
	if err != nil {
		return nil, err
	}
	return &ssh.ClientConfig{
		User:              user,
		Auth:              []ssh.AuthMethod{ssh.PublicKeys(signers...)},
		HostKeyCallback:   checkHostKey,
		HostKeyAlgorithms: algorithms,
	}, nil
}

func newActionSSHClient(transport net.Conn, address string, config *ssh.ClientConfig) (*ssh.Client, error) {
	conn, channels, requests, err := ssh.NewClientConn(transport, address, config)
	if err != nil {
		return nil, err
	}
	return ssh.NewClient(conn, channels, requests), nil
}
