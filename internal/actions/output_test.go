package actions

import (
	"context"
	"io"
	"reflect"
	"strings"
	"testing"
)

const openshiftHeader = "NAME CPU(cores) CPU(%) MEMORY(bytes) MEMORY(%)\n"

func openshiftOutput() OutputSpec {
	return OutputSpec{
		Format: "table",
		Fields: map[string]OutputField{
			"node":        {Column: "NAME", Type: "string"},
			"cpu_percent": {Column: "CPU(%)", Type: "percent", Missing: []string{"<unknown>"}},
		},
		Highlight: &HighlightSpec{Field: "cpu_percent", Operator: "greater_than", Parameter: "cpu_limit"},
	}
}

func TestOpenShiftAmostraEExecucao(t *testing.T) {
	raw := " \t\n" + openshiftHeader +
		"worker-a 800m 80% 250Mi 10%\n" +
		"worker-b\t810m\t81%\t250Mi\t10%\n" +
		"worker-c <unknown> <unknown> <unknown> <unknown>\n" +
		"linha inválida\n"

	plan := ExecutionPlan{
		ActionID:   "openshift.node_usage",
		Targets:    []Destination{{Endpoint: Endpoint{Name: "bastion"}}},
		Output:     openshiftOutput(),
		Parameters: map[string]int{"cpu_limit": 80},
	}
	sample := EvaluateSample(plan.ActionID, plan.Output, plan.Parameters, strings.NewReader(raw))
	run := func(_ context.Context, _ Destination, _ []string, stdout, _ io.Writer) (*int, error) {
		_, err := io.WriteString(stdout, raw)
		return new(0), err
	}
	executed := Execute(t.Context(), plan, run)
	want := []map[string]any{
		{"node": "worker-a", "cpu_percent": 80, "highlighted": false},
		{"node": "worker-b", "cpu_percent": 81, "highlighted": true},
		{"node": "worker-c", "cpu_percent": nil, "highlighted": false},
	}
	for _, result := range []Result{sample, executed} {
		host := result.Results[0]
		if result.Status != "partial" || host.Status != "partial" || host.Stdout != "" ||
			len(host.Warnings) != 2 || !reflect.DeepEqual(host.Rows, want) {
			t.Fatalf("resultado OpenShift: %+v", result)
		}
	}
}

func TestOpenShiftSaidaInvalida(t *testing.T) {
	for _, test := range []struct {
		name   string
		sample string
	}{
		{name: "vazio", sample: "\n\t "},
		{name: "sem linhas", sample: openshiftHeader},
		{name: "coluna incompatível", sample: strings.Replace(openshiftHeader, "CPU(%)", "cpu(%)", 1)},
		{name: "coluna duplicada", sample: strings.Replace(openshiftHeader, "CPU(cores)", "CPU(%)", 1)},
		{name: "percentual inválido", sample: openshiftHeader + "worker x 80 x x\n"},
	} {
		t.Run(test.name, func(t *testing.T) {
			result := EvaluateSample("openshift.node_usage", openshiftOutput(), map[string]int{"cpu_limit": 80},
				strings.NewReader(test.sample))
			if result.Status != "error" || result.Results[0].Status != "parse_error" || len(result.Results[0].Rows) != 0 {
				t.Fatalf("resultado OpenShift: %+v", result)
			}
		})
	}
}
