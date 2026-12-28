package communitycatalog

import (
	"context"
	"errors"
	"os"
	"slices"
	"time"
)

const cacheTTL = 24 * time.Hour

// News contém os IDs que ainda aguardam confirmação de exibição no menu.
type News struct {
	IDs     []string `json:"ids,omitempty"`
	Initial bool     `json:"initial,omitempty"`
}

type cacheState struct {
	SchemaVersion  int          `json:"schema_version"`
	FetchedAt      time.Time    `json:"fetched_at"`
	IndexFetchedAt time.Time    `json:"index_fetched_at,omitzero"`
	Index          catalogIndex `json:"index"`
	News           News         `json:"news"`
}

func (state cacheState) indexReceivedAt() time.Time {
	if state.IndexFetchedAt.IsZero() {
		return state.FetchedAt
	}
	return state.IndexFetchedAt
}

func (state *cacheState) markRevalidated(checked, now time.Time) bool {
	if state.FetchedAt.Equal(checked) || (state.FetchedAt.After(checked) && !state.FetchedAt.After(now)) {
		return false
	}
	// A validação da mesma release avança o TTL, sem competir com um novo índice.
	state.IndexFetchedAt = state.indexReceivedAt()
	state.FetchedAt = checked
	return true
}

func (state cacheState) fresh(now time.Time) bool {
	age := now.Sub(state.FetchedAt)
	return age >= 0 && age < cacheTTL
}

// ListCached consulta a publicação oficial quando o cache expira ou force é verdadeiro.
// Stale indica o uso de uma cópia vencida após falha da consulta.
func (c *Client) ListCached(ctx context.Context, force bool) (entries []Entry, stale bool, err error) {
	state, stale, err := c.refreshCache(ctx, force)
	if err != nil {
		return nil, false, err
	}
	return state.Index.Actions, stale, nil
}

// CheckNews revalida o catálogo sem marcar como vistos os IDs pendentes.
func (c *Client) CheckNews(ctx context.Context) (News, error) {
	state, _, err := c.revalidateCatalog(ctx, false)
	if err != nil {
		return News{}, err
	}
	return state.News, nil
}

// AcknowledgeNews confirma apenas os IDs entregues ao menu.
func (c *Client) AcknowledgeNews(ctx context.Context, ids []string) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	if len(ids) == 0 {
		return nil
	}
	cache, err := c.openCache(false)
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	defer func() { _ = cache.Close() }()

	selected := make(map[string]bool, len(ids))
	for _, id := range ids {
		selected[id] = true
	}

	return withCacheLock(ctx, cache, func() error {
		state, err := readCacheState(cache)
		if errors.Is(err, os.ErrNotExist) {
			return nil
		}
		if err != nil {
			return err
		}
		before := len(state.News.IDs)
		state.News.IDs = slices.DeleteFunc(state.News.IDs, func(id string) bool { return selected[id] })
		if len(state.News.IDs) == before {
			return nil
		}
		state.News.Initial = false
		return writeCacheState(ctx, cache, state)
	})
}

func (c *Client) refreshCache(ctx context.Context, force bool) (cacheState, bool, error) {
	if err := ctx.Err(); err != nil {
		return cacheState{}, false, err
	}
	before, cacheErr := c.readCache()
	started := c.now().UTC()
	if !force && cacheErr == nil && before.fresh(started) {
		return before, false, nil
	}

	index, err := c.readIndex(ctx)
	if ctx.Err() != nil {
		return cacheState{}, false, ctx.Err()
	}
	if err != nil {
		if !force {
			latest, latestErr := c.readCache()
			if latestErr == nil {
				return latest, !latest.fresh(c.now()), nil
			}
			if cacheErr == nil {
				return before, true, nil
			}
		}
		return cacheState{}, false, err
	}
	var state cacheState
	if cacheErr == nil && before.Index.Release == index.Release {
		state, err = c.confirmCachedRelease(ctx, index.Release, started)
	} else {
		state, err = c.recordIndex(ctx, index, started)
	}
	if err != nil {
		if ctx.Err() != nil {
			return cacheState{}, false, ctx.Err()
		}
		return cacheState{Index: index}, false, nil
	}
	return state, false, nil
}

func (c *Client) readCache() (cacheState, error) {
	cache, err := c.openCache(false)
	if err != nil {
		return cacheState{}, err
	}
	defer func() { _ = cache.Close() }()
	return readCacheState(cache)
}

func (c *Client) recordIndex(ctx context.Context, index catalogIndex, started time.Time) (cacheState, error) {
	cache, err := c.openCache(true)
	if err != nil {
		return cacheState{}, err
	}
	defer func() { _ = cache.Close() }()
	var state cacheState
	err = withCacheLock(ctx, cache, func() error {
		previous, _ := readCacheState(cache)
		state = previous
		now := c.now()
		if previous.Index.Release == index.Release {
			if !state.markRevalidated(started, now) {
				return nil
			}
			return writeCacheState(ctx, cache, state)
		}
		// Uma consulta mais recente pode ter recebido outra release enquanto esta baixava.
		received := previous.indexReceivedAt()
		if received.After(started) && !received.After(now) {
			return nil
		}
		state = advanceCache(previous, index, started)
		return writeCacheState(ctx, cache, state)
	})
	return state, err
}

func advanceCache(previous cacheState, index catalogIndex, fetched time.Time) cacheState {
	known := make(map[string]bool, len(previous.Index.Actions))
	for _, entry := range previous.Index.Actions {
		known[entry.ID] = true
	}
	pending := make(map[string]bool, len(previous.News.IDs))
	for _, id := range previous.News.IDs {
		pending[id] = true
	}

	state := cacheState{SchemaVersion: 1, FetchedAt: fetched, IndexFetchedAt: fetched, Index: index}
	for _, entry := range index.Actions {
		if !known[entry.ID] || pending[entry.ID] {
			state.News.IDs = append(state.News.IDs, entry.ID)
		}
	}
	state.News.Initial = len(state.News.IDs) != 0 && (previous.FetchedAt.IsZero() || previous.News.Initial)
	return state
}
