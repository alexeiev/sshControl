package cmd

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/alexeiev/sshControl/config"
	"github.com/alexeiev/sshControl/internal/communitycatalog"
	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"
)

type fakeCatalogMenuSource struct {
	cached  func() ([]communitycatalog.Entry, error)
	refresh func(context.Context) ([]communitycatalog.Entry, bool, error)
	show    func(context.Context, string) (communitycatalog.Item, error)
}

func (f fakeCatalogMenuSource) CachedEntries() ([]communitycatalog.Entry, error) {
	return f.cached()
}

func (f fakeCatalogMenuSource) RefreshCatalog(ctx context.Context) ([]communitycatalog.Entry, bool, error) {
	return f.refresh(ctx)
}

func (f fakeCatalogMenuSource) Show(ctx context.Context, id string) (communitycatalog.Item, error) {
	return f.show(ctx, id)
}

func updateCatalogMenu(m catalogMenuModel, msg tea.Msg) (catalogMenuModel, tea.Cmd) {
	updated, cmd := m.Update(msg)
	return updated.(catalogMenuModel), cmd
}

func catalogMenuKey(key string) tea.KeyMsg {
	return tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune(key)}
}

func TestCatalogMenuPreservaListaOnlineEFiltra(t *testing.T) {
	old := communitycatalog.Entry{ID: "linux.cached", Description: "Uma revisão em cache", Effect: "read", Author: "cached"}
	health := communitycatalog.Entry{ID: "linux.health", Version: "9.8.7", Description: "Estado do Linux", Effect: "read", Author: "health", ActionSHA256: strings.Repeat("a", 64)}
	okd := communitycatalog.Entry{ID: "openshift.nodes", Description: "Nós do OpenShift", Effect: "read", Author: "ocp", ActionSHA256: strings.Repeat("b", 64)}
	var refreshes int
	source := fakeCatalogMenuSource{
		cached: func() ([]communitycatalog.Entry, error) { return []communitycatalog.Entry{old}, nil },
		refresh: func(ctx context.Context) ([]communitycatalog.Entry, bool, error) {
			if ctx.Err() != nil {
				t.Fatal(ctx.Err())
			}
			refreshes++
			if refreshes == 2 {
				return []communitycatalog.Entry{health, okd}, true, nil
			}
			return []communitycatalog.Entry{health, okd}, false, nil
		},
	}
	m := newCatalogMenu(t.Context(), source)
	m.version = "v1.2.2-dev"
	revisions := map[string]catalogLocalDefinition{health.ID: {revision: health.ActionSHA256}}
	m.inventory = func() (map[string]catalogLocalDefinition, error) { return revisions, nil }
	m, _ = updateCatalogMenu(m, tea.WindowSizeMsg{Width: 112, Height: 14})
	startup := m.Init()().(tea.BatchMsg)
	cached, online, installed := startup[0], startup[1], startup[2]
	m, _ = updateCatalogMenu(m, online())
	m, _ = updateCatalogMenu(m, cached()) // chega depois da consulta oficial
	m, _ = updateCatalogMenu(m, installed())
	view := m.View()
	for _, text := range []string{"SSH Control", "v1.2.2-dev", "Catálogo de actions", "Grupo", "Action", "Autor", "Permissão", "Estado", "Descrição", "linux", "health", "openshift", "nodes", "@health", "@ocp", "Leitura", "instalado", "disponível"} {
		if !strings.Contains(view, text) {
			t.Fatalf("lista sem %q: %s", text, view)
		}
	}
	if strings.Contains(view, "@cached") {
		t.Fatalf("cache anterior substituiu o índice oficial: %s", view)
	}
	if strings.Contains(view, "Versão") || strings.Contains(view, health.Version) {
		t.Fatalf("a versão apareceu na tabela: %s", view)
	}
	if lipgloss.Width(view) > m.width || lipgloss.Height(view) > m.height {
		t.Fatalf("tabela e cabeçalho excedem o terminal: %d×%d", lipgloss.Width(view), lipgloss.Height(view))
	}
	m, _ = updateCatalogMenu(m, tea.KeyMsg{Type: tea.KeyDown})
	m, _ = updateCatalogMenu(m, tea.WindowSizeMsg{Width: 80, Height: 10})
	if view := m.View(); !strings.Contains(view, "@ocp") || strings.Contains(view, "@health") {
		t.Fatalf("a linha selecionada saiu da área visível ao redimensionar: %s", view)
	}
	m, _ = updateCatalogMenu(m, tea.WindowSizeMsg{Width: 80, Height: 11})
	if !strings.Contains(m.View(), "Descrição: Nós do OpenShift") {
		t.Fatalf("a descrição não acompanhou a seleção: %s", m.View())
	}
	m, _ = updateCatalogMenu(m, tea.WindowSizeMsg{Width: 80, Height: 5})
	if dialog, open := updateCatalogMenu(m, tea.KeyMsg{Type: tea.KeyEnter}); open != nil || dialog.page != catalogListPage {
		t.Fatal("uma action fora da área visível abriu a inspeção")
	}
	m, _ = updateCatalogMenu(m, tea.WindowSizeMsg{Width: 112, Height: 14})

	m, _ = updateCatalogMenu(m, catalogMenuKey("/"))
	m, _ = updateCatalogMenu(m, catalogMenuKey("grupo:OpenShift"))
	m, _ = updateCatalogMenu(m, tea.KeyMsg{Type: tea.KeyEnter})
	if rows := m.grid.Rows(); len(rows) != 1 || catalogActionRef(rows[0]) != okd.ID {
		t.Fatalf("falha ao buscar pelo grupo: %v", rows)
	}
	revisions = map[string]catalogLocalDefinition{okd.ID: {revision: okd.ActionSHA256}}
	m, refresh := updateCatalogMenu(m, catalogMenuKey("r"))
	for _, cmd := range refresh().(tea.BatchMsg) {
		m, _ = updateCatalogMenu(m, cmd())
	}
	if rows := m.grid.Rows(); len(rows) != 1 || rows[0][catalogStateColumn] != catalogInstalled ||
		m.actionState(health) != catalogAvailable || !strings.Contains(m.View(), "Exibindo a lista em cache") {
		t.Fatalf("a atualização perdeu a busca, o inventário ou o aviso de cache: %s", m.View())
	}
}

