package application

import (
	"container/list"
	"context"
	"sync"

	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/roadcost/domain"
)

// Completed paths can be shared. An in-flight search belongs to the
// admission class that paid for its slot, so one class never waits on another.
type pathCache struct {
	mu      sync.Mutex
	paths   map[pathKey]*list.Element
	recent  list.List
	pending map[pendingKey]*pathSearch
}
type cachedPath struct {
	key  pathKey
	path domain.Path
}
type pendingKey struct {
	lane chan *domain.Search
	key  pathKey
}
type pathSearch struct {
	done chan struct{}
	path domain.Path
	err  error
}

func newPathCache() *pathCache {
	return &pathCache{paths: make(map[pathKey]*list.Element), pending: make(map[pendingKey]*pathSearch)}
}

func (c *pathCache) load(key pathKey) (domain.Path, bool) {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.lookup(key)
}

func (c *pathCache) lookup(key pathKey) (domain.Path, bool) {
	if e := c.paths[key]; e != nil {
		c.recent.MoveToFront(e)
		return e.Value.(cachedPath).path, true
	}
	return domain.Path{}, false
}

// store is called under the lock. Reuse the oldest node on eviction.
func (c *pathCache) store(key pathKey, path domain.Path) {
	entry := cachedPath{key, path}
	if e := c.paths[key]; e != nil {
		c.recent.MoveToFront(e)
		return
	}
	if len(c.paths) < maxCachedPaths {
		c.paths[key] = c.recent.PushFront(entry)
		return
	}
	e := c.recent.Back()
	delete(c.paths, e.Value.(cachedPath).key)
	e.Value = entry
	c.recent.MoveToFront(e)
	c.paths[key] = e
}

// resolve runs after acquiring a slot. Rechecking here avoids repeating work
// done during the wait and bounds the pending map by the number of slots.
func (c *pathCache) resolve(ctx context.Context, lane chan *domain.Search, key pathKey, search func() (domain.Path, error)) (domain.Path, error) {
	if err := ctx.Err(); err != nil {
		return domain.Path{}, err
	}
	k := pendingKey{lane, key}
	c.mu.Lock()
	if path, ok := c.lookup(key); ok {
		c.mu.Unlock()
		return path, nil
	}
	if p := c.pending[k]; p != nil {
		c.mu.Unlock()
		select {
		case <-ctx.Done():
			return domain.Path{}, ctx.Err()
		case <-p.done:
			if err := ctx.Err(); err != nil {
				return domain.Path{}, err
			}
			return p.path, p.err
		}
	}
	p := &pathSearch{done: make(chan struct{}), err: ErrBusy}
	c.pending[k] = p
	c.mu.Unlock()
	// Release waiters even if a search panics. Only complete successes are shared.
	defer func() {
		c.mu.Lock()
		if p.err == nil {
			c.store(key, p.path)
		}
		delete(c.pending, k)
		close(p.done)
		c.mu.Unlock()
	}()
	p.path, p.err = search()
	if err := ctx.Err(); err != nil {
		return domain.Path{}, err
	}
	return p.path, p.err
}
