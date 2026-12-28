package communitycatalog

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"time"
)

const testRelease = "catalog-0123456789abcdef0123456789abcdef01234567"

const testAction = `schema_version: 1
id: linux.health
description: Saúde Linux
effect: read
target: linux-fleet
command: [uptime]
`

const testRole = "tags: [linux]\naccess: read_only\n"

func testIndex(action, role string) catalogIndex {
	return catalogIndex{SchemaVersion: 1, Release: testRelease, Actions: []Entry{{
		ID: "linux.health", Version: "1.0.0", Description: "Saúde Linux", Effect: "read",
		Requirements: "Linux e uptime", Author: "Comunidade",
		ActionSHA256: fmt.Sprintf("%x", sha256.Sum256([]byte(action))),
		RoleSHA256:   fmt.Sprintf("%x", sha256.Sum256([]byte(role))),
	}}}
}

type catalogTestTransport func(*http.Request) (*http.Response, error)

func (transport catalogTestTransport) RoundTrip(request *http.Request) (*http.Response, error) {
	return transport(request)
}

// Redireciona todos os pedidos ao loopback, mantendo as URLs oficiais no Client.
func newCatalogTestClient(t *testing.T, handler http.HandlerFunc) *Client {
	t.Helper()
	server := httptest.NewServer(handler)
	t.Cleanup(server.Close)
	local, err := url.Parse(server.URL)
	if err != nil {
		t.Fatal(err)
	}
	client := NewClient()
	client.http.Transport = catalogTestTransport(func(request *http.Request) (*http.Response, error) {
		proxyRequest := request.Clone(request.Context())
		proxyRequest.Host = request.URL.Host
		proxyRequest.URL.Scheme = local.Scheme
		proxyRequest.URL.Host = local.Host
		return server.Client().Transport.RoundTrip(proxyRequest)
	})
	return client
}

func TestCatalogListAndShowUsePinnedRelease(t *testing.T) {
	index := testIndex(testAction, testRole)
	other := index.Actions[0]
	other.ID = "openshift.node_usage"
	index.Actions = []Entry{other, index.Actions[0]}
	pinned := catalogReleasePath + "download/" + testRelease + "/"
	client := newCatalogTestClient(t, func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.Host == "github.com" && r.URL.Path == catalogReleasePath+"latest/download/index.json":
			if r.Header.Get("Cache-Control") != "no-cache" {
				t.Error("a URL latest deve pedir revalidação")
			}
			http.Redirect(w, r, pinned+"index.json", http.StatusFound)
		case r.Host == "github.com" && r.URL.Path == pinned+"index.json":
			http.Redirect(w, r, "https://release-assets.githubusercontent.com/index.json?sig=test", http.StatusFound)
		case r.Host == "release-assets.githubusercontent.com" && r.URL.Path == "/index.json":
			_ = json.NewEncoder(w).Encode(index)
		case r.Host == "github.com" && r.URL.Path == pinned+"linux.health.yaml":
			if r.Header.Get("Cache-Control") != "" {
				t.Error("assets imutáveis podem ser servidos pelo cache HTTP")
			}
			_, _ = io.WriteString(w, testAction)
		case r.Host == "github.com" && r.URL.Path == pinned+"linux.health.role.yaml":
			_, _ = io.WriteString(w, testRole)
		case r.Host == "github.com" && r.URL.Path == pinned+"linux.health.changes.txt":
			_, _ = io.WriteString(w, "## 1.0.0\nAdiciona a primeira consulta de saúde.\n")
		default:
			t.Errorf("pedido inesperado: %s%s", r.Host, r.URL.Path)
			http.NotFound(w, r)
		}
	})

	entries, err := client.List(t.Context())
	if err != nil || len(entries) != 2 || entries[0] != index.Actions[1] || entries[1] != index.Actions[0] {
		t.Fatalf("catálogo = %+v, erro = %v", entries, err)
	}
	item, err := client.Show(t.Context(), "linux.health")
	if err != nil || item.Entry != entries[0] || item.Release != testRelease ||
		string(item.ActionYAML) != testAction || string(item.RoleYAML) != testRole ||
		item.Changes != "## 1.0.0\nAdiciona a primeira consulta de saúde." ||
		item.Definition.ID != "linux.health" || item.Definition.Effect != "read" {
		t.Fatalf("item = %+v, erro = %v", item, err)
	}
	if _, err := client.Show(t.Context(), "linux.absent"); err == nil || !strings.Contains(err.Error(), "não encontrada") {
		t.Fatalf("ID ausente no índice = %v", err)
	}
	if _, err := client.Show(t.Context(), "../linux.health"); err == nil || !strings.Contains(err.Error(), "ID de action inválido") {
		t.Fatalf("ID inválido = %v", err)
	}
}

