package actionmcp

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"log"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/alexeiev/sshControl/config"
	"github.com/alexeiev/sshControl/internal/actions"
	"github.com/modelcontextprotocol/go-sdk/mcp"
)

const configTemplate = `schema_version: 1
config:
  mcp: {enabled: %t}
  default_user: deploy
  users:
    - {name: deploy, ssh_keys: [deploy.key]}
hosts:
  - {name: alpha, host: a.example.org}
  - {name: beta, host: b.example.org}
`

const sampleAction = `schema_version: 1
id: linux.health
description: Mostra a carga média
examples: ["Verifique a saúde dos hosts"]
target: fleet
parameters:
  units: {description: Unidade, type: integer, min: 1, max: 10, default: 3}
  limit: {description: Limite, type: integer, min: 1, max: 10}
command: ["uptime", {parameter: units, flag: "--units"}, {parameter: limit, flag: "--limit"}]
`

func writeFile(t *testing.T, dir, name, data string) {
	t.Helper()
	if err := os.WriteFile(filepath.Join(dir, name), []byte(data), 0600); err != nil {
		t.Fatal(err)
	}
}

func createProfile(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	for _, name := range []string{"mcp", "mcp_roles"} {
		if err := os.Mkdir(filepath.Join(dir, name), 0700); err != nil {
			t.Fatal(err)
		}
	}
	writeFile(t, dir, "config.yaml", fmt.Sprintf(configTemplate, true))
	writeFile(t, dir, "mcp/linux.yaml", sampleAction)
	writeFile(t, dir, "mcp_roles/fleet.yaml", "host: alpha\n")
	return dir
}

func approve(t *testing.T, dir, id string, mcpScope bool) {
	t.Helper()
	cfg, err := config.LoadConfig(filepath.Join(dir, "config.yaml"))
	if err != nil {
		t.Fatal(err)
	}
	catalog, err := actions.Discover(dir)
	if err != nil {
		t.Fatal(err)
	}
	entry, err := catalog.Find(id)
	if err != nil {
		t.Fatal(err)
	}
	resolved, err := entry.Resolve(dir, cfg)
	if err != nil {
		t.Fatal(err)
	}
	if err := actions.Enable(dir, resolved, mcpScope); err != nil {
		t.Fatal(err)
	}
}

func connect(t *testing.T, dir string, diagnostics io.Writer, run actions.SSHRunner) *mcp.ClientSession {
	t.Helper()
	return connectWithContext(t, t.Context(), dir, "", diagnostics, run)
}

func connectWithContext(t *testing.T, serverCtx context.Context, dir, instance string, diagnostics io.Writer, run actions.SSHRunner) *mcp.ClientSession {
	t.Helper()
	var logger *log.Logger
	if diagnostics != nil {
		logger = log.New(diagnostics, "", 0)
	}
	server, err := NewServer(serverCtx, dir, "teste", instance, logger, nil, run)
	if err != nil {
		t.Fatal(err)
	}
	clientSide, serverSide := mcp.NewInMemoryTransports()
	serverSession, err := server.Connect(t.Context(), serverSide, nil)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = serverSession.Close() })
	client := mcp.NewClient(&mcp.Implementation{Name: "teste", Version: "1"}, nil)
	session, err := client.Connect(t.Context(), clientSide, nil)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = session.Close() })
	return session
}

func tools(t *testing.T, session *mcp.ClientSession) []*mcp.Tool {
	t.Helper()
	res, err := session.ListTools(t.Context(), nil)
	if err != nil {
		t.Fatal(err)
	}
	return res.Tools
}

func call(t *testing.T, session *mcp.ClientSession, name string, args any) *mcp.CallToolResult {
	t.Helper()
	res, err := session.CallTool(t.Context(), &mcp.CallToolParams{Name: name, Arguments: args})
	if err != nil {
		t.Fatal(err)
	}
	return res
}

func TestMCPDesabilitadoAntesDeVarrerCatalogo(t *testing.T) {
	dir := t.TempDir()
	writeFile(t, dir, "config.yaml", fmt.Sprintf(configTemplate, false))
	writeFile(t, dir, "mcp", "arquivo no lugar do catálogo")
	if _, err := NewServer(t.Context(), dir, "teste", "", nil, nil, nil); err != errDisabled {
		t.Fatalf("erro inesperado: %v", err)
	}
}

