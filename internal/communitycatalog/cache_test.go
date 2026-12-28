package communitycatalog

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

type cacheTestResponse struct {
	index  catalogIndex
	status int
}

type catalogCacheFixture struct {
	client       *Client
	baseDir      string
	now          atomic.Int64
	calls        atomic.Int64
	publications atomic.Int64
	response     atomic.Pointer[cacheTestResponse]
}

func newCatalogCacheFixture(t *testing.T) *catalogCacheFixture {
	t.Helper()
	fixture := &catalogCacheFixture{baseDir: t.TempDir()}
	fixture.now.Store(time.Unix(1750000000, 0).UnixNano())
	fixture.setIndex(testIndex(testAction, testRole))
	fixture.client = newCatalogTestClient(t, func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodGet {
			fixture.calls.Add(1)
		}
		response := fixture.response.Load()
		if response.status != 0 {
			w.WriteHeader(response.status)
			return
		}
		if r.Method == http.MethodHead {
			http.Redirect(w, r, catalogReleasePath+"download/"+response.index.Release+"/index.json", http.StatusFound)
			return
		}
		_ = json.NewEncoder(w).Encode(response.index)
	})
	fixture.client.cacheDir = func() (string, error) { return fixture.baseDir, nil }
	fixture.client.now = func() time.Time { return time.Unix(0, fixture.now.Load()) }
	return fixture
}

func (fixture *catalogCacheFixture) setIndex(index catalogIndex) {
	index.Release = fmt.Sprintf("catalog-%040x", fixture.publications.Add(1))
	fixture.response.Store(&cacheTestResponse{index: index})
}

func (fixture *catalogCacheFixture) cacheFile() string {
	return filepath.Join(fixture.baseDir, catalogCacheDir, catalogCacheFile)
}

func cacheTestData(t *testing.T, path string) []byte {
	t.Helper()
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return data
}

func TestListCachedLifetimeAndForcedRefresh(t *testing.T) {
	fixture := newCatalogCacheFixture(t)
	client := fixture.client
	entries, stale, err := client.ListCached(t.Context(), false)
	if err != nil || stale || len(entries) != 1 || fixture.calls.Load() != 1 {
		t.Fatalf("primeira consulta = %v, %v, %v; chamadas = %d", entries, stale, err, fixture.calls.Load())
	}
	for path, mode := range map[string]os.FileMode{fixture.cacheFile(): 0600, filepath.Dir(fixture.cacheFile()): 0700} {
		info, err := os.Stat(path)
		if err != nil || info.Mode().Perm() != mode {
			t.Fatalf("modo de %q = %v, %v; esperava %o", path, info, err, mode)
		}
	}
	before := cacheTestData(t, fixture.cacheFile())

	fixture.now.Add(int64(cacheTTL - time.Nanosecond))
	fixture.response.Store(&cacheTestResponse{status: http.StatusServiceUnavailable})
	entries, stale, err = client.ListCached(t.Context(), false)
	if err != nil || stale || len(entries) != 1 || fixture.calls.Load() != 1 {
		t.Fatalf("consulta com cache recente = %v, %v, %v; chamadas = %d", entries, stale, err, fixture.calls.Load())
	}

	fixture.now.Add(int64(time.Nanosecond))
	entries, stale, err = client.ListCached(t.Context(), false)
	if err != nil || !stale || len(entries) != 1 || fixture.calls.Load() != 2 {
		t.Fatalf("consulta com cache vencido = %v, %v, %v; chamadas = %d", entries, stale, err, fixture.calls.Load())
	}
	_, _, err = client.ListCached(t.Context(), true)
	if err == nil || !strings.Contains(err.Error(), "HTTP 503") || fixture.calls.Load() != 3 {
		t.Fatalf("consulta forçada = %v; chamadas = %d", err, fixture.calls.Load())
	}
	if after := cacheTestData(t, fixture.cacheFile()); !bytes.Equal(before, after) {
		t.Fatalf("origem indisponível alterou o cache: %s", after)
	}

	updated := testIndex(testAction, testRole)
	updated.Actions[0].Version = "1.1.0"
	fixture.setIndex(updated)
	entries, stale, err = client.ListCached(t.Context(), true)
	if err != nil || stale || len(entries) != 1 || entries[0].Version != "1.1.0" || fixture.calls.Load() != 4 {
		t.Fatalf("atualização forçada = %v, %v, %v; chamadas = %d", entries, stale, err, fixture.calls.Load())
	}
}

