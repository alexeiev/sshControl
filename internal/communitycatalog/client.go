// Package communitycatalog lê releases do catálogo público de actions do sc.
package communitycatalog

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"regexp"
	"slices"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/alexeiev/sshControl/internal/actions"
)

const (
	catalogReleaseURL  = "https://github.com/alexeiev/sshcontrol-mcp/releases"
	catalogIndexURL    = catalogReleaseURL + "/latest/download/index.json"
	catalogReleasePath = "/alexeiev/sshcontrol-mcp/releases/"
	maxIndexBytes      = 1 << 20
	maxAssetBytes      = 1 << 20
	maxChangesBytes    = 32 << 10
	maxVersionLength   = 170
	catalogTimeout     = 15 * time.Second
)

var (
	errAssetNotFound = errors.New("HTTP 404")
	releasePattern   = regexp.MustCompile(`^catalog-[0-9a-f]{40}$`)
	idPattern        = regexp.MustCompile(`^[a-z][a-z0-9_]{0,31}\.[a-z][a-z0-9_]{0,31}$`)
	versionPattern   = regexp.MustCompile(`^(0|[1-9][0-9]*)\.(0|[1-9][0-9]*)\.(0|[1-9][0-9]*)$`)
	checksumPattern  = regexp.MustCompile(`^[0-9a-f]{64}$`)
)

type Entry struct {
	ID           string `json:"id"`
	Version      string `json:"version"`
	Description  string `json:"description"`
	Effect       string `json:"effect"`
	Requirements string `json:"requirements"`
	Author       string `json:"author"`
	ActionSHA256 string `json:"action_sha256"`
	RoleSHA256   string `json:"role_sha256"`
}

// Item contém a definição validada e o vínculo fictício da mesma release.
type Item struct {
	Entry      Entry
	Release    string
	ActionYAML []byte
	RoleYAML   []byte
	Changes    string
	Definition actions.Definition
}

type catalogIndex struct {
	SchemaVersion int     `json:"schema_version"`
	Release       string  `json:"release"`
	Actions       []Entry `json:"actions"`
}

type Client struct {
	http     *http.Client
	cacheDir func() (string, error)
	now      func() time.Time
}

func NewClient() *Client {
	return &Client{
		http:     &http.Client{Timeout: catalogTimeout, CheckRedirect: checkRedirect},
		cacheDir: os.UserCacheDir,
		now:      time.Now,
	}
}

// List lê o índice oficial e retorna as entradas em ordem de ID.
func (c *Client) List(ctx context.Context) ([]Entry, error) {
	index, err := c.readIndex(ctx)
	if err != nil {
		return nil, err
	}
	return index.Actions, nil
}

// Show lê uma action e o exemplo de vínculo da release indicada no índice.
func (c *Client) Show(ctx context.Context, id string) (Item, error) {
	if !idPattern.MatchString(id) {
		return Item{}, fmt.Errorf("ID de action inválido %q", id)
	}
	ctx, cancel := context.WithTimeout(ctx, catalogTimeout)
	defer cancel()
	index, err := c.readIndex(ctx)
	if err != nil {
		return Item{}, err
	}
	i, ok := slices.BinarySearchFunc(index.Actions, id, func(entry Entry, id string) int {
		return strings.Compare(entry.ID, id)
	})
	if !ok {
		return Item{}, fmt.Errorf("action %q não encontrada no catálogo público", id)
	}
	return c.readItem(ctx, index.Release, index.Actions[i])
}

func (c *Client) readIndex(ctx context.Context) (catalogIndex, error) {
	return c.readIndexAt(ctx, catalogIndexURL)
}

func (c *Client) readIndexAt(ctx context.Context, address string) (catalogIndex, error) {
	const label = "índice do catálogo"
	data, err := c.download(ctx, address, label, maxIndexBytes)
	if err != nil {
		return catalogIndex{}, err
	}
	decoder := json.NewDecoder(bytes.NewReader(data))
	decoder.DisallowUnknownFields()
	var index catalogIndex
	if err := decoder.Decode(&index); err != nil {
		return catalogIndex{}, fmt.Errorf("índice do catálogo inválido: %w", err)
	}
	if err := decoder.Decode(new(json.RawMessage)); !errors.Is(err, io.EOF) {
		return catalogIndex{}, errors.New("o índice do catálogo deve conter um único documento JSON")
	}
	return validateIndex(index)
}

