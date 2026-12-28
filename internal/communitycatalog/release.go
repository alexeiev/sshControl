package communitycatalog

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"strings"
	"time"
)

var errReleaseHeadUnsupported = errors.New("a origem do catálogo não aceita HEAD")

// CachedEntries lê somente o índice local, em ordem de ID.
func (c *Client) CachedEntries() ([]Entry, error) {
	state, err := c.readCache()
	if err != nil {
		return nil, err
	}
	return state.Index.Actions, nil
}

// RefreshCatalog revalida a publicação oficial. Cached indica uso da cópia após falha.
func (c *Client) RefreshCatalog(ctx context.Context) (entries []Entry, cached bool, err error) {
	state, cached, err := c.revalidateCatalog(ctx, true)
	if err != nil {
		return nil, false, err
	}
	return state.Index.Actions, cached, nil
}

func (c *Client) revalidateCatalog(ctx context.Context, allowUnstored bool) (cacheState, bool, error) {
	if err := ctx.Err(); err != nil {
		return cacheState{}, false, err
	}
	before, readErr := c.readCache()
	started := c.now().UTC()
	requestCtx, cancel := context.WithTimeout(ctx, catalogTimeout)
	defer cancel()
	index, unchanged, err := c.inspectRelease(requestCtx, before.Index.Release)
	if err == nil {
		var state cacheState
		if unchanged {
			state, err = c.confirmCachedRelease(ctx, before.Index.Release, started)
		} else {
			state, err = c.recordIndex(ctx, index, started)
		}
		if err == nil {
			return state, false, nil
		}
		if !unchanged && allowUnstored && ctx.Err() == nil {
			return cacheState{Index: index}, false, nil
		}
	}

	if ctx.Err() != nil {
		return cacheState{}, false, ctx.Err()
	}
	// Outra consulta pode ter atualizado o cache enquanto a origem era consultada.
	if latest, latestErr := c.readCache(); latestErr == nil {
		return latest, true, nil
	}
	if readErr == nil {
		return before, true, nil
	}
	return cacheState{}, false, err
}

func (c *Client) inspectRelease(ctx context.Context, cachedTag string) (catalogIndex, bool, error) {
	if cachedTag == "" {
		index, err := c.readIndex(ctx)
		return index, false, err
	}
	tag, err := c.latestReleaseTag(ctx)
	if errors.Is(err, errReleaseHeadUnsupported) {
		index, err := c.readIndex(ctx)
		return index, err == nil && index.Release == cachedTag, err
	}
	if err != nil {
		return catalogIndex{}, false, err
	}
	if tag == cachedTag {
		return catalogIndex{}, true, nil
	}
	index, err := c.readIndexAt(ctx, catalogReleaseURL+"/download/"+tag+"/index.json")
	if err != nil {
		return catalogIndex{}, false, err
	}
	if index.Release != tag {
		return catalogIndex{}, false, fmt.Errorf("o índice da release %q declara a release %q", tag, index.Release)
	}
	return index, false, nil
}

func (c *Client) latestReleaseTag(ctx context.Context) (string, error) {
	request, err := http.NewRequestWithContext(ctx, http.MethodHead, catalogIndexURL, nil)
	if err != nil {
		return "", err
	}
	request.Header.Set("Cache-Control", "no-cache")
	probe := *c.http
	probe.CheckRedirect = func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }
	response, err := probe.Do(request)
	if err != nil {
		return "", fmt.Errorf("erro ao consultar a release do catálogo: %w", err)
	}
	defer func() { _ = response.Body.Close() }()

	switch response.StatusCode {
	case http.StatusMethodNotAllowed, http.StatusNotImplemented:
		return "", errReleaseHeadUnsupported
	case http.StatusMovedPermanently, http.StatusFound, http.StatusSeeOther, http.StatusTemporaryRedirect, http.StatusPermanentRedirect:
	default:
		return "", fmt.Errorf("erro ao consultar a release do catálogo: HTTP %d", response.StatusCode)
	}

	destination, err := request.URL.Parse(response.Header.Get("Location"))
	if err != nil || destination.Scheme != "https" || !strings.EqualFold(destination.Hostname(), "github.com") || destination.User != nil ||
		(destination.Port() != "" && destination.Port() != "443") ||
		destination.EscapedPath() != destination.Path || destination.RawQuery != "" || destination.ForceQuery || destination.Fragment != "" {
		return "", errors.New("redirecionamento inválido na consulta da release do catálogo")
	}
	path, hasPrefix := strings.CutPrefix(destination.Path, catalogReleasePath+"download/")
	tag, hasSuffix := strings.CutSuffix(path, "/index.json")
	if !hasPrefix || !hasSuffix || !releasePattern.MatchString(tag) {
		return "", errors.New("redirecionamento inválido para o índice da release do catálogo")
	}
	return tag, nil
}

func (c *Client) confirmCachedRelease(ctx context.Context, tag string, checked time.Time) (cacheState, error) {
	cache, err := c.openCache(false)
	if err != nil {
		return cacheState{}, err
	}
	defer func() { _ = cache.Close() }()
	var state cacheState
	err = withCacheLock(ctx, cache, func() error {
		current, err := readCacheState(cache)
		if err != nil {
			return err
		}
		state = current
		// A tag consultada não confirma a validade de uma release publicada por outra consulta.
		if state.Index.Release != tag || !state.markRevalidated(checked, c.now()) {
			return nil
		}
		return writeCacheState(ctx, cache, state)
	})
	return state, err
}
