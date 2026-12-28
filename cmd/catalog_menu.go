package cmd

import (
	"context"
	"fmt"
	"io"
	"strings"
	"time"
	"unicode"

	"github.com/alexeiev/sshControl/internal/communitycatalog"
	"github.com/charmbracelet/bubbles/list"
	"github.com/charmbracelet/bubbles/table"
	"github.com/charmbracelet/bubbles/textinput"
	"github.com/charmbracelet/bubbles/viewport"
	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"
	"golang.org/x/text/unicode/norm"
)

type catalogMenuSource interface {
	CachedEntries() ([]communitycatalog.Entry, error)
	RefreshCatalog(context.Context) ([]communitycatalog.Entry, bool, error)
	Show(context.Context, string) (communitycatalog.Item, error)
}

func catalogMenuLine(text string) string {
	return strings.Join(strings.Fields(catalogYAML([]byte(text))), " ")
}

type catalogMenuPage uint8

const (
	catalogGroupColumn = iota
	catalogActionColumn
	catalogAuthorColumn
	catalogPermissionColumn
	catalogStateColumn
	catalogDescriptionColumn
	catalogColumnCount
)

const (
	catalogAvailable = "disponível"
	catalogInstalled = "instalado"
	catalogOutdated  = "desatualizado"
)

const (
	catalogListPage catalogMenuPage = iota
	catalogDetailPage
	catalogConfirmPage
	catalogInstallingPage
	catalogInstalledPage
)

type catalogCacheMsg struct {
	entries []communitycatalog.Entry
	err     error
}

type catalogRefreshMsg struct {
	entries  []communitycatalog.Entry
	fallback bool
	err      error
}

type catalogInventoryMsg struct {
	request   uint64
	installed map[string]catalogLocalDefinition
	err       error
}

type catalogDetailMsg struct {
	request uint64
	item    communitycatalog.Item
	err     error
}

type catalogInstallationMsg struct {
	path   string
	backup string
	err    error
}

type catalogMenuModel struct {
	ctx       context.Context
	client    catalogMenuSource
	inventory func() (map[string]catalogLocalDefinition, error)
	install   func(communitycatalog.Item) (string, error)
	update    func(communitycatalog.Item, catalogLocalDefinition) (string, string, error)

	version string
	grid    table.Model
	filter  textinput.Model
	details viewport.Model
	page    catalogMenuPage
	width   int
	height  int
	search  bool

	entries          []communitycatalog.Entry
	installed        map[string]catalogLocalDefinition
	inventoryChecked bool
	inventoryFailed  bool
	inventoryRequest uint64
	refreshing       bool
	refreshed        bool
	listStatus       string

	item          *communitycatalog.Item
	updateFrom    catalogLocalDefinition
	detailRequest uint64
	cancelDetail  context.CancelFunc
	detailStatus  string
}

func runCatalogMenu(ctx context.Context, input io.Reader, output io.Writer, client catalogMenuSource, profileDir, version string) error {
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	model := newCatalogMenu(ctx, client)
	model.version = version
	model.inventory = func() (map[string]catalogLocalDefinition, error) {
		return catalogInstalledDefinitions(profileDir)
	}
	model.install = func(item communitycatalog.Item) (string, error) {
		return installCatalogItemInProfile(profileDir, item)
	}
	model.update = func(item communitycatalog.Item, local catalogLocalDefinition) (string, string, error) {
		return updateCatalogItemInProfile(profileDir, item, local)
	}
	_, err := tea.NewProgram(model, tea.WithContext(ctx), tea.WithInput(input), tea.WithOutput(output), tea.WithAltScreen()).Run()
	return err
}

