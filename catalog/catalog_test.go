package catalog

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"reflect"
	"testing"

	"github.com/alexeiev/sshControl/internal/actions"
)

func TestCatalogFixtures(t *testing.T) {
	root, err := os.OpenRoot(".")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = root.Close() })
	entries, err := fs.ReadDir(root.FS(), ".")
	if err != nil {
		t.Fatal(err)
	}

	count := 0
	for _, entry := range entries {
		if !entry.IsDir() {
			continue
		}
		count++
		t.Run(entry.Name(), func(t *testing.T) {
			id := entry.Name()
			source := readCatalogFile(t, root, filepath.Join(id, "action.yaml"))
			definition, err := actions.ReadDefinition(bytes.NewReader(source))
			if err != nil {
				t.Fatal(err)
			}
			// A igualdade com o nome do diretório também garante a unicidade.
			if definition.ID != id {
				t.Fatalf("ID da action %q deve coincidir com o diretório %q", definition.ID, id)
			}
			readme := readCatalogFile(t, root, filepath.Join(id, "README.md"))
			if len(bytes.TrimSpace(readme)) == 0 {
				t.Fatal("README.md da action está vazio")
			}
			fixtures := filepath.Join(id, "fixtures")
			parameters, err := fixtureParameters(root, filepath.Join(fixtures, "parameters.json"))
			if err != nil {
				t.Fatal(err)
			}
			effective, err := definition.ResolveParameters(parameters)
			if err != nil {
				t.Fatal(err)
			}
			sample := readCatalogFile(t, root, filepath.Join(fixtures, "stdout.txt"))
			result := actions.EvaluateSample(id, definition.Output, effective, bytes.NewReader(sample))
			if result.Status != "ok" && result.Status != "partial" {
				t.Fatalf("a amostra principal deve produzir dados úteis: %+v", result.Results)
			}
			actual, err := json.MarshalIndent(result, "", "  ")
			if err != nil {
				t.Fatal(err)
			}
			expected := readCatalogFile(t, root, filepath.Join(fixtures, "expected.json"))
			if !reflect.DeepEqual(jsonValue(t, actual), jsonValue(t, expected)) {
				t.Fatalf("resultado da amostra diverge de expected.json\nObtido: %s\nEsperado: %s", actual, expected)
			}
		})
	}
	if count == 0 {
		t.Fatal("catálogo sem entradas")
	}
}

func TestCatalogOpenShiftMatchesSkill(t *testing.T) {
	const skillAssets = "../.agents/skills/sshcontrol/assets"
	copies := [][2]string{
		{"openshift.node_usage/action.yaml", skillAssets + "/openshift.node_usage.yaml"},
		{"openshift.node_usage/fixtures/stdout.txt", skillAssets + "/oc-top-nodes.txt"},
	}
	for _, pair := range copies {
		catalog, err := os.ReadFile(pair[0])
		if err != nil {
			t.Fatal(err)
		}
		asset, err := os.ReadFile(pair[1])
		if err != nil {
			t.Fatal(err)
		}
		if !bytes.Equal(catalog, asset) {
			t.Errorf("%s diverge do exemplo distribuído na skill em %s", pair[0], pair[1])
		}
	}
}

func readCatalogFile(t *testing.T, root *os.Root, path string) []byte {
	t.Helper()
	data, err := root.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return data
}

func fixtureParameters(root *os.Root, path string) (map[string]int, error) {
	data, err := root.ReadFile(path)
	if errors.Is(err, fs.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	decoder := json.NewDecoder(bytes.NewReader(data))
	first, err := decoder.Token()
	if err != nil || first != json.Delim('{') || !json.Valid(data) {
		return nil, fmt.Errorf("%s deve conter um objeto JSON", path)
	}
	parameters := make(map[string]int)
	for decoder.More() {
		token, err := decoder.Token()
		if err != nil {
			return nil, fmt.Errorf("%s: %w", path, err)
		}
		name := token.(string)
		if _, exists := parameters[name]; exists {
			return nil, fmt.Errorf("%s: parâmetro %q repetido", path, name)
		}
		var value *int
		if err := decoder.Decode(&value); err != nil || value == nil {
			return nil, fmt.Errorf("%s: o parâmetro %q deve ser um inteiro", path, name)
		}
		parameters[name] = *value
	}
	return parameters, nil
}

func jsonValue(t *testing.T, data []byte) any {
	t.Helper()
	if !json.Valid(data) {
		t.Fatalf("JSON de resultado inválido: %s", data)
	}
	var value any
	decoder := json.NewDecoder(bytes.NewReader(data))
	decoder.UseNumber()
	if err := decoder.Decode(&value); err != nil {
		t.Fatal(err)
	}
	return value
}
