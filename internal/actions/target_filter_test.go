package actions

import (
	"slices"
	"strings"
	"testing"
)

func TestPlanForHostsFiltersResolvedTargetsInPlanOrder(t *testing.T) {
	dir := newTestProfile(t, "hosts: [beta, alpha, lab]\nexclude: {hosts: [lab]}\naccess: read_only\nvalues: {context: prod}\n")
	writeProfileFile(t, dir, "mcp/openshift.node_usage.yaml", strings.ReplaceAll(profileAction, "threshold", "hosts")+"effect: read\n")
	resolved := resolveTestAction(t, dir, "openshift.node_usage")
	if err := Enable(dir, resolved, true); err != nil {
		t.Fatal(err)
	}
	fingerprint := resolved.Fingerprint
	for _, tc := range []struct {
		name      string
		requested []string
		want      []string
	}{
		{name: "sem filtro", want: []string{"alpha", "beta"}},
		{name: "um alias", requested: []string{"beta"}, want: []string{"beta"}},
		{name: "ordem do plano", requested: []string{"beta", "alpha"}, want: []string{"alpha", "beta"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			plan, err := resolved.PlanForHosts(map[string]int{"hosts": 90}, tc.requested)
			if err != nil {
				t.Fatal(err)
			}
			var names []string
			for _, target := range plan.Targets {
				names = append(names, target.Name)
			}
			if !slices.Equal(names, tc.want) || plan.Parameters["hosts"] != 90 || !slices.Contains(plan.Args, "--hosts=90") {
				t.Fatalf("plano = %+v; esperava alvos %v e parâmetro hosts=90", plan, tc.want)
			}
		})
	}
	full, err := resolved.Plan(nil)
	if err != nil || len(full.Targets) != 2 || full.Targets[0].Name != "alpha" || full.Targets[1].Name != "beta" {
		t.Fatalf("plano integral depois do filtro = %+v, %v", full, err)
	}
	approvals, err := ReadApprovals(dir)
	if err != nil || resolved.Fingerprint != fingerprint || !approvals[resolved.Definition.ID].Allows(resolved, true) {
		t.Fatalf("aprovação integral depois do filtro = %+v, %v", approvals, err)
	}
}

func TestPlanForHostsRejectsInvalidAliases(t *testing.T) {
	dir := newTestProfile(t, "hosts: [alpha, beta, lab]\nexclude: {hosts: [lab]}\nvalues: {context: prod}\n")
	writeProfileFile(t, dir, "mcp/openshift.node_usage.yaml", profileAction+"effect: read\n")
	resolved := resolveTestAction(t, dir, "openshift.node_usage")
	for _, tc := range []struct {
		name      string
		requested []string
		wantError string
	}{
		{name: "lista vazia", requested: []string{}, wantError: "ao menos um alias"},
		{name: "alias vazio", requested: []string{""}, wantError: "texto não vazio"},
		{name: "alias em branco", requested: []string{" "}, wantError: "texto não vazio"},
		{name: "alias com NUL", requested: []string{"alpha\x00"}, wantError: "sem NUL"},
		{name: "alias duplicado", requested: []string{"alpha", "alpha"}, wantError: "alias duplicado"},
		{name: "alias excluído", requested: []string{"alpha", "lab"}, wantError: `alias "lab" não faz parte`},
		{name: "alias inexistente", requested: []string{"beta", "outro"}, wantError: `alias "outro" não faz parte`},
		{name: "alias com maiúsculas distintas", requested: []string{"ALPHA"}, wantError: `alias "ALPHA" não faz parte`},
		{name: "alias com espaços distintos", requested: []string{" alpha"}, wantError: `alias " alpha" não faz parte`},
		{name: "alias não é endereço", requested: []string{"a.example.org"}, wantError: `alias "a.example.org" não faz parte`},
	} {
		t.Run(tc.name, func(t *testing.T) {
			plan, err := resolved.PlanForHosts(nil, tc.requested)
			if err == nil || !strings.Contains(err.Error(), tc.wantError) || len(plan.Targets) != 0 {
				t.Fatalf("plano = %+v, erro = %v; esperava rejeição com %q", plan, err, tc.wantError)
			}
		})
	}
}

func TestPlanForHostsRequiresDeclaredReadEffect(t *testing.T) {
	for _, tc := range []struct {
		name   string
		role   string
		action string
	}{
		{name: "legada", action: profileAction},
		{name: "escrita", role: "access: read_write\n", action: profileAction + "effect: write\n"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			dir := newTestProfile(t, "host: alpha\nvalues: {context: prod}\n"+tc.role)
			writeProfileFile(t, dir, "mcp/openshift.node_usage.yaml", tc.action)
			resolved := resolveTestAction(t, dir, "openshift.node_usage")
			full, err := resolved.Plan(nil)
			if err != nil || len(full.Targets) != 1 {
				t.Fatalf("plano completo = %+v, erro = %v", full, err)
			}
			filtered, err := resolved.PlanForHosts(nil, []string{"alpha"})
			if err == nil || !strings.Contains(err.Error(), "exige effect: read") || len(filtered.Targets) != 0 {
				t.Fatalf("plano filtrado = %+v, erro = %v", filtered, err)
			}
		})
	}
}
