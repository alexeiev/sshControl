package actions

import (
	"fmt"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/alexeiev/sshControl/config"
)

const rolePolicyActionID = "openshift.node_usage"
const rolePolicyRoleFile = "mcp_roles/openshift-prod.yaml"
const rolePolicyActionFile = "mcp/openshift.node_usage.yaml"

func resolvePolicyTestAction(t *testing.T, dir string) (ResolvedAction, error) {
	t.Helper()
	cfg, err := config.LoadConfig(filepath.Join(dir, config.ConfigFileName))
	if err != nil {
		t.Fatal(err)
	}
	catalog, err := Discover(dir)
	if err != nil {
		t.Fatal(err)
	}
	entry, err := catalog.Find(rolePolicyActionID)
	if err != nil {
		t.Fatal(err)
	}
	return entry.Resolve(dir, cfg)
}

func TestRoleAccessPolicy(t *testing.T) {
	for _, tc := range []struct {
		access, effect, wantError string
	}{
		{access: "", effect: ""},
		{access: "", effect: "read"},
		{access: "", effect: "write", wantError: "exige access: read_write"},
		{access: "read_only", effect: "", wantError: "deve declarar effect"},
		{access: "read_only", effect: "read"},
		{access: "read_only", effect: "write", wantError: "exige access: read_write"},
		{access: "read_write", effect: "", wantError: "deve declarar effect"},
		{access: "read_write", effect: "read"},
		{access: "read_write", effect: "write"},
	} {
		t.Run(fmt.Sprintf("access=%q effect=%q", tc.access, tc.effect), func(t *testing.T) {
			role := "host: alpha\nvalues: {context: prod}\n"
			if tc.access != "" {
				role += "access: " + tc.access + "\n"
			}
			dir := newTestProfile(t, role)
			if tc.effect != "" {
				writeProfileFile(t, dir, rolePolicyActionFile, profileAction+"effect: "+tc.effect+"\n")
			}
			resolved, err := resolvePolicyTestAction(t, dir)
			if tc.wantError != "" {
				if err == nil || !strings.Contains(err.Error(), tc.wantError) || len(resolved.Targets) != 0 || resolved.Fingerprint != "" {
					t.Fatalf("plano = %+v, erro = %v; esperava rejeição com %q", resolved, err, tc.wantError)
				}
				return
			}
			if err != nil || resolved.Access != tc.access || resolved.Definition.Effect != tc.effect || len(resolved.Targets) != 1 {
				t.Fatalf("plano = %+v, erro = %v; esperava access %q, effect %q e um alvo", resolved, err, tc.access, tc.effect)
			}
		})
	}
}

func TestActionEffectRejectsUnknownValuesAndTypes(t *testing.T) {
	for _, invalid := range []string{"read_only", "WRITE", "''", "true", "1", "null", "[read]", "{read: write}"} {
		t.Run(invalid, func(t *testing.T) {
			input := profileAction + "effect: " + invalid + "\n"
			if _, err := ReadDefinition(strings.NewReader(input)); err == nil {
				t.Fatalf("effect %s foi aceito", invalid)
			}
		})
	}
}

func TestRoleRejectsInvalidHostsAndAccess(t *testing.T) {
	for _, tc := range []struct {
		fields, want string
	}{
		{"access: read\nhost: alpha", "access deve ser read_only ou read_write"},
		{"access: [read_only]\nhost: alpha", "access deve ser read_only ou read_write"},
		{"access: 1\nhost: alpha", "access deve ser read_only ou read_write"},
		{"access: ''\nhost: alpha", "access deve ser read_only ou read_write"},
		{"access: null\nhost: alpha", "!!null"},
		{"hosts: []", "hosts deve ser uma lista não vazia"},
		{"hosts: alpha", "hosts deve ser uma lista não vazia"},
		{"hosts: [1]", "cada item de hosts"},
		{"hosts: [' ']", "cada item de hosts"},
		{"hosts: [alpha, alpha]\nexclude: {hosts: [alpha]}", "alias duplicado na seleção"},
		{"hosts: [alpha, desconhecido]\nexclude: {hosts: [desconhecido]}", "alias \"desconhecido\" não encontrado"},
		{"hosts: [ALPHA]", "alias \"ALPHA\" não encontrado"},
		{"hosts: [alpha]\nhost: alpha", "exatamente um"},
		{"hosts: [alpha]\ntags: [linux]", "exatamente um"},
	} {
		t.Run(tc.fields, func(t *testing.T) {
			dir := newTestProfile(t, tc.fields+"\nvalues: {context: prod}\n")
			if _, err := resolvePolicyTestAction(t, dir); err == nil || !strings.Contains(err.Error(), tc.want) {
				t.Fatalf("erro = %v; esperava %q", err, tc.want)
			}
		})
	}
}

