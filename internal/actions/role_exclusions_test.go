package actions

import (
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/alexeiev/sshControl/config"
)

func TestRoleExclusionsReportUnionAfterInclusion(t *testing.T) {
	const role = "tags: [prod, linux]\nvalues: {context: prod}\n"
	dir := newTestProfile(t, role)
	writeProfileFile(t, dir, "config.yaml", `schema_version: 1
config:
  users: [{name: deploy}]
hosts:
  - {name: zulu, host: z.example.org, tags: [prod, linux, standby]}
  - {name: beta, host: b.example.org, tags: [prod, linux]}
  - {name: outside, host: o.example.org, tags: [linux, standby]}
  - {name: gamma, host: g.example.org, tags: [prod, linux]}
  - {name: alpha, host: a.example.org, tags: [prod, linux, STANDBY, Drain]}
`)
	for _, tc := range []struct {
		name     string
		filter   string
		targets  []string
		excluded []ExcludedHost
	}{
		{
			name:     "aliases exatos sem correspondência são ignorados",
			filter:   "{hosts: [beta, ALPHA, outside, inexistente]}",
			targets:  []string{"alpha", "gamma", "zulu"},
			excluded: []ExcludedHost{{Name: "beta", ByHost: true}},
		},
		{
			name:    "qualquer tag exclui sem distinguir maiúsculas",
			filter:  "{tags: [DRAIN, standby, inexistente]}",
			targets: []string{"beta", "gamma"},
			excluded: []ExcludedHost{
				{Name: "alpha", MatchedTags: []string{"DRAIN", "standby"}},
				{Name: "zulu", MatchedTags: []string{"standby"}},
			},
		},
		{
			name:    "união em ordem estável com todos os motivos",
			filter:  "{tags: [standby], hosts: [alpha, beta]}",
			targets: []string{"gamma"},
			excluded: []ExcludedHost{
				{Name: "alpha", ByHost: true, MatchedTags: []string{"standby"}},
				{Name: "beta", ByHost: true},
				{Name: "zulu", MatchedTags: []string{"standby"}},
			},
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			writeProfileFile(t, dir, "mcp_roles/openshift-prod.yaml", role+"exclude: "+tc.filter+"\n")
			resolved := resolveTestAction(t, dir, "openshift.node_usage")
			plan, err := resolved.Plan(nil)
			if err != nil {
				t.Fatal(err)
			}
			var names []string
			for _, destination := range plan.Targets {
				names = append(names, destination.Name)
			}
			if !reflect.DeepEqual(names, tc.targets) || !reflect.DeepEqual(resolved.ExcludedHosts, tc.excluded) {
				t.Fatalf("alvos = %v e excluídos = %+v; esperava %v e %+v", names, resolved.ExcludedHosts, tc.targets, tc.excluded)
			}
		})
	}
}

func TestRoleExclusionsPrecedeTargetLimitAndEndpointValidation(t *testing.T) {
	dir := newTestProfile(t, "tags: [prod]\nvalues: {context: prod}\nexclude: {tags: [drain]}\n")
	var inventory strings.Builder
	inventory.WriteString("schema_version: 1\nconfig: {users: [{name: deploy}]}\nhosts:\n")
	for i := range maxTargets {
		fmt.Fprintf(&inventory, "  - {name: host-%02d, host: node.example.org, tags: [prod]}\n", i)
	}
	inventory.WriteString("  - {name: broken, port: 0, tags: [prod, drain]}\n")
	writeProfileFile(t, dir, "config.yaml", inventory.String())

	resolved := resolveTestAction(t, dir, "openshift.node_usage")
	if len(resolved.Targets) != maxTargets || !reflect.DeepEqual(resolved.ExcludedHosts, []ExcludedHost{
		{Name: "broken", MatchedTags: []string{"drain"}},
	}) {
		t.Fatalf("alvos após exclusão = %d, excluídos = %+v", len(resolved.Targets), resolved.ExcludedHosts)
	}
}

func TestRoleExclusionsRejectAliasInTargetsAndExcludedHosts(t *testing.T) {
	dir := newTestProfile(t, "tags: [prod]\nvalues: {context: prod}\nexclude: {tags: [drain]}\n")
	writeProfileFile(t, dir, "config.yaml", `schema_version: 1
config: {users: [{name: deploy}]}
hosts:
  - {name: web, host: web-a.example.org, tags: [prod]}
  - {name: web, host: web-b.example.org, tags: [prod, drain]}
`)
	cfg, err := config.LoadConfig(filepath.Join(dir, config.ConfigFileName))
	if err != nil {
		t.Fatal(err)
	}
	catalog, err := Discover(dir)
	if err != nil {
		t.Fatal(err)
	}
	entry, err := catalog.Find("openshift.node_usage")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := entry.Resolve(dir, cfg); err == nil || !strings.Contains(err.Error(), `alias duplicado na seleção: "web"`) {
		t.Fatalf("seleção com alias ambíguo: %v", err)
	}
}

