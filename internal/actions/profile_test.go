package actions

import (
	"os"
	"path/filepath"
	"reflect"
	"strconv"
	"strings"
	"sync"
	"testing"

	"github.com/alexeiev/sshControl/config"
)

const profileAction = `schema_version: 1
id: openshift.node_usage
description: Mostra a CPU dos nós.
target: openshift-prod
parameters:
  threshold: {description: Limite de CPU em percentual, type: integer, min: 1, max: 100, default: 80}
command:
  - oc
  - {binding: context, flag: "--context"}
  - {parameter: threshold, flag: "--threshold"}
`

func newTestProfile(t *testing.T, role string) string {
	t.Helper()
	dir := t.TempDir()
	for _, name := range []string{config.MCPDirName, config.MCPRolesDirName} {
		if err := os.Mkdir(filepath.Join(dir, name), 0700); err != nil {
			t.Fatal(err)
		}
	}
	writeProfileFile(t, dir, "config.yaml", `schema_version: 1
config:
  default_user: deploy
  users:
    - {name: deploy, ssh_keys: [deploy.key]}
    - {name: jump, ssh_keys: [jump.key]}
  jump_hosts:
    - {name: bastion, host: jump.example.org, user: jump, port: 2222}
hosts:
  - {name: beta, host: b.example.org, tags: [prod, linux]}
  - {name: alpha, host: a.example.org, tags: [prod, linux]}
  - {name: lab, host: lab.example.org, tags: [linux]}
`)
	writeProfileFile(t, dir, "mcp/openshift.node_usage.yaml", profileAction)
	writeProfileFile(t, dir, "mcp_roles/openshift-prod.yaml", role)
	return dir
}

func writeProfileFile(t *testing.T, dir, path, text string) {
	t.Helper()
	if err := os.WriteFile(filepath.Join(dir, path), []byte(text), 0600); err != nil {
		t.Fatal(err)
	}
}

func resolveTestAction(t *testing.T, dir, id string) ResolvedAction {
	t.Helper()
	cfg, err := config.LoadConfig(filepath.Join(dir, config.ConfigFileName))
	if err != nil {
		t.Fatal(err)
	}
	catalog, err := Discover(dir)
	if err != nil {
		t.Fatal(err)
	}
	entry, err := catalog.Find(id)
	if err != nil {
		t.Fatal(err)
	}
	resolved, err := entry.Resolve(dir, cfg)
	if err != nil {
		t.Fatal(err)
	}
	return resolved
}

func TestActionResolutionAndApprovalDrift(t *testing.T) {
	dir := newTestProfile(t, "tags: [prod, linux]\njump_host: bastion\nvalues: {context: \"cluster de produção\"}\n")
	resolved := resolveTestAction(t, dir, "openshift.node_usage")
	plan, err := resolved.Plan(nil)
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(plan.Args, []string{"oc", "--context=cluster de produção", "--threshold=80"}) || len(plan.Targets) != 2 ||
		plan.Targets[0].Name != "alpha" || plan.Targets[1].Name != "beta" || plan.Targets[0].User != "deploy" || plan.Targets[0].Jump.User != "jump" {
		t.Fatalf("plano inesperado: %+v", plan)
	}
	profileRoot, err := filepath.EvalSymlinks(dir)
	if err != nil || plan.Targets[0].Keys[0] != filepath.Join(profileRoot, "deploy.key") ||
		plan.Targets[0].Jump.Keys[0] != filepath.Join(profileRoot, "jump.key") {
		t.Fatalf("chaves não foram resolvidas a partir do perfil: %+v, %v", plan.Targets[0], err)
	}
	if _, err := resolved.Plan(map[string]int{"threshold": 101}); err == nil {
		t.Fatal("parâmetro fora do intervalo aceito")
	}
	if err := Enable(dir, resolved, true); err != nil {
		t.Fatal(err)
	}
	approvals, err := ReadApprovals(dir)
	if err != nil || !approvals[resolved.Definition.ID].Allows(resolved, true) {
		t.Fatalf("aprovação MCP ausente: %v, %v", approvals, err)
	}
	otherDir := newTestProfile(t, "tags: [prod, linux]\njump_host: bastion\nvalues: {context: \"cluster de produção\"}\n")
	if approvals[resolved.Definition.ID].Allows(resolveTestAction(t, otherDir, resolved.Definition.ID), false) {
		t.Fatal("aprovação atravessou perfis")
	}
	writeProfileFile(t, dir, "mcp_roles/openshift-prod.yaml", "host: lab\nvalues: {context: teste}\n")
	changed := resolveTestAction(t, dir, resolved.Definition.ID)
	if err := Enable(dir, resolved, false); err == nil || !strings.Contains(err.Error(), "mudou") {
		t.Fatalf("plano antigo habilitado: %v", err)
	}
	if approvals[resolved.Definition.ID].Allows(changed, false) {
		t.Fatal("destino alterado recebeu aprovação da revisão anterior")
	}
	if err := Enable(dir, changed, false); err != nil {
		t.Fatal(err)
	}
	approvals, err = ReadApprovals(dir)
	if err != nil || !approvals[changed.Definition.ID].Allows(changed, false) || approvals[changed.Definition.ID].Allows(changed, true) {
		t.Fatalf("reaprovação CLI preservou autorização MCP: %v, %v", approvals, err)
	}
	if err := os.Remove(filepath.Join(dir, "mcp", "openshift.node_usage.yaml")); err != nil {
		t.Fatal(err)
	}
	if removed, err := Disable(dir, changed.Definition.ID); err != nil || !removed {
		t.Fatalf("revogação após remover definição = %v, %v", removed, err)
	}
}

