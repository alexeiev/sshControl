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
	"sync/atomic"
	"testing"
	"time"
)

const nextTestRelease = "catalog-fedcba9876543210fedcba9876543210fedcba98"

func releaseIndexPath(tag string) string {
	return catalogReleasePath + "download/" + tag + "/index.json"
}

func releaseTestClient(t *testing.T, handler http.HandlerFunc) (*Client, *atomic.Int64, string) {
	t.Helper()
	cacheDir := t.TempDir()
	client := newCatalogTestClient(t, handler)
	var clock atomic.Int64
	clock.Store(time.Unix(1750000000, 0).UnixNano())
	client.cacheDir = func() (string, error) { return cacheDir, nil }
	client.now = func() time.Time { return time.Unix(0, clock.Load()) }
	return client, &clock, filepath.Join(cacheDir, catalogCacheDir, catalogCacheFile)
}

func TestCatalogSameReleaseRevalidatesFreshCacheWithoutDownload(t *testing.T) {
	index := catalogIndexForIDs("linux.first", "linux.second")
	var heads, gets atomic.Int64
	client, clock, _ := releaseTestClient(t, func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != catalogReleasePath+"latest/download/index.json" || r.Header.Get("Cache-Control") != "no-cache" {
			t.Errorf("pedido inesperado: %s %s, Cache-Control %q", r.Method, r.URL.Path, r.Header.Get("Cache-Control"))
			http.NotFound(w, r)
			return
		}
		if r.Method == http.MethodHead {
			heads.Add(1)
			http.Redirect(w, r, releaseIndexPath(index.Release), http.StatusFound)
			return
		}
		gets.Add(1)
		_ = json.NewEncoder(w).Encode(index)
	})
	if _, err := client.CachedEntries(); err == nil || heads.Load()+gets.Load() != 0 {
		t.Fatalf("leitura local sem cache = %v; chamadas HEAD/GET = %d/%d", err, heads.Load(), gets.Load())
	}
	assertCacheNews(t, client, true, "linux.first", "linux.second")
	if heads.Load() != 0 || gets.Load() != 1 {
		t.Fatalf("primeira consulta fez HEAD/GET %d/%d; esperava 0/1", heads.Load(), gets.Load())
	}
	start := client.now()
	clock.Add(int64(time.Hour))
	entries, err := client.CachedEntries()
	if err != nil || len(entries) != 2 || heads.Load() != 0 || gets.Load() != 1 {
		t.Fatalf("leitura local = %+v, %v; chamadas HEAD/GET %d/%d", entries, err, heads.Load(), gets.Load())
	}

	assertCacheNews(t, client, true, "linux.first", "linux.second")
	updated, err := client.readCache()
	if err != nil || !updated.FetchedAt.Equal(start.Add(time.Hour)) || heads.Load() != 1 || gets.Load() != 1 {
		t.Fatalf("cache confirmado = %+v, %v; chamadas HEAD/GET %d/%d", updated, err, heads.Load(), gets.Load())
	}
	if err := client.AcknowledgeNews(t.Context(), []string{"linux.first"}); err != nil {
		t.Fatal(err)
	}
	entries, cached, err := client.RefreshCatalog(t.Context())
	if err != nil || cached || len(entries) != 2 || heads.Load() != 2 || gets.Load() != 1 {
		t.Fatalf("consulta com tag igual = %+v, %v, %v; chamadas HEAD/GET %d/%d", entries, cached, err, heads.Load(), gets.Load())
	}
	state, err := client.readCache()
	if err != nil || state.News.Initial || !slices.Equal(state.News.IDs, []string{"linux.second"}) {
		t.Fatalf("confirmação da release alterou as novidades = %+v, %v", state.News, err)
	}
}