func TestCatalogMenuCombinaFiltrosDaTabela(t *testing.T) {
	entries := []communitycatalog.Entry{
		{ID: "linux.health", Author: "dev", Effect: "read", ActionSHA256: "atual"},
		{ID: "linux_fleet.capacity", Author: "dev", Effect: "read"},
		{ID: "openshift.health", Author: "ana", Effect: "write", ActionSHA256: "novo"},
		{ID: "openshift.linux_probe", Author: "ana", Effect: "read", Description: "Texto só na descrição"},
	}
	m := newCatalogMenu(t.Context(), nil)
	m, _ = updateCatalogMenu(m, catalogCacheMsg{entries: entries})
	m, _ = updateCatalogMenu(m, catalogInventoryMsg{err: errors.New("sem acesso")})
	if state := m.grid.Rows()[0][catalogStateColumn]; state != "—" {
		t.Fatalf("estado local exibido sem inventário: %q", state)
	}
	m, _ = updateCatalogMenu(m, catalogInventoryMsg{installed: map[string]catalogLocalDefinition{"linux.health": {revision: "atual"}, "openshift.health": {revision: "antigo"}}})
	for _, tc := range []struct {
		query string
		want  []string
	}{
		{"grupo:linux", []string{"linux.health"}},
		{"health", []string{"linux.health", "openshift.health"}},
		{"openshift.health", []string{"openshift.health"}},
		{"grupo:openshift autor:@ANA action:health estado:desatualizado", []string{"openshift.health"}},
		{"@dev instalado", []string{"linux.health"}},
		{"estado:disponivel", []string{"linux_fleet.capacity", "openshift.linux_probe"}},
		{"texto", nil},
		{"escrita", nil},
	} {
		m.filter.SetValue(tc.query)
		m.setEntries()
		var got []string
		for _, row := range m.grid.Rows() {
			got = append(got, catalogActionRef(row))
		}
		if !reflect.DeepEqual(got, tc.want) {
			t.Errorf("busca %q retornou %v, queria %v", tc.query, got, tc.want)
		}
	}
}