func TestListCachedRevalidatesTheStoredIndex(t *testing.T) {
	fixture := newCatalogCacheFixture(t)
	if _, _, err := fixture.client.ListCached(t.Context(), false); err != nil {
		t.Fatal(err)
	}
	state, err := fixture.client.readCache()
	if err != nil {
		t.Fatal(err)
	}
	state.Index.Actions[0].RoleSHA256 = strings.Repeat("Z", 64)
	invalid, err := json.Marshal(state)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(fixture.cacheFile(), invalid, 0600); err != nil {
		t.Fatal(err)
	}

	fixture.response.Store(&cacheTestResponse{status: http.StatusServiceUnavailable})
	if entries, stale, err := fixture.client.ListCached(t.Context(), false); err == nil || stale || len(entries) != 0 {
		t.Fatalf("índice inválido foi usado como fallback: %v, %v, %v", entries, stale, err)
	}
	if after := cacheTestData(t, fixture.cacheFile()); !bytes.Equal(after, invalid) {
		t.Fatalf("erro remoto mudou o cache inválido: %q", after)
	}

	fixture.setIndex(testIndex(testAction, testRole))
	entries, stale, err := fixture.client.ListCached(t.Context(), false)
	if err != nil || stale || len(entries) != 1 || entries[0].RoleSHA256 != testIndex(testAction, testRole).Actions[0].RoleSHA256 {
		t.Fatalf("recuperação do cache = %v, %v, %v", entries, stale, err)
	}
	if _, err := fixture.client.readCache(); err != nil {
		t.Fatal(err)
	}
}

func TestListCachedCanReadLiveWithoutUsableCache(t *testing.T) {
	fixture := newCatalogCacheFixture(t)
	outside := t.TempDir()
	cacheDir := filepath.Join(fixture.baseDir, catalogCacheDir)
	if err := os.Symlink(outside, cacheDir); err != nil {
		t.Fatal(err)
	}
	entries, stale, err := fixture.client.ListCached(t.Context(), false)
	if err != nil || stale || len(entries) != 1 || fixture.calls.Load() != 1 {
		t.Fatalf("consulta com cache indisponível = %v, %v, %v; chamadas = %d", entries, stale, err, fixture.calls.Load())
	}
	outsideEntries, err := os.ReadDir(outside)
	if err != nil || len(outsideEntries) != 0 {
		t.Fatalf("cache gravou através de link: %v, %v", outsideEntries, err)
	}
}

func TestListCachedRejectsLinksToFilesInsideCacheRoot(t *testing.T) {
	for _, link := range []struct {
		name   string
		create func(string, string) error
	}{
		{name: "link simbólico", create: os.Symlink},
		{name: "link físico", create: os.Link},
	} {
		t.Run(link.name, func(t *testing.T) {
			fixture := newCatalogCacheFixture(t)
			if _, _, err := fixture.client.ListCached(t.Context(), false); err != nil {
				t.Fatal(err)
			}
			path := fixture.cacheFile()
			origin := filepath.Join(filepath.Dir(path), "original.json")
			if err := os.Rename(path, origin); err != nil {
				t.Fatal(err)
			}
			if err := link.create(origin, path); err != nil {
				t.Fatal(err)
			}
			before := cacheTestData(t, origin)
			fixture.response.Store(&cacheTestResponse{status: http.StatusServiceUnavailable})
			if entries, stale, err := fixture.client.ListCached(t.Context(), false); err == nil || stale || len(entries) != 0 {
				t.Fatalf("cache conseguiu ler arquivo por link: %v, %v, %v", entries, stale, err)
			}
			fixture.setIndex(catalogIndexForIDs("linux.atual"))
			entries, stale, err := fixture.client.ListCached(t.Context(), false)
			if err != nil || stale || len(entries) != 1 || entries[0].ID != "linux.atual" {
				t.Fatalf("consulta com arquivo de cache indisponível = %v, %v, %v", entries, stale, err)
			}
			if after := cacheTestData(t, origin); !bytes.Equal(after, before) {
				t.Fatalf("consulta alterou o arquivo de destino: %q", after)
			}
		})
	}
}