func TestCatalogRejectsInvalidIndex(t *testing.T) {
	for _, tc := range []struct {
		name   string
		change func(*catalogIndex)
	}{
		{"schema futuro", func(index *catalogIndex) { index.SchemaVersion = 2 }},
		{"tag inválida", func(index *catalogIndex) { index.Release = "catalog-main" }},
		{"lista nula", func(index *catalogIndex) { index.Actions = nil }},
		{"ID inválido", func(index *catalogIndex) { index.Actions[0].ID = "linux.health/../outro" }},
		{"ID duplicado", func(index *catalogIndex) { index.Actions = append(index.Actions, index.Actions[0]) }},
		{"versão inválida", func(index *catalogIndex) { index.Actions[0].Version = "1.0" }},
		{"versão longa", func(index *catalogIndex) { index.Actions[0].Version = "1.0." + strings.Repeat("1", maxVersionLength) }},
		{"efeito inválido", func(index *catalogIndex) { index.Actions[0].Effect = "read_only" }},
		{"hash ausente", func(index *catalogIndex) { index.Actions[0].RoleSHA256 = "" }},
		{"hash maiúsculo", func(index *catalogIndex) { index.Actions[0].ActionSHA256 = strings.Repeat("A", 64) }},
	} {
		t.Run(tc.name, func(t *testing.T) {
			index := testIndex(testAction, testRole)
			tc.change(&index)
			client := newCatalogTestClient(t, func(w http.ResponseWriter, _ *http.Request) {
				_ = json.NewEncoder(w).Encode(index)
			})
			if _, err := client.List(t.Context()); err == nil {
				t.Fatal("índice inválido foi aceito")
			}
		})
	}
}

func TestCatalogHistoryOptionalAndBounded(t *testing.T) {
	for _, tc := range []struct {
		name string
		body string
		want string
	}{
		{name: "publicação antiga"},
		{name: "texto inválido", body: "\xff", want: "UTF-8"},
		{name: "arquivo acima do limite", body: strings.Repeat("a", maxChangesBytes+1), want: "excede o limite"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			index := testIndex(testAction, testRole)
			pinned := catalogReleasePath + "download/" + testRelease + "/"
			client := newCatalogTestClient(t, func(w http.ResponseWriter, r *http.Request) {
				switch r.URL.Path {
				case catalogReleasePath + "latest/download/index.json":
					_ = json.NewEncoder(w).Encode(index)
				case pinned + "linux.health.yaml":
					_, _ = io.WriteString(w, testAction)
				case pinned + "linux.health.role.yaml":
					_, _ = io.WriteString(w, testRole)
				case pinned + "linux.health.changes.txt":
					if tc.body == "" {
						http.NotFound(w, r)
						return
					}
					_, _ = io.WriteString(w, tc.body)
				default:
					t.Errorf("pedido inesperado: %s", r.URL.Path)
					http.NotFound(w, r)
				}
			})
			item, err := client.Show(t.Context(), "linux.health")
			if tc.want == "" {
				if err != nil || item.Changes != "" || string(item.ActionYAML) != testAction {
					t.Fatalf("definição legada sem histórico indisponível: %v", err)
				}
			} else if err == nil || !strings.Contains(err.Error(), tc.want) {
				t.Fatalf("histórico inválido: %v", err)
			}
		})
	}
}

