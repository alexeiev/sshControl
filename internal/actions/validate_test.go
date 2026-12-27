package actions

import (
	"strings"
	"testing"
)

const minimalAction = `schema_version: 1
id: linux.health
description: Mostra a carga média dos hosts Linux.
target: linux-fleet
command: ["uptime"]
`

const parameter = `parameters:
  limit: {description: Limite em percentual, type: integer, min: 1, max: 100, default: 80}
`

const tableOutput = `output:
  format: table
  fields:
    cpu: {column: "CPU(%)", type: percent, missing: ["<unknown>"]}
  highlight: {field: cpu, operator: greater_than, parameter: limit}
`

func TestValidate(t *testing.T) {
	for _, source := range []string{
		minimalAction,
		minimalAction + parameter + tableOutput,
		strings.Replace(minimalAction, `["uptime"]`, `["oc", {binding: context, flag: "--context"}, {parameter: limit, flag: "--limit"}]`, 1) + parameter,
		strings.Replace(minimalAction, `["uptime"]`, `["oc", {parameter: limit, flag: "--limit"}]`, 1) + strings.Replace(parameter, "min: 1", "min: -1", 1),
	} {
		id, err := Validate(strings.NewReader(source))
		if err != nil || id != "linux.health" {
			t.Fatalf("Validate = %q, %v; esperado linux.health", id, err)
		}
	}
}

func TestValidateRejectsInvalidDocument(t *testing.T) {
	tests := []struct {
		name   string
		source string
		want   string
	}{
		{"arquivo vazio", "", "vazio"},
		{"estrutura raiz", "[]", "mapa YAML"},
		{"segundo documento", minimalAction + "---\n{}\n", "documento YAML"},
		{"chave repetida", minimalAction + "id: linux.other\n", `"id"`},
		{"chave com tipo errado", minimalAction + "1: valor\n", "chave YAML"},
		{"âncora", strings.Replace(minimalAction, "[\"uptime\"]", `&cmd ["uptime"]`, 1), "âncoras"},
		{"tag customizada", strings.Replace(minimalAction, "[\"uptime\"]", `!custom ["uptime"]`, 1), "tipo"},
		{"versão futura", strings.Replace(minimalAction, ": 1", ": 2", 1), "schema_version"},
		{"versão em texto", strings.Replace(minimalAction, `: 1`, `: "1"`, 1), "schema_version"},
		{"versão decimal", strings.Replace(minimalAction, ": 1", ": 1.0", 1), "!!float"},
		{"inteiro YAML inválido", strings.Replace(minimalAction, `: 1`, `: !!int "one"`, 1), "linha 1"},
		{"campo extra", minimalAction + "enabled: 1\n", "enabled"},
		{"prazo fora da faixa", minimalAction + "timeout: 121s\n", "/timeout"},
		{"executável em branco Unicode", strings.Replace(minimalAction, `["uptime"]`, `["\u00a0"]`, 1), "/command/0"},
		{"NUL em comando", strings.Replace(minimalAction, `["uptime"]`, `["uptime", "a\0b"]`, 1), "/command/1"},
		{"uma referência por argumento", strings.Replace(minimalAction, `["uptime"]`, `["oc", {binding: context, parameter: limit}]`, 1), "/command/1"},
		{"parâmetro no comando ausente", strings.Replace(minimalAction, `["uptime"]`, `["oc", {parameter: limit}]`, 1), "command[1].parameter"},
		{"parâmetro posicional aceita negativos", strings.Replace(minimalAction, `["uptime"]`, `["oc", {parameter: limit}]`, 1) + strings.Replace(parameter, "min: 1", "min: -1", 1), "command[1].parameter"},
		{"intervalo invertido", minimalAction + strings.Replace(parameter, "max: 100", "max: 0", 1), "parameters.limit"},
		{"padrão fora da faixa", minimalAction + strings.Replace(parameter, "default: 80", "default: 101", 1), "parameters.limit.default"},
		{"campos com saída texto", minimalAction + "output: {format: text, fields: {}}\n", "/output"},
		{"parâmetro no destaque ausente", minimalAction + tableOutput, "output.highlight.parameter"},
		{"campo do destaque não é percentual", minimalAction + parameter + strings.Replace(tableOutput, "type: percent", "type: string", 1), "output.highlight.field"},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			id, err := Validate(strings.NewReader(test.source))
			if id != "" || err == nil || !strings.Contains(err.Error(), test.want) {
				t.Fatalf("Validate = %q, %v; esperado erro contendo %q", id, err, test.want)
			}
		})
	}
}
