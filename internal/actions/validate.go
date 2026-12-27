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
	definition, err := ReadDefinition(reader)
	if err != nil {
		return "", err
	}
	return definition.ID, nil
}

// ReadDefinition valida o YAML e devolve a definição tipada.
func ReadDefinition(reader io.Reader) (Definition, error) {
	root, err := readYAMLMapping(reader)
	definition := Definition{ID: declaredActionID(root)}
	if err != nil {
		return definition, err
	}
	var values map[string]any
	if err := root.Decode(&values); err != nil {
		return definition, fmt.Errorf("YAML inválido: %w", err)
	}
	schema, err := schemaV1()
	if err != nil {
		return definition, fmt.Errorf("erro ao carregar o esquema interno da action: %w", err)
	}
	if err := schema.Validate(values); err != nil {
		return definition, fmt.Errorf("estrutura da action inválida: %w", err)
	}
	if err := root.Decode(&definition); err != nil {
		return definition, fmt.Errorf("YAML inválido: %w", err)
	}
	if err := definition.validateReferences(); err != nil {
		return definition, err
	}
	if definition.Output.Format == "" {
		definition.Output.Format = "text"
	}
	return definition, nil
}

// Um ID explícito continua identificando a definição para detectar conflitos
// quando outro campo torna o arquivo inválido.
func declaredActionID(root *yaml.Node) string {
	if root == nil {
		return ""
	}
	var id *yaml.Node
	for i := 0; i < len(root.Content); i += 2 {
		key := root.Content[i]
		if key.Kind == yaml.ScalarNode && key.ShortTag() == "!!str" && key.Value == "id" {
			if id != nil {
				return ""
			}
			id = root.Content[i+1]
		}
	}
	if id != nil && id.Kind == yaml.ScalarNode && id.ShortTag() == "!!str" {
		return id.Value
	}
	return ""
}

func readYAMLMapping(reader io.Reader) (*yaml.Node, error) {
	decoder := yaml.NewDecoder(reader)
	var document yaml.Node
	if err := decoder.Decode(&document); err != nil {
		if errors.Is(err, io.EOF) {
			return nil, errors.New("arquivo YAML vazio")
		}
		return nil, fmt.Errorf("YAML inválido: %w", err)
	}
	root := document.Content[0]
	if root.Kind != yaml.MappingNode {
		return nil, fmt.Errorf("linha %d: o documento deve ser um mapa YAML", root.Line)
	}
	var extra yaml.Node
	if err := decoder.Decode(&extra); !errors.Is(err, io.EOF) {
		if err != nil {
			return root, fmt.Errorf("YAML inválido: %w", err)
		}
		return root, fmt.Errorf("linha %d: o arquivo deve conter um único documento YAML", extra.Line)
	}
	if err := validateYAML(root); err != nil {
		return root, err
	}
	return root, nil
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

func (d Definition) validateReferences() error {
	for _, name := range slices.Sorted(maps.Keys(d.Parameters)) {
		parameter := d.Parameters[name]
		if parameter.Min > parameter.Max {
			return fmt.Errorf("parameters.%s: min deve ser menor ou igual a max", name)
		}
		if value := parameter.Default; value != nil && (*value < parameter.Min || *value > parameter.Max) {
			return fmt.Errorf("parameters.%s.default: valor deve estar entre min e max", name)
		}
	}
	for i, arg := range d.Command {
		if arg.Parameter == "" {
			continue
		}
		parameter, ok := d.Parameters[arg.Parameter]
		if !ok {
			return fmt.Errorf("command[%d].parameter: parâmetro %q não foi declarado", i, arg.Parameter)
		}
		if arg.Flag == "" && parameter.Min < 0 {
			return fmt.Errorf("command[%d].parameter: parâmetro posicional %q exige min não negativo", i, arg.Parameter)
		}
	}
	highlight := d.Output.Highlight
	if highlight == nil {
		return nil
	}
	if d.Output.Fields[highlight.Field].Type != "percent" {
		return fmt.Errorf("output.highlight.field: campo %q deve ser declarado com type: percent", highlight.Field)
	}
	if _, ok := d.Parameters[highlight.Parameter]; !ok {
		return fmt.Errorf("output.highlight.parameter: parâmetro %q não foi declarado", highlight.Parameter)
	}
	return nil
}