func TestCatalogNewReleaseDownloadsPinnedIndex(t *testing.T) {
	old := catalogIndexForIDs("linux.first")
	next := catalogIndexForIDs("linux.first", "linux.second")
	next.Release = nextTestRelease
	var latestGets, pinnedGets, heads atomic.Int64
	client, clock, _ := releaseTestClient(t, func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.Method == http.MethodHead && r.URL.Path == catalogReleasePath+"latest/download/index.json":
			heads.Add(1)
			w.Header().Set("Location", "../../download/"+next.Release+"/index.json")
			w.WriteHeader(http.StatusFound)
		case r.Method == http.MethodGet && r.URL.Path == catalogReleasePath+"latest/download/index.json":
			latestGets.Add(1)
			_ = json.NewEncoder(w).Encode(old)
		case r.Method == http.MethodGet && r.URL.Path == releaseIndexPath(next.Release):
			pinnedGets.Add(1)
			_ = json.NewEncoder(w).Encode(next)
		default:
			t.Errorf("pedido inesperado %s %s", r.Method, r.URL.Path)
			http.NotFound(w, r)
		}
	})
	assertCacheNews(t, client, true, "linux.first")
	if err := client.AcknowledgeNews(t.Context(), []string{"linux.first"}); err != nil {
		t.Fatal(err)
	}
	clock.Add(int64(time.Hour))
	assertCacheNews(t, client, false, "linux.second")
	state, err := client.readCache()
	if err != nil || state.Index.Release != nextTestRelease || len(state.Index.Actions) != 2 ||
		latestGets.Load() != 1 || pinnedGets.Load() != 1 || heads.Load() != 1 {
		t.Fatalf("atualização para nova release: %+v, %v; latest GET=%d fixado GET=%d HEAD=%d",
			state, err, latestGets.Load(), pinnedGets.Load(), heads.Load())
	}
}

func TestCatalogInvalidReleaseDoesNotReplaceFreshCache(t *testing.T) {
	for _, tc := range []struct {
		name, location string
		headStatus     int
		download       bool
	}{
		{name: "origem fora do GitHub", location: "https://example.org" + releaseIndexPath(nextTestRelease)},
		{name: "host de assets no primeiro redirecionamento", location: "https://release-assets.githubusercontent.com" + releaseIndexPath(nextTestRelease)},
		{name: "HTTP", location: "http://github.com" + releaseIndexPath(nextTestRelease)},
		{name: "repositório diferente", location: strings.Replace(releaseIndexPath(nextTestRelease), "alexeiev", "other", 1)},
		{name: "tag inválida", location: releaseIndexPath("catalog-main")},
		{name: "caminho escapado", location: strings.Replace(releaseIndexPath(nextTestRelease), "catalog-", "%63atalog-", 1)},
		{name: "query inesperada", location: releaseIndexPath(nextTestRelease) + "?tag=other"},
		{name: "sem Location"},
		{name: "falha HTTP", headStatus: http.StatusServiceUnavailable},
		{name: "índice com release diferente", location: releaseIndexPath(nextTestRelease), download: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			old := catalogIndexForIDs("linux.first")
			var heads, pinnedGets atomic.Int64
			client, clock, cachePath := releaseTestClient(t, func(w http.ResponseWriter, r *http.Request) {
				switch {
				case r.Method == http.MethodHead && r.URL.Path == catalogReleasePath+"latest/download/index.json":
					heads.Add(1)
					if tc.headStatus != 0 {
						w.WriteHeader(tc.headStatus)
					} else {
						w.Header().Set("Location", tc.location)
						w.WriteHeader(http.StatusFound)
					}
				case r.Method == http.MethodGet && r.URL.Path == catalogReleasePath+"latest/download/index.json":
					_ = json.NewEncoder(w).Encode(old)
				case tc.download && r.Method == http.MethodGet && r.URL.Path == releaseIndexPath(nextTestRelease):
					pinnedGets.Add(1)
					_ = json.NewEncoder(w).Encode(catalogIndexForIDs("linux.other"))
				default:
					t.Errorf("pedido inesperado %s %s", r.Method, r.URL.Path)
					http.NotFound(w, r)
				}
			})
			if _, _, err := client.ListCached(t.Context(), false); err != nil {
				t.Fatal(err)
			}
			before := cacheTestData(t, cachePath)
			clock.Add(int64(time.Hour))
			entries, cached, err := client.RefreshCatalog(t.Context())
			if err != nil || !cached || len(entries) != 1 || entries[0].ID != "linux.first" {
				t.Fatalf("release inválida = %+v, %v, %v", entries, cached, err)
			}
			assertCacheNews(t, client, true, "linux.first")
			if heads.Load() != 2 || (pinnedGets.Load() == 2) != tc.download {
				t.Fatalf("chamadas inesperadas: HEAD=%d GET fixado=%d", heads.Load(), pinnedGets.Load())
			}
			if after := cacheTestData(t, cachePath); !bytes.Equal(before, after) {
				t.Fatalf("release inválida modificou o cache: %q", after)
			}
		})
	}
}

