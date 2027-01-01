package application

import (
	"context"
	"errors"
	"runtime"
	"strconv"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/roadcost/domain"
)

func TestPathCacheChurnKeepsRecentlyUsedRoutes(t *testing.T) {
	c := newPathCache()
	key := func(i int) pathKey { return pathKey{from: strconv.Itoa(i), to: "destination"} }
	for i := range maxCachedPaths {
		c.store(key(i), domain.Path{})
	}
	for i := range 50 {
		if _, ok := c.load(key(i)); !ok {
			t.Fatal(i)
		}
	}
	c.store(key(maxCachedPaths), domain.Path{})
	if _, ok := c.load(key(50)); ok {
		t.Fatal("oldest entry retained")
	}
	for i := range 50 {
		if _, ok := c.load(key(i)); !ok {
			t.Fatal("lost hot route", i)
		}
	}
	if len(c.paths) != maxCachedPaths || c.recent.Len() != maxCachedPaths {
		t.Fatal("capacity")
	}
	t.Logf("entries=%d hot routes retained=50", len(c.paths))
}

func TestSameRouteCollapsesAfterAdmissionAndPreservesClasses(t *testing.T) {
	c := newPathCache()
	key := pathKey{from: "a", to: "b"}
	public, paid := make(chan *domain.Search), make(chan *domain.Search)
	var n atomic.Int64
	held, started := make(chan struct{}), make(chan struct{})
	search := func() (domain.Path, error) {
		if n.Add(1) == 1 {
			close(started)
		}
		<-held
		return domain.Path{DistanceMeters: 7}, nil
	}
	var g sync.WaitGroup
	for range 100 {
		g.Go(func() {
			got, err := c.resolve(t.Context(), public, key, search)
			if err != nil || got.DistanceMeters != 7 {
				t.Errorf("path=%v err=%v", got, err)
			}
		})
	}
	<-started
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if _, err := c.resolve(ctx, public, key, search); !errors.Is(err, context.Canceled) {
		t.Error(err)
	}
	ctx2, stop := context.WithTimeout(t.Context(), time.Second)
	defer stop()
	var other int
	for _, s := range []struct {
		lane chan *domain.Search
		key  pathKey
	}{{paid, key}, {public, pathKey{"b", "a", false}}, {public, pathKey{"a", "b", true}}} {
		if _, err := c.resolve(ctx2, s.lane, s.key, func() (domain.Path, error) { other++; return domain.Path{DistanceMeters: 7}, nil }); err != nil {
			t.Error(err)
		}
	}
	close(held)
	g.Wait()
	t.Logf("100 parallel requests, actual searches=%d, independent variants=%d", n.Load(), other)
	if n.Load() != 1 || other != 3 || len(c.pending) != 0 || c.recent.Len() != 3 {
		t.Fatal("cross-class wait, duplicate search or cache entry")
	}
}

func TestRouteFailureDoesNotPoisonLaterSearch(t *testing.T) {
	c := newPathCache()
	var calls int
	for range 2 {
		_, err := c.resolve(t.Context(), nil, pathKey{}, func() (domain.Path, error) { calls++; return domain.Path{}, ErrNoRoute })
		if !errors.Is(err, ErrNoRoute) {
			t.Fatal(err)
		}
	}
	if calls != 2 || len(c.pending) != 0 || len(c.paths) != 0 {
		t.Fatalf("attempts=%d", calls)
	}
}

func BenchmarkPathCacheTurnover(b *testing.B) {
	c := newPathCache()
	keys := make([]pathKey, maxCachedPaths+1)
	for i := range keys {
		keys[i] = pathKey{from: strconv.Itoa(i), to: "destination"}
	}
	for _, key := range keys[:maxCachedPaths] {
		c.store(key, domain.Path{})
	}
	b.ReportAllocs()
	i := maxCachedPaths
	for b.Loop() {
		c.store(keys[i], domain.Path{})
		if _, ok := c.load(keys[i]); !ok {
			b.Fatal("lost route")
		}
		i = (i + 1) % len(keys)
	}
}

func TestCancelledRequestCannotReceiveAHotRoute(t *testing.T) {
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	s := &Service{paths: newPathCache()}
	s.paths.store(pathKey{}, domain.Path{})
	_, err := s.path(ctx, pathKey{}, domain.City{}, domain.City{})
	if !errors.Is(err, context.Canceled) {
		t.Fatal(err)
	}
}

func TestFullRouteCacheFootprint(t *testing.T) {
	var before, after runtime.MemStats
	runtime.GC()
	runtime.ReadMemStats(&before)
	c := newPathCache()
	for i := range maxCachedPaths + 1 {
		c.store(pathKey{from: strconv.Itoa(i), to: "destination"}, domain.Path{DistanceMeters: 93000, TollIDs: []string{"1", "2", "3", "4"}})
	}
	runtime.ReadMemStats(&after)
	runtime.KeepAlive(c)
	t.Logf("allocated bytes to fill cache and evict one path=%d", after.TotalAlloc-before.TotalAlloc)
}