func TestCatalogMenuInstalaSomenteItemInspecionadoEConfirmado(t *testing.T) {
	entry := communitycatalog.Entry{ID: "linux.health", Version: "1.0.0", Description: "Coleta o estado", Effect: "read", Author: "tester", ActionSHA256: strings.Repeat("a", 64)}
	item := communitycatalog.Item{Entry: entry, Release: "catalog-v1", ActionYAML: []byte("command: [uptime]\n"), RoleYAML: []byte("hosts: [teste]\n")}
	showCalls, installCalls := 0, 0
	source := fakeCatalogMenuSource{
		show: func(_ context.Context, id string) (communitycatalog.Item, error) {
			showCalls++
			if id != entry.ID {
				t.Fatalf("ID solicitado: %s", id)
			}
			return item, nil
		},
	}
	m := newCatalogMenu(t.Context(), source)
	m.inventory = func() (map[string]catalogLocalDefinition, error) {
		return map[string]catalogLocalDefinition{item.Entry.ID: {revision: item.Entry.ActionSHA256, version: item.Entry.Version}}, nil
	}
	m.install = func(got communitycatalog.Item) (string, error) {
		installCalls++
		if !reflect.DeepEqual(got, item) {
			t.Fatalf("instalou conteúdo diferente da inspeção: %+v", got)
		}
		return "/perfil/mcp/linux.health.yaml", nil
	}
	m, _ = updateCatalogMenu(m, tea.WindowSizeMsg{Width: 80, Height: 32})
	m, _ = updateCatalogMenu(m, catalogCacheMsg{entries: []communitycatalog.Entry{entry}})
	m, notInspected := updateCatalogMenu(m, catalogMenuKey("i"))
	if notInspected != nil || installCalls != 0 {
		t.Fatal("instalação iniciada direto da lista")
	}

	m, open := updateCatalogMenu(m, tea.KeyMsg{Type: tea.KeyEnter})
	m, _ = updateCatalogMenu(m, open())
	view := m.View()
	for _, text := range []string{"Action: linux.health", "Versão: 1.0.0", "Permissão: Leitura", "@tester", "catalog-v1", "command: [uptime]", "hosts: [teste]"} {
		if !strings.Contains(view, text) {
			t.Fatalf("inspeção sem %q: %s", text, view)
		}
	}

	current := entry
	current.Version = "2.0.0"
	current.ActionSHA256 = strings.Repeat("b", 64)
	m, _ = updateCatalogMenu(m, catalogRefreshMsg{entries: []communitycatalog.Entry{current}})
	m, confirm := updateCatalogMenu(m, catalogMenuKey("i"))
	if confirm != nil || !strings.Contains(m.View(), "1.0.0") {
		t.Fatal("a confirmação iniciou a gravação ou trocou a revisão inspecionada")
	}
	m, reject := updateCatalogMenu(m, catalogMenuKey("n"))
	if reject != nil || m.page != catalogDetailPage || installCalls != 0 {
		t.Fatal("a recusa não voltou à inspeção")
	}
	m, _ = updateCatalogMenu(m, catalogMenuKey("i"))
	m, _ = updateCatalogMenu(m, tea.WindowSizeMsg{Width: 32, Height: 3})
	m, hiddenConfirmation := updateCatalogMenu(m, catalogMenuKey("s"))
	if hiddenConfirmation != nil || m.page != catalogConfirmPage || installCalls != 0 ||
		!strings.Contains(m.View(), "Amplie o terminal") {
		t.Fatal("terminal pequeno permitiu confirmar sem exibir a pergunta e o ID")
	}
	m, _ = updateCatalogMenu(m, tea.WindowSizeMsg{Width: 40, Height: 5})
	if view := m.View(); !strings.Contains(view, "linux.health (1.0.0)") || !strings.Contains(view, "s Confirmar") {
		t.Fatalf("a confirmação não reapareceu em espaço suficiente: %s", view)
	}
	m, write := updateCatalogMenu(m, catalogMenuKey("s"))
	if write == nil || installCalls != 0 {
		t.Fatal("a instalação não foi agendada")
	}
	m, recheck := updateCatalogMenu(m, write())
	m, _ = updateCatalogMenu(m, catalogInventoryMsg{installed: map[string]catalogLocalDefinition{}})
	if m.installed[item.Entry.ID].revision != item.Entry.ActionSHA256 {
		t.Fatal("uma leitura anterior do perfil apagou a action recém-instalada")
	}
	m, _ = updateCatalogMenu(m, recheck())
	if showCalls != 1 || installCalls != 1 || !strings.Contains(m.View(), "Pendente de aprovação local") {
		t.Fatalf("estado final inesperado: %s (inspeções %d, instalações %d)", m.View(), showCalls, installCalls)
	}
	m, _ = updateCatalogMenu(m, tea.KeyMsg{Type: tea.KeyEsc})
	m, _ = updateCatalogMenu(m, tea.WindowSizeMsg{Width: 75, Height: 12})
	if !strings.Contains(m.View(), "desatualizado") || m.installed[item.Entry.ID].revision != item.Entry.ActionSHA256 {
		t.Fatalf("a lista não distinguiu a revisão instalada da publicação atual: %s", m.View())
	}
}

