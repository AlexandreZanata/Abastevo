package read

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"slices"
	"sync/atomic"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/jackc/pgx/v5/pgxpool"

	directory "github.com/AlexandreZanata/brazil-fuel-prices/backend/db/queries/directory"
	application "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/directory/application"
)

const (
	// nearbyCheckEvery also limits the rebuilds: a registry sync changes tens
	// of thousands of stations over minutes, and each check loads at most once.
	nearbyCheckEvery = 30 * time.Second
	// Independently rebuild after a restore or an administrative write with
	// triggers disabled. Ordinary changes still reach the next 30 s check.
	nearbyReconcileEvery = 10 * time.Minute
	// nearbyMaxAge bounds how old an answer may be. Past it the database
	// answers again.
	nearbyMaxAge       = 60 * time.Second
	nearbyRefreshLimit = 20 * time.Second
	// nearbyFirstRetry doubles after each failed check. A new pod's first
	// connections can be refused for a moment, and without a copy every
	// nearby search costs the database milliseconds.
	nearbyFirstRetry = 250 * time.Millisecond
	// nearbyFirstLoadWait is how long a new process holds readers back for its
	// first copy. Past it they are served, by the database if need be.
	nearbyFirstLoadWait = 20 * time.Second
	// nearbyLoadPage is a few milliseconds of work. The API runs on one
	// processor, and waiting requests go first between two pages.
	nearbyLoadPage = 250
	// nearbyCellM is the edge of a cell. The largest search looks into at most
	// 125 of them, nearly all empty.
	nearbyCellM = 10_000.0
)

// NearbyIndex answers nearby pages from a copy of the positioned stations in
// this process, because no cache can keep them: every reader asks from another
// position. It gives the bytes that Reader.Nearby would give for the directory
// as it was at most nearbyMaxAge ago, and nothing when it cannot. A position is
// used to answer and is never kept, counted or logged.
type NearbyIndex struct {
	pool     *pgxpool.Pool
	now      func() time.Time
	started  time.Time
	snapshot atomic.Pointer[nearbySnapshot]
}

// nearbySnapshot never changes after it is published.
type nearbySnapshot struct {
	version  string
	rebuilt  time.Time
	verified time.Time // when the check that confirmed it started
	stations *stationGrid
}

// NewNearbyIndex returns an empty index: every page comes from the database
// until Run has loaded the stations.
func NewNearbyIndex(pool *pgxpool.Pool) *NearbyIndex {
	return &NearbyIndex{pool: pool, now: time.Now, started: time.Now()}
}

// Ready says whether this process should take readers: once the first copy is
// loaded, or after nearbyFirstLoadWait without one. A new release then never
// sends the nearby searches of everybody to the database. A copy that gets old
// later does not close the process.
func (x *NearbyIndex) Ready() error {
	if x.snapshot.Load() != nil || x.now().Sub(x.started) >= nearbyFirstLoadWait {
		return nil
	}
	return errors.New("read: the nearby index has no copy yet")
}

// nextNearbyCheck is the pause after a check, given how many failed in a row.
func nextNearbyCheck(failures int) time.Duration {
	if failures == 0 {
		return nearbyCheckEvery
	}
	return min(nearbyFirstRetry<<min(failures-1, 10), nearbyCheckEvery)
}

// Run keeps the index fresh until ctx ends. report receives each failed check;
// readers keep the last good copy for as long as it may be used.
func (x *NearbyIndex) Run(ctx context.Context, report func(error)) {
	failures := 0
	for {
		if err := x.Refresh(ctx); err == nil {
			failures = 0
		} else if failures++; ctx.Err() == nil {
			report(err)
		}
		pause := time.NewTimer(nextNearbyCheck(failures))
		select {
		case <-ctx.Done():
			pause.Stop()
			return
		case <-pause.C:
		}
	}
}

// Refresh confirms the copy or replaces it, in one read-only snapshot of the
// database.
func (x *NearbyIndex) Refresh(ctx context.Context) (err error) {
	defer func() {
		// Outside a request no router recovers a panic for us.
		if cause := recover(); cause != nil {
			err = fmt.Errorf("read: nearby index refresh panicked: %T", cause)
		}
	}()
	ctx, cancel := context.WithTimeout(ctx, nearbyRefreshLimit)
	defer cancel()
	started := x.now()
	return pgx.BeginTxFunc(ctx, x.pool, pgx.TxOptions{IsoLevel: pgx.RepeatableRead, AccessMode: pgx.ReadOnly}, func(tx pgx.Tx) error {
		q := directory.New(tx)
		version, err := q.NearbyIndexVersion(ctx)
		if err != nil {
			return err
		}
		current := x.snapshot.Load()
		if current != nil && current.version == version && started.Sub(current.rebuilt) < nearbyReconcileEvery {
			x.snapshot.Store(&nearbySnapshot{version: version, rebuilt: current.rebuilt, verified: started, stations: current.stations})
			return nil
		}
		var previous *stationGrid
		if current != nil {
			previous = current.stations
		}
		stations, err := loadStationGrid(ctx, q, previous)
		if err != nil {
			return err
		}
		x.snapshot.Store(&nearbySnapshot{version: version, rebuilt: started, verified: started, stations: stations})
		return nil
	})
}

// NearbyPage returns the items of a page as JSON and the key of the next one.
// ok is false when the index is empty, too old or cannot read the filter.
func (x *NearbyIndex) NearbyPage(f application.NearbyFilter) (items []byte, nextKey string, ok bool) {
	current := x.snapshot.Load()
	if current == nil || len(current.stations.ids) == 0 || x.now().Sub(current.verified) > nearbyMaxAge {
		return nil, "", false
	}
	page, err := newNearbyPage(f)
	if err != nil {
		return nil, "", false
	}
	items, nextKey = current.stations.answer(page)
	return items, nextKey, true
}

