package cmd

import (
	"context"
	"fmt"
	"os"
	"strings"
	"time"

	"github.com/alexeiev/sshControl/config"
	"github.com/alexeiev/sshControl/internal/communitycatalog"
	"github.com/charmbracelet/bubbles/list"
	"github.com/charmbracelet/bubbles/textinput"
	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"
)

// Estilos
var (
	titleStyle = lipgloss.NewStyle().
			Foreground(lipgloss.Color("#7D56F4")).
			Bold(true).
			Padding(0, 1)

	bannerStyle = lipgloss.NewStyle().
			Border(lipgloss.RoundedBorder()).
			BorderForeground(lipgloss.Color("#7D56F4")).
			Padding(0, 2).
			MarginBottom(1)

	infoStyle = lipgloss.NewStyle().
			Foreground(lipgloss.Color("#626262"))

	userInfoStyle = lipgloss.NewStyle().
			Foreground(lipgloss.Color("#04B575")).
			Bold(true)

	jumpHostEnabledStyle = lipgloss.NewStyle().
				Foreground(lipgloss.Color("#04B575")).
				Bold(true)

	jumpHostDisabledStyle = lipgloss.NewStyle().
				Foreground(lipgloss.Color("#FF6B6B"))

	connectionStyle = lipgloss.NewStyle().
			Foreground(lipgloss.Color("#04B575")).
			Bold(true).
			Padding(1, 2).
			Border(lipgloss.RoundedBorder()).
			BorderForeground(lipgloss.Color("#04B575"))
)

// hostItem implementa list.Item para trabalhar com bubbles/list
type hostItem struct {
	host          config.Host
	sshKeys       []string
	effectiveUser string
}

func (i hostItem) FilterValue() string {
	filterValue := i.host.Name + " " + i.host.Host
	// Adiciona tags ao valor de filtro para permitir busca por tag
	if len(i.host.Tags) > 0 {
		filterValue += " " + strings.Join(i.host.Tags, " ")
	}
	return filterValue
}

func (i hostItem) Title() string {
	return i.host.Name
}

func (i hostItem) Description() string {
	desc := i.host.Host
	if len(i.host.Tags) > 0 {
		desc += " [" + strings.Join(i.host.Tags, ", ") + "]"
	}
	return desc
}

type menuCatalog interface {
	CheckNews(context.Context) (communitycatalog.News, error)
	AcknowledgeNews(context.Context, []string) error
}

type catalogNewsMsg communitycatalog.News
type catalogNewsRenderedMsg struct{}

const menuKeyHint = "Pressione '/' para filtrar, 'Enter' para conectar, 'q' para sair"
const menuTimeFormat = "02/01/2006 15:04:05"

func renderMenuBanner(version string, fields ...string) string {
	heading := titleStyle.Render("🚀 SSH Control")
	if version != "" {
		heading += " " + infoStyle.Render(version)
	}
	return bannerStyle.Render(strings.Join(append([]string{heading}, fields...), "  |  "))
}

// model representa o estado da aplicação
type model struct {
	list            list.Model
	filter          textinput.Model
	filterActive    bool
	cfg             *config.ConfigFile
	selectedUser    *config.User
	jumpHost        *config.JumpHost
	allItems        []list.Item
	selectedHost    *config.Host
	selectedSSHKeys []string
	effectiveUser   string
	version         string
	quitting        bool
	proxyEnabled    bool
	verbose         bool
	hostKeyOptions  HostKeyOptions

	catalog           menuCatalog
	catalogCtx        context.Context
	catalogNews       communitycatalog.News
	catalogAckPending bool
	catalogAckSent    bool
}