func newCatalogMenu(ctx context.Context, client catalogMenuSource) catalogMenuModel {
	styles := table.DefaultStyles()
	styles.Header = titleStyle.BorderBottom(true).BorderStyle(lipgloss.NormalBorder()).BorderForeground(lipgloss.Color("#7D56F4"))
	styles.Selected = list.NewDefaultDelegate().Styles.SelectedTitle.UnsetBorderStyle().UnsetPadding().Bold(true)
	grid := table.New(table.WithFocused(true), table.WithStyles(styles), table.WithColumns(catalogColumns(0)))
	filter := textinput.New()
	filter.Prompt = "Buscar: "
	filter.Placeholder = "Grupo, action, autor ou estado"
	filter.CharLimit = 100
	pager := viewport.New(0, 0)
	pager.SetHorizontalStep(4)
	return catalogMenuModel{
		ctx: ctx, client: client,
		grid: grid, filter: filter, details: pager, installed: make(map[string]catalogLocalDefinition), refreshing: true,
	}
}

func (m catalogMenuModel) Init() tea.Cmd {
	return tea.Batch(
		func() tea.Msg {
			entries, err := m.client.CachedEntries()
			return catalogCacheMsg{entries: entries, err: err}
		},
		m.refreshCatalog(),
		m.readInventory(),
	)
}

func (m catalogMenuModel) refreshCatalog() tea.Cmd {
	return func() tea.Msg {
		entries, fallback, err := m.client.RefreshCatalog(m.ctx)
		return catalogRefreshMsg{entries: entries, fallback: fallback, err: err}
	}
}

func (m catalogMenuModel) readInventory() tea.Cmd {
	return func() tea.Msg {
		installed, err := m.inventory()
		return catalogInventoryMsg{request: m.inventoryRequest, installed: installed, err: err}
	}
}

func (m *catalogMenuModel) setEntries() {
	var selectedID string
	if row := m.grid.SelectedRow(); row != nil {
		selectedID = catalogActionRef(row)
	}
	rows := make([]table.Row, 0, len(m.entries))
	newIndex := 0
	terms := strings.Fields(normalizeCatalogSearch(m.filter.Value()))
	for _, entry := range m.entries {
		group, name, _ := strings.Cut(entry.ID, ".")
		row := table.Row{
			catalogGroupColumn:       group,
			catalogActionColumn:      name,
			catalogAuthorColumn:      catalogAuthor(entry.Author),
			catalogPermissionColumn:  catalogPermission(entry.Effect),
			catalogStateColumn:       m.actionState(entry),
			catalogDescriptionColumn: catalogMenuLine(entry.Description),
		}
		if !catalogRowMatches(row, terms) {
			continue
		}
		if entry.ID == selectedID {
			newIndex = len(rows)
		}
		rows = append(rows, row)
	}
	m.grid.GotoTop()
	m.grid.SetRows(rows)
	m.resizeGrid(m.contentHeight())
	m.grid.MoveDown(newIndex)
}

func catalogActionRef(row table.Row) string {
	return row[catalogGroupColumn] + "." + row[catalogActionColumn]
}

func (m catalogMenuModel) actionState(entry communitycatalog.Entry) string {
	if local, exists := m.installed[entry.ID]; exists {
		if local.needsUpdate(entry) {
			return catalogOutdated
		}
		return catalogInstalled
	}
	if m.inventoryChecked {
		return catalogAvailable
	}
	return "—"
}

func normalizeCatalogSearch(value string) string {
	return strings.Map(func(r rune) rune {
		if unicode.IsMark(r) {
			return -1
		}
		return unicode.ToLower(r)
	}, norm.NFD.String(value))
}

func catalogRowMatches(row table.Row, terms []string) bool {
	if len(terms) == 0 {
		return true
	}
	ref := catalogActionRef(row)
	author := normalizeCatalogSearch(row[catalogAuthorColumn])
	state := normalizeCatalogSearch(row[catalogStateColumn])
	for _, term := range terms {
		var matches bool
		field, value, scoped := strings.Cut(term, ":")
		switch {
		case !scoped:
			matches = strings.Contains(ref, term) || strings.Contains(author, term) || strings.Contains(state, term)
		case field == "grupo":
			matches = value == "" || row[catalogGroupColumn] == value
		case field == "action":
			matches = strings.Contains(row[catalogActionColumn], value)
		case field == "autor":
			matches = strings.Contains(author, value)
		case field == "estado":
			matches = strings.Contains(state, value)
		}
		if !matches {
			return false
		}
	}
	return true
}

