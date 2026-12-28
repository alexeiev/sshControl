package cmd

import (
	"context"
	"errors"
	"io"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/alexeiev/sshControl/config"
	"github.com/alexeiev/sshControl/internal/communitycatalog"
	"github.com/charmbracelet/bubbles/list"
	"github.com/charmbracelet/bubbles/textinput"
	tea "github.com/charmbracelet/bubbletea"
)

type fakeMenuCatalog struct {
	check func(context.Context) (communitycatalog.News, error)
	ack   func(context.Context, []string) error
}

func (f fakeMenuCatalog) CheckNews(ctx context.Context) (communitycatalog.News, error) {
	return f.check(ctx)
}

func (f fakeMenuCatalog) AcknowledgeNews(ctx context.Context, ids []string) error {
	return f.ack(ctx, ids)
}

func newCatalogTestMenu(ctx context.Context, catalog menuCatalog) model {
	items := []list.Item{
		hostItem{host: config.Host{Name: "alpha", Host: "a.example.org"}},
		hostItem{host: config.Host{Name: "beta", Host: "b.example.org"}},
	}
	hosts := list.New(items, list.NewDefaultDelegate(), 0, 0)
	hosts.SetShowStatusBar(false)
	hosts.SetFilteringEnabled(false)
	return model{
		list: hosts, filter: textinput.New(), cfg: &config.ConfigFile{}, allItems: items,
		catalog: catalog, catalogCtx: ctx,
	}
}

func TestMenuCatalogoAguardaFaixaVisivelParaConfirmar(t *testing.T) {
	ids := []string{"linux.health", "openshift.node_usage"}
	var acknowledged []string
	catalog := fakeMenuCatalog{
		check: func(context.Context) (communitycatalog.News, error) {
			return communitycatalog.News{IDs: ids, Initial: true}, nil
		},
		ack: func(_ context.Context, ids []string) error {
			acknowledged = append(acknowledged, ids...)
			return nil
		},
	}
	m := newCatalogTestMenu(t.Context(), catalog)
	updated, _ := m.Update(tea.WindowSizeMsg{Width: 24, Height: 11})
	m = updated.(model)
	updated, cmd := m.Update(m.Init()())
	m = updated.(model)
	if cmd != nil || strings.Contains(m.View(), "sc ai catalog list") {
		t.Fatal("terminal estreito recebeu ou confirmou aviso que não cabe")
	}

	updated, _ = m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune("/")})
	m = updated.(model)
	updated, _ = m.Update(tea.WindowSizeMsg{Width: 60, Height: 11})
	m = updated.(model)
	updated, _ = m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune("alpha")})
	m = updated.(model)
	if len(m.list.Items()) != 1 || strings.Contains(m.View(), "sc ai catalog list") || len(acknowledged) != 0 {
		t.Fatal("o aviso interferiu com o filtro de hosts")
	}

	perPage, height := m.list.Paginator.PerPage, m.list.Height()
	updated, cmd = m.Update(tea.KeyMsg{Type: tea.KeyEnter})
	m = updated.(model)
	if view := m.View(); !strings.Contains(view, "2 actions no catálogo · sc ai catalog list") ||
		!strings.Contains(view, "/ Enter q") || cmd == nil ||
		m.list.Paginator.PerPage != perPage || m.list.Height() != height || len(m.list.Items()) != 1 {
		t.Fatal("o aviso não foi renderizado com a paginação e o filtro preservados")
	}
	if len(acknowledged) != 0 {
		t.Fatal("o aviso foi confirmado antes do evento de renderização")
	}

	// Se o filtro voltar antes de o quadro ser exibido, a novidade fica pendente.
	updated, _ = m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune("/")})
	m = updated.(model)
	updated, ack := m.Update(cmd())
	m = updated.(model)
	if ack != nil || len(acknowledged) != 0 {
		t.Fatal("o filtro escondeu o aviso antes da confirmação")
	}
	updated, cmd = m.Update(tea.KeyMsg{Type: tea.KeyEnter})
	m = updated.(model)
	if cmd == nil {
		t.Fatal("a confirmação não foi reagendada após o filtro")
	}
	updated, ack = m.Update(cmd())
	m = updated.(model)
	if ack == nil {
		t.Fatal("o aviso renderizado não foi confirmado")
	}
	ack()
	if !slices.Equal(acknowledged, ids) {
		t.Fatalf("IDs confirmados: %v", acknowledged)
	}
	_, repeatedAck := m.Update(catalogNewsRenderedMsg{})
	if repeatedAck != nil {
		t.Fatal("o ACK foi emitido mais de uma vez")
	}
}

func TestMenuCatalogoNaoBloqueiaSaida(t *testing.T) {
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()

	started, finished := make(chan struct{}), make(chan struct{})
	catalog := fakeMenuCatalog{
		check: func(ctx context.Context) (communitycatalog.News, error) {
			close(started)
			<-ctx.Done()
			close(finished)
			return communitycatalog.News{}, ctx.Err()
		},
	}
	m := newCatalogTestMenu(ctx, catalog)
	p := tea.NewProgram(m, tea.WithInput(nil), tea.WithOutput(io.Discard), tea.WithoutRenderer())
	done := make(chan error, 1)
	go func() {
		_, err := p.Run()
		cancel()
		done <- err
	}()
	t.Cleanup(p.Kill)
	wait := time.After(5 * time.Second)
	select {
	case <-started:
	case <-wait:
		t.Fatal("a verificação do catálogo não iniciou")
	}
	go p.Send(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune("q")})
	select {
	case err := <-done:
		if err != nil {
			t.Fatal(err)
		}
	case <-wait:
		t.Fatal("o menu não respondeu enquanto a consulta estava pendente")
	}
	select {
	case <-finished:
	case <-wait:
		t.Fatal("a consulta não foi cancelada na saída")
	}
}

func TestMenuCatalogoFalhaSilenciosa(t *testing.T) {
	catalog := fakeMenuCatalog{
		check: func(context.Context) (communitycatalog.News, error) {
			return communitycatalog.News{}, errors.New("falha simulada")
		},
	}
	m := newCatalogTestMenu(t.Context(), catalog)
	if msg := m.Init()(); msg != nil {
		t.Fatalf("a falha de catálogo gerou mensagem na TUI: %v", msg)
	}
}