func TestCatalogRejectsDuplicatesEvenWhenOneDefinitionIsInvalid(t *testing.T) {
	dir := newTestProfile(t, "host: alpha\nvalues: {context: prod}\n")
	writeProfileFile(t, dir, "mcp/broken.yml", profileAction+"enabled: true\n")
	writeProfileFile(t, dir, "mcp/uptime.yaml", minimalAction)
	catalog, err := Discover(dir)
	if err != nil || len(catalog.Entries) != 1 || catalog.Entries[0].Definition.ID != "linux.health" {
		t.Fatalf("descoberta: %+v, %v", catalog, err)
	}
	if _, err := catalog.Find("openshift.node_usage"); err == nil || !strings.Contains(err.Error(), "duplicado") {
		t.Fatalf("ID duplicado disponível: %v", err)
	}
}

func TestInvalidRolePreventsPlan(t *testing.T) {
	for _, test := range []struct{ binding, want string }{
		{"host: alpha\ntags: [linux]\n", "exatamente um"},
		{"host: alpha\nvalues: {context: 123}\n", "values.context"},
		{"host: alpha\nvalues: {context: ' '}\n", "values.context"},
		{"host: alpha\nvalues: {}\n", "values.context"},
		{"host: unknown\nvalues: {context: prod}\n", "alias"},
		{"tags: [absent]\nvalues: {context: prod}\n", "nenhum host"},
		{"host: alpha\nvalues: {context: prod}\nexclude: []\n", "exclude deve ser um mapa"},
		{"host: alpha\nvalues: {context: prod}\nexclude: {host: [beta]}\n", "exclude.host"},
		{"host: alpha\nvalues: {context: prod}\nexclude: {hosts: beta}\n", "exclude.hosts"},
		{"host: alpha\nvalues: {context: prod}\nexclude: {tags: [123]}\n", "exclude.tags"},
		{"host: alpha\nvalues: {context: prod}\nexclude: {hosts: [' ']}\n", "exclude.hosts"},
		{"host: alpha\nvalues: {context: prod}\nexclude: {tags: [\"\\0\"]}\n", "sem NUL"},
		{"host: alpha\nvalues: {context: prod}\nexclude: {tags: [], tags: [linux]}\n", "already defined"},
		{"host: alpha\nvalues: {context: prod}\nexclude: {hosts: null}\n", "!!null"},
		{"host: alpha\nvalues: {context: prod}\nexclude: {hosts: [alpha]}\n", "removem todos"},
		{"values: {context: prod}\nexclude: {hosts: [alpha]}\n", "exatamente um"},
	} {
		dir := newTestProfile(t, test.binding)
		catalog, err := Discover(dir)
		if err != nil {
			t.Fatal(err)
		}
		cfg, err := config.LoadConfig(filepath.Join(dir, config.ConfigFileName))
		if err != nil {
			t.Fatal(err)
		}
		if _, err := catalog.Entries[0].Resolve(dir, cfg); err == nil || !strings.Contains(err.Error(), test.want) {
			t.Errorf("vínculo %q: erro %v; esperava %q", test.binding, err, test.want)
		}
	}
}

func TestConcurrentApprovalUpdatesPreserveOtherIDs(t *testing.T) {
	dir := newTestProfile(t, "host: alpha\nvalues: {context: prod}\n")
	const count = 6
	var plans []ResolvedAction
	for i := 0; i < count; i++ {
		id := "openshift.test_" + strconv.Itoa(i)
		writeProfileFile(t, dir, "mcp/"+id+".yaml", strings.Replace(profileAction, "openshift.node_usage", id, 1))
		plans = append(plans, resolveTestAction(t, dir, id))
	}
	var wg sync.WaitGroup
	for _, plan := range plans[:count/2] {
		if err := Enable(dir, plan, false); err != nil {
			t.Fatal(err)
		}
		wg.Go(func() {
			if _, err := Disable(dir, plan.Definition.ID); err != nil {
				t.Error(err)
			}
		})
	}
	for _, plan := range plans[count/2:] {
		wg.Go(func() {
			if err := Enable(dir, plan, false); err != nil {
				t.Error(err)
			}
		})
	}
	wg.Wait()
	approvals, err := ReadApprovals(dir)
	if err != nil || len(approvals) != count/2 {
		t.Fatalf("aprovações concorrentes: %v, %v", approvals, err)
	}
	for _, plan := range plans[count/2:] {
		if !approvals[plan.Definition.ID].Allows(plan, false) {
			t.Errorf("aprovação de %s foi perdida", plan.Definition.ID)
		}
	}
}