func catalogColumns(width int) []table.Column {
	columns := []table.Column{{Title: "Grupo"}, {Title: "Action"}, {Title: "Autor"}, {Title: "Permissão"}, {Title: "Estado"}, {Title: "Descrição"}}
	var widths [catalogColumnCount]int
	// Bubbles acrescenta uma coluna de espaçamento de cada lado de cada célula.
	switch {
	case width >= 88:
		widths = [catalogColumnCount]int{12, 16, 13, 9, 13, width - 75}
	case width >= 72:
		widths = [catalogColumnCount]int{12, width - 57, 13, 9, 13, 0}
	case width >= 47:
		widths = [catalogColumnCount]int{10, width - 38, 7, 0, 13, 0}
	case width >= 35:
		widths = [catalogColumnCount]int{8, width - 27, 0, 0, 13, 0}
	default:
		widths[catalogGroupColumn] = max(0, width/2-2)
		widths[catalogActionColumn] = max(0, width-width/2-2)
	}
	for i, width := range widths {
		columns[i].Width = width
	}
	return columns
}

func (m *catalogMenuModel) inspect(id string) tea.Cmd {
	m.page = catalogDetailPage
	m.detailRequest++
	request := m.detailRequest
	ctx, cancel := context.WithCancel(m.ctx)
	m.cancelDetail = cancel
	m.item = nil
	m.updateFrom = catalogLocalDefinition{}
	m.detailStatus = "Consultando " + id + "…"
	m.details.SetContent(m.detailStatus)
	m.details.GotoTop()
	m.details.SetXOffset(0)
	return func() tea.Msg {
		item, err := m.client.Show(ctx, id)
		if err == nil && item.Entry.ID != id {
			err = fmt.Errorf("o catálogo retornou uma action diferente da selecionada")
		}
		return catalogDetailMsg{request: request, item: item, err: err}
	}
}

func (m *catalogMenuModel) backToList() {
	if m.cancelDetail != nil {
		m.cancelDetail()
		m.cancelDetail = nil
	}
	m.item = nil
	m.detailStatus = ""
	m.page = catalogListPage
}

func (m catalogMenuModel) installInspected() tea.Cmd {
	item := *m.item
	return func() tea.Msg {
		if err := m.ctx.Err(); err != nil {
			return catalogInstallationMsg{err: err}
		}
		if m.updateFrom.revision != "" {
			path, backup, err := m.update(item, m.updateFrom)
			return catalogInstallationMsg{path: path, backup: backup, err: err}
		}
		path, err := m.install(item)
		return catalogInstallationMsg{path: path, err: err}
	}
}

func (m catalogMenuModel) inspectedText() string {
	body := catalogItemText(*m.item)
	if local, exists := m.installed[m.item.Entry.ID]; exists {
		body = catalogLocalVersionText(local) + "\n" + body
	}
	if m.detailStatus != "" {
		body = m.detailStatus + "\n\n" + body
	}
	return body
}

func (m catalogMenuModel) confirmationStillValid() bool {
	if m.updateFrom.revision == "" {
		return m.canInstallInspected()
	}
	return m.installed[m.item.Entry.ID] == m.updateFrom
}

func (m catalogMenuModel) canInstallInspected() bool {
	if m.item == nil {
		return false
	}
	_, installed := m.installed[m.item.Entry.ID]
	return !installed
}