func TestCatalogMenuNaoMarcaActionInvalidaComoDisponivel(t *testing.T) {
	profile := t.TempDir()
	dir := filepath.Join(profile, config.MCPDirName)
	if err := os.Mkdir(dir, 0700); err != nil {
		t.Fatal(err)
	}
	invalid := "schema_version: 1\nid: linux.health\ncommand: []\n"
	if err := os.WriteFile(filepath.Join(dir, "linux.health.yaml"), []byte(invalid), 0600); err != nil {
		t.Fatal(err)
	}
	entry := communitycatalog.Entry{ID: "linux.health", ActionSHA256: "atual"}
	m := newCatalogMenu(t.Context(), nil)
	m.inventory = func() (map[string]catalogLocalDefinition, error) { return catalogInstalledDefinitions(profile) }
	m, _ = updateCatalogMenu(m, m.readInventory()())
	if !m.inventoryFailed || m.actionState(entry) == catalogAvailable {
		t.Fatalf("inventário inválido marcou a action como disponível: %q", m.actionState(entry))
	}
}

func TestCatalogMenuSoOfereceInstalacaoSemCopiaLocal(t *testing.T) {
	entry := communitycatalog.Entry{ID: "linux.health", Version: "1.0.0", ActionSHA256: "publicada"}
	m := newCatalogMenu(t.Context(), nil)
	m, _ = updateCatalogMenu(m, tea.WindowSizeMsg{Width: 100, Height: 20})
	m.page = catalogDetailPage
	m.item = &communitycatalog.Item{Entry: entry}
	for _, copy := range []struct{ revision, message string }{
		{"publicada", "já está instalada"},
		{"personalizada", "u Atualizar"},
	} {
		m, _ = updateCatalogMenu(m, catalogInventoryMsg{installed: map[string]catalogLocalDefinition{entry.ID: {revision: copy.revision}}})
		if view := m.View(); strings.Contains(view, "i Instalar") || !strings.Contains(view, copy.message) {
			t.Fatalf("opções incorretas para a cópia %q: %s", copy.revision, view)
		}
		if next, cmd := updateCatalogMenu(m, catalogMenuKey("i")); next.page != catalogDetailPage || cmd != nil {
			t.Fatal("uma action com cópia local entrou em confirmação")
		}
	}
	m, _ = updateCatalogMenu(m, catalogInventoryMsg{})
	m, _ = updateCatalogMenu(m, catalogMenuKey("i"))
	if m.page != catalogConfirmPage {
		t.Fatal("o catálogo não ofereceu instalação após a remoção da cópia local")
	}
	m, _ = updateCatalogMenu(m, catalogInventoryMsg{installed: map[string]catalogLocalDefinition{entry.ID: {revision: "personalizada"}}})
	if next, cmd := updateCatalogMenu(m, catalogMenuKey("s")); next.page != catalogDetailPage || cmd != nil {
		t.Fatal("uma cópia local descoberta durante a confirmação permitiu instalar")
	}
	m, _ = updateCatalogMenu(m, catalogInventoryMsg{installed: map[string]catalogLocalDefinition{
		entry.ID: {revision: entry.ActionSHA256, version: "0.9.9"},
	}})
	if !strings.Contains(m.View(), "u Atualizar") {
		t.Fatalf("a versão mais recente sumiu porque o YAML coincide: %s", m.View())
	}
}

