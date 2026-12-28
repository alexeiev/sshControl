package main

import (
	"bytes"
	"context"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/alexeiev/sshControl/config"
	"github.com/alexeiev/sshControl/internal/actions"
	"github.com/alexeiev/sshControl/internal/mcpruntime"
	"github.com/modelcontextprotocol/go-sdk/mcp"
)

func TestMCPCLIRefusesDisabledOrLegacyProfileAndLogsFailure(t *testing.T) {
	for _, test := range []struct{ name, config, want string }{
		{"desligado", "schema_version: 1\nconfig: {mcp: {enabled: false}}\n", "config.mcp.enabled"},
		{"legado", "config: {mcp: {enabled: true}}\n", "sc -s"},
	} {
		t.Run(test.name, func(t *testing.T) {
			dir := t.TempDir()
			writeMCPCLIFixture(t, dir, config.ConfigFileName, test.config)
			// Se o comando tentar enumerar actions, encontrará um arquivo em vez de um diretório.
			writeMCPCLIFixture(t, dir, config.MCPDirName, "sentinela")
			process := mcpCLIProcess(t.Context(), dir, "mcp")
			var diagnostics bytes.Buffer
			process.Stderr = &diagnostics
			output, err := process.Output()
			if err == nil || len(output) != 0 || !strings.Contains(diagnostics.String(), test.want) {
				t.Fatalf("sc mcp: erro = %v, stdout = %q, stderr = %q", err, output, &diagnostics)
			}
			logs, err := mcpCLIProcess(t.Context(), dir, "mcp", "logs").CombinedOutput()
			if err != nil || !strings.Contains(string(logs), "falha na inicialização") || !strings.Contains(string(logs), test.want) {
				t.Fatalf("mcp logs: %s (%v)", logs, err)
			}
			mcpFile, err := os.ReadFile(filepath.Join(dir, config.MCPDirName))
			if err != nil || string(mcpFile) != "sentinela" {
				t.Fatalf("o MCP alterou o catálogo: %q, %v", mcpFile, err)
			}
			current, err := os.ReadFile(filepath.Join(dir, config.ConfigFileName))
			if err != nil || string(current) != test.config {
				t.Fatalf("a configuração mudou: %q, %v", current, err)
			}
		})
	}
}