func TestMCPPublicaSomenteAprovacoesValidas(t *testing.T) {
	dir := createProfile(t)
	for _, id := range []string{"linux.cli", "linux.duplicate"} {
		writeFile(t, dir, "mcp/"+id+".yml", strings.Replace(sampleAction, "linux.health", id, 1))
		approve(t, dir, id, id != "linux.cli")
	}
	approve(t, dir, "linux.health", true)
	writeFile(t, dir, "mcp/duplicate.yaml", "id: linux.duplicate\n")
	writeFile(t, dir, "mcp/invalid.yaml", "id: linux.invalid\nsecret: marcador-confidencial\n")

	var diagnostics bytes.Buffer
	runs := make(chan []string, callBurst)
	session := connect(t, dir, &diagnostics,
		func(_ context.Context, target actions.Destination, args []string, out, _ io.Writer) (*int, error) {
			runs <- append([]string{target.Name}, args...)
			_, err := io.WriteString(out, "ativo\t\n\x1b")
			return new(0), err
		})
	list := tools(t, session)
	if len(list) != 1 || list[0].Name != "sc.linux.health" || !strings.Contains(list[0].Description, "Verifique a saúde") {
		t.Fatalf("lista inesperada: %+v", list)
	}
	got, err := json.Marshal(list[0].InputSchema)
	want := `{"additionalProperties":false,"properties":{"limit":{"description":"Limite","maximum":10,"minimum":1,"type":"integer"},"units":{"default":3,"description":"Unidade","maximum":10,"minimum":1,"type":"integer"}},"required":["limit"],"type":"object"}`
	if err != nil || string(got) != want {
		t.Fatalf("schema: %s (%v)", got, err)
	}
	if logs := diagnostics.String(); !strings.Contains(logs, "catálogo") || strings.Contains(logs, "marcador-confidencial") {
		t.Fatalf("diagnósticos inesperados: %q", logs)
	}

	result := call(t, session, "sc.linux.health", map[string]int{"limit": 4})
	if result.IsError || len(result.Content) != 1 {
		t.Fatalf("retorno inesperado: %+v", result)
	}
	jsonText := result.Content[0].(*mcp.TextContent).Text
	var output actions.Result
	if err := json.Unmarshal([]byte(jsonText), &output); err != nil || output.Status != "ok" || output.Results[0].Stdout != "ativo\t\n" {
		t.Fatalf("resultado inesperado: %s (%v)", jsonText, err)
	}
	if structured, err := json.Marshal(result.StructuredContent); err != nil || string(structured) == "null" {
		t.Fatalf("resultado estruturado ausente: %s (%v)", structured, err)
	}
	if got := <-runs; !reflect.DeepEqual(got, []string{"alpha", "uptime", "--units=3", "--limit=4"}) {
		t.Fatalf("argumentos inesperados: %v", got)
	}
	if result := call(t, session, "sc.linux.health", json.RawMessage(`{"limit":4.00,"units":20e-1}`)); result.IsError {
		t.Fatalf("representações inteiras exatas recusadas: %+v", result)
	}
	if got := <-runs; !reflect.DeepEqual(got, []string{"alpha", "uptime", "--units=2", "--limit=4"}) {
		t.Fatalf("argumentos normalizados inesperados: %v", got)
	}

	for _, args := range []any{
		map[string]int{"limit": 0}, map[string]int{"limit": 1, "host": 1}, map[string]int{},
		json.RawMessage(`{"limit":null}`), json.RawMessage(`{"limit":2,"limit":3}`),
		json.RawMessage(`{"limit":4.000000000000000001}`),
	} {
		if res := call(t, session, "sc.linux.health", args); !res.IsError {
			t.Errorf("argumentos inválidos aceitos: %v", args)
		}
	}
	if _, err := session.CallTool(t.Context(), &mcp.CallToolParams{Name: "sc.linux.cli"}); err == nil {
		t.Error("action não publicada deveria gerar erro de protocolo")
	}
	if len(runs) != 0 {
		t.Fatal("runner chamado com argumentos ou escopo inválidos")
	}
}