// gridCell is a cube of the space around the Earth, so that no longitude or
// pole needs a special case.
type gridCell struct{ x, y, z int16 }

func cellIndex(metres float64) int16 { return int16(math.Floor(metres / nearbyCellM)) }

func cellAt(p surfacePoint) gridCell {
	return gridCell{cellIndex(p.x), cellIndex(p.y), cellIndex(p.z)}
}

func (c gridCell) compare(o gridCell) int {
	return cmp.Or(cmp.Compare(c.x, o.x), cmp.Compare(c.y, o.y), cmp.Compare(c.z, o.z))
}

type cellRange struct{ from, to int32 }

// stationGrid holds stations grouped by cell. Position, ID and public JSON of a
// station share one index.
type stationGrid struct {
	cells  map[gridCell]cellRange
	points []surfacePoint
	ids    [][16]byte
	bodies []string // the public station as a JSON object, still open
}

// answer writes the page into one buffer of the exact capacity.
func (g *stationGrid) answer(page *nearbyPage) ([]byte, string) {
	// A straight line is never longer than the way over the surface, so the
	// cube around the circle holds every station of the radius.
	reach, origin := page.radiusM+1, page.origin
	for x := cellIndex(origin.x - reach); x <= cellIndex(origin.x+reach); x++ {
		for y := cellIndex(origin.y - reach); y <= cellIndex(origin.y+reach); y++ {
			for z := cellIndex(origin.z - reach); z <= cellIndex(origin.z+reach); z++ {
				members := g.cells[gridCell{x, y, z}]
				for at := members.from; at < members.to; at++ {
					page.offer(g.points[at], g.ids[at], int(at))
				}
			}
		}
	}
	const distanceKey, longestNumber = `,"distance_m":`, 24
	stations, nextKey := page.stations()
	size := len("[]")
	for _, station := range stations {
		size += len(g.bodies[station.at]) + len(distanceKey) + longestNumber + len("},")
	}
	out := append(make([]byte, 0, size), '[')
	for i, station := range stations {
		if i > 0 {
			out = append(out, ',')
		}
		out = append(out, g.bodies[station.at]...)
		out = append(out, distanceKey...)
		out = appendJSONNumber(out, station.distanceM)
		out = append(out, '}')
	}
	return append(out, ']'), nextKey
}

// loadStationGrid reads the directory in pages, so that neither the database
// nor this process holds it twice. Stations that did not change keep the text
// of the previous grid.
func loadStationGrid(ctx context.Context, q *directory.Queries, previous *stationGrid) (*stationGrid, error) {
	anchors, err := q.OfficialAnchors(ctx)
	if err != nil {
		return nil, err
	}
	official := make(map[string]*application.OfficialAnchor, len(anchors))
	for _, a := range anchors {
		official[a.SourceKey] = officialAnchor(a.Source, a.DisplayName, a.SourceKey, a.MunicipalityCode, a.State, a.RunFinishedAt)
	}
	known := previous.byID()
	loaded := &stationGrid{}
	after := pgtype.UUID{Valid: true}
	for {
		rows, err := q.NearbyIndexStations(ctx, directory.NearbyIndexStationsParams{AfterID: after, PageSize: nearbyLoadPage})
		if err != nil {
			return nil, err
		}
		for _, row := range rows {
			var cnpj *string
			if row.Cnpj != "" {
				cnpj = &row.Cnpj
			}
			station, err := stationView(row.ID, row.DisplayName, row.LegalName, row.AddressSource, row.MunicipalityCode, row.State,
				row.CurrentPointWkt, row.CurrentQuality, row.CurrentRevisionID, row.Address, cnpj, official[row.Cnpj])
			if err != nil {
				return nil, err
			}
			whole, err := json.Marshal(station)
			if err != nil {
				return nil, err
			}
			open := whole[:len(whole)-len("}")]
			body, same := known[row.ID.Bytes]
			if !same || body != string(open) {
				body = string(open)
			}
			loaded.points = append(loaded.points, surfaceAt(row.Lat, row.Lon))
			loaded.ids = append(loaded.ids, row.ID.Bytes)
			loaded.bodies = append(loaded.bodies, body)
		}
		if len(rows) < nearbyLoadPage {
			return loaded.grouped(), nil
		}
		after = rows[len(rows)-1].ID
	}
}

func (g *stationGrid) byID() map[[16]byte]string {
	if g == nil {
		return nil
	}
	bodies := make(map[[16]byte]string, len(g.ids))
	for i, id := range g.ids {
		bodies[id] = g.bodies[i]
	}
	return bodies
}

// grouped returns the same stations with those of a cell next to each other.
func (g *stationGrid) grouped() *stationGrid {
	order := make([]int32, len(g.ids))
	for i := range order {
		order[i] = int32(i)
	}
	slices.SortFunc(order, func(a, b int32) int { return cellAt(g.points[a]).compare(cellAt(g.points[b])) })
	out := &stationGrid{
		cells:  map[gridCell]cellRange{},
		points: make([]surfacePoint, len(order)), ids: make([][16]byte, len(order)), bodies: make([]string, len(order)),
	}
	for to, from := range order {
		out.points[to], out.ids[to], out.bodies[to] = g.points[from], g.ids[from], g.bodies[from]
		cell := cellAt(out.points[to])
		members, ok := out.cells[cell]
		if !ok {
			members.from = int32(to)
		}
		members.to = int32(to) + 1
		out.cells[cell] = members
	}
	return out
}