func validateIndex(index catalogIndex) (catalogIndex, error) {
	if index.SchemaVersion != 1 || !releasePattern.MatchString(index.Release) || index.Actions == nil {
		return catalogIndex{}, errors.New("o índice do catálogo exige schema_version 1, release válida e lista de actions")
	}
	slices.SortFunc(index.Actions, func(a, b Entry) int { return strings.Compare(a.ID, b.ID) })
	for i, entry := range index.Actions {
		if !idPattern.MatchString(entry.ID) || len(entry.Version) > maxVersionLength || !versionPattern.MatchString(entry.Version) ||
			(entry.Effect != "read" && entry.Effect != "write") ||
			strings.TrimSpace(entry.Description) == "" || strings.TrimSpace(entry.Requirements) == "" || strings.TrimSpace(entry.Author) == "" ||
			!checksumPattern.MatchString(entry.ActionSHA256) || !checksumPattern.MatchString(entry.RoleSHA256) {
			return catalogIndex{}, fmt.Errorf("metadados inválidos no índice para a action %q", entry.ID)
		}
		if i > 0 && index.Actions[i-1].ID == entry.ID {
			return catalogIndex{}, fmt.Errorf("ID %q duplicado no índice do catálogo", entry.ID)
		}
	}
	return index, nil
}

func (c *Client) readItem(ctx context.Context, release string, entry Entry) (Item, error) {
	base := catalogReleaseURL + "/download/" + release + "/" + entry.ID
	action, err := c.downloadAsset(ctx, base+".yaml", "definição da action", entry.ActionSHA256)
	if err != nil {
		return Item{}, err
	}
	definition, err := actions.ReadDefinition(bytes.NewReader(action))
	if err != nil {
		return Item{}, fmt.Errorf("definição de %q inválida: %w", entry.ID, err)
	}
	if definition.ID != entry.ID || definition.Description != entry.Description || definition.Effect != entry.Effect {
		return Item{}, fmt.Errorf("a definição de %q não corresponde ao ID, à descrição ou ao efeito do índice", entry.ID)
	}
	role, err := c.downloadAsset(ctx, base+".role.yaml", "exemplo de vínculo", entry.RoleSHA256)
	if err != nil {
		return Item{}, err
	}
	changes, err := c.download(ctx, base+".changes.txt", "histórico da action", maxChangesBytes)
	if err != nil && !errors.Is(err, errAssetNotFound) {
		return Item{}, err
	}
	if len(changes) != 0 && !utf8.Valid(changes) {
		return Item{}, fmt.Errorf("histórico de %q inválido: esperado texto UTF-8", entry.ID)
	}
	return Item{Entry: entry, Release: release, ActionYAML: action, RoleYAML: role, Changes: strings.TrimSpace(string(changes)), Definition: definition}, nil
}

func (c *Client) downloadAsset(ctx context.Context, address, label, checksum string) ([]byte, error) {
	data, err := c.download(ctx, address, label, maxAssetBytes)
	if err != nil {
		return nil, err
	}
	sum := sha256.Sum256(data)
	if hex.EncodeToString(sum[:]) != checksum {
		return nil, fmt.Errorf("checksum SHA-256 divergente para %s", label)
	}
	return data, nil
}

func (c *Client) download(ctx context.Context, address, label string, limit int64) ([]byte, error) {
	request, err := http.NewRequestWithContext(ctx, http.MethodGet, address, nil)
	if err != nil {
		return nil, err
	}
	if address == catalogIndexURL {
		request.Header.Set("Cache-Control", "no-cache")
	}
	response, err := c.http.Do(request)
	if err != nil {
		var requestErr *url.Error
		if errors.As(err, &requestErr) {
			// A URL de download de um asset pode conter parâmetros assinados.
			err = requestErr.Err
		}
		return nil, fmt.Errorf("erro ao baixar %s: %w", label, err)
	}
	defer func() { _ = response.Body.Close() }()
	if response.StatusCode == http.StatusNotFound {
		return nil, fmt.Errorf("erro ao baixar %s: %w", label, errAssetNotFound)
	}
	if response.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("erro ao baixar %s: HTTP %d", label, response.StatusCode)
	}
	if response.ContentLength > limit {
		return nil, fmt.Errorf("%s excede o limite de %d bytes", label, limit)
	}
	data, err := io.ReadAll(io.LimitReader(response.Body, limit+1))
	if err != nil {
		return nil, fmt.Errorf("erro ao ler %s: %w", label, err)
	}
	if int64(len(data)) > limit {
		return nil, fmt.Errorf("%s excede o limite de %d bytes", label, limit)
	}
	return data, nil
}

func checkRedirect(request *http.Request, via []*http.Request) error {
	if len(via) >= 5 {
		return errors.New("muitos redirecionamentos no catálogo")
	}
	destination := request.URL
	if destination.Scheme == "https" && destination.User == nil && (destination.Port() == "" || destination.Port() == "443") {
		switch strings.ToLower(destination.Hostname()) {
		case "github.com":
			if strings.HasPrefix(destination.Path, catalogReleasePath) {
				return nil
			}
		case "release-assets.githubusercontent.com":
			return nil
		}
	}
	return errors.New("redirecionamento do catálogo para fora da origem permitida")
}