func TestMCPRevalidaDerivaRevogacaoEFlag(t *testing.T) {
	dir := createProfile(t)
	definition := strings.Replace(sampleAction, `"uptime",`, `"uptime", {binding: context, flag: "--context"},`, 1)
	writeFile(t, dir, "mcp/linux.yaml", definition)
	writeFile(t, dir, "mcp_roles/fleet.yaml", "host: alpha\nvalues: {context: antigo}\n")
	approve(t, dir, "linux.health", true)
	runs := make(chan []string, callBurst)
	run := func(_ context.Context, target actions.Destination, args []string, _, _ io.Writer) (*int, error) {
		runs <- append([]string{target.Name}, args...)
		return new(0), nil
	}
	session := connect(t, dir, nil, run)
	before := tools(t, session)
	if len(before) != 1 {
		t.Fatal("definição inicial ausente")
	}

	args := map[string]int{"limit": 3}
	assertUnavailable := func(session *mcp.ClientSession) {
		t.Helper()
		if !call(t, session, "sc.linux.health", args).IsError || len(tools(t, session)) != 0 {
			t.Fatal("action indisponível foi aceita ou listada")
		}
	}
	writeFile(t, dir, "mcp_roles/fleet.yaml", "host: beta\nvalues: {context: novo}\n")
	assertUnavailable(session)
	if _, err := actions.Disable(dir, "linux.health"); err != nil {
		t.Fatal(err)
	}
	assertUnavailable(session)
	approve(t, dir, "linux.health", false)
	assertUnavailable(session)
	if len(runs) != 0 {
		t.Fatal("runner chamado sem aprovação MCP para o novo plano")
	}

	approve(t, dir, "linux.health", true)
	if result := call(t, session, "sc.linux.health", args); result.IsError {
		t.Fatalf("novo vínculo deve funcionar sem nova listagem: %+v", result)
	}
	select {
	case got := <-runs:
		want := []string{"beta", "uptime", "--context=novo", "--units=3", "--limit=3"}
		if !reflect.DeepEqual(got, want) {
			t.Fatalf("plano executado: %v, esperado: %v", got, want)
		}
	default:
		t.Fatal("runner não recebeu o novo plano")
	}
	if after := tools(t, session); !reflect.DeepEqual(before, after) {
		t.Fatalf("metadados da ferramenta mudaram: %+v", after)
	}

	writeFile(t, dir, "config.yaml", fmt.Sprintf(configTemplate, false))
	assertUnavailable(session)
	writeFile(t, dir, "config.yaml", fmt.Sprintf(configTemplate, true))
	assertUnavailable(session)
	if len(tools(t, connect(t, dir, nil, run))) != 1 || len(runs) != 0 {
		t.Fatal("religar o MCP só deve republicar após reconexão")
	}
}