func TestCatalogMenuAtualizaARevisaoConfirmadaDepoisDeMostrarNovidades(t *testing.T) {
	entry := communitycatalog.Entry{ID: "linux.health", Version: "0.0.2", ActionSHA256: "nova"}
	item := communitycatalog.Item{Entry: entry, Changes: "## 0.0.2\nMostra a memória disponível."}
	local := catalogLocalDefinition{revision: "anterior", version: "0.0.1"}
	m := newCatalogMenu(t.Context(), fakeCatalogMenuSource{show: func(context.Context, string) (communitycatalog.Item, error) {
		return item, nil
	}})
	updates := 0
	m.update = func(got communitycatalog.Item, expected catalogLocalDefinition) (string, string, error) {
		updates++
		if !reflect.DeepEqual(got, item) || expected != local {
			t.Fatalf("atualização recebeu outro item ou outra revisão: %+v, %+v", got, expected)
		}
		return "/perfil/mcp/linux.health.yaml", "/perfil/mcp_backups/linux.health_v0.0.1.yaml", nil
	}
	m, _ = updateCatalogMenu(m, tea.WindowSizeMsg{Width: 100, Height: 25})
	m, _ = updateCatalogMenu(m, catalogCacheMsg{entries: []communitycatalog.Entry{entry}})
	m, _ = updateCatalogMenu(m, catalogInventoryMsg{installed: map[string]catalogLocalDefinition{entry.ID: local}})
	m, inspect := updateCatalogMenu(m, tea.KeyMsg{Type: tea.KeyEnter})
	m, _ = updateCatalogMenu(m, inspect())
	for _, text := range []string{"Versão local: 0.0.1", "Versão: 0.0.2", "Mostra a memória disponível", "u Atualizar"} {
		if !strings.Contains(m.View(), text) {
			t.Fatalf("inspeção sem %q: %s", text, m.View())
		}
	}
	m, _ = updateCatalogMenu(m, catalogMenuKey("u"))
	if view := m.View(); !strings.Contains(view, "Atualizar linux.health para v0.0.2") || !strings.Contains(view, "backup") {
		t.Fatalf("confirmação incompleta: %s", view)
	}
	m, _ = updateCatalogMenu(m, catalogMenuKey("n"))
	if m.page != catalogDetailPage || updates != 0 {
		t.Fatal("recusar a atualização alterou a action")
	}
	m, _ = updateCatalogMenu(m, catalogMenuKey("u"))
	m, _ = updateCatalogMenu(m, catalogInventoryMsg{installed: map[string]catalogLocalDefinition{entry.ID: {revision: "mudou"}}})
	if next, cmd := updateCatalogMenu(m, catalogMenuKey("s")); next.page != catalogDetailPage || cmd != nil {
		t.Fatal("uma alteração local permitiu confirmar a atualização anterior")
	}
	m, _ = updateCatalogMenu(m, catalogInventoryMsg{installed: map[string]catalogLocalDefinition{entry.ID: local}})
	m, _ = updateCatalogMenu(m, catalogMenuKey("u"))
	m, write := updateCatalogMenu(m, catalogMenuKey("s"))
	if write == nil || updates != 0 {
		t.Fatal("a gravação deve acontecer somente na execução do comando confirmado")
	}
	m, _ = updateCatalogMenu(m, write())
	if view := m.View(); updates != 1 || !strings.Contains(view, "linux.health_v0.0.1.yaml") || !strings.Contains(view, "Pendente de nova aprovação") {
		t.Fatalf("atualização sem backup ou revisão: %s", view)
	}
}