// ShowInteractive exibe o menu interativo usando bubbletea
func ShowInteractive(cfg *config.ConfigFile, selectedUser *config.User, jumpHost *config.JumpHost, version string, proxyEnabled bool, verbose bool, hostKeys ...HostKeyOptions) {
	// Filtra hosts para TUI (exclui hosts com tag "autocreated")
	tuiHosts := cfg.GetHostsForTUI()

	if len(tuiHosts) == 0 {
		fmt.Println("Nenhum host configurado no arquivo config.yaml")
		return
	}

	// Cria os items da lista
	items := make([]list.Item, len(tuiHosts))

	// Determina o usuário efetivo para esta sessão
	effectiveUser := cfg.GetEffectiveUser(selectedUser)
	if effectiveUser == nil {
		fmt.Println("Erro: Nenhum usuário configurado")
		return
	}

	// Valida chaves SSH apenas do usuário efetivo
	config.ValidateEffectiveUserSSHKeys(effectiveUser)

	// Obtém as chaves SSH do usuário efetivo
	var sshKeys []string
	for _, key := range effectiveUser.SSHKeys {
		sshKeys = append(sshKeys, config.ExpandHomePath(key))
	}

	for i, h := range tuiHosts {
		items[i] = hostItem{
			host:          h,
			sshKeys:       sshKeys,
			effectiveUser: effectiveUser.Name,
		}
	}

	// Cria o filtro de texto
	ti := textinput.New()
	ti.Placeholder = "Filtrar hosts..."
	ti.CharLimit = 50

	// Cria a lista
	l := list.New(items, list.NewDefaultDelegate(), 0, 0)
	l.Title = "SSH Control - Selecione um host"
	l.SetShowStatusBar(false)
	l.SetFilteringEnabled(false)

	catalogCtx, cancelCatalog := context.WithCancel(context.Background())
	defer cancelCatalog()
	m := model{
		catalog:      communitycatalog.NewClient(),
		catalogCtx:   catalogCtx,
		list:         l,
		filter:       ti,
		filterActive: false,
		cfg:          cfg,
		selectedUser: selectedUser,
		jumpHost:     jumpHost,
		allItems:     items,
		version:      version,
		proxyEnabled: proxyEnabled,
		verbose:      verbose,
	}

	if len(hostKeys) > 0 {
		m.hostKeyOptions = hostKeys[0]
	}
	p := tea.NewProgram(m, tea.WithAltScreen())
	finalModel, err := p.Run()
	cancelCatalog()
	if err != nil {
		fmt.Fprintf(os.Stderr, "Erro ao executar o menu: %v\n", err)
		os.Exit(1)
	}

	// Conecta ao host selecionado
	if m, ok := finalModel.(model); ok && m.selectedHost != nil {
		// Busca as chaves SSH do jump host se estiver usando jump host
		var jumpHostSSHKeys []string
		if m.jumpHost != nil {
			jumpHostSSHKeys = m.cfg.GetJumpHostSSHKeys(m.jumpHost)
		}

		// Obtém configuração de proxy
		proxyAddress, proxyPort, proxyConfigured := m.cfg.Config.GetProxyConfig()
		proxyActive := m.proxyEnabled && proxyConfigured

		if !proxyActive && m.proxyEnabled {
			fmt.Fprintf(os.Stderr, "⚠️  Aviso: Proxy solicitado mas não configurado no config.yaml\n")
		}

		sshConn := NewSSHConnection(
			m.effectiveUser,
			m.selectedHost.Host,
			m.selectedHost.Port,
			m.selectedSSHKeys,
			"", // Senha vazia - será pedida interativamente se necessário
			m.jumpHost,
			jumpHostSSHKeys,
			"", // Modo interativo não executa comandos remotos
			proxyActive,
			proxyAddress,
			proxyPort,
			m.verbose,
			m.hostKeyOptions,
		)

		if err := sshConn.Connect(); err != nil {
			fmt.Fprintf(os.Stderr, "\n❌ Erro na conexão SSH: %v\n", err)
			os.Exit(1)
		}
	}
}

func (m model) Init() tea.Cmd {
	if m.catalog == nil {
		return nil
	}
	return func() tea.Msg {
		news, err := m.catalog.CheckNews(m.catalogCtx)
		if err != nil || len(news.IDs) == 0 {
			return nil
		}
		return catalogNewsMsg(news)
	}
}

func (m model) catalogNotice() string {
	if m.filterActive || m.quitting || m.selectedHost != nil || m.list.Height() < 2 || len(m.catalogNews.IDs) == 0 {
		return ""
	}
	var notice string
	count := len(m.catalogNews.IDs)
	switch {
	case m.catalogNews.Initial && count == 1:
		notice = "1 action no catálogo · sc ai catalog list"
	case m.catalogNews.Initial:
		notice = fmt.Sprintf("%d actions no catálogo · sc ai catalog list", count)
	case count == 1:
		notice = "1 nova action no catálogo · sc ai catalog list"
	default:
		notice = fmt.Sprintf("%d novas actions no catálogo · sc ai catalog list", count)
	}
	for _, keys := range []string{menuKeyHint, "/ filtra · Enter conecta · q sai", "/ Enter q"} {
		line := notice + "  |  " + keys
		if lipgloss.Width(line) <= m.list.Width() {
			return line
		}
	}
	return ""
}

func (m *model) queueCatalogAck() tea.Cmd {
	if m.catalogAckPending || m.catalogAckSent || m.catalogNotice() == "" {
		return nil
	}
	m.catalogAckPending = true
	// O renderer agrupa quadros. Dê tempo para exibir a faixa antes de confirmar.
	return tea.Tick(150*time.Millisecond, func(time.Time) tea.Msg { return catalogNewsRenderedMsg{} })
}