func TestMCPRevalidaAcessoEListaDeHosts(t *testing.T) {
	dir := createProfile(t)
	const readID = "linux.health"
	const writeID = "linux.change"
	const rolePath = "mcp_roles/fleet.yaml"
	writeFile(t, dir, "mcp/linux.yaml", `schema_version: 1
id: linux.health
description: Consulta o estado
effect: read
target: fleet
command: ["uptime"]
`)
	writeFile(t, dir, "mcp/change.yaml", `schema_version: 1
id: linux.change
description: Altera estado no executor simulado
effect: write
target: fleet
command: ["fixture-write"]
`)
	const selection = "hosts: [alpha, beta]\nexclude: {hosts: [beta]}\n"
	writeFile(t, dir, rolePath, selection+"access: read_write\n")
	approve(t, dir, readID, true)
	approve(t, dir, writeID, true)

	runs := make(chan string, callBurst)
	session := connect(t, dir, nil, func(_ context.Context, target actions.Destination, args []string, _, _ io.Writer) (*int, error) {
		runs <- target.Name + ":" + strings.Join(args, " ")
		return new(0), nil
	})
	initial := tools(t, session)
	if len(initial) != 2 || initial[0].Name != "sc."+writeID || initial[1].Name != "sc."+readID {
		t.Fatalf("publicação inicial incompleta: %+v", initial)
	}

	writeFile(t, dir, rolePath, selection+"access: read_only\n")
	approve(t, dir, readID, true)
	listed := tools(t, session)
	if len(listed) != 1 || listed[0].Name != "sc."+readID {
		t.Fatalf("a role read_only deveria publicar somente a leitura: %+v", listed)
	}
	if result := call(t, session, initial[0].Name, nil); !result.IsError || len(runs) != 0 {
		t.Fatalf("a chamada em cache de escrita deveria falhar sem execução: %+v", result)
	}
	assertRead := func(host string) {
		t.Helper()
		if result := call(t, session, "sc."+readID, nil); result.IsError {
			t.Fatalf("consulta autorizada falhou: %+v", result)
		}
		if len(runs) != 1 {
			t.Fatalf("esperada uma execução no host %s, obtidas %d", host, len(runs))
		}
		if got := <-runs; got != host+":uptime" {
			t.Fatalf("plano executado: %s, esperado: %s:uptime", got, host)
		}
	}
	assertRead("alpha")

	writeFile(t, dir, rolePath, "hosts: [beta]\naccess: read_only\n")
	if result := call(t, session, "sc."+readID, nil); !result.IsError || len(runs) != 0 {
		t.Fatalf("a lista de hosts alterada precisa de reaprovação: %+v", result)
	}
	if listed := tools(t, session); len(listed) != 0 {
		t.Fatalf("a lista de hosts sem aprovação permaneceu publicada: %+v", listed)
	}
	approve(t, dir, readID, true)
	assertRead("beta")
}

func TestMCPDefinicaoMudadaENovaActionExigemReconexao(t *testing.T) {
	dir := createProfile(t)
	approve(t, dir, "linux.health", true)
	var runs atomic.Int32
	run := func(context.Context, actions.Destination, []string, io.Writer, io.Writer) (*int, error) {
		runs.Add(1)
		return new(0), nil
	}
	session := connectWithContext(t, t.Context(), dir, "editor-local", nil, run)
	args := map[string]int{"limit": 3}

	// Mesmo um comentário altera o digest da definição publicada.
	writeFile(t, dir, "mcp/linux.yaml", sampleAction+"# alteração de comentário\n")
	for _, cliOnly := range []bool{false, true} {
		if cliOnly {
			approve(t, dir, "linux.health", false)
		}
		result := call(t, session, "sc.linux.health", args)
		if !result.IsError || !strings.Contains(result.Content[0].(*mcp.TextContent).Text, "Reaprove a revisão") {
			t.Fatalf("revisão sem aprovação MCP deveria exigir reaprovação: %+v", result)
		}
	}
	approve(t, dir, "linux.health", true)
	writeFile(t, dir, "mcp/new.yaml", strings.Replace(sampleAction, "linux.health", "linux.new", 1))
	approve(t, dir, "linux.new", true)

	result := call(t, session, "sc.linux.health", args)
	message := result.Content[0].(*mcp.TextContent).Text
	for _, want := range []string{"aprovação MCP da revisão atual está válida", "basta reconectar este cliente", "editor-local", fmt.Sprintf("PID %d", os.Getpid()), "cliente anunciado"} {
		if !result.IsError || !strings.Contains(message, want) {
			t.Fatalf("mensagem sem %q: %s", want, message)
		}
	}
	if _, err := session.CallTool(t.Context(), &mcp.CallToolParams{Name: "sc.linux.new", Arguments: args}); err == nil {
		t.Fatal("action nova foi registrada antes da reconexão")
	}
	if len(tools(t, session)) != 0 || runs.Load() != 0 {
		t.Fatal("definição nova ou modificada foi listada ou executada")
	}

	reconnected := connect(t, dir, nil, run)
	if len(tools(t, reconnected)) != 2 || call(t, reconnected, "sc.linux.health", args).IsError || runs.Load() != 1 {
		t.Fatal("nova sessão deveria listar e executar as novas revisões")
	}
}

