package cmd

import (
	"path/filepath"
	"testing"

	"github.com/alexeiev/sshControl/config"
)

func TestSSHPasswordScopes(t *testing.T) {
	t.Setenv("SSH_AUTH_SOCK", "")
	connection := NewSSHConnection("target-user", "target.example", 22, nil, "senha-de-teste", &config.JumpHost{
		Host: "jump.example",
		Port: 22,
		User: "jump-user",
	}, nil, "", false, "", 0, false, HostKeyOptions{KnownHostsFile: filepath.Join(t.TempDir(), "known_hosts")})

	connection.InteractivePasswordAllowed = false
	targetConfig, err := connection.createSSHConfig()
	if err != nil {
		t.Fatal(err)
	}
	if len(targetConfig.Auth) != 1 {
		t.Fatalf("métodos de autenticação do destino = %d, esperava 1 para a senha fornecida", len(targetConfig.Auth))
	}
	jumpConfig, err := connection.createJumpHostSSHConfig("jump.example:22")
	if err != nil {
		t.Fatal(err)
	}
	if len(jumpConfig.Auth) != 0 {
		t.Fatalf("métodos de autenticação do salto sem chaves nem interação = %d, esperava 0", len(jumpConfig.Auth))
	}

	connection.InteractivePasswordAllowed = true
	jumpConfig, err = connection.createJumpHostSSHConfig("jump.example:22")
	if err != nil {
		t.Fatal(err)
	}
	if len(jumpConfig.Auth) != 1 {
		t.Fatalf("métodos de autenticação do salto em modo interativo = %d, esperava 1 para o prompt", len(jumpConfig.Auth))
	}
}