func TestCatalogShowChecksBothAssetsAndDefinition(t *testing.T) {
	for _, tc := range []struct {
		name              string
		action            string
		role              string
		want              string
		hashesFromFixture bool
	}{
		{"checksum da definição", testAction + "# alteração\n", testRole, "checksum SHA-256 divergente para definição", true},
		{"checksum do vínculo", testAction, testRole + "# alteração\n", "checksum SHA-256 divergente para exemplo", true},
		{"YAML inválido", testAction + "campo_desconhecido: 1\n", testRole, "definição de \"linux.health\" inválida", false},
		{"ID divergente", strings.Replace(testAction, "linux.health", "linux.outro", 1), testRole, "não corresponde", false},
		{"descrição divergente", strings.Replace(testAction, "Saúde Linux", "Outra", 1), testRole, "não corresponde", false},
		{"efeito divergente", strings.Replace(testAction, "effect: read", "effect: write", 1), testRole, "não corresponde", false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			index := testIndex(tc.action, tc.role)
			if tc.hashesFromFixture {
				index = testIndex(testAction, testRole)
			}
			client := newCatalogTestClient(t, func(w http.ResponseWriter, r *http.Request) {
				switch {
				case strings.HasSuffix(r.URL.Path, "/index.json"):
					_ = json.NewEncoder(w).Encode(index)
				case strings.HasSuffix(r.URL.Path, "/linux.health.yaml"):
					_, _ = io.WriteString(w, tc.action)
				case strings.HasSuffix(r.URL.Path, "/linux.health.role.yaml"):
					_, _ = io.WriteString(w, tc.role)
				default:
					http.NotFound(w, r)
				}
			})
			if item, err := client.Show(t.Context(), "linux.health"); err == nil ||
				!strings.Contains(err.Error(), tc.want) || item.Entry.ID != "" {
				t.Fatalf("item = %+v, erro = %v; esperava %q", item, err, tc.want)
			}
		})
	}
}

func TestCatalogDownloadRejectsUntrustedRedirect(t *testing.T) {
	for _, next := range []string{
		"https://github.com.evil.example/alexeiev/sshcontrol-mcp/releases/latest/download/index.json",
		"http://release-assets.githubusercontent.com/index.json",
		"https://release-assets.githubusercontent.com:8443/index.json",
		"https://usuario@release-assets.githubusercontent.com/index.json",
		"https://github.com/other/catalog/releases/latest/download/index.json",
	} {
		t.Run(next, func(t *testing.T) {
			client := newCatalogTestClient(t, func(w http.ResponseWriter, r *http.Request) {
				if r.Host != "github.com" || r.URL.Path != catalogReleasePath+"latest/download/index.json" {
					t.Errorf("seguiu redirecionamento inesperado: %s%s", r.Host, r.URL.Path)
				}
				http.Redirect(w, r, next+"?assinatura=exemplo", http.StatusFound)
			})
			if _, err := client.List(t.Context()); err == nil ||
				!strings.Contains(err.Error(), "fora da origem permitida") || strings.Contains(err.Error(), "assinatura=") {
				t.Fatalf("redirecionamento fora da origem: %v", err)
			}
		})
	}
}

func TestCatalogDownloadLimitsAndFailures(t *testing.T) {
	t.Run("índice acima do limite", func(t *testing.T) {
		client := newCatalogTestClient(t, func(w http.ResponseWriter, _ *http.Request) {
			_, _ = io.WriteString(w, strings.Repeat("x", maxIndexBytes+1))
		})
		if _, err := client.List(t.Context()); err == nil || !strings.Contains(err.Error(), "excede o limite") {
			t.Fatalf("índice acima do limite = %v", err)
		}
	})
	t.Run("asset acima do limite", func(t *testing.T) {
		client := newCatalogTestClient(t, func(w http.ResponseWriter, r *http.Request) {
			if strings.HasSuffix(r.URL.Path, "/index.json") {
				_ = json.NewEncoder(w).Encode(testIndex(testAction, testRole))
				return
			}
			w.Header().Set("Content-Length", fmt.Sprint(maxAssetBytes+1))
			w.WriteHeader(http.StatusOK)
		})
		if _, err := client.Show(t.Context(), "linux.health"); err == nil || !strings.Contains(err.Error(), "excede o limite") {
			t.Fatalf("asset acima do limite = %v", err)
		}
	})
	t.Run("origem indisponível", func(t *testing.T) {
		client := newCatalogTestClient(t, func(w http.ResponseWriter, _ *http.Request) {
			w.WriteHeader(http.StatusServiceUnavailable)
		})
		if _, err := client.List(t.Context()); err == nil || !strings.Contains(err.Error(), "HTTP 503") {
			t.Fatalf("erro HTTP = %v", err)
		}
	})
	t.Run("prazo da chamada", func(t *testing.T) {
		client := newCatalogTestClient(t, func(w http.ResponseWriter, r *http.Request) {
			w.WriteHeader(http.StatusOK)
			w.(http.Flusher).Flush()
			<-r.Context().Done()
		})
		ctx, cancel := context.WithTimeout(t.Context(), 100*time.Millisecond)
		defer cancel()
		if _, err := client.List(ctx); !errors.Is(err, context.DeadlineExceeded) {
			t.Fatalf("erro = %v; esperava prazo esgotado", err)
		}
	})
}