func (m catalogMenuModel) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	switch msg := msg.(type) {
	case catalogCacheMsg:
		if !m.refreshed && msg.err == nil {
			m.entries = msg.entries
			m.setEntries()
		}
	case catalogRefreshMsg:
		m.refreshing = false
		if msg.err == nil {
			m.refreshed = true
			m.entries = msg.entries
			m.setEntries()
		}
		switch {
		case msg.err != nil:
			m.listStatus = "Não foi possível consultar a publicação oficial."
		case msg.fallback:
			m.listStatus = "Publicação indisponível. Exibindo a lista em cache."
		default:
			m.listStatus = "Catálogo oficial atualizado."
		}
	case catalogInventoryMsg:
		if msg.request != m.inventoryRequest {
			return m, nil
		}
		m.inventoryFailed = msg.err != nil
		m.inventoryChecked = msg.err == nil
		m.installed = msg.installed
		if m.installed == nil {
			m.installed = make(map[string]catalogLocalDefinition)
		}
		m.setEntries()
		if m.page == catalogConfirmPage && !m.confirmationStillValid() {
			m.page = catalogDetailPage
			m.detailStatus = "A definição local mudou. Revise a action novamente."
		}
		if m.page == catalogDetailPage && m.item != nil {
			m.details.SetContent(m.inspectedText())
		}
	case catalogDetailMsg:
		if m.page != catalogDetailPage || msg.request != m.detailRequest {
			return m, nil
		}
		m.cancelDetail()
		m.cancelDetail = nil
		if msg.err != nil {
			m.detailStatus = "Falha na inspeção. Volte à lista para tentar novamente."
			m.details.SetContent(catalogYAML([]byte(msg.err.Error())))
			return m, nil
		}
		m.item = &msg.item
		m.detailStatus = ""
		m.details.SetContent(m.inspectedText())
	case catalogInstallationMsg:
		if msg.err != nil {
			m.page = catalogDetailPage
			m.detailStatus = "Falha: " + catalogMenuLine(msg.err.Error())
			m.details.SetContent(m.inspectedText())
			m.details.GotoTop()
			m.details.SetXOffset(0)
			m.inventoryRequest++
			return m, m.readInventory()
		}
		m.installed[m.item.Entry.ID] = catalogLocalDefinition{revision: m.item.Entry.ActionSHA256, version: m.item.Entry.Version}
		m.setEntries()
		m.page = catalogInstalledPage
		if msg.backup != "" {
			m.details.SetContent(catalogUpdateText(*m.item, msg.path, msg.backup))
		} else {
			m.details.SetContent(catalogInstallText(*m.item, msg.path))
		}
		m.details.GotoTop()
		m.details.SetXOffset(0)
		m.inventoryRequest++
		return m, m.readInventory()
	case tea.WindowSizeMsg:
		m.width, m.height = msg.Width, msg.Height
		cursor := m.grid.Cursor()
		m.grid.GotoTop()
		m.grid.SetColumns(catalogColumns(m.width))
		m.grid.SetWidth(m.width)
		height := m.contentHeight()
		m.resizeGrid(height)
		m.grid.MoveDown(cursor)
		m.filter.Width = max(1, m.width-lipgloss.Width(m.filter.Prompt))
		m.details.Width = max(1, m.width)
		m.details.Height = max(1, height-3)
	case tea.KeyMsg:
		return m.handleKey(msg)
	default:
		if m.search {
			previous := m.filter.Value()
			var cmd tea.Cmd
			m.filter, cmd = m.filter.Update(msg)
			if m.filter.Value() != previous {
				m.setEntries()
			}
			return m, cmd
		}
	}
	return m, nil
}

