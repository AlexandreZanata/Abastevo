package domain

import (
	"sync"
	"sync/atomic"
	"time"
)

// cachedZones bounds the cache: a saved rule chooses the name.
const cachedZones = 128

var (
	zones     sync.Map // name -> *time.Location
	zoneCount atomic.Int32
)

// Location is time.LoadLocation, loading a zone once. A schedule is read for
// every rule and price, and each load reads the zone database again.
func Location(name string) (*time.Location, error) {
	if found, ok := zones.Load(name); ok {
		return found.(*time.Location), nil
	}
	loc, err := time.LoadLocation(name)
	if err != nil {
		return nil, err
	}
	if zoneCount.Load() < cachedZones {
		if kept, loaded := zones.LoadOrStore(name, loc); loaded {
			return kept.(*time.Location), nil
		}
		zoneCount.Add(1)
	}
	return loc, nil
}