func TestMCPBloqueiaRedirecionamentoDoPerfil(t *testing.T) {
	dir := createProfile(t)
	other := createProfile(t)
	approve(t, dir, "linux.health", true)
	approve(t, other, "linux.health", true)
	var runs atomic.Int32
	run := func(context.Context, actions.Destination, []string, io.Writer, io.Writer) (*int, error) {
		runs.Add(1)
		return new(0), nil
	}
	session := connect(t, dir, nil, run)
	if err := os.Rename(dir, filepath.Join(t.TempDir(), "original")); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(other, dir); err != nil {
		t.Fatal(err)
	}
	result := call(t, session, "sc.linux.health", map[string]int{"limit": 3})
	if !result.IsError || len(tools(t, session)) != 0 || runs.Load() != 0 {
		t.Fatal("sessão aceitou aprovação de outro perfil com a mesma definição")
	}
}

func TestMCPCancelaELimitaChamadasConcorrentes(t *testing.T) {
	dir := createProfile(t)
	approve(t, dir, "linux.health", true)
	started := make(chan struct{}, callBurst)
	stopped := make(chan struct{}, callBurst)
	session := connect(t, dir, nil,
		func(ctx context.Context, _ actions.Destination, _ []string, _, _ io.Writer) (*int, error) {
			started <- struct{}{}
			<-ctx.Done()
			stopped <- struct{}{}
			return nil, ctx.Err()
		})
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()

	for range maxConcurrentCalls {
		go func() {
			_, _ = session.CallTool(ctx, &mcp.CallToolParams{Name: "sc.linux.health", Arguments: map[string]int{"limit": 2}})
		}()
	}
	deadline := time.After(5 * time.Second)
	for range maxConcurrentCalls {
		select {
		case <-started:
		case <-deadline:
			t.Fatal("runner não iniciou")
		}
	}
	extraCtx, extraCancel := context.WithTimeout(t.Context(), time.Second)
	defer extraCancel()
	extra, err := session.CallTool(extraCtx, &mcp.CallToolParams{Name: "sc.linux.health", Arguments: map[string]int{"limit": 2}})
	if err != nil || !extra.IsError || len(started) != 0 {
		t.Fatalf("limite de concorrência: %+v (%v)", extra, err)
	}
	cancel()
	for range maxConcurrentCalls {
		select {
		case <-stopped:
		case <-deadline:
			t.Fatal("cancelamento não chegou ao runner")
		}
	}
}

func TestMCPCancelaExecucaoAoEncerrarServidor(t *testing.T) {
	dir := createProfile(t)
	approve(t, dir, "linux.health", true)
	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()
	serverCtx, stop := context.WithCancel(ctx)
	defer stop()
	started := make(chan struct{})
	stopped := make(chan struct{})
	session := connectWithContext(t, serverCtx, dir, "", nil,
		func(ctx context.Context, _ actions.Destination, _ []string, _, _ io.Writer) (*int, error) {
			close(started)
			<-ctx.Done()
			close(stopped)
			return nil, ctx.Err()
		})
	go func() {
		_, _ = session.CallTool(ctx, &mcp.CallToolParams{Name: "sc.linux.health", Arguments: map[string]int{"limit": 2}})
	}()
	select {
	case <-started:
	case <-ctx.Done():
		t.Fatal("runner não iniciou")
	}
	stop()
	select {
	case <-stopped:
	case <-ctx.Done():
		t.Fatal("encerramento do servidor não cancelou o runner")
	}
}

