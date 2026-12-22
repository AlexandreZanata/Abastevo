package read

import (
	"container/list"
	"context"
	"fmt"
	"sync"
	"time"

	application "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/official/application"
)

// coverageLoadTimeout ends a shared load that no reader can use any more: the
// transport drops a response after 15 seconds.
const coverageLoadTimeout = 10 * time.Second

// rankingCoverageKey names one coverage. The revision is part of it, so a
// corrected week never reads the coverage of the week it replaces.
type rankingCoverageKey struct{ revision, fuel, unit, uf string }

// rankingCoverage is the part of a ranking that is the same for every cursor,
// limit and sort. Readers share it, so nobody changes it after the load.
type rankingCoverage struct {
	municipalities        []application.MunicipalityAggregate
	sourceStations        int64
	sourceObservations    int64
	unlocatedObservations int64
}

// coverageCache keeps the coverage of the most recently read rankings. It is
// bounded because a reader may ask for any past week.
type coverageCache struct {
	mu         sync.Mutex
	entries    map[rankingCoverageKey]*list.Element
	order      *list.List
	maxEntries int
	ttl        time.Duration
	now        func() time.Time
}

type coverageEntry struct {
	key     rankingCoverageKey
	loaded  chan struct{}
	value   rankingCoverage
	err     error
	expires time.Time // zero while the load runs
}

func newCoverageCache(maxEntries int, ttl time.Duration, now func() time.Time) *coverageCache {
	return &coverageCache{
		entries: map[rankingCoverageKey]*list.Element{}, order: list.New(),
		maxEntries: maxEntries, ttl: ttl, now: now,
	}
}

// get answers from a fresh entry, joins the load that is running, or starts
// one. The load belongs to no reader and always runs to its end; whoever started
// it stays that long too, so the place of that request in its room covers the
// work. Readers who joined may leave. A failure reaches everyone who waited for
// it and is not kept.
func (c *coverageCache) get(ctx context.Context, key rankingCoverageKey, load func(context.Context) (rankingCoverage, error)) (rankingCoverage, error) {
	c.mu.Lock()
	element, ok := c.entries[key]
	if ok {
		if entry := element.Value.(*coverageEntry); !entry.expires.IsZero() && !c.now().Before(entry.expires) {
			c.remove(element)
			ok = false
		}
	}
	if ok {
		c.order.MoveToFront(element)
	} else {
		element = c.order.PushFront(&coverageEntry{key: key, loaded: make(chan struct{})})
		c.entries[key] = element
		for len(c.entries) > c.maxEntries {
			c.remove(c.order.Back())
		}
		go c.load(context.WithoutCancel(ctx), element, load)
	}
	entry := element.Value.(*coverageEntry)
	c.mu.Unlock()
	if !ok {
		<-entry.loaded // bounded by coverageLoadTimeout
		if err := ctx.Err(); err != nil {
			return rankingCoverage{}, err
		}
	}
	select {
	case <-entry.loaded:
		return entry.value, entry.err
	case <-ctx.Done():
		return rankingCoverage{}, ctx.Err()
	}
}

func (c *coverageCache) load(ctx context.Context, element *list.Element, load func(context.Context) (rankingCoverage, error)) {
	entry := element.Value.(*coverageEntry)
	ctx, cancel := context.WithTimeout(ctx, coverageLoadTimeout)
	defer cancel()
	value, err := func() (value rankingCoverage, err error) {
		// Outside a request no router recovers a panic for us.
		defer func() {
			if cause := recover(); cause != nil {
				err = fmt.Errorf("read: ranking coverage load panicked: %T", cause)
			}
		}()
		return load(ctx)
	}()
	c.mu.Lock()
	defer c.mu.Unlock()
	entry.value, entry.err = value, err
	entry.expires = c.now().Add(c.ttl)
	if err != nil {
		c.remove(element)
	}
	close(entry.loaded)
}

// remove forgets element unless its key already belongs to a newer one.
func (c *coverageCache) remove(element *list.Element) {
	key := element.Value.(*coverageEntry).key
	if c.entries[key] == element {
		delete(c.entries, key)
		c.order.Remove(element)
	}
}