func TestMCPCLIStdioPublishesOnlyApprovedTools(t *testing.T) {
	dir := t.TempDir()
	for _, folder := range []string{config.MCPDirName, config.MCPRolesDirName} {
		if err := os.Mkdir(filepath.Join(dir, folder), 0700); err != nil {
			t.Fatal(err)
		}
	}
	const profile = `schema_version: 1
config: {mcp: {enabled: true}, users: [{name: deploy}]}
hosts: [{name: fixture, host: 127.0.0.1, port: 1}]
`
	writeMCPCLIFixture(t, dir, config.ConfigFileName, profile)
	writeMCPCLIFixture(t, dir, "mcp_roles/fixture.yaml", "host: fixture\n")
	const action = `schema_version: 1
id: linux.health
description: Mostra a carga média.
target: fixture
command: ["uptime"]
`
	writeMCPCLIFixture(t, dir, "mcp/linux.health.yaml", action)
	writeMCPCLIFixture(t, dir, "mcp/linux.cli_only.yaml", strings.Replace(action, "linux.health", "linux.cli_only", 1))
	writeMCPCLIFixture(t, dir, "mcp/invalida.yaml", "schema_version: 20\nid: linux.invalid\n")
	cfg, err := config.LoadConfig(filepath.Join(dir, config.ConfigFileName))
	if err != nil {
		t.Fatal(err)
	}
	catalog, err := actions.Discover(dir)
	if err != nil || len(catalog.Entries) != 2 {
		t.Fatalf("catálogo de teste: %+v, %v", catalog, err)
	}
	for _, entry := range catalog.Entries {
		plan, err := entry.Resolve(dir, cfg)
		if err != nil {
			t.Fatal(err)
		}
		if err := actions.Enable(dir, plan, entry.Definition.ID == "linux.health"); err != nil {
			t.Fatal(err)
		}
	}

	ctx, cancel := context.WithTimeout(t.Context(), 15*time.Second)
	defer cancel()
	process := mcpCLIProcess(ctx, dir, "mcp", "--instance", "teste-editor")
	var diagnostics bytes.Buffer
	process.Stderr = &diagnostics
	client := mcp.NewClient(&mcp.Implementation{Name: "teste-sc", Version: "1"}, nil)
	session, err := client.Connect(ctx, &mcp.CommandTransport{Command: process}, nil)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = session.Close() })
	listed, err := session.ListTools(ctx, nil)
	if err != nil || len(listed.Tools) != 1 || listed.Tools[0].Name != "sc.linux.health" {
		t.Fatalf("tools/list = %+v, %v", listed, err)
	}
	if _, err := session.CallTool(ctx, &mcp.CallToolParams{Name: "sc.linux.cli_only"}); err == nil {
		t.Fatal("uma action com aprovação apenas CLI foi aceita no MCP")
	}
	if revoked, err := actions.Disable(dir, "linux.health"); err != nil || !revoked {
		t.Fatalf("revogação: %v, %v", revoked, err)
	}
	listed, err = session.ListTools(ctx, nil)
	if err != nil || len(listed.Tools) != 0 {
		t.Fatalf("a listagem reteve uma action revogada: %+v, %v", listed, err)
	}
	result, err := session.CallTool(ctx, &mcp.CallToolParams{Name: "sc.linux.health"})
	if err == nil && (result == nil || !result.IsError) {
		t.Fatalf("uma chamada em cache executou após revogação: %+v, %v", result, err)
	}

	// A sessão antiga deve explicar que a nova revisão está aprovada sem iniciá-la.
	writeMCPCLIFixture(t, dir, "mcp/linux.health.yaml", action+"# revisão nova\n")
	catalog, err = actions.Discover(dir)
	if err != nil {
		t.Fatal(err)
	}
	entry, err := catalog.Find("linux.health")
	if err != nil {
		t.Fatal(err)
	}
	revision, err := entry.Resolve(dir, cfg)
	if err != nil {
		t.Fatal(err)
	}
	if err := actions.Enable(dir, revision, true); err != nil {
		t.Fatal(err)
	}
	stale, err := session.CallTool(ctx, &mcp.CallToolParams{Name: "sc.linux.health"})
	if err != nil || !stale.IsError {
		t.Fatalf("a revisão nova deveria exigir reconexão: %+v, %v", stale, err)
	}
	message := stale.Content[0].(*mcp.TextContent).Text
	for _, want := range []string{"está válida", "teste-editor", fmt.Sprintf("PID %d", process.Process.Pid), "teste-sc"} {
		if !strings.Contains(message, want) {
			t.Fatalf("mensagem sem %q: %s", want, message)
		}
	}

	if err := session.Close(); err != nil {
		t.Fatal(err)
	}
	logs, err := mcpCLIProcess(ctx, dir, "mcp", "logs", "--instance", "teste-editor").CombinedOutput()
	if err != nil || !strings.Contains(string(logs), "leitura do catálogo") || !strings.Contains(string(logs), "revisão aprovada requer reconexão") {
		t.Fatalf("diagnósticos indisponíveis: %s (%v), stderr: %s", logs, err, &diagnostics)
	}
	current, err := os.ReadFile(filepath.Join(dir, config.ConfigFileName))
	if err != nil || string(current) != profile {
		t.Fatalf("a configuração mudou: %q, %v", current, err)
	}
}

