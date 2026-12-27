package actions

import (
	"bytes"
	_ "embed"
	"errors"
	"fmt"
	"io"
	"maps"
	"slices"
	"sync"

	"github.com/santhosh-tekuri/jsonschema/v6"
	"gopkg.in/yaml.v3"
)

const schemaV1URL = "urn:sshcontrol:action:v1"

//go:embed action-v1.schema.json
var schemaV1JSON []byte

var schemaV1 = sync.OnceValues(func() (*jsonschema.Schema, error) {
	doc, err := jsonschema.UnmarshalJSON(bytes.NewReader(schemaV1JSON))
	if err != nil {
		return nil, err
	}
	compiler := jsonschema.NewCompiler()
	compiler.UseLoader(jsonschema.SchemeURLLoader{})
	if err := compiler.AddResource(schemaV1URL, doc); err != nil {
		return nil, err
	}
	return compiler.Compile(schemaV1URL)
})

// Validate verifica a definição portátil da action e devolve seu ID.
func Validate(reader io.Reader) (string, error) {
	decoder := yaml.NewDecoder(reader)
	var document yaml.Node
	if err := decoder.Decode(&document); err != nil {
		if errors.Is(err, io.EOF) {
			return "", errors.New("arquivo YAML vazio")
		}
		return "", fmt.Errorf("YAML inválido: %w", err)
	}
	var extra yaml.Node
	if err := decoder.Decode(&extra); !errors.Is(err, io.EOF) {
		if err != nil {
			return "", fmt.Errorf("YAML inválido: %w", err)
		}
		return "", fmt.Errorf("linha %d: o arquivo deve conter um único documento YAML", extra.Line)
	}
	root := document.Content[0]
	if root.Kind != yaml.MappingNode {
		return "", fmt.Errorf("linha %d: a action deve ser um mapa YAML", root.Line)
	}
	if err := validateYAML(root); err != nil {
		return "", err
	}
	var action map[string]any
	if err := root.Decode(&action); err != nil {
		return "", fmt.Errorf("YAML inválido: %w", err)
	}

	schema, err := schemaV1()
	if err != nil {
		return "", fmt.Errorf("erro ao carregar o esquema interno da action: %w", err)
	}
	if err := schema.Validate(action); err != nil {
		return "", fmt.Errorf("estrutura da action inválida: %w", err)
	}
	if err := validateReferences(action); err != nil {
		return "", err
	}
	return action["id"].(string), nil
}

func validateYAML(node *yaml.Node) error {
	if node.Anchor != "" || node.Kind == yaml.AliasNode {
		return fmt.Errorf("linha %d: âncoras e aliases YAML não são permitidos", node.Line)
	}
	tag := node.ShortTag()
	switch {
	case node.Kind == yaml.MappingNode && tag == "!!map":
		for i := 0; i < len(node.Content); i += 2 {
			key := node.Content[i]
			if key.Kind != yaml.ScalarNode || key.ShortTag() != "!!str" {
				return fmt.Errorf("linha %d: a chave YAML deve ser um texto", key.Line)
			}
		}
	case node.Kind == yaml.SequenceNode && tag == "!!seq":
	case node.Kind == yaml.ScalarNode && tag == "!!str":
	case node.Kind == yaml.ScalarNode && tag == "!!int":
		var value int64
		if err := node.Decode(&value); err != nil {
			return fmt.Errorf("linha %d: inteiro YAML inválido: %w", node.Line, err)
		}
	default:
		return fmt.Errorf("linha %d: valor YAML do tipo %q não é aceito em uma action", node.Line, tag)
	}
	for _, child := range node.Content {
		if err := validateYAML(child); err != nil {
			return err
		}
	}
	return nil
}

// As verificações semânticas usam os tipos garantidos pelo esquema estrutural.
func validateReferences(action map[string]any) error {
	parameters, _ := action["parameters"].(map[string]any)
	for _, name := range slices.Sorted(maps.Keys(parameters)) {
		parameter := parameters[name].(map[string]any)
		min, max := parameter["min"].(int), parameter["max"].(int)
		if min > max {
			return fmt.Errorf("parameters.%s: min deve ser menor ou igual a max", name)
		}
		if value, ok := parameter["default"].(int); ok && (value < min || value > max) {
			return fmt.Errorf("parameters.%s.default: valor deve estar entre min e max", name)
		}
	}
	for i, token := range action["command"].([]any) {
		arg, _ := token.(map[string]any)
		name, ok := arg["parameter"].(string)
		if !ok {
			continue
		}
		parameter, ok := parameters[name].(map[string]any)
		if !ok {
			return fmt.Errorf("command[%d].parameter: parâmetro %q não foi declarado", i, name)
		}
		if arg["flag"] == nil && parameter["min"].(int) < 0 {
			return fmt.Errorf("command[%d].parameter: parâmetro posicional %q exige min não negativo", i, name)
		}
	}
	output, _ := action["output"].(map[string]any)
	highlight, ok := output["highlight"].(map[string]any)
	if !ok {
		return nil
	}
	fields := output["fields"].(map[string]any)
	name := highlight["field"].(string)
	field, ok := fields[name].(map[string]any)
	if !ok || field["type"] != "percent" {
		return fmt.Errorf("output.highlight.field: campo %q deve ser declarado com type: percent", name)
	}
	parameter := highlight["parameter"].(string)
	if parameters[parameter] == nil {
		return fmt.Errorf("output.highlight.parameter: parâmetro %q não foi declarado", parameter)
	}
	return nil
}
