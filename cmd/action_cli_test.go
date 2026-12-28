package cmd

import (
	"bytes"
	"encoding/json"
	"io"
	"net"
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
	otherAddress, otherClosed := startActionTestListener(t, func(net.Conn) {})
	otherHost, otherPort := splitActionTestAddress(t, otherAddress)
	cfg := &config.ConfigFile{
		Config: config.Config{User: []config.User{{Name: "deploy", SSHKeys: []string{keyPath}}}},
		Hosts: []config.Host{
			{Name: "web", Host: host, Port: port},
			{Name: "other", Host: otherHost, Port: otherPort},
		},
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
effect: read
parameters:
  threshold: {type: integer, description: Limite de exemplo, min: 1, max: 100, default: 80}
command: ["uptime"]
`
	const role = "hosts: [web, other]\n"
	writeActionTestFile(t, profile, "mcp/linux.health.yaml", action)
	writeActionTestFile(t, profile, "mcp_roles/linux-fleet.yaml", role)

	output, err := invokeActionCLI(t, "enable", "linux.health")
	if err == nil || !strings.Contains(err.Error(), "terminal") || output != "" {
		t.Fatalf("enable sem confirmação: %q, %v", output, err)
	}
	output, err = invokeActionCLI(t, "run", "linux.health", "--dry-run", "--json", "--param", "threshold=90")
	if err != nil || !strings.Contains(output, `"argv":["uptime"]`) || !strings.Contains(output, `"name":"web"`) ||
		!strings.Contains(output, `"name":"other"`) || !strings.Contains(output, `"parameter_values":{"threshold":90}`) || !strings.Contains(output, `"output":{"format":"text"}`) {
		t.Fatalf("prévia: %q, %v", output, err)
	}
	output, err = invokeActionCLI(t, "run", "linux.health", "--host", "web", "--json")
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
	output, err = invokeActionCLI(t, "run", "linux.health", "--host", "web", "--json")
	if err != nil || json.Unmarshal([]byte(output), &result) != nil || result.Status != "ok" || len(result.Results) != 1 ||
		result.Results[0].Target != "web" || result.Results[0].Stdout != "uptime de teste\n" ||
		result.Results[0].ExitCode == nil || *result.Results[0].ExitCode != 0 {
		t.Fatalf("action aprovada: %q, %v", output, err)
	}
	if got := <-commands; got != "'uptime'" {
		t.Fatalf("comando remoto = %q", got)
	}
	waitForActionTestClose(t, closed)
	select {
	case <-otherClosed:
		t.Fatal("abriu SSH para o alias fora da seleção")
	default:
	}

	writeActionTestFile(t, profile, "mcp_roles/linux-fleet.yaml", "hosts: [web]\n")
	output, err = invokeActionCLI(t, "run", "linux.health", "--host", "web", "--json")
	if err == nil || json.Unmarshal([]byte(output), &result) != nil || !strings.Contains(result.Error, "aprovação") || len(result.Results) != 0 {
		t.Fatalf("subset permitiu reutilizar a aprovação após alterar o plano integral: %q, %v", output, err)
	}
	writeActionTestFile(t, profile, "mcp_roles/linux-fleet.yaml", role)
	writeActionTestFile(t, profile, "mcp/linux.health.yaml", action+"# revisão nova\n")
	output, err = invokeActionCLI(t, "run", "linux.health", "--host", "web", "--json")
	if err == nil || json.Unmarshal([]byte(output), &result) != nil || !strings.Contains(result.Error, "aprovação") || len(result.Results) != 0 {
		t.Fatalf("action modificada: %q, %v", output, err)
	}
	if output, err := invokeActionCLI(t, "list"); err != nil || !strings.Contains(output, "revisão alterada") {
		t.Fatalf("lista: %q, %v", output, err)
	}
	writeActionTestFile(t, profile, config.ConfigFileName, "schema_version: 99\n")
	if output, err := invokeActionCLI(t, "disable", "linux.health"); err != nil || !strings.Contains(output, "desabilitada") ||
		!strings.Contains(output, "preserva o YAML local") {
		t.Fatalf("revogação: %q, %v", output, err)
	}
	if got, err := os.ReadFile(filepath.Join(profile, "mcp", "linux.health.yaml")); err != nil || string(got) != action+"# revisão nova\n" {
		t.Fatalf("revogação alterou o YAML local: %q, %v", got, err)
	}
}

func TestActionCLIShowsHostsExclusionsAndAccessInPlan(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("SCCONFIG", dir)
	writeActionTestFile(t, dir, config.ConfigFileName, `schema_version: 1
config: {users: [{name: deploy}]}
hosts:
  - {name: app, host: app.example.org, tags: [prod]}
  - {name: dns, host: dns.example.org, tags: [prod, ansible]}
  - {name: lab, host: lab.example.org, tags: [ansible]}
  - {name: queue, host: queue.example.org, tags: [prod]}
`)
	if _, err := config.PrepareConfigDir(io.Discard); err != nil {
		t.Fatal(err)
	}
	const definition = `schema_version: 1
id: linux.health
description: Mostra a carga média.
target: linux-fleet
effect: read
parameters:
  hosts: {type: integer, description: Parâmetro da action, min: 1, max: 10, default: 1}
command: ["uptime"]
`
	const role = `hosts: [queue, app, dns]
access: read_only
exclude:
  tags: [ansible]
  hosts: [dns, lab]
`
	writeActionTestFile(t, dir, "mcp/linux.health.yaml", definition)
	writeActionTestFile(t, dir, "mcp_roles/linux-fleet.yaml", role)
	output, err := invokeActionCLI(t, "run", "linux.health", "--dry-run", "--json")
	if err != nil {
		t.Fatal(err)
	}
	var plan, filtered struct {
		Targets         []actions.Destination  `json:"targets"`
		ExcludedHosts   []actions.ExcludedHost `json:"excluded_hosts"`
		Effect          string                 `json:"effect"`
		Access          string                 `json:"access"`
		Fingerprint     string                 `json:"fingerprint"`
		ParameterValues map[string]int         `json:"parameter_values"`
	}
	if err := json.Unmarshal([]byte(output), &plan); err != nil {
		t.Fatal(err)
	}
	if len(plan.Targets) != 2 || plan.Targets[0].Name != "app" || plan.Targets[1].Name != "queue" ||
		len(plan.ExcludedHosts) != 1 || plan.Effect != "read" || plan.Access != "read_only" {
		t.Fatalf("seleção inesperada: %s", output)
	}
	excluded := plan.ExcludedHosts[0]
	if excluded.Name != "dns" || !excluded.ByHost || len(excluded.MatchedTags) != 1 || excluded.MatchedTags[0] != "ansible" {
		t.Fatalf("motivos incorretos no JSON: %s", output)
	}
	output, err = invokeActionCLI(t, "run", "linux.health", "--dry-run")
	if err != nil || !strings.Contains(output, `Excluído "dns" por alias e tags ["ansible"]`) ||
		!strings.Contains(output, "Efeito declarado: read") || !strings.Contains(output, "Acesso do vínculo: read_only") {
		t.Fatalf("prévia incorreta: %q, %v", output, err)
	}

	output, err = invokeActionCLI(t, "run", "linux.health", "--dry-run", "--json", "--host", "queue", "--param", "hosts=3")
	if err != nil || json.Unmarshal([]byte(output), &filtered) != nil || len(filtered.Targets) != 1 ||
		filtered.Targets[0].Name != "queue" || filtered.Fingerprint != plan.Fingerprint || filtered.ParameterValues["hosts"] != 3 {
		t.Fatalf("prévia filtrada: %q, %v", output, err)
	}
	output, err = invokeActionCLI(t, "run", "linux.health", "--dry-run", "--host", "queue", "--host", "app")
	appAt := strings.Index(output, `  "app" `)
	queueAt := strings.Index(output, `  "queue" `)
	if err != nil || appAt < 0 || queueAt <= appAt {
		t.Fatalf("ordem da prévia filtrada: %q, %v", output, err)
	}
	output, err = invokeActionCLI(t, "run", "linux.health", "--dry-run", "--host", "queue")
	if err != nil || !strings.Contains(output, `  "queue" `) || strings.Contains(output, `  "app" `) {
		t.Fatalf("prévia textual filtrada: %q, %v", output, err)
	}
	for _, tc := range []struct {
		hosts []string
		want  string
	}{
		{[]string{"--host="}, "texto não vazio"},
		{[]string{"--host", "app", "--host", "app"}, "alias duplicado"},
		{[]string{"--host", "dns"}, `alias "dns" não faz parte`},
		{[]string{"--host", "lab"}, `alias "lab" não faz parte`},
		{[]string{"--host", "app,queue"}, `alias "app,queue" não faz parte`},
	} {
		args := append([]string{"run", "linux.health", "--dry-run", "--json"}, tc.hosts...)
		output, err = invokeActionCLI(t, args...)
		var invalid actions.Result
		if err == nil || json.Unmarshal([]byte(output), &invalid) != nil || !strings.Contains(invalid.Error, tc.want) || len(invalid.Results) != 0 {
			t.Fatalf("filtro inválido %v: %q, %v", tc.hosts, output, err)
		}
	}

	writeActionTestFile(t, dir, "mcp/linux.health.yaml", strings.Replace(definition, "effect: read", "effect: write", 1))
	output, err = invokeActionCLI(t, "run", "linux.health", "--json")
	var blocked actions.Result
	if err == nil || json.Unmarshal([]byte(output), &blocked) != nil || blocked.Status != "error" ||
		len(blocked.Results) != 0 || !strings.Contains(blocked.Error, "access: read_write") {
		t.Fatalf("escrita aceita ou erro de política ausente: %q, %v", output, err)
	}

	writeActionTestFile(t, dir, "mcp_roles/linux-fleet.yaml", strings.Replace(role, "access: read_only", "access: read_write", 1))
	output, err = invokeActionCLI(t, "run", "linux.health", "--dry-run", "--json", "--host", "app")
	if err == nil || json.Unmarshal([]byte(output), &blocked) != nil || blocked.Status != "error" ||
		len(blocked.Results) != 0 || !strings.Contains(blocked.Error, "exige effect: read") {
		t.Fatalf("filtro aceito para escrita autorizada: %q, %v", output, err)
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