func (m catalogMenuModel) handleKey(msg tea.KeyMsg) (tea.Model, tea.Cmd) {
	if msg.String() == "ctrl+c" {
		return m, tea.Quit
	}
	if m.page == catalogInstallingPage {
		return m, nil
	}
	if m.page == catalogConfirmPage {
		switch msg.String() {
		case "s":
			if _, visible := m.confirmationView(); visible && m.confirmationStillValid() {
				m.page = catalogInstallingPage
				return m, m.installInspected()
			}
		case "n", "esc", "q":
			m.page = catalogDetailPage
		}
		return m, nil
	}
	if m.page != catalogListPage {
		switch msg.String() {
		case "esc", "q":
			m.backToList()
			return m, nil
		case "i":
			if m.page == catalogDetailPage && m.canInstallInspected() && m.contentHeight() >= 4 {
				m.updateFrom = catalogLocalDefinition{}
				m.page = catalogConfirmPage
				return m, nil
			}
		case "u":
			if m.page == catalogDetailPage && m.item != nil && m.contentHeight() >= 4 && m.actionState(m.item.Entry) == catalogOutdated {
				m.updateFrom = m.installed[m.item.Entry.ID]
				m.page = catalogConfirmPage
				return m, nil
			}
		}
		var cmd tea.Cmd
		m.details, cmd = m.details.Update(msg)
		return m, cmd
	}
	if m.search {
		switch msg.String() {
		case "esc":
			m.filter.SetValue("")
			m.setEntries()
			fallthrough
		case "enter":
			m.search = false
			m.filter.Blur()
			return m, nil
		default:
			var cmd tea.Cmd
			m.filter, cmd = m.filter.Update(msg)
			m.setEntries()
			return m, cmd
		}
	}

	switch msg.String() {
	case "esc", "q":
		return m, tea.Quit
	case "/":
		m.search = true
		cmd := m.filter.Focus()
		return m, cmd
	case "r":
		if !m.refreshing {
			m.refreshing = true
			m.inventoryRequest++
			return m, tea.Batch(m.refreshCatalog(), m.readInventory())
		}
		return m, nil
	case "enter":
		if row := m.grid.SelectedRow(); row != nil && m.tableFits(m.contentHeight()) {
			cmd := m.inspect(catalogActionRef(row))
			return m, cmd
		}
	}
	var cmd tea.Cmd
	m.grid, cmd = m.grid.Update(msg)
	return m, cmd
}

func (m catalogMenuModel) banner() string {
	if m.height < 10 {
		return ""
	}
	for _, banner := range []string{
		renderMenuBanner(m.version, time.Now().Format(menuTimeFormat)),
		renderMenuBanner(m.version),
		renderMenuBanner(""),
	} {
		if lipgloss.Width(banner) <= m.width {
			return banner + "\n"
		}
	}
	return ""
}

func (m catalogMenuModel) contentHeight() int {
	return m.height - strings.Count(m.banner(), "\n")
}

func (m catalogMenuModel) tableFits(height int) bool {
	return height >= 6 && m.width >= 16
}

func (m *catalogMenuModel) resizeGrid(height int) {
	space := height - 3 // título, atalhos e estado da publicação
	if height >= 7 {
		for _, row := range m.grid.Rows() {
			if m.descriptionClipped(row) {
				space-- // descrição da action selecionada
				break
			}
		}
	}
	m.grid.SetHeight(max(3, min(space, len(m.grid.Rows())+2)))
}

func (m catalogMenuModel) descriptionClipped(row table.Row) bool {
	return lipgloss.Width(row[catalogDescriptionColumn]) > m.grid.Columns()[catalogDescriptionColumn].Width
}

func (m catalogMenuModel) confirmationView() (string, bool) {
	if m.width < 1 || m.height < 1 {
		return "", false
	}
	question := fmt.Sprintf("Instalar %s (%s) no perfil?", m.item.Entry.ID, m.item.Entry.Version)
	heading := "Confirme a instalação"
	if m.updateFrom.revision != "" {
		heading = "Confirme a atualização"
		question = fmt.Sprintf("Atualizar %s para v%s?\n%s\nO SC guardará um backup e exigirá nova aprovação.",
			m.item.Entry.ID, m.item.Entry.Version, catalogLocalVersionText(m.updateFrom))
	}
	const keys = "s Confirmar · n/Esc Voltar"
	line := lipgloss.NewStyle().Width(m.width)
	view := lipgloss.NewStyle().MaxWidth(m.width).Render(titleStyle.Render(heading)) +
		"\n" + line.Render(question) + "\n" + line.Render(keys)
	if m.width >= lipgloss.Width(keys) && lipgloss.Height(view) <= m.contentHeight() {
		return view, true
	}
	message := lipgloss.NewStyle().MaxWidth(m.width).Render("Amplie o terminal para confirmar.")
	if m.height > 1 {
		message += "\n" + lipgloss.NewStyle().MaxWidth(m.width).Render("Esc Voltar")
	}
	return message, false
}