func TestMCPResultadoParcialEEstadoInvalido(t *testing.T) {
	dir := createProfile(t)
	cfg := strings.ReplaceAll(fmt.Sprintf(configTemplate, true), ".example.org}", ".example.org, tags: [fleet]}")
	writeFile(t, dir, "config.yaml", cfg)
	writeFile(t, dir, "mcp_roles/fleet.yaml", "tags: [fleet]\n")
	writeFile(t, dir, "mcp/linux.yaml", `schema_version: 1
id: linux.health
description: Mostra a carga média
target: fleet
command: ["uptime"]
`)
	approve(t, dir, "linux.health", true)
	var runs atomic.Int32
	session := connect(t, dir, nil,
		func(_ context.Context, target actions.Destination, _ []string, out, _ io.Writer) (*int, error) {
			runs.Add(1)
			if target.Name == "beta" {
				return new(1), nil
			}
			_, err := io.WriteString(out, "ativo")
			return new(0), err
		})
	list := tools(t, session)
	if len(list) != 1 {
		t.Fatalf("lista inesperada: %+v", list)
	}
	schema, err := json.Marshal(list[0].InputSchema)
	if err != nil || string(schema) != `{"additionalProperties":false,"properties":{},"type":"object"}` {
		t.Fatalf("schema sem parâmetros incorreto: %s (%v)", schema, err)
	}

	result := call(t, session, "sc.linux.health", nil)
	jsonText := result.Content[0].(*mcp.TextContent).Text
	var output actions.Result
	if err := json.Unmarshal([]byte(jsonText), &output); err != nil || result.IsError || output.Status != "partial" || len(output.Results) != 2 {
		t.Fatalf("resultado parcial inesperado: %s (%v)", jsonText, err)
	}

	writeFile(t, dir, "mcp_roles/.approvals.yaml", "schema_version: 10\n")
	if len(tools(t, session)) != 0 || !call(t, session, "sc.linux.health", nil).IsError || runs.Load() != 2 {
		t.Fatal("estado de aprovações inválido aceitou uma chamada")
	}
}

func TestMCPDevolveMesmosDestaquesDaAmostraOpenShift(t *testing.T) {
	dir := createProfile(t)
	const action = `schema_version: 1
id: openshift.node_usage
description: Mostra a CPU dos nós do OpenShift.
target: fleet
parameters:
  cpu_limit: {type: integer, description: Limite de CPU, min: 1, max: 100, default: 80}
command: ["oc", "adm", "top", "nodes"]
output:
  format: table
  fields:
    node: {column: "NAME", type: string}
    cpu_percent: {column: "CPU(%)", type: percent, missing: ["<unknown>"]}
  highlight: {field: cpu_percent, operator: greater_than, parameter: cpu_limit}
`
	writeFile(t, dir, "mcp/ocp.yaml", action)
	approve(t, dir, "openshift.node_usage", true)
	const sample = "NAME CPU(%)\nworker-a 80%\nworker-b 81%\nworker-c <unknown>\n"
	session := connect(t, dir, nil,
		func(_ context.Context, _ actions.Destination, _ []string, out, _ io.Writer) (*int, error) {
			_, err := io.WriteString(out, sample)
			return new(0), err
		})
	result := call(t, session, "sc.openshift.node_usage", nil)
	text := result.Content[0].(*mcp.TextContent).Text
	var output actions.Result
	if json.Unmarshal([]byte(text), &output) != nil || len(output.Results) != 1 {
		t.Fatalf("resultado inválido: %s", text)
	}
	jsonContent, err := json.Marshal(result.StructuredContent)
	var structured actions.Result
	if err != nil || json.Unmarshal(jsonContent, &structured) != nil || !reflect.DeepEqual(output, structured) {
		t.Fatalf("o texto e o resultado estruturado divergem: %s, %s (%v)", text, jsonContent, err)
	}
	definition, err := actions.ReadDefinition(strings.NewReader(action))
	if err != nil {
		t.Fatal(err)
	}
	local := actions.EvaluateSample(definition.ID, definition.Output, map[string]int{"cpu_limit": 80}, strings.NewReader(sample))
	rows := output.Results[0].Rows
	actual, err := json.Marshal(rows)
	expected, wantErr := json.Marshal(local.Results[0].Rows)
	if err != nil || wantErr != nil || !bytes.Equal(actual, expected) || output.Status != "partial" || output.Status != local.Status || result.IsError {
		t.Fatalf("MCP e amostra divergem: %s, %s (%v, %v)", actual, expected, err, wantErr)
	}
	if len(rows) != 3 || rows[0]["highlighted"] != false || rows[1]["highlighted"] != true || rows[2]["cpu_percent"] != nil {
		t.Fatalf("destaques inesperados: %+v", rows)
	}
}

const hostSelectionAction = `schema_version: 1
id: linux.health
description: Consulta o estado
effect: read
target: fleet
command: ["uptime"]
`

