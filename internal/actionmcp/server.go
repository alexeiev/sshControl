package actionmcp

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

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
var errDefinitionUnapproved = errors.New("a definição da action mudou e precisa de aprovação para MCP. Reaprove a revisão e reconecte este cliente")
var errDefinitionApproved = errors.New("a revisão aprovada para MCP ainda não foi publicada para esta conexão")

type approvedAction struct {
	actions.ResolvedAction
	definitionRevision [sha256.Size]byte
}

type profile struct {
	dir         string
	diagnostics *log.Logger

	mu       sync.Mutex
	disabled bool
}

// NewServer publica as revisões aprovadas no perfil ao iniciar esta instância.
func NewServer(serverCtx context.Context, profileDir, version, instance string, diagnostics *log.Logger, initialized func(), run actions.SSHRunner) (*mcp.Server, error) {
	if diagnostics == nil {
		diagnostics = log.New(io.Discard, "", 0)
	}
	dir, err := filepath.Abs(profileDir)
	if err != nil {
		return nil, errors.New("não foi possível localizar o perfil para o MCP")
	}
	dir, err = filepath.EvalSymlinks(dir)
	if err != nil {
		return nil, errors.New("não foi possível localizar o perfil para o MCP")
	}
	state := &profile{dir: dir, diagnostics: diagnostics}
	published, err := state.readApproved("", nil)
	if err != nil {
		return nil, err
	}

	markReady := sync.OnceFunc(func() {
		diagnostics.Print("cliente concluiu a negociação MCP")
		if initialized != nil {
			initialized()
		}
	})
	server := mcp.NewServer(&mcp.Implementation{Name: "sshControl", Version: version}, &mcp.ServerOptions{
		Capabilities:       &mcp.ServerCapabilities{Tools: &mcp.ToolCapabilities{}},
		InitializedHandler: func(context.Context, *mcp.InitializedRequest) { markReady() },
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
	revisions := make(map[string][sha256.Size]byte, len(published))
	for name, resolved := range published {
		revisions[name] = resolved.definitionRevision
		server.AddTool(toolFor(resolved.Definition), func(ctx context.Context, req *mcp.CallToolRequest) (*mcp.CallToolResult, error) {
			markReady()
			id := resolved.Definition.ID
			reject := func(reason, message string) (*mcp.CallToolResult, error) {
				diagnostics.Printf("action %q recusada (%s)", id, reason)
				return toolError(id, message)
			}
			if !limiter.Allow() {
				return reject("limite de chamadas", "limite de chamadas MCP excedido")
			}
			select {
			case active <- struct{}{}:
				defer func() { <-active }()
			default:
				return reject("limite de concorrência", "limite de chamadas MCP simultâneas excedido")
			}
			current, err := state.readApproved(name, revisions)
			if errors.Is(err, errDefinitionApproved) {
				return reject("revisão aprovada requer reconexão", approvedRevisionMessage(instance, req.ClientInfo()))
			}
			if err != nil {
				return reject("perfil ou revisão indisponível", err.Error())
			}
			action, ok := current[name]
			if !ok {
				return reject("vínculo ou aprovação indisponível", "action indisponível. Confira a definição e o vínculo e reaprove a action para MCP. Se a definição mudou, reconecte")
			}
			parameters, hosts, err := decodeArguments(req.Params.Arguments, hostFilterName(action.Definition))
			if err != nil {
				return reject("argumentos inválidos", err.Error())
			}
			plan, err := action.PlanForHosts(parameters, hosts)
			if err != nil {
				return reject("plano inválido", err.Error())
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
			start := time.Now()
			diagnostics.Printf("action %q iniciada", id)
			result := actions.Execute(executionCtx, plan, run)
			diagnostics.Printf("action %q concluída (%s, %d resultado(s), %d ms)", id, result.Status, len(result.Results), time.Since(start).Milliseconds())
			return toolResult(result)
		})
	}

	server.AddReceivingMiddleware(func(next mcp.MethodHandler) mcp.MethodHandler {
		return func(ctx context.Context, method string, req mcp.Request) (mcp.Result, error) {
			result, err := next(ctx, method, req)
			if err != nil {
				return result, err
			}
			// Clientes com versão por requisição podem omitir a notificação inicial.
			switch result.(type) {
			case *mcp.DiscoverResult, *mcp.ListToolsResult:
				markReady()
			}
			list, isList := result.(*mcp.ListToolsResult)
			if !isList {
				return result, err
			}
			current, err := state.readApproved("", revisions)
			if err != nil {
				diagnostics.Print("lista de ferramentas indisponível no perfil atual")
				return &mcp.ListToolsResult{Tools: []*mcp.Tool{}, Cacheable: list.Cacheable}, nil
			}
			list.Tools = slices.DeleteFunc(list.Tools, func(tool *mcp.Tool) bool {
				_, available := current[tool.Name]
				return !available
			})
			diagnostics.Printf("cliente consultou ferramentas (%d disponível(is))", len(list.Tools))
			return list, nil
		}
	})
	diagnostics.Printf("servidor configurado (%d ferramenta(s) publicada(s))", len(published))
	return server, nil
}

// readApproved mantém a opção desligada para esta instância depois de observá-la.
// revisions == nil indica a inicialização. As outras leituras exigem a mesma
// definição publicada e verificam a aprovação MCP para o plano atual.
func (p *profile) readApproved(only string, revisions map[string][sha256.Size]byte) (map[string]approvedAction, error) {
	p.mu.Lock()
	defer p.mu.Unlock()

	if p.disabled {
		return nil, errDisabled
	}
	dir, err := filepath.EvalSymlinks(p.dir)
	if err != nil || dir != p.dir {
		return nil, p.profileError("caminho do perfil MCP indisponível ou alterado. Reconecte")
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
		p.diagnostics.Printf("%d problema(s) na leitura do catálogo de actions", len(catalog.Warnings))
	}
	approvals, err := actions.ReadApprovals(p.dir)
	if err != nil {
		return nil, p.profileError("não foi possível ler as aprovações MCP")
	}

	current := make(map[string]approvedAction)
	var unavailable error
	for _, entry := range catalog.Entries {
		id := entry.Definition.ID
		name := "sc." + id
		if only != "" && only != name {
			continue
		}
		revision := entry.DefinitionRevision()
		if revisions != nil {
			published, exists := revisions[name]
			if !exists {
				continue
			}
			if revision != published {
				if only == "" {
					continue
				}
				unavailable = errDefinitionUnapproved
			}
		}
		approval := approvals[id]
		if approval.Scope != "mcp" {
			continue
		}
		resolved, err := entry.Resolve(p.dir, cfg)
		if err != nil {
			p.diagnostics.Printf("vínculo indisponível para a action %q", id)
			continue
		}
		// Confere também a raiz usada pelo Resolve caso ela tenha mudado
		// entre a primeira verificação e a leitura do vínculo.
		if resolved.ProfileDir() != p.dir {
			return nil, p.profileError("caminho do perfil MCP indisponível ou alterado. Reconecte")
		}
		if approval.Allows(resolved, true) {
			if unavailable != nil {
				return nil, errDefinitionApproved
			}
			current[name] = approvedAction{ResolvedAction: resolved, definitionRevision: revision}
		}
	}
	return current, unavailable
}

func approvedRevisionMessage(instance string, client *mcp.Implementation) string {
	identity := "instância sem rótulo"
	if instance != "" {
		identity = fmt.Sprintf("instância %q", instance)
	}
	identity += fmt.Sprintf(", PID %d", os.Getpid())
	if client != nil && client.Name != "" {
		identity += fmt.Sprintf(", cliente anunciado %.80q", client.Name)
	}
	return fmt.Sprintf("a aprovação MCP da revisão atual está válida. Para publicar a revisão, basta reconectar este cliente (%s)", identity)
}

func (p *profile) profileError(message string) error {
	p.diagnostics.Print(message)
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
	if filter := hostFilterName(def); filter != "" {
		properties[filter] = map[string]any{
			"type": "array", "minItems": 1, "uniqueItems": true,
			"items":       map[string]any{"type": "string", "minLength": 1},
			"description": "Aliases exatos e distintos dos alvos aprovados após exclusões. Omita para consultar todos os alvos do plano.",
		}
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

func hostFilterName(def actions.Definition) string {
	if def.Effect != "read" {
		return ""
	}
	if _, exists := def.Parameters["hosts"]; exists {
		return "_sc_hosts"
	}
	return "hosts"
}

func decodeArguments(raw json.RawMessage, hostFilter string) (map[string]int, []string, error) {
	if len(raw) == 0 {
		return nil, nil, nil
	}
	decoder := json.NewDecoder(bytes.NewReader(raw))
	token, err := decoder.Token()
	if err != nil || token != json.Delim('{') {
		return nil, nil, errors.New("os argumentos da action devem ser um objeto JSON")
	}
	parameters := make(map[string]int)
	var hosts []string
	for decoder.More() {
		token, err := decoder.Token()
		if err != nil {
			return nil, nil, errors.New("objeto de argumentos inválido")
		}
		name := token.(string)
		var value json.RawMessage
		if err := decoder.Decode(&value); err != nil {
			return nil, nil, errors.New("valor de argumento inválido")
		}
		if hostFilter != "" && name == hostFilter {
			if hosts != nil {
				return nil, nil, fmt.Errorf("parâmetro %q repetido", name)
			}
			var aliases []*string
			if err := json.Unmarshal(value, &aliases); err != nil || len(aliases) == 0 {
				return nil, nil, fmt.Errorf("o parâmetro %q deve ser uma lista não vazia de aliases", name)
			}
			hosts = make([]string, len(aliases))
			for i, alias := range aliases {
				if alias == nil || *alias == "" {
					return nil, nil, fmt.Errorf("o parâmetro %q deve conter aliases de texto não vazios", name)
				}
				hosts[i] = *alias
			}
			continue
		}
		if _, exists := parameters[name]; exists {
			return nil, nil, fmt.Errorf("parâmetro %q repetido", name)
		}
		number, ok := jsonInteger(string(value))
		if !ok {
			return nil, nil, fmt.Errorf("o parâmetro %q deve ser um inteiro", name)
		}
		parameters[name] = number
	}
	return parameters, hosts, nil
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
