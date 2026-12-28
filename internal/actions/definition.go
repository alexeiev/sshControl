package actions

import (
	"fmt"
	"maps"
	"slices"
	"strconv"
	"strings"
	"time"

	"gopkg.in/yaml.v3"
)

// Definition é o conteúdo validado de uma action portátil.
type Definition struct {
	ID          string               `yaml:"id"`
	Description string               `yaml:"description"`
	Examples    []string             `yaml:"examples"`
	Target      string               `yaml:"target"`
	Effect      string               `yaml:"effect,omitempty" json:"effect,omitempty"`
	Timeout     string               `yaml:"timeout"`
	Parameters  map[string]Parameter `yaml:"parameters"`
	Command     []Argument           `yaml:"command"`
	Output      OutputSpec           `yaml:"output"`
}

type Parameter struct {
	Description string `yaml:"description" json:"description"`
	Type        string `yaml:"type" json:"type"`
	Min         int    `yaml:"min" json:"min"`
	Max         int    `yaml:"max" json:"max"`
	Default     *int   `yaml:"default" json:"default,omitempty"`
}

type Argument struct {
	Literal   *string `yaml:"-"`
	Binding   string  `yaml:"binding"`
	Parameter string  `yaml:"parameter"`
	Flag      string  `yaml:"flag"`
}

func (argument *Argument) UnmarshalYAML(node *yaml.Node) error {
	if node.Kind == yaml.ScalarNode {
		literal := node.Value
		argument.Literal = &literal
		return nil
	}
	type fields Argument
	return node.Decode((*fields)(argument))
}

// ResolveParameters valida os argumentos informados e preenche valores padrão.
func (d Definition) ResolveParameters(provided map[string]int) (map[string]int, error) {
	for _, name := range slices.Sorted(maps.Keys(provided)) {
		if _, ok := d.Parameters[name]; !ok {
			return nil, fmt.Errorf("parâmetro %q não foi declarado", name)
		}
	}
	resolved := make(map[string]int, len(d.Parameters))
	for _, name := range slices.Sorted(maps.Keys(d.Parameters)) {
		spec := d.Parameters[name]
		value, ok := provided[name]
		if !ok {
			if spec.Default == nil {
				return nil, fmt.Errorf("parâmetro obrigatório %q ausente", name)
			}
			value = *spec.Default
		}
		if value < spec.Min || value > spec.Max {
			return nil, fmt.Errorf("parâmetro %q deve estar entre %d e %d", name, spec.Min, spec.Max)
		}
		resolved[name] = value
	}
	return resolved, nil
}

func (d Definition) commandArguments(bindings map[string]string, parameters map[string]int) ([]string, error) {
	args := make([]string, 0, len(d.Command))
	for _, token := range d.Command {
		if token.Literal != nil {
			args = append(args, *token.Literal)
			continue
		}
		var value string
		if token.Binding != "" {
			value = bindings[token.Binding]
			if strings.TrimSpace(value) == "" || strings.ContainsRune(value, 0) {
				return nil, fmt.Errorf("vínculo %q requer values.%s com texto não vazio e sem NUL", d.Target, token.Binding)
			}
			if token.Flag == "" && strings.HasPrefix(value, "-") {
				return nil, fmt.Errorf("values.%s começa com hífen e requer flag", token.Binding)
			}
		} else if parameters == nil {
			value = "<parâmetro:" + token.Parameter + ">"
		} else {
			value = strconv.Itoa(parameters[token.Parameter])
		}
		if token.Flag != "" {
			value = token.Flag + "=" + value
		}
		args = append(args, value)
	}
	return args, nil
}

func (d Definition) deadline() (time.Duration, error) {
	if d.Timeout == "" {
		return 30 * time.Second, nil
	}
	return time.ParseDuration(d.Timeout)
}