func TestRoleExclusionsPreserveLegacyApprovalWhenEmpty(t *testing.T) {
	const id = "openshift.node_usage"
	const role = "tags: [prod, linux]\njump_host: bastion\nvalues: {context: prod}\n"
	dir := newTestProfile(t, role)
	original := resolveTestAction(t, dir, id)
	keys := make([][]string, 0, len(original.Targets)+1)
	for _, target := range original.Targets {
		keys = append(keys, target.Keys)
	}
	keys = append(keys, original.Targets[0].Jump.Keys)
	// Formato serializado antes da inclusão de exclude em roleBinding.
	legacy, err := json.Marshal(struct {
		Profile  string
		Revision [sha256.Size]byte
		Role     json.RawMessage
		Targets  []Destination
		Keys     [][]string
	}{
		Profile: original.ProfileDir(), Revision: sha256.Sum256([]byte(profileAction)),
		Role:    json.RawMessage(`{"Host":"","Tags":["prod","linux"],"JumpHost":"bastion","Values":{"context":"prod"}}`),
		Targets: original.Targets, Keys: keys,
	})
	if err != nil {
		t.Fatal(err)
	}
	digest := fmt.Sprintf("%x", sha256.Sum256(legacy))
	if original.Fingerprint != digest {
		t.Fatalf("fingerprint sem exclusões = %s; legado = %s", original.Fingerprint, digest)
	}
	if err := Enable(dir, original, true); err != nil {
		t.Fatal(err)
	}
	approvals, err := ReadApprovals(dir)
	if err != nil {
		t.Fatal(err)
	}
	for _, empty := range []string{"{}", "{tags: []}", "{hosts: []}", "{tags: [], hosts: []}"} {
		writeProfileFile(t, dir, "mcp_roles/openshift-prod.yaml", role+"exclude: "+empty+"\n")
		resolved := resolveTestAction(t, dir, id)
		if resolved.Fingerprint != digest || len(resolved.ExcludedHosts) != 0 || !approvals[id].Allows(resolved, true) {
			t.Fatalf("filtro %q invalidou aprovação antiga: fingerprint = %s, excluídos = %+v", empty, resolved.Fingerprint, resolved.ExcludedHosts)
		}
	}

	// Uma regra preenchida exige revisão mesmo quando não encontra candidatos.
	writeProfileFile(t, dir, "mcp_roles/openshift-prod.yaml", role+"exclude: {hosts: [inexistente]}\n")
	unmatched := resolveTestAction(t, dir, id)
	if len(unmatched.ExcludedHosts) != 0 || !reflect.DeepEqual(unmatched.Targets, original.Targets) ||
		unmatched.Fingerprint == digest || approvals[id].Allows(unmatched, true) {
		t.Fatalf("filtro sem correspondência não foi considerado na aprovação: %+v", unmatched)
	}
	if err := Enable(dir, unmatched, true); err != nil {
		t.Fatal(err)
	}
	approvals, err = ReadApprovals(dir)
	if err != nil || !approvals[id].Allows(unmatched, true) {
		t.Fatalf("filtro sem correspondência não pôde ser aprovado: %v, %v", approvals, err)
	}

	writeProfileFile(t, dir, "mcp_roles/openshift-prod.yaml", role+"exclude: {hosts: [beta]}\n")
	filtered := resolveTestAction(t, dir, id)
	if approvals[id].Allows(filtered, true) {
		t.Fatal("regra alterada recebeu aprovação anterior")
	}
	if err := Enable(dir, unmatched, true); err == nil || !strings.Contains(err.Error(), "mudou") {
		t.Fatalf("confirmação de plano antigo = %v; esperava erro de plano alterado", err)
	}
	if err := Enable(dir, filtered, true); err != nil {
		t.Fatal(err)
	}
	approvals, err = ReadApprovals(dir)
	if err != nil || !approvals[id].Allows(filtered, true) || approvals[id].Allows(unmatched, true) {
		t.Fatalf("reaprovação incorreta: %v, %v", approvals, err)
	}
}