func catalogIndexForIDs(ids ...string) catalogIndex {
	index := testIndex(testAction, testRole)
	template := index.Actions[0]
	index.Actions = []Entry{}
	for _, id := range ids {
		template.ID = id
		index.Actions = append(index.Actions, template)
	}
	return index
}

func assertCacheNews(t *testing.T, client *Client, initial bool, ids ...string) {
	t.Helper()
	news, err := client.CheckNews(t.Context())
	if err != nil || news.Initial != initial || !slices.Equal(news.IDs, ids) {
		t.Fatalf("novidades = %+v, %v; esperava %v (inicial: %v)", news, err, ids, initial)
	}
}

func TestCacheNewsPersistsUntilAcknowledged(t *testing.T) {
	fixture := newCatalogCacheFixture(t)
	client := fixture.client
	fixture.setIndex(catalogIndexForIDs("linux.second", "linux.first"))
	if _, _, err := client.ListCached(t.Context(), false); err != nil {
		t.Fatal(err)
	}
	assertCacheNews(t, client, true, "linux.first", "linux.second")
	assertCacheNews(t, client, true, "linux.first", "linux.second")
	if err := client.AcknowledgeNews(t.Context(), []string{"linux.first", "linux.unknown"}); err != nil {
		t.Fatal(err)
	}
	assertCacheNews(t, client, false, "linux.second")
	before := cacheTestData(t, fixture.cacheFile())
	if err := client.AcknowledgeNews(t.Context(), []string{"linux.first"}); err != nil {
		t.Fatal(err)
	}
	if after := cacheTestData(t, fixture.cacheFile()); !bytes.Equal(after, before) {
		t.Fatalf("ACK repetido alterou o cache: %q", after)
	}
	if err := client.AcknowledgeNews(t.Context(), []string{"linux.second"}); err != nil {
		t.Fatal(err)
	}
	assertCacheNews(t, client, false)
	if fixture.calls.Load() != 1 {
		t.Fatalf("consultas da mesma release baixaram o índice %d vezes", fixture.calls.Load())
	}

	updated := catalogIndexForIDs("linux.first", "linux.second")
	updated.Actions[0].Version = "2.0.0"
	fixture.now.Add(int64(cacheTTL))
	fixture.setIndex(updated)
	assertCacheNews(t, client, false)

	fixture.now.Add(int64(cacheTTL))
	fixture.setIndex(catalogIndexForIDs("linux.first", "linux.second", "linux.third"))
	assertCacheNews(t, client, false, "linux.third")

	fixture.now.Add(int64(cacheTTL))
	fixture.setIndex(catalogIndexForIDs("linux.first", "linux.fourth", "linux.third"))
	assertCacheNews(t, client, false, "linux.fourth", "linux.third")
	if err := client.AcknowledgeNews(t.Context(), []string{"linux.third"}); err != nil {
		t.Fatal(err)
	}
	assertCacheNews(t, client, false, "linux.fourth")

	fixture.now.Add(int64(cacheTTL))
	fixture.setIndex(catalogIndexForIDs("linux.first", "linux.third"))
	assertCacheNews(t, client, false)
}

func TestCacheNewsAcknowledgesInitialNoticeWhenNewIDsArrive(t *testing.T) {
	fixture := newCatalogCacheFixture(t)
	client := fixture.client
	fixture.setIndex(catalogIndexForIDs("linux.first", "linux.second"))
	initial, err := client.CheckNews(t.Context())
	if err != nil || !initial.Initial || !slices.Equal(initial.IDs, []string{"linux.first", "linux.second"}) {
		t.Fatalf("aviso inicial = %+v, %v", initial, err)
	}

	fixture.now.Add(int64(cacheTTL))
	fixture.setIndex(catalogIndexForIDs("linux.first", "linux.second", "linux.third"))
	if _, _, err := client.ListCached(t.Context(), true); err != nil {
		t.Fatal(err)
	}
	if err := client.AcknowledgeNews(t.Context(), initial.IDs); err != nil {
		t.Fatal(err)
	}
	assertCacheNews(t, client, false, "linux.third")
}