func TestMCPSelecionaHostsApenasDoPlanoAprovado(t *testing.T) {
	dir := createProfile(t)
	cfg := fmt.Sprintf(configTemplate, true) + "  - {name: gamma, host: g.example.org}\n  - {name: delta, host: d.example.org}\n"
	writeFile(t, dir, "config.yaml", cfg)
	writeFile(t, dir, "mcp/linux.yaml", hostSelectionAction)
	const rolePath = "mcp_roles/fleet.yaml"
	writeFile(t, dir, rolePath, "hosts: [alpha, beta, gamma, delta]\nexclude: {hosts: [gamma]}\naccess: read_only\n")
	approve(t, dir, "linux.health", true)

	var runs atomic.Int32
	session := connect(t, dir, nil, func(_ context.Context, _ actions.Destination, _ []string, _, _ io.Writer) (*int, error) {
		runs.Add(1)
		return new(0), nil
	})
	list := tools(t, session)
	if len(list) != 1 {
		t.Fatalf("publicação inicial: %+v", list)
	}
	schema, err := json.Marshal(list[0].InputSchema)
	if err != nil || !bytes.Contains(schema, []byte(`"minItems":1`)) ||
		!bytes.Contains(schema, []byte(`"uniqueItems":true`)) || bytes.Contains(schema, []byte(`"enum"`)) {
		t.Fatalf("esquema do filtro: %s (%v)", schema, err)
	}

	assertTargets := func(arguments any, want ...string) {
		t.Helper()
		before := runs.Load()
		result := call(t, session, "sc.linux.health", arguments)
		var output actions.Result
		if err := json.Unmarshal([]byte(result.Content[0].(*mcp.TextContent).Text), &output); result.IsError || err != nil {
			t.Fatalf("chamada inesperada: %+v, %v", result, err)
		}
		var targets []string
		for _, host := range output.Results {
			targets = append(targets, host.Target)
		}
		if !reflect.DeepEqual(targets, want) || runs.Load()-before != int32(len(want)) {
			t.Fatalf("alvos executados: %v, esperado: %v", targets, want)
		}
	}
	assertTargets(nil, "alpha", "beta", "delta")
	assertTargets(map[string]any{"hosts": []string{"beta"}}, "beta")
	assertTargets(map[string]any{"hosts": []string{"delta", "alpha"}}, "alpha", "delta")

	before := runs.Load()
	for _, aliases := range [][]string{{"alpha", "gamma"}, {"alpha", "inventado"}, {"alpha", "alpha"}} {
		result := call(t, session, "sc.linux.health", map[string]any{"hosts": aliases})
		if !result.IsError || runs.Load() != before {
			t.Fatalf("filtro inválido executou para %v: %+v", aliases, result)
		}
	}

	// Embora alpha continue selecionável, uma mudança nos outros alvos
	// ainda exige reaprovação do plano integral.
	writeFile(t, dir, rolePath, "hosts: [alpha, beta]\naccess: read_only\n")
	selection := map[string]any{"hosts": []string{"alpha"}}
	if result := call(t, session, "sc.linux.health", selection); !result.IsError || runs.Load() != before {
		t.Fatalf("chamada aceitou aprovação desatualizada: %+v", result)
	}
	approve(t, dir, "linux.health", true)
	assertTargets(selection, "alpha")
}

func TestMCPRejeitaFiltroDeHostsMalformado(t *testing.T) {
	dir := createProfile(t)
	writeFile(t, dir, "mcp/linux.yaml", hostSelectionAction)
	approve(t, dir, "linux.health", true)
	var runs atomic.Int32
	session := connect(t, dir, nil, func(context.Context, actions.Destination, []string, io.Writer, io.Writer) (*int, error) {
		runs.Add(1)
		return new(0), nil
	})
	for _, arguments := range []string{
		`{"hosts":null}`, `{"hosts":[]}`, `{"hosts":[null]}`, `{"hosts":[""]}`, `{"hosts":[1]}`,
		`{"hosts":"alpha"}`, `{"hosts":["alpha"],"hosts":["alpha"]}`,
	} {
		result := call(t, session, "sc.linux.health", json.RawMessage(arguments))
		if !result.IsError || runs.Load() != 0 {
			t.Fatalf("argumentos inválidos chegaram ao executor: %s: %+v", arguments, result)
		}
	}
}

