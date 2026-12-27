package cmd

import (
	"crypto/ed25519"
	"crypto/rand"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"golang.org/x/crypto/ssh"
)

func TestInstallPublicKeysPreservesExistingRestrictions(t *testing.T) {
	t.Parallel()
	address, hostKey, remoteRoot := startTestSFTPServer(t, "selected-user")
	connection := transferTestConnection(t, address, trustedTestHostKeys(t, map[string]ssh.PublicKey{address: hostKey}), nil)

	restrictedKey := generateAuthorizedTestKey(t)
	missingKey := generateAuthorizedTestKey(t)
	const comment = " chave da estação de trabalho"
	remoteSSHDir := filepath.Join(remoteRoot, ".ssh")
	if err := os.Mkdir(remoteSSHDir, 0700); err != nil {
		t.Fatal(err)
	}
	authorizedKeysPath := filepath.Join(remoteSSHDir, "authorized_keys")
	existing := "# Chaves locais\r\n\r\nrestrict,command=\"echo teste com espaço\" " + restrictedKey + " comentário do servidor  "
	if err := os.WriteFile(authorizedKeysPath, []byte(existing), 0600); err != nil {
		t.Fatal(err)
	}

	localDir := t.TempDir()
	configured := []struct{ name, line string }{
		{"restrita", restrictedKey + comment},
		{"nova", missingKey + comment},
		{"duplicada", missingKey + " comentário duplicado"},
		{"invalida", "# sem chave"},
	}
	for _, key := range configured {
		privateKeyPath := filepath.Join(localDir, key.name)
		if err := os.WriteFile(privateKeyPath+".pub", []byte(key.line+"\n"), 0600); err != nil {
			t.Fatal(err)
		}
		connection.SSHKeys = append(connection.SSHKeys, privateKeyPath)
	}
	config, err := connection.createSSHConfig()
	if err != nil {
		t.Fatal(err)
	}
	client, err := connection.dial(config)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = client.Close() })

	want := existing + "\n" + missingKey + comment + "\n"
	for range 2 {
		if err := connection.installPublicKeyIfNeeded(client); err != nil {
			t.Fatal(err)
		}
		assertTransferContent(t, authorizedKeysPath, want)
	}
}

func generateAuthorizedTestKey(t *testing.T) string {
	t.Helper()
	publicKey, _, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	key, err := ssh.NewPublicKey(publicKey)
	if err != nil {
		t.Fatal(err)
	}
	return strings.TrimSpace(string(ssh.MarshalAuthorizedKey(key)))
}