func TestCatalogMenuCancelaInspecaoEAceitaCacheOfflineEmTerminalPequeno(t *testing.T) {
	entry := communitycatalog.Entry{ID: "linux.health", Description: "Coleta o estado", Effect: "read"}
	var detailCtx context.Context
	source := fakeCatalogMenuSource{
		show: func(ctx context.Context, id string) (communitycatalog.Item, error) {
			detailCtx = ctx
			return communitycatalog.Item{Entry: entry}, nil
		},
	}
	m := newCatalogMenu(t.Context(), source)
	m, _ = updateCatalogMenu(m, tea.WindowSizeMsg{Width: 24, Height: 6})
	m, _ = updateCatalogMenu(m, catalogCacheMsg{entries: []communitycatalog.Entry{entry}})
	m, _ = updateCatalogMenu(m, catalogRefreshMsg{err: errors.New("sem rede")})
	view := m.View()
	if !strings.Contains(view, "linux") || !strings.Contains(view, "health") || lipgloss.Height(view) > 6 {
		t.Fatalf("cache ou layout indisponíveis em terminal pequeno: %q", view)
	}
	m, open := updateCatalogMenu(m, tea.KeyMsg{Type: tea.KeyEnter})
	m, _ = updateCatalogMenu(m, tea.KeyMsg{Type: tea.KeyEsc})
	m, _ = updateCatalogMenu(m, open()) // resposta tardia da consulta que perdeu a tela
	if detailCtx.Err() != context.Canceled || m.page != catalogListPage || m.item != nil {
		t.Fatal("a inspeção tardia reabriu a action ou não foi cancelada")
	}
}

func TestCatalogMenuRecusaInstalacaoQuandoPerfilMuda(t *testing.T) {
	firstProfile, secondProfile := t.TempDir(), t.TempDir()
	activeProfile := filepath.Join(t.TempDir(), "perfil-ativo")
	if err := os.Symlink(firstProfile, activeProfile); err != nil {
		t.Fatal(err)
	}
	t.Setenv("SCCONFIG", activeProfile)
	profileDir, err := config.GetConfigDir()
	if err != nil {
		t.Fatal(err)
	}
	if err := os.Remove(activeProfile); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(secondProfile, activeProfile); err != nil {
		t.Fatal(err)
	}
	if _, err := installCatalogItemInProfile(profileDir, communitycatalog.Item{}); err == nil || !strings.Contains(err.Error(), "o perfil ativo mudou") {
		t.Fatalf("instalação com perfil diferente: %v", err)
	}
	for _, profile := range []string{firstProfile, secondProfile} {
		entries, err := os.ReadDir(profile)
		if err != nil || len(entries) != 0 {
			t.Fatalf("perfil %q alterado: %v, %v", profile, entries, err)
		}
	}
}