func (m model) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	switch msg := msg.(type) {
	case catalogNewsMsg:
		m.catalogNews = communitycatalog.News(msg)
		cmd := m.queueCatalogAck()
		return m, cmd
	case catalogNewsRenderedMsg:
		m.catalogAckPending = false
		if m.catalog == nil || m.catalogAckSent || m.catalogNotice() == "" {
			return m, nil
		}
		m.catalogAckSent = true
		return m, func() tea.Msg {
			_ = m.catalog.AcknowledgeNews(m.catalogCtx, m.catalogNews.IDs)
			return nil
		}
	case tea.KeyMsg:
		// Se está filtrando
		if m.filterActive {
			switch msg.String() {
			case "esc":
				m.filterActive = false
				m.filter.SetValue("")
				m.list.SetItems(m.allItems)
				cmd := m.queueCatalogAck()
				return m, cmd
			case "enter":
				m.filterActive = false
				cmd := m.queueCatalogAck()
				return m, cmd
			default:
				var cmd tea.Cmd
				m.filter, cmd = m.filter.Update(msg)
				m.applyFilter()
				return m, cmd
			}
		}

		// Navegação normal
		switch msg.String() {
		case "q", "ctrl+c":
			m.quitting = true
			return m, tea.Quit

		case "/":
			m.filterActive = true
			m.filter.Focus()
			return m, nil

		case "enter":
			if i, ok := m.list.SelectedItem().(hostItem); ok {
				m.selectedHost = &i.host
				m.selectedSSHKeys = i.sshKeys
				m.effectiveUser = i.effectiveUser
				return m, tea.Quit
			}
		}

	case tea.WindowSizeMsg:
		h, v := lipgloss.NewStyle().GetFrameSize()
		m.list.SetSize(msg.Width-h, msg.Height-v-8)
	}

	var cmd tea.Cmd
	m.list, cmd = m.list.Update(msg)
	ack := m.queueCatalogAck()
	return m, tea.Batch(cmd, ack)
}

func (m model) View() string {
	if m.quitting {
		return ""
	}

	// Informação do usuário SSH
	sshUserInfo := infoStyle.Render("not configured")
	if m.selectedUser != nil {
		sshUserInfo = userInfoStyle.Render(m.selectedUser.Name)
	} else if defaultUser := m.cfg.GetDefaultUser(); defaultUser != nil {
		sshUserInfo = userInfoStyle.Render(defaultUser.Name)
	}

	// Status do Jump Host
	jumpHostStatus := jumpHostDisabledStyle.Render("None")
	if m.jumpHost != nil {
		jumpHostStatus = jumpHostEnabledStyle.Render(m.jumpHost.Name)
	}

	// Status do Proxy
	_, proxyPort, proxyConfigured := m.cfg.Config.GetProxyConfig()
	proxyStatus := jumpHostDisabledStyle.Render("FALSE")
	if m.proxyEnabled && proxyConfigured {
		proxyStatus = jumpHostEnabledStyle.Render(fmt.Sprintf("TRUE (:%d)", proxyPort))
	} else if m.proxyEnabled && !proxyConfigured {
		proxyStatus = infoStyle.Render("Not Configured")
	}

	banner := renderMenuBanner(m.version,
		"SSH User: "+sshUserInfo,
		"Jump Host: "+jumpHostStatus,
		"Proxy: "+proxyStatus,
		time.Now().Format(menuTimeFormat),
	)

	// Filtro
	filterView := ""
	if m.filterActive {
		filterView = "\n" + m.filter.View() + "\n"
	} else if notice := m.catalogNotice(); notice != "" {
		filterView = "\n" + infoStyle.Render(notice) + "\n"
	} else {
		filterView = "\n" + infoStyle.Render(menuKeyHint) + "\n"
	}

	return banner + filterView + "\n" + m.list.View()
}

// applyFilter filtra os items baseado no texto digitado
// Termos separados por espaço são combinados (todos devem coincidir).
// Termos com '@' (ex: @web @prod) exigem que o host possua exatamente aquela tag.
func (m *model) applyFilter() {
	terms := strings.Fields(strings.ToLower(m.filter.Value()))
	if len(terms) == 0 {
		m.list.SetItems(m.allItems)
		return
	}

	var filtered []list.Item
	for _, item := range m.allItems {
		if hostMatchesFilter(item.(hostItem), terms) {
			filtered = append(filtered, item)
		}
	}

	m.list.SetItems(filtered)
}

// hostMatchesFilter verifica se o host atende a todos os termos do filtro
func hostMatchesFilter(item hostItem, terms []string) bool {
	filterValue := strings.ToLower(item.FilterValue())
	for _, term := range terms {
		if tag := strings.TrimPrefix(term, "@"); tag != term {
			if tag != "" && !item.host.HasTag(tag) {
				return false
			}
			continue
		}
		if !strings.Contains(filterValue, term) {
			return false
		}
	}
	return true
}