func TestCacheConcurrentRefreshDoesNotReplaceNewerIndexOrResurrectAck(t *testing.T) {
	dir := t.TempDir()
	var now atomic.Int64
	now.Store(time.Unix(1750000000, 0).UnixNano())
	var requests atomic.Int64
	olderStarted := make(chan struct{})
	unblockOlder := make(chan struct{})
	client := newCatalogTestClient(t, func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodHead {
			tag := testRelease
			if requests.Load() >= 3 {
				tag = nextTestRelease
			}
			http.Redirect(w, r, releaseIndexPath(tag), http.StatusFound)
			return
		}
		index := catalogIndexForIDs("linux.first")
		switch requests.Add(1) {
		case 2:
			index = catalogIndexForIDs("linux.first", "linux.older")
			index.Release = "catalog-1111111111111111111111111111111111111111"
			close(olderStarted)
			select {
			case <-unblockOlder:
			case <-r.Context().Done():
				return
			}
		case 3:
			index = catalogIndexForIDs("linux.first", "linux.current")
			index.Release = nextTestRelease
		}
		_ = json.NewEncoder(w).Encode(index)
	})
	client.cacheDir = func() (string, error) { return dir, nil }
	client.now = func() time.Time { return time.Unix(0, now.Load()) }
	assertCacheNews(t, client, true, "linux.first")
	if err := client.AcknowledgeNews(t.Context(), []string{"linux.first"}); err != nil {
		t.Fatal(err)
	}

	now.Add(int64(time.Hour))
	olderDone := make(chan error, 1)
	go func() {
		_, _, err := client.ListCached(t.Context(), true)
		olderDone <- err
	}()
	select {
	case <-olderStarted:
	case <-time.After(5 * time.Second):
		t.Fatal("atualização anterior não chegou ao servidor")
	}
	var release sync.Once
	unblock := func() { release.Do(func() { close(unblockOlder) }) }
	defer unblock()

	now.Add(int64(time.Hour))
	if _, _, err := client.ListCached(t.Context(), true); err != nil {
		t.Fatal(err)
	}
	assertCacheNews(t, client, false, "linux.current")
	if err := client.AcknowledgeNews(t.Context(), []string{"linux.current"}); err != nil {
		t.Fatal(err)
	}

	// Libera a resposta antiga depois de gravar o ACK da publicação atual.
	unblock()
	select {
	case err := <-olderDone:
		if err != nil {
			t.Fatal(err)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("atualização anterior não terminou")
	}
	assertCacheNews(t, client, false)
	state, err := client.readCache()
	if err != nil || len(state.Index.Actions) != 2 || state.Index.Actions[0].ID != "linux.current" || requests.Load() != 3 {
		t.Fatalf("publicação após concorrência = %+v, %v; chamadas = %d", state, err, requests.Load())
	}
}

func TestCacheCancellationKeepsLastValidIndex(t *testing.T) {
	dir := t.TempDir()
	var calls atomic.Int64
	started := make(chan struct{})
	client := newCatalogTestClient(t, func(w http.ResponseWriter, r *http.Request) {
		if calls.Add(1) == 1 {
			_ = json.NewEncoder(w).Encode(testIndex(testAction, testRole))
			return
		}
		w.WriteHeader(http.StatusOK)
		w.(http.Flusher).Flush()
		close(started)
		<-r.Context().Done()
	})
	client.cacheDir = func() (string, error) { return dir, nil }
	if _, _, err := client.ListCached(t.Context(), false); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(dir, catalogCacheDir, catalogCacheFile)
	before := cacheTestData(t, path)
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()

	done := make(chan error, 1)
	go func() {
		_, _, err := client.ListCached(ctx, true)
		done <- err
	}()
	select {
	case <-started:
	case <-time.After(5 * time.Second):
		t.Fatal("consulta forçada não chegou ao servidor")
	}
	cancel()
	select {
	case err := <-done:
		if !errors.Is(err, context.Canceled) {
			t.Fatalf("erro ao cancelar = %v", err)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("consulta HTTP não foi cancelada")
	}
	if after := cacheTestData(t, path); !bytes.Equal(before, after) {
		t.Fatalf("cancelamento alterou o cache: %q", after)
	}
}
