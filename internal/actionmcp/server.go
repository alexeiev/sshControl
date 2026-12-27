package actionmcp

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync"

	"github.com/alexeiev/sshControl/config"
	"github.com/alexeiev/sshControl/internal/actions"
	"github.com/modelcontextprotocol/go-sdk/mcp"
	"golang.org/x/time/rate"
)

const (
	maxConcurrentCalls = 4
	callsPerSecond     = 4
	callBurst          = 8
)

var errDisabled = errors.New("MCP desabilitado no perfil. Habilite config.mcp.enabled e reconecte")

type profile struct {
	dir         string
	diagnostics io.Writer

	mu       sync.Mutex
	disabled bool
}

// NewServer publica as revisões aprovadas no perfil ao iniciar esta instância.
func NewServer(serverCtx context.Context, profileDir, version string, diagnostics io.Writer, run actions.SSHRunner) (*mcp.Server, error) {
	if diagnostics == nil {
		diagnostics = io.Discard
	}
	dir, err := filepath.Abs(profileDir)
	if err != nil {
		return nil, errors.New("não foi possível localizar o perfil para o MCP")
	}
	state := &profile{dir: dir, diagnostics: diagnostics}
	published, err := state.readApproved("", nil)
	if err != nil {
		return nil, err
	}

	server := mcp.NewServer(&mcp.Implementation{Name: "sshControl", Version: version}, &mcp.ServerOptions{
		Capabilities: &mcp.ServerCapabilities{Tools: &mcp.ToolCapabilities{}},
		// Uma página inclui todo o registro inicial. Assim, a filtragem das
		// revisões vigentes não expõe cursors de ferramentas removidas.
		PageSize: max(1, len(published)),
		SetCacheable: func(_ context.Context, _ mcp.Request, cache *mcp.Cacheable) {
			cache.TTLMs = 0
			cache.CacheScope = "private"
		},
	})
	limiter := rate.NewLimiter(callsPerSecond, callBurst)
	active := make(chan struct{}, maxConcurrentCalls)
	revisions := make(map[string]string, len(published))
	for name, resolved := range published {
		revisions[name] = resolved.Fingerprint
		server.AddTool(toolFor(resolved.Definition), func(ctx context.Context, req *mcp.CallToolRequest) (*mcp.CallToolResult, error) {
			id := resolved.Definition.ID
			if !limiter.Allow() {
				return toolError(id, "limite de chamadas MCP excedido")
			}
			select {
			case active <- struct{}{}:
				defer func() { <-active }()
			default:
				return toolError(id, "limite de chamadas MCP simultâneas excedido")
			}
			current, err := state.readApproved(name, revisions)
			if err != nil {
				return toolError(id, err.Error())
			}
			action, ok := current[name]
			if !ok {
				return toolError(id, "revisão da action indisponível. Confira a aprovação local e reconecte")
			}
			parameters, err := decodeArguments(req.Params.Arguments)
			if err != nil {
				return toolError(id, err.Error())
			}
			plan, err := action.Plan(parameters)
			if err != nil {
				return toolError(id, err.Error())
			}
			// O SDK cancela a requisição com o cliente, mas o contexto de Run
			// não chega ao handler stdio quando o processo recebe um sinal.
			executionCtx, cancel := context.WithCancel(ctx)
			defer cancel()
			stop := context.AfterFunc(serverCtx, cancel)
			defer stop()
			if serverCtx.Err() != nil {
				cancel()
			}
			return toolResult(actions.Execute(executionCtx, plan, run))
		})
	}

	server.AddReceivingMiddleware(func(next mcp.MethodHandler) mcp.MethodHandler {
		return func(ctx context.Context, method string, req mcp.Request) (mcp.Result, error) {
			result, err := next(ctx, method, req)
			list, isList := result.(*mcp.ListToolsResult)
			if err != nil || !isList {
				return result, err
			}
			current, err := state.readApproved("", revisions)
			if err != nil {
				return &mcp.ListToolsResult{Tools: []*mcp.Tool{}, Cacheable: list.Cacheable}, nil
			}
			list.Tools = slices.DeleteFunc(list.Tools, func(tool *mcp.Tool) bool {
				_, available := current[tool.Name]
				return !available
			})
			return list, nil
		}
	})
	return server, nil
}