func TestMCPCLIDiagnosesAndStopsOnlySelectedSession(t *testing.T) {
	dir := t.TempDir()
	writeMCPCLIFixture(t, dir, config.ConfigFileName, "schema_version: 1\nconfig: {mcp: {enabled: true}}\n")
	ctx, cancel := context.WithTimeout(t.Context(), 25*time.Second)
	defer cancel()
	run := func(dir string, args ...string) (string, error) {
		out, err := mcpCLIProcess(ctx, dir, args...).CombinedOutput()
		return string(out), err
	}
	connect := func(protocol string, args ...string) (*mcp.ClientSession, string) {
		client := mcp.NewClient(&mcp.Implementation{Name: "cliente-teste", Version: "1"}, nil)
		process := mcpCLIProcess(ctx, dir, args...)
		var diagnostics bytes.Buffer
		process.Stderr = &diagnostics
		session, err := client.Connect(ctx, &mcp.CommandTransport{Command: process}, &mcp.ClientSessionOptions{ProtocolVersion: protocol})
		if err != nil {
			t.Fatalf("conexão MCP: %v", err)
		}
		t.Cleanup(func() { _ = session.Close() })
		list, err := session.ListTools(ctx, nil)
		if err != nil || len(list.Tools) != 0 {
			t.Fatalf("lista inicial: %+v, %v", list, err)
		}
		return session, fmt.Sprint(process.Process.Pid)
	}
	first, firstPID := connect("2025-11-25", "ai", "mcp", "start", "--instance", "codex")
	second, secondPID := connect("", "mcp", "--instance", "editor")
	historical, err := mcpruntime.Register(dir, "histórico", "build anterior", "", "")
	if err != nil {
		t.Fatal(err)
	}
	if err := historical.Close(); err != nil {
		t.Fatal(err)
	}
	records, err := mcpruntime.List(dir)
	if err != nil || len(records) != 3 || records[0].Instance != "histórico" {
		t.Fatalf("sessões: %+v (%v)", records, err)
	}
	if err := os.Remove(records[0].LogPath); err != nil {
		t.Fatal(err)
	}
	status, err := run(dir, "ai", "mcp", "status")
	if err != nil || !strings.Contains(status, "PID "+firstPID+" · instância \"codex\" · conectada") ||
		!strings.Contains(status, "PID "+secondPID+" · instância \"editor\" · conectada") || !strings.Contains(status, "Executável:") {
		logs, _ := run(dir, "mcp", "logs", "--pid", firstPID)
		t.Fatalf("mcp status: %s (%v)\n%s", status, err, logs)
	}
	if out, err := run(t.TempDir(), "mcp", "stop", "--pid", firstPID); err == nil {
		t.Fatalf("um perfil diferente encerrou a sessão: %s", out)
	}
	if out, err := run(dir, "ai", "mcp", "stop", "--pid", firstPID); err != nil {
		t.Fatalf("mcp stop: %s (%v)", out, err)
	}
	if _, err := first.ListTools(ctx, nil); err == nil {
		t.Fatal("sessão selecionada continuou respondendo")
	}
	if _, err := second.ListTools(ctx, nil); err != nil {
		t.Fatalf("a outra sessão perdeu o transporte: %v", err)
	}
	status, err = run(dir, "mcp", "status", "--instance", "codex")
	if err != nil || !strings.Contains(status, "Nenhuma sessão MCP ativa") {
		t.Fatalf("mcp status após stop: %s (%v)", status, err)
	}
	logs, err := run(dir, "mcp", "logs", "--pid", firstPID)
	if err != nil || !strings.Contains(logs, "cliente concluiu a negociação MCP") || !strings.Contains(logs, "encerramento solicitado") {
		t.Fatalf("mcp logs após stop: %s (%v)", logs, err)
	}
}

func mcpCLIProcess(ctx context.Context, dir string, args ...string) *exec.Cmd {
	process := exec.CommandContext(ctx, os.Args[0], append([]string{"-test.run=^TestCLIHelperProcess$", "--"}, args...)...)
	env := slices.DeleteFunc(os.Environ(), func(value string) bool { return strings.HasPrefix(value, "SCCONFIG=") })
	process.Env = append(env, "SSHCONTROL_TEST_CLI_PROCESS=1", "SCCONFIG="+dir)
	return process
}

func writeMCPCLIFixture(t *testing.T, dir, path, text string) {
	t.Helper()
	if err := os.WriteFile(filepath.Join(dir, path), []byte(text), 0600); err != nil {
		t.Fatal(err)
	}
}
