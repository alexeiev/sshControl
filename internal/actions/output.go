package actions

import (
	"fmt"
	"io"
	"maps"
	"slices"
	"strconv"
	"strings"
	"unicode"
)

type OutputSpec struct {
	Format    string                 `yaml:"format" json:"format"`
	Fields    map[string]OutputField `yaml:"fields,omitempty" json:"fields,omitempty"`
	Highlight *HighlightSpec         `yaml:"highlight,omitempty" json:"highlight,omitempty"`
}

type OutputField struct {
	Column  string   `yaml:"column" json:"column"`
	Type    string   `yaml:"type" json:"type"`
	Missing []string `yaml:"missing,omitempty" json:"missing,omitempty"`
}

type HighlightSpec struct {
	Field     string `yaml:"field" json:"field"`
	Operator  string `yaml:"operator" json:"operator"`
	Parameter string `yaml:"parameter" json:"parameter"`
}

// EvaluateSample aplica o mesmo interpretador sem executar um comando remoto.
func EvaluateSample(actionID string, output OutputSpec, parameters map[string]int, sample io.Reader) Result {
	data, err := io.ReadAll(io.LimitReader(sample, maxOutputBytes+1))
	host := HostResult{Target: "amostra"}
	switch {
	case err != nil:
		host.Status, host.Error = "parse_error", sanitizeOutput(err.Error())
	case len(data) > maxOutputBytes:
		host.Status, host.Error = "output_limit", errOutputLimit.Error()
	default:
		interpretOutput(&host, output, parameters, string(data))
	}
	return collectResults(actionID, []HostResult{host})
}

func interpretOutput(result *HostResult, output OutputSpec, parameters map[string]int, raw string) {
	switch output.Format {
	case "", "text":
		result.Status, result.Stdout = "ok", sanitizeOutput(raw)
	case "table":
		rows, warnings, err := parseTable(output, parameters, raw)
		result.Rows, result.Warnings = rows, warnings
		switch {
		case err != nil:
			result.Status, result.Error = "parse_error", sanitizeOutput(err.Error())
		case len(warnings) > 0:
			result.Status = "partial"
		default:
			result.Status = "ok"
		}
	default:
		result.Status, result.Error = "parse_error", "formato de saída desconhecido"
	}
}

func parseTable(output OutputSpec, parameters map[string]int, raw string) ([]map[string]any, []string, error) {
	lines := strings.Split(raw, "\n")
	headerIndex := slices.IndexFunc(lines, func(line string) bool { return len(tableCells(line)) > 0 })
	if headerIndex == -1 {
		return nil, nil, fmt.Errorf("saída sem cabeçalho")
	}
	header := tableCells(lines[headerIndex])
	fields, err := tableFields(output, header)
	if err != nil {
		return nil, nil, err
	}
	var limit int
	if highlight := output.Highlight; highlight != nil {
		value, ok := parameters[highlight.Parameter]
		if !ok || highlight.Operator != "greater_than" || output.Fields[highlight.Field].Type != "percent" {
			return nil, nil, fmt.Errorf("configuração de destaque inválida")
		}
		limit = value
	}

	var rows []map[string]any
	var warnings []string
	for i := headerIndex + 1; i < len(lines); i++ {
		cells := tableCells(lines[i])
		if len(cells) == 0 {
			continue
		}
		var row map[string]any
		var missing bool
		if len(cells) == len(header) {
			row, missing = parseTableRow(fields, cells)
		}
		if row == nil {
			warnings = append(warnings, fmt.Sprintf("linha %d inválida ou sem dados", i+1))
			continue
		}
		if missing {
			warnings = append(warnings, fmt.Sprintf("linha %d contém dados ausentes", i+1))
		}
		if output.Highlight != nil {
			value, ok := row[output.Highlight.Field].(int)
			row["highlighted"] = ok && value > limit
		}
		rows = append(rows, row)
	}
	if len(rows) == 0 {
		return nil, warnings, fmt.Errorf("saída sem linhas interpretáveis")
	}
	return rows, warnings, nil
}

func tableCells(line string) []string {
	return strings.FieldsFunc(strings.TrimSuffix(line, "\r"), func(r rune) bool { return r == ' ' || r == '\t' })
}

type tableField struct {
	name string
	col  int
	spec OutputField
}

func tableFields(output OutputSpec, header []string) ([]tableField, error) {
	columns := make(map[string]int, len(header))
	for i, column := range header {
		if _, exists := columns[column]; exists {
			return nil, fmt.Errorf("coluna %q repetida no cabeçalho", column)
		}
		columns[column] = i
	}
	if len(output.Fields) == 0 {
		return nil, fmt.Errorf("campos da tabela não declarados")
	}

	fields := make([]tableField, 0, len(output.Fields))
	for _, name := range slices.Sorted(maps.Keys(output.Fields)) {
		spec := output.Fields[name]
		index, ok := columns[spec.Column]
		if !ok {
			return nil, fmt.Errorf("coluna %q ausente no cabeçalho", spec.Column)
		}
		if spec.Type != "string" && spec.Type != "percent" {
			return nil, fmt.Errorf("tipo desconhecido no campo %q", name)
		}
		fields = append(fields, tableField{name: name, col: index, spec: spec})
	}
	return fields, nil
}

func parseTableRow(fields []tableField, cells []string) (map[string]any, bool) {
	row := make(map[string]any, len(fields))
	var missing int
	for _, field := range fields {
		cell := cells[field.col]
		switch {
		case slices.Contains(field.spec.Missing, cell):
			row[field.name] = nil
			missing++
		case field.spec.Type == "percent":
			number, withPercent := strings.CutSuffix(cell, "%")
			value, err := strconv.Atoi(number)
			if !withPercent || err != nil || value < 0 {
				return nil, false
			}
			row[field.name] = value
		default:
			value := sanitizeOutput(cell)
			if value == "" {
				return nil, false
			}
			row[field.name] = value
		}
	}
	if missing == len(fields) {
		return nil, false
	}
	return row, missing > 0
}

func sanitizeOutput(text string) string {
	return strings.Map(func(r rune) rune {
		if r != '\n' && r != '\t' && unicode.IsControl(r) {
			return -1
		}
		return r
	}, text)
}
