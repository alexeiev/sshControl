package cmd

import (
	"bytes"
	"encoding/json"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/alexeiev/sshControl/config"
	"github.com/alexeiev/sshControl/internal/actions"
	"golang.org/x/crypto/ssh"
	"golang.org/x/crypto/ssh/knownhosts"
)

func TestActionCLIUsesProfileApprovalAndSSH(t *testing.T) {
	profile := t.TempDir()
	home := t.TempDir()
	t.Setenv("SCCONFIG", profile)
	t.Setenv("HOME", home)
	sshConfig, keyPath := newActionTestSSHConfig(t, "deploy")
	commands := make(chan string, 1)
	address, key, closed := startActionTestSSHServer(t, sshConfig, func(incoming ssh.NewChannel) {
		channel, requests, err := incoming.Accept()
		if err != nil {
			return
		}
		defer func() { _ = channel.Close() }()
		request, ok := <-requests
		if !ok {
			return
		}
		var payload struct{ Command string }
		if request.Type != "exec" || ssh.Unmarshal(request.Payload, &payload) != nil {
			_ = request.Reply(false, nil)
			return
		}
		commands <- payload.Command
		_ = request.Reply(true, nil)
		_, _ = io.WriteString(channel, "uptime de teste\n")
		_, _ = channel.SendRequest("exit-status", false, ssh.Marshal(struct{ Status uint32 }{0}))
	})
	host, port := splitActionTestAddress(t, address)
	cfg := &config.ConfigFile{
		Config: config.Config{User: []config.User{{Name: "deploy", SSHKeys: []string{keyPath}}}},
		Hosts:  []config.Host{{Name: "web", Host: host, Port: port}},
	}
	configFile := filepath.Join(profile, config.ConfigFileName)
	if err := cfg.SaveConfig(configFile); err != nil {
		t.Fatal(err)
	}
	if _, err := config.PrepareConfigDir(io.Discard); err != nil {
		t.Fatal(err)
	}
	if err := os.Mkdir(filepath.Join(home, ".ssh"), 0700); err != nil {
		t.Fatal(err)
	}
	writeActionTestFile(t, home, ".ssh/known_hosts", knownhosts.Line([]string{address}, key)+"\n")
	const action = `schema_version: 1
id: linux.health
description: Mostra a carga média.
target: linux-fleet
parameters:
  threshold: {type: integer, description: Limite de exemplo, min: 1, max: 100, default: 80}
command: ["uptime"]
`
	writeActionTestFile(t, profile, "mcp/linux.health.yaml", action)
	writeActionTestFile(t, profile, "mcp_roles/linux-fleet.yaml", "host: web\n")

	output, err := invokeActionCLI(t, "enable", "linux.health")
	if err == nil || !strings.Contains(err.Error(), "terminal") || output != "" {
		t.Fatalf("enable sem confirmação: %q, %v", output, err)
	}
	output, err = invokeActionCLI(t, "run", "linux.health", "--dry-run", "--json", "--param", "threshold=90")
	if err != nil || !strings.Contains(output, `"argv":["uptime"]`) || !strings.Contains(output, `"name":"web"`) ||
		!strings.Contains(output, `"parameter_values":{"threshold":90}`) || !strings.Contains(output, `"output":{"format":"text"}`) {
		t.Fatalf("prévia: %q, %v", output, err)
	}
	output, err = invokeActionCLI(t, "run", "linux.health", "--json")
	var result actions.Result
	if err == nil || json.Unmarshal([]byte(output), &result) != nil || result.Status != "error" ||
		len(result.Results) != 0 || !strings.Contains(result.Error, "aprovação") || len(commands) != 0 {
		t.Fatalf("action desabilitada: %q, %v", output, err)
	}
	catalog, err := actions.Discover(profile)
	if err != nil || len(catalog.Entries) != 1 {
		t.Fatalf("catálogo: %+v, %v", catalog, err)
	}
	resolved, err := catalog.Entries[0].Resolve(profile, cfg)
	if err != nil {
		t.Fatal(err)
	}
	if err := actions.Enable(profile, resolved, false); err != nil {
		t.Fatal(err)
	}
	output, err = invokeActionCLI(t, "run", "linux.health", "--json")
	if err != nil || json.Unmarshal([]byte(output), &result) != nil || result.Status != "ok" || len(result.Results) != 1 ||
		result.Results[0].Stdout != "uptime de teste\n" || result.Results[0].ExitCode == nil || *result.Results[0].ExitCode != 0 {
		t.Fatalf("action aprovada: %q, %v", output, err)
	}
	if got := <-commands; got != "'uptime'" {
		t.Fatalf("comando remoto = %q", got)
	}
	waitForActionTestClose(t, closed)
	writeActionTestFile(t, profile, "mcp/linux.health.yaml", action+"# revisão nova\n")
	output, err = invokeActionCLI(t, "run", "linux.health", "--json")
	if err == nil || json.Unmarshal([]byte(output), &result) != nil || !strings.Contains(result.Error, "aprovação") || len(result.Results) != 0 {
		t.Fatalf("action modificada: %q, %v", output, err)
	}
	if output, err := invokeActionCLI(t, "list"); err != nil || !strings.Contains(output, "revisão alterada") {
		t.Fatalf("lista: %q, %v", output, err)
	}
	writeActionTestFile(t, profile, config.ConfigFileName, "schema_version: 99\n")
	if output, err := invokeActionCLI(t, "disable", "linux.health"); err != nil || !strings.Contains(output, "desabilitada") {
		t.Fatalf("revogação: %q, %v", output, err)
	}
}

func writeActionTestFile(t *testing.T, dir, path, text string) {
	t.Helper()
	if err := os.WriteFile(filepath.Join(dir, path), []byte(text), 0600); err != nil {
		t.Fatal(err)
	}
}

func invokeActionCLI(t *testing.T, args ...string) (string, error) {
	t.Helper()
	var out bytes.Buffer
	command := NewActionCommand()
	command.SilenceErrors = true
	command.SetArgs(args)
	command.SetOut(&out)
	command.SetErr(io.Discard)
	command.SetIn(strings.NewReader("sim\n"))
	err := command.ExecuteContext(t.Context())
	return out.String(), err
}