// readApproved mantém a opção desligada para esta instância depois de observá-la.
// revisions == nil indica a inicialização. As outras leituras só aceitam o
// escopo e a impressão digital publicados na inicialização.
func (p *profile) readApproved(only string, revisions map[string]string) (map[string]actions.ResolvedAction, error) {
	p.mu.Lock()
	defer p.mu.Unlock()

	if p.disabled {
		return nil, errDisabled
	}
	cfg, err := config.LoadConfig(filepath.Join(p.dir, config.ConfigFileName))
	if err != nil {
		return nil, p.profileError("configuração do perfil MCP ausente ou inválida")
	}
	if cfg.SchemaVersion != config.CurrentSchemaVersion {
		return nil, p.profileError("perfil MCP precisa de migração. Execute sc -s no mesmo perfil")
	}
	if !cfg.Config.MCP.Enabled {
		p.disabled = true
		return nil, errDisabled
	}

	catalog, err := actions.Discover(p.dir)
	if err != nil {
		return nil, p.profileError("não foi possível ler o catálogo MCP")
	}
	if len(catalog.Warnings) != 0 {
		// Erros do decoder podem incluir valores do YAML local.
		_, _ = fmt.Fprintf(p.diagnostics, "MCP: %d problema(s) na leitura do catálogo de actions\n", len(catalog.Warnings))
	}
	approvals, err := actions.ReadApprovals(p.dir)
	if err != nil {
		return nil, p.profileError("não foi possível ler as aprovações MCP")
	}

	current := make(map[string]actions.ResolvedAction)
	for _, entry := range catalog.Entries {
		id := entry.Definition.ID
		name := "sc." + id
		if only != "" && only != name {
			continue
		}
		approval := approvals[id]
		if approval.Scope != "mcp" || revisions != nil && revisions[name] != approval.Fingerprint {
			continue
		}
		resolved, err := entry.Resolve(p.dir, cfg)
		if err != nil {
			_, _ = fmt.Fprintf(p.diagnostics, "MCP: vínculo indisponível para a action %s\n", id)
			continue
		}
		if approval.Allows(resolved, true) {
			current[name] = resolved
		}
	}
	return current, nil
}

func (p *profile) profileError(message string) error {
	_, _ = fmt.Fprintln(p.diagnostics, "MCP:", message)
	return errors.New(message)
}

func toolFor(def actions.Definition) *mcp.Tool {
	properties := make(map[string]any, len(def.Parameters))
	var required []string
	for name, parameter := range def.Parameters {
		schema := map[string]any{
			"type": parameter.Type, "description": parameter.Description,
			"minimum": parameter.Min, "maximum": parameter.Max,
		}
		if parameter.Default == nil {
			required = append(required, name)
		} else {
			schema["default"] = *parameter.Default
		}
		properties[name] = schema
	}
	input := map[string]any{"type": "object", "additionalProperties": false, "properties": properties}
	if len(required) > 0 {
		slices.Sort(required)
		input["required"] = required
	}
	description := def.Description
	if len(def.Examples) > 0 {
		description += "\n\nExemplos\n- " + strings.Join(def.Examples, "\n- ")
	}
	return &mcp.Tool{Name: "sc." + def.ID, Description: description, InputSchema: input}
}

func decodeArguments(raw json.RawMessage) (map[string]int, error) {
	if len(raw) == 0 {
		return nil, nil
	}
	decoder := json.NewDecoder(bytes.NewReader(raw))
	token, err := decoder.Token()
	if err != nil || token != json.Delim('{') {
		return nil, errors.New("os argumentos da action devem ser um objeto JSON")
	}
	parameters := make(map[string]int)
	for decoder.More() {
		token, err := decoder.Token()
		if err != nil {
			return nil, errors.New("objeto de argumentos inválido")
		}
		name := token.(string)
		if _, exists := parameters[name]; exists {
			return nil, fmt.Errorf("parâmetro %q repetido", name)
		}
		var value json.RawMessage
		if err := decoder.Decode(&value); err != nil {
			return nil, errors.New("valor de argumento inválido")
		}
		number, ok := jsonInteger(string(value))
		if !ok {
			return nil, fmt.Errorf("o parâmetro %q deve ser um inteiro", name)
		}
		parameters[name] = number
	}
	return parameters, nil
}

// jsonInteger recebe um valor já validado pelo decoder JSON. O esquema v1
// limita inteiros a 32 bits e permite notação decimal ou exponencial exata.
func jsonInteger(value string) (int, bool) {
	digits, negative := strings.CutPrefix(value, "-")
	if digits == "" || digits[0] < '0' || digits[0] > '9' {
		return 0, false
	}
	mantissa, exponent := digits, "0"
	if index := strings.IndexAny(digits, "eE"); index >= 0 {
		mantissa, exponent = digits[:index], digits[index+1:]
	}
	whole, fraction, _ := strings.Cut(mantissa, ".")
	digits = strings.TrimLeft(whole+fraction, "0")
	if digits == "" {
		return 0, true
	}
	significant := strings.TrimRight(digits, "0")
	scale := len(fraction) - (len(digits) - len(significant))
	shift, err := strconv.Atoi(exponent)
	if err != nil || shift < scale || shift > scale+10-len(significant) {
		return 0, false
	}
	integer := significant + strings.Repeat("0", shift-scale)
	if negative {
		integer = "-" + integer
	}
	number, err := strconv.ParseInt(integer, 10, 32)
	return int(number), err == nil
}

func toolError(id, message string) (*mcp.CallToolResult, error) {
	return toolResult(actions.Result{ActionID: id, Status: "error", Results: []actions.HostResult{}, Error: message})
}

func toolResult(result actions.Result) (*mcp.CallToolResult, error) {
	data, err := json.Marshal(result)
	if err != nil {
		return nil, err
	}
	return &mcp.CallToolResult{
		StructuredContent: result,
		Content:           []mcp.Content{&mcp.TextContent{Text: string(data)}},
		IsError:           result.Status == "error",
	}, nil
}