func TestMCPPreservaParametroInteiroHosts(t *testing.T) {
	dir := createProfile(t)
	writeFile(t, dir, "mcp/linux.yaml", `schema_version: 1
id: linux.health
description: Consulta o estado
effect: read
target: fleet
parameters:
  hosts: {description: Contagem, type: integer, min: 1, max: 10}
command: ["uptime", {parameter: hosts, flag: "--count"}]
`)
	approve(t, dir, "linux.health", true)
	runs := make(chan []string, callBurst)
	session := connect(t, dir, nil, func(_ context.Context, _ actions.Destination, args []string, _, _ io.Writer) (*int, error) {
		runs <- args
		return new(0), nil
	})
	list := tools(t, session)
	if len(list) != 1 {
		t.Fatalf("publicação inicial: %+v", list)
	}
	schema, err := json.Marshal(list[0].InputSchema)
	if err != nil || !bytes.Contains(schema, []byte(`"_sc_hosts":{`)) ||
		!bytes.Contains(schema, []byte(`"hosts":{"description":"Contagem","maximum":10,"minimum":1,"type":"integer"}`)) ||
		!bytes.Contains(schema, []byte(`"required":["hosts"]`)) {
		t.Fatalf("esquema mudou o parâmetro inteiro hosts: %s (%v)", schema, err)
	}
	assertCall := func(arguments string) {
		t.Helper()
		result := call(t, session, "sc.linux.health", json.RawMessage(arguments))
		if result.IsError || len(runs) != 1 {
			t.Fatalf("parâmetro inteiro ou filtro rejeitados: %+v", result)
		}
		if got := <-runs; !reflect.DeepEqual(got, []string{"uptime", "--count=3"}) {
			t.Fatalf("argumentos inesperados: %v", got)
		}
	}
	assertCall(`{"hosts":3}`)
	assertCall(`{"hosts":3,"_sc_hosts":["alpha"]}`)
	for _, arguments := range []string{
		`{"hosts":["alpha"]}`, `{"_sc_hosts":["alpha"]}`, `{"hosts":3,"_sc_hosts":null}`,
		`{"hosts":3,"hosts":4,"_sc_hosts":["alpha"]}`, `{"hosts":3,"_sc_hosts":["alpha"],"_sc_hosts":["alpha"]}`,
	} {
		if result := call(t, session, "sc.linux.health", json.RawMessage(arguments)); !result.IsError || len(runs) != 0 {
			t.Fatalf("argumentos inválidos chegaram ao executor: %s: %+v", arguments, result)
		}
	}
}

func TestMCPFiltroDeHostsNaoSeAplicaASemEfeitoOuEscrita(t *testing.T) {
	dir := createProfile(t)
	legacy := strings.Replace(hostSelectionAction, "effect: read\n", "", 1)
	writeFile(t, dir, "mcp/linux.yaml", legacy)
	writeFile(t, dir, "mcp/change.yaml", `schema_version: 1
id: linux.change
description: Altera estado no executor simulado
effect: write
target: admin
command: ["fixture-write"]
`)
	writeFile(t, dir, "mcp_roles/admin.yaml", "host: alpha\naccess: read_write\n")
	approve(t, dir, "linux.health", true)
	approve(t, dir, "linux.change", true)
	var runs atomic.Int32
	session := connect(t, dir, nil, func(context.Context, actions.Destination, []string, io.Writer, io.Writer) (*int, error) {
		runs.Add(1)
		return new(0), nil
	})
	list := tools(t, session)
	if len(list) != 2 {
		t.Fatalf("publicação inicial: %+v", list)
	}
	for _, tool := range list {
		schema, err := json.Marshal(tool.InputSchema)
		if err != nil || bytes.Contains(schema, []byte(`"hosts"`)) || bytes.Contains(schema, []byte(`"_sc_hosts"`)) {
			t.Fatalf("filtro apareceu na ferramenta %s: %s (%v)", tool.Name, schema, err)
		}
		for _, parameter := range []string{"hosts", "_sc_hosts"} {
			result := call(t, session, tool.Name, map[string]any{parameter: []string{"alpha"}})
			if !result.IsError || runs.Load() != 0 {
				t.Fatalf("filtro não autorizado chegou ao executor: %+v", result)
			}
		}
	}
}