func TestRoleHostsApplyExclusions(t *testing.T) {
	dir := newTestProfile(t, `hosts: [beta, lab, alpha]
values: {context: prod}
exclude:
  hosts: [alpha]
  tags: [prod]
`)
	resolved := resolveTestAction(t, dir, rolePolicyActionID)
	plan, err := resolved.Plan(nil)
	if err != nil {
		t.Fatal(err)
	}
	want := []ExcludedHost{
		{Name: "alpha", ByHost: true, MatchedTags: []string{"prod"}},
		{Name: "beta", MatchedTags: []string{"prod"}},
	}
	if len(plan.Targets) != 1 || plan.Targets[0].Name != "lab" || !reflect.DeepEqual(resolved.ExcludedHosts, want) {
		t.Fatalf("alvos = %+v, excluídos = %+v; esperava lab e %+v", plan.Targets, resolved.ExcludedHosts, want)
	}
}

func TestRoleHostsRejectAmbiguousInventoryAlias(t *testing.T) {
	dir := newTestProfile(t, "hosts: [alpha, beta]\nvalues: {context: prod}\nexclude: {tags: [ignored]}\n")
	writeProfileFile(t, dir, config.ConfigFileName, `schema_version: 1
config: {users: [{name: deploy}]}
hosts:
  - {name: alpha, host: first.example.org, tags: [ignored]}
  - {name: alpha, host: second.example.org}
  - {name: beta, host: beta.example.org}
`)
	if _, err := resolvePolicyTestAction(t, dir); err == nil || !strings.Contains(err.Error(), `alias "alpha" ambíguo`) {
		t.Fatalf("erro = %v; esperava rejeição do alias ambíguo", err)
	}
}

func TestRoleHostsFilterBeforeTargetLimitAndEndpointValidation(t *testing.T) {
	var inventory strings.Builder
	inventory.WriteString("schema_version: 1\nconfig: {users: [{name: deploy}]}\nhosts:\n")
	var aliases []string
	for i := range maxTargets {
		alias := fmt.Sprintf("host-%02d", i)
		aliases = append(aliases, alias)
		fmt.Fprintf(&inventory, "  - {name: %s, host: node.example.org}\n", alias)
	}
	aliases = append(aliases, "broken")
	inventory.WriteString("  - {name: broken, port: 0}\n")
	role := "hosts: [" + strings.Join(aliases, ", ") + "]\nvalues: {context: prod}\n"
	dir := newTestProfile(t, role)
	writeProfileFile(t, dir, config.ConfigFileName, inventory.String())
	if _, err := resolvePolicyTestAction(t, dir); err == nil || !strings.Contains(err.Error(), "acima do limite") {
		t.Fatalf("erro = %v; esperava rejeição da lista acima do limite", err)
	}

	writeProfileFile(t, dir, rolePolicyRoleFile, role+"exclude: {hosts: [broken]}\n")
	resolved := resolveTestAction(t, dir, rolePolicyActionID)
	if len(resolved.Targets) != maxTargets || !reflect.DeepEqual(resolved.ExcludedHosts, []ExcludedHost{{Name: "broken", ByHost: true}}) {
		t.Fatalf("alvos = %d, excluídos = %+v", len(resolved.Targets), resolved.ExcludedHosts)
	}
}

func TestRolePolicyFieldsInvalidateApprovalWithSameTargets(t *testing.T) {
	const role = "host: alpha\nvalues: {context: prod}\n"
	dir := newTestProfile(t, role)
	previous := resolveTestAction(t, dir, rolePolicyActionID)
	for _, change := range []struct {
		file, content string
	}{
		{rolePolicyActionFile, profileAction + "effect: read\n"},
		{rolePolicyRoleFile, role + "access: read_only\n"},
		{rolePolicyRoleFile, "hosts: [alpha]\nvalues: {context: prod}\naccess: read_only\n"},
		{rolePolicyRoleFile, "hosts: [alpha]\nvalues: {context: prod}\naccess: read_write\n"},
	} {
		if err := Enable(dir, previous, true); err != nil {
			t.Fatal(err)
		}
		approvals, err := ReadApprovals(dir)
		if err != nil {
			t.Fatal(err)
		}
		approval := approvals[rolePolicyActionID]
		if !approval.Allows(previous, true) {
			t.Fatal("plano anterior deveria estar aprovado para MCP")
		}

		writeProfileFile(t, dir, change.file, change.content)
		current := resolveTestAction(t, dir, rolePolicyActionID)
		if !reflect.DeepEqual(current.Targets, previous.Targets) {
			t.Fatalf("alteração %q mudou os alvos: %+v", change.content, current.Targets)
		}
		if current.Fingerprint == previous.Fingerprint || approval.Allows(current, false) || approval.Allows(current, true) {
			t.Fatalf("alteração %q reutilizou aprovação anterior", change.content)
		}
		if err := Enable(dir, previous, true); err == nil || !strings.Contains(err.Error(), "mudou") {
			t.Fatalf("confirmação anterior após %q = %v", change.content, err)
		}
		previous = current
	}
}