func TestCatalogFallsBackToOfficialGETIfHeadUnsupported(t *testing.T) {
	for _, code := range []int{http.StatusMethodNotAllowed, http.StatusNotImplemented} {
		t.Run(fmt.Sprint(code), func(t *testing.T) {
			var gets, heads atomic.Int64
			client, clock, _ := releaseTestClient(t, func(w http.ResponseWriter, r *http.Request) {
				if r.URL.Path != catalogReleasePath+"latest/download/index.json" || r.Header.Get("Cache-Control") != "no-cache" {
					t.Errorf("pedido fora de latest sem cache: %s %s", r.Method, r.URL.Path)
					http.NotFound(w, r)
					return
				}
				if r.Method == http.MethodHead {
					heads.Add(1)
					w.WriteHeader(code)
					return
				}
				index := catalogIndexForIDs("linux.first")
				if gets.Add(1) > 1 {
					index = catalogIndexForIDs("linux.first", "linux.second")
					index.Release = nextTestRelease
				}
				_ = json.NewEncoder(w).Encode(index)
			})
			assertCacheNews(t, client, true, "linux.first")
			if err := client.AcknowledgeNews(t.Context(), []string{"linux.first"}); err != nil {
				t.Fatal(err)
			}
			clock.Add(int64(time.Hour))
			assertCacheNews(t, client, false, "linux.second")
			if heads.Load() != 1 || gets.Load() != 2 {
				t.Fatalf("chamadas inesperadas: HEAD=%d GET=%d", heads.Load(), gets.Load())
			}
		})
	}
}

func TestCatalogConcurrentConfirmationDoesNotDisplaceNewRelease(t *testing.T) {
	for _, tc := range []struct {
		name      string
		cli       bool
		sameFirst bool
	}{
		{name: "HEAD confirma antes da publicação", sameFirst: true},
		{name: "HEAD confirma depois da publicação"},
		{name: "GET da CLI confirma antes da publicação", cli: true, sameFirst: true},
		{name: "GET da CLI confirma depois da publicação", cli: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			testCatalogConcurrentConfirmation(t, tc.cli, tc.sameFirst)
		})
	}
}

