package main

import (
	"bytes"
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/alexeiev/sshControl/config"
	"github.com/alexeiev/sshControl/internal/actions"
	"github.com/modelcontextprotocol/go-sdk/mcp"
)

func TestMCPCLIRefusesDisabledOrLegacyProfileWithoutWriting(t *testing.T) {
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
			entries, err := os.ReadDir(dir)
			if err != nil || len(entries) != 2 {
				t.Fatalf("o MCP alterou o perfil: %v, %v", entries, err)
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
	process := mcpCLIProcess(ctx, dir, "mcp")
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
	if err := session.Close(); err != nil {
		t.Fatal(err)
	}
	if diagnostics.Len() == 0 {
		t.Fatal("o diagnóstico da definição inválida não chegou ao stderr")
	}
	current, err := os.ReadFile(filepath.Join(dir, config.ConfigFileName))
	if err != nil || string(current) != profile {
		t.Fatalf("a configuração mudou: %q, %v", current, err)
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
