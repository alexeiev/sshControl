package config

import (
	"fmt"

	"gopkg.in/yaml.v3"
)

func scalar(tag, value string) *yaml.Node {
	return &yaml.Node{Kind: yaml.ScalarNode, Tag: tag, Value: value}
}

func dereference(node *yaml.Node) *yaml.Node {
	if node != nil && node.Kind == yaml.AliasNode {
		return node.Alias
	}
	return node
}

func rawConfigField(mapping *yaml.Node, name string) *yaml.Node {
	if mapping == nil || mapping.Kind != yaml.MappingNode {
		return nil
	}
	for i := 0; i < len(mapping.Content); i += 2 {
		key := dereference(mapping.Content[i])
		if key.ShortTag() == "!!str" && key.Value == name {
			return mapping.Content[i+1]
		}
	}
	return nil
}

// configField consulta valores herdados como o decodificador YAML, com
// precedência para o campo declarado diretamente no mapa.
func configField(mapping *yaml.Node, name string) *yaml.Node {
	mapping = dereference(mapping)
	if mapping == nil || mapping.Kind != yaml.MappingNode {
		return nil
	}
	if value := rawConfigField(mapping, name); value != nil {
		return value
	}
	for i := 0; i < len(mapping.Content); i += 2 {
		if mapping.Content[i].ShortTag() != "!!merge" {
			continue
		}
		merged := dereference(mapping.Content[i+1])
		if merged.Kind == yaml.SequenceNode {
			for _, source := range merged.Content {
				if value := configField(source, name); value != nil {
					return value
				}
			}
			return nil
		}
		return configField(merged, name)
	}
	return nil
}

func setConfigField(mapping *yaml.Node, name string, value *yaml.Node) {
	if previous := rawConfigField(mapping, name); previous != nil {
		copyComments(value, previous)
		value.Anchor = previous.Anchor
		*previous = *value
		return
	}
	mapping.Content = append(mapping.Content, scalar("!!str", name), value)
}

func editConfigContainer(parent *yaml.Node, key string, kind yaml.Kind) (*yaml.Node, error) {
	local := rawConfigField(parent, key)
	if local != nil && local.Kind == kind {
		return local, nil
	}
	value := dereference(configField(parent, key))
	if value == nil || value.ShortTag() == "!!null" {
		tag := "!!map"
		if kind == yaml.SequenceNode {
			tag = "!!seq"
		}
		setConfigField(parent, key, &yaml.Node{Kind: kind, Tag: tag})
	} else {
		if value.Kind != kind {
			return nil, fmt.Errorf("%s: tipo YAML inesperado na linha %d", key, value.Line)
		}
		setConfigField(parent, key, copyContainer(configField(parent, key)))
	}
	return rawConfigField(parent, key), nil
}

// Um bloco herdado ganha uma cópia local com os valores já resolvidos.
// Referências por nome poderiam apontar para outra âncora ao mudar de posição.
func copyContainer(original *yaml.Node) *yaml.Node {
	value := dereference(original)
	copy := *value
	copy.Anchor = ""
	copy.Content = make([]*yaml.Node, len(value.Content))
	for i, child := range value.Content {
		copy.Content[i] = copyContainer(child)
	}
	copyComments(&copy, original)
	return &copy
}

func copyComments(target, source *yaml.Node) {
	if source.HeadComment != "" {
		target.HeadComment = source.HeadComment
	}
	if source.LineComment != "" {
		target.LineComment = source.LineComment
	}
	if source.FootComment != "" {
		target.FootComment = source.FootComment
	}
}