func (m catalogMenuModel) View() string {
	if m.width < 1 || m.height < 1 {
		return ""
	}
	banner := m.banner()
	height := m.height - strings.Count(banner, "\n")
	if m.page == catalogConfirmPage {
		view, _ := m.confirmationView()
		return banner + view
	}
	if m.page == catalogListPage {
		return banner + m.listView(height)
	}
	var header, body, status, commands string
	switch m.page {
	case catalogDetailPage:
		header, body, status, commands = "Inspeção da action", m.details.View(), m.detailStatus, "←/→ Rolagem · Esc Voltar"
		if m.item != nil {
			if status == "" {
				switch m.actionState(m.item.Entry) {
				case catalogInstalled:
					status = "Esta action já está instalada no perfil."
				case catalogOutdated:
					status = "Há uma publicação para revisar e atualizar."
				}
			}
			if m.canInstallInspected() {
				if height >= 4 {
					commands = "i Instalar · ←/→ Rolagem · Esc Voltar"
				} else {
					status = "Amplie o terminal para inspecionar a action."
				}
			} else if m.actionState(m.item.Entry) == catalogOutdated && height >= 4 {
				commands = "u Atualizar · ↑/↓ ←/→ Rolagem · Esc Voltar"
			}
		}
	case catalogInstallingPage:
		header, body, status, commands = "Instalação", m.details.View(), "Gravando a definição inspecionada…", ""
		if m.updateFrom.revision != "" {
			header = "Atualização"
		}
	case catalogInstalledPage:
		header, body, status, commands = "Action instalada", m.details.View(), "Pendente de aprovação local.", "Esc Voltar"
		if m.updateFrom.revision != "" {
			header, status = "Action atualizada", "Pendente de nova aprovação."
		}
	}
	line := lipgloss.NewStyle().MaxWidth(m.width)
	switch height {
	case 1:
		return banner + line.Render(commands)
	case 2:
		return banner + line.Render(header) + "\n" + line.Render(commands)
	case 3:
		return banner + line.Render(header) + "\n" + line.Render(status) + "\n" + line.Render(commands)
	default:
		return banner + line.Render(titleStyle.Render(header)) + "\n" + body + "\n" + line.Render(status) + "\n" + line.Render(infoStyle.Render(commands))
	}
}

func (m catalogMenuModel) listView(height int) string {
	header := list.DefaultStyles().Title.Render("Catálogo de actions")
	commands := "↑/↓ Navegar · / Buscar · Enter Inspecionar · r Atualizar · q Sair"
	status := m.listStatus
	if m.refreshing {
		status = "Consultando publicação oficial…"
	}
	if m.inventoryFailed {
		status = strings.TrimSpace(status + " Estado local indisponível.")
	}
	switch {
	case m.search:
		header, commands = m.filter.View(), "Enter Aplicar · Esc Limpar · Ex.: grupo:linux estado:disponível"
	case m.filter.Value() != "":
		header += " · Busca: " + catalogMenuLine(m.filter.Value())
	}
	line := lipgloss.NewStyle().MaxWidth(m.width)
	if height <= 1 {
		return line.Render(commands)
	}
	parts := []string{line.Render(header), line.Render(infoStyle.Render(commands))}
	switch {
	case m.tableFits(height) && len(m.grid.Rows()) != 0:
		parts = append(parts, m.grid.View())
		if row := m.grid.SelectedRow(); row != nil && height >= 7 && m.descriptionClipped(row) {
			parts = append(parts, line.Render("Descrição: "+row[catalogDescriptionColumn]))
		}
	case height >= 4 && len(m.grid.Rows()) == 0:
		parts = append(parts, line.Render("Sem actions para exibir."))
	case height >= 4:
		parts = append(parts, line.Render("Amplie o terminal para ver as actions."))
	}
	if height >= 3 && status != "" {
		parts = append(parts, line.Render(infoStyle.Render(status)))
	}
	return strings.Join(parts, "\n")
}