func testCatalogConcurrentConfirmation(t *testing.T, cli, sameFirst bool) {
	t.Helper()
	old := catalogIndexForIDs("linux.first", "linux.second")
	next := catalogIndexForIDs("linux.first", "linux.second", "linux.third")
	next.Release = nextTestRelease
	pinnedStarted, sameStarted := make(chan struct{}), make(chan struct{})
	allowPinned, allowSame := make(chan struct{}), make(chan struct{})
	var heads, latestGets atomic.Int64
	client, clock, path := releaseTestClient(t, func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.Method == http.MethodHead && r.URL.Path == catalogReleasePath+"latest/download/index.json":
			if heads.Add(1) == 1 {
				http.Redirect(w, r, releaseIndexPath(next.Release), http.StatusFound)
				return
			}
			close(sameStarted)
			select {
			case <-allowSame:
				http.Redirect(w, r, releaseIndexPath(old.Release), http.StatusFound)
			case <-r.Context().Done():
			}
		case r.Method == http.MethodGet && r.URL.Path == catalogReleasePath+"latest/download/index.json":
			if latestGets.Add(1) > 1 {
				close(sameStarted)
				select {
				case <-allowSame:
				case <-r.Context().Done():
					return
				}
			}
			_ = json.NewEncoder(w).Encode(old)
		case r.Method == http.MethodGet && r.URL.Path == releaseIndexPath(next.Release):
			close(pinnedStarted)
			select {
			case <-allowPinned:
				_ = json.NewEncoder(w).Encode(next)
			case <-r.Context().Done():
			}
		default:
			t.Errorf("pedido inesperado %s %s", r.Method, r.URL.Path)
			http.NotFound(w, r)
		}
	})
	assertCacheNews(t, client, true, "linux.first", "linux.second")

	// Começa com o formato da tarefa 13, que guarda apenas a data de consulta.
	legacy, err := client.readCache()
	if err != nil {
		t.Fatal(err)
	}
	legacy.IndexFetchedAt = time.Time{}
	data, err := json.Marshal(legacy)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, data, 0600); err != nil {
		t.Fatal(err)
	}

	clock.Add(int64(time.Hour))
	updatedAt := client.now()
	newDone := make(chan error, 1)
	go func() {
		_, _, err := client.RefreshCatalog(t.Context())
		newDone <- err
	}()
	select {
	case <-pinnedStarted:
	case <-time.After(5 * time.Second):
		t.Fatal("atualização da nova release não chegou ao servidor")
	}

	clock.Add(int64(time.Hour))
	revalidatedAt := client.now()
	type checkResult struct {
		entries []Entry
		err     error
	}
	sameDone := make(chan checkResult, 1)
	go func() {
		if cli {
			entries, _, err := client.ListCached(t.Context(), true)
			sameDone <- checkResult{entries, err}
			return
		}
		entries, _, err := client.RefreshCatalog(t.Context())
		sameDone <- checkResult{entries, err}
	}()
	select {
	case <-sameStarted:
	case <-time.After(5 * time.Second):
		t.Fatal("revalidação da release anterior não chegou ao servidor")
	}

	if err := client.AcknowledgeNews(t.Context(), []string{"linux.first"}); err != nil {
		t.Fatal(err)
	}
	finishSame := func(wantEntries int) {
		close(allowSame)
		select {
		case result := <-sameDone:
			if result.err != nil || len(result.entries) != wantEntries {
				t.Fatalf("revalidação concorrente = %+v, %v; esperava %d entradas", result.entries, result.err, wantEntries)
			}
		case <-time.After(5 * time.Second):
			t.Fatal("revalidação da release anterior não terminou")
		}
	}

	if sameFirst {
		finishSame(2)
		state, err := client.readCache()
		if err != nil || state.Index.Release != old.Release ||
			!legacy.FetchedAt.Equal(state.IndexFetchedAt) || !revalidatedAt.Equal(state.FetchedAt) {
			t.Fatalf("a revalidação mudou a versão recebida: %+v, %v", state, err)
		}
	}

	close(allowPinned)
	select {
	case err := <-newDone:
		if err != nil {
			t.Fatal(err)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("atualização da nova release não terminou")
	}
	if !sameFirst {
		finishSame(3)
	}

	state, err := client.readCache()
	if err != nil || state.Index.Release != next.Release ||
		!updatedAt.Equal(state.IndexFetchedAt) || !updatedAt.Equal(state.FetchedAt) ||
		state.News.Initial || !slices.Equal(state.News.IDs, []string{"linux.second", "linux.third"}) {
		t.Fatalf("confirmação anterior deslocou a release ou os avisos: %+v, %v", state, err)
	}
}

func TestCatalogReleaseCancellationKeepsPendingNewsAndTimestamp(t *testing.T) {
	old := catalogIndexForIDs("linux.first", "linux.second")
	pinnedStarted := make(chan struct{})
	client, clock, path := releaseTestClient(t, func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.Method == http.MethodHead && r.URL.Path == catalogReleasePath+"latest/download/index.json":
			http.Redirect(w, r, releaseIndexPath(nextTestRelease), http.StatusFound)
		case r.Method == http.MethodGet && r.URL.Path == catalogReleasePath+"latest/download/index.json":
			_ = json.NewEncoder(w).Encode(old)
		case r.Method == http.MethodGet && r.URL.Path == releaseIndexPath(nextTestRelease):
			w.WriteHeader(http.StatusOK)
			w.(http.Flusher).Flush()
			close(pinnedStarted)
			<-r.Context().Done()
		default:
			t.Errorf("pedido inesperado %s %s", r.Method, r.URL.Path)
			http.NotFound(w, r)
		}
	})
	assertCacheNews(t, client, true, "linux.first", "linux.second")
	before := cacheTestData(t, path)
	clock.Add(int64(time.Hour))

	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	finished := make(chan error, 1)
	go func() {
		_, _, err := client.RefreshCatalog(ctx)
		finished <- err
	}()
	select {
	case <-pinnedStarted:
	case <-time.After(5 * time.Second):
		t.Fatal("download da release fixada não chegou ao servidor")
	}
	cancel()
	select {
	case err := <-finished:
		if !errors.Is(err, context.Canceled) {
			t.Fatalf("erro ao cancelar = %v; esperava contexto cancelado", err)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("download da release fixada não foi cancelado")
	}
	if after := cacheTestData(t, path); !bytes.Equal(before, after) {
		t.Fatalf("cancelamento alterou o cache: %q", after)
	}
}
