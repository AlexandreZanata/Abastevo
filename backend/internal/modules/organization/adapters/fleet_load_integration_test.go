//go:build integration && linux

package adapters_test

import (
	"context"
	"errors"
	"fmt"
	"math/rand/v2"
	"net/http"
	"os"
	"runtime"
	"slices"
	"sync"
	"sync/atomic"
	"syscall"
	"testing"
	"time"

	accountpg "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/account/adapters"
	account "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/account/domain"
	"github.com/jackc/pgx/v5/pgxpool"
)

func capacityCPU() time.Duration {
	var u syscall.Rusage
	_ = syscall.Getrusage(syscall.RUSAGE_SELF, &u)
	return time.Duration(u.Utime.Nano() + u.Stime.Nano())
}

type measurement struct {
	mu                                                 sync.Mutex
	panelAges, currentAges, reads, writes, pending     []time.Duration
	accepted, refused, queryFailures, replays, retries int
	bySecond                                           map[int]int
	heap                                               atomic.Uint64
}

// Count the old positions still on screen during ramp-up separately from
// samples scheduled during this trial. Every age is still part of panelP95.
func (m *measurement) observeAges(ages []time.Duration, started time.Time) {
	elapsed := time.Since(started)
	m.panelAges = append(m.panelAges, ages...)
	for _, age := range ages {
		if age <= elapsed {
			m.currentAges = append(m.currentAges, age)
		}
	}
}
func (m *measurement) observeReads(ctx context.Context, fleets []*capacityFleet, router, public http.Handler, started time.Time) {
	ticker := time.NewTicker(100 * time.Millisecond)
	defer ticker.Stop()
	n := 0
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
		}
		var mem runtime.MemStats
		runtime.ReadMemStats(&mem)
		m.heap.Store(max(m.heap.Load(), mem.HeapAlloc))
		start := time.Now()
		code := readPublic(ctx, public)
		m.reads = append(m.reads, time.Since(start))
		if code != 200 && ctx.Err() == nil {
			m.queryFailures++
		}
		if n%10 == 0 {
			for _, f := range fleets {
				ages, status := f.readPanel(ctx, router)
				if status != 200 && ctx.Err() == nil {
					m.queryFailures++
				}
				m.observeAges(ages, started)
			}
		}
		n++
	}
}

func fleetP95(values []time.Duration) time.Duration {
	slices.Sort(values)
	if len(values) == 0 {
		return 0
	}
	return values[(len(values)*95-1)/100].Round(time.Microsecond)
}

// One outstanding delivery per device. A new proof wraps the same operation
// after an ambiguous response. Only the opt-in reconnection trial deliberately
// loses an accepted response and replays it.
func runFleetWave(t *testing.T, fleets []*capacityFleet, db *pgxpool.Pool, router, public http.Handler, reconnect bool) {
	var clients []*capacityClient
	for i := range len(fleets[0].clients) {
		for _, f := range fleets {
			clients = append(clients, f.clients[i])
		}
	}
	if reconnect {
		clients = clients[:500]
	}
	n := len(clients)
	ids := make([]string, n)
	var firstFailure string
	m := measurement{bySecond: make(map[int]int)}
	reads, cancel := context.WithCancel(t.Context())
	var work, poll sync.WaitGroup
	before := db.Stat()
	cpu := capacityCPU()
	started := time.Now()
	poll.Go(func() { m.observeReads(reads, fleets, router, public, started) })
	var prepared atomic.Int64
	permits := make(chan struct{}, 12)
	cycles := 2
	if reconnect {
		cycles = 1
	}
	rng := rand.New(rand.NewPCG(37, 29))
	for index, c := range clients {
		delay := 3 * time.Second * time.Duration(index) / time.Duration(n)
		if reconnect {
			// A common server minimum plus independent deterministic device jitter.
			// Android QueueRetryPolicy with a 16s Retry-After and 30s base.
			delay = 16*time.Second + time.Duration(rng.IntN(15001))*time.Millisecond
		}
		work.Go(func() {
			for cycle := range cycles {
				due := started.Add(delay + time.Duration(cycle)*3*time.Second)
				time.Sleep(time.Until(due))
				collected := due
				if reconnect {
					collected = started
				}
				op := c.pointAt(t, collected, reconnect)
				ids[index] = op.ID()
				prepared.Add(1)
				// Preserve the operation across transient refusals. Each attempt
				// uses a new proof and obeys the server's minimum before jitter.
				for attempt := 0; ; attempt++ {
					permits <- struct{}{}
					issued, err := func() (time.Time, error) {
						defer func() { <-permits }()
						req := c.request(t, op)
						issued := time.Now()
						return issued, sendPoint(router, req, op)
					}()
					took := time.Since(issued)
					m.mu.Lock()
					m.bySecond[int(issued.Sub(started)/time.Second)]++
					m.writes = append(m.writes, took)
					if attempt > 0 {
						m.retries++
					} else {
						m.pending = append(m.pending, issued.Sub(due))
					}
					if err == nil {
						m.accepted++
					} else {
						m.refused++
						if firstFailure == "" {
							firstFailure = err.Error()
						}
					}
					m.mu.Unlock()
					if err == nil {
						break
					}
					var transient capacityRetry
					if attempt >= 2 || !errors.As(err, &transient) || transient.seconds > 120 {
						return
					}
					floor := max(15<<attempt, transient.seconds)
					time.Sleep(time.Duration(floor)*time.Second + time.Duration(rand.IntN(15001))*time.Millisecond)
				}
				if reconnect && index%10 == 0 {
					permits <- struct{}{}
					at, err := func() (time.Time, error) {
						defer func() { <-permits }()
						retry := c.request(t, op)
						at := time.Now()
						return at, sendPoint(router, retry, op)
					}()
					if err != nil {
						t.Error("accepted operation not replayable", err)
						return
					}
					m.mu.Lock()
					m.bySecond[int(at.Sub(started)/time.Second)]++
					m.replays++
					m.mu.Unlock()
				}
			}
		})
	}
	work.Wait()
	elapsed := time.Since(started)
	cancel()
	poll.Wait()
	for _, f := range fleets {
		ages, code := f.readPanel(t.Context(), router)
		if code != 200 {
			t.Error("final panel refused", code)
		}
		m.observeAges(ages, started)
	}
	after := db.Stat()
	peak := 0
	for _, q := range m.bySecond {
		peak = max(peak, q)
	}
	t.Logf("fleets=%d vehicles=%d reconnect=%t cycles=%d prepared=%d accepted=%d refused=%d replayed=%d duration=%v peakRPS=%d retries=%d pendingP95=%v writeP95=%v public=%d publicP95=%v panelSamples=%d panelAgeP95=%v currentSamples=%d currentAgeP95=%v failedReads=%d processCPU=%v peakHeapMiB=%.1f poolWait=%v queued=%d",
		len(fleets), n, reconnect, cycles, prepared.Load(), m.accepted, m.refused, m.replays, elapsed, peak, m.retries, fleetP95(m.pending), fleetP95(m.writes), len(m.reads), fleetP95(m.reads), len(m.panelAges), fleetP95(m.panelAges), len(m.currentAges), fleetP95(m.currentAges), m.queryFailures, capacityCPU()-cpu, float64(m.heap.Load())/(1<<20), after.EmptyAcquireWaitTime()-before.EmptyAcquireWaitTime(), after.EmptyAcquireCount()-before.EmptyAcquireCount())
	if firstFailure != "" {
		t.Log("first refusal", firstFailure)
	}
	if reconnect {
		fleets[0].verifyReconnect(t, ids)
	}
	if m.accepted == 0 || len(m.reads) == 0 || len(m.panelAges) == 0 || m.accepted+m.refused != int(prepared.Load())+m.retries {
		t.Fatal("incomplete load run")
	}
	if reconnect && (m.accepted != n || m.replays != 50) {
		t.Fatal("reconnect queue did not drain")
	}
}

// TestFleetGPSCapacity is a capacity measurement, not a promise of a rate.
// Every client has a real account, proof key, enrollment, assigned vehicle,
// running trip and recording session on the same disposable PostGIS server.
func TestFleetGPSCapacity(t *testing.T) {
	mode := os.Getenv("ANPFUEL_MEASURE_FLEETS")
	if mode == "" {
		t.Skip("opt-in signed fleet capacity")
	}
	first := newCapacityFleet(t, nil)
	db := first.x.f.RuntimePool(t, 18)
	selector := os.Getenv("ANPFUEL_MEASURE_VEHICLES")
	if selector != "" && selector != "100" && selector != "500" && selector != "1000" {
		t.Fatal("vehicles must be 100, 500 or 1000")
	}
	if mode != "1" && mode != "5" && mode != "all" {
		t.Fatal("select 1, 5 or all")
	}
	var groups [][]*capacityFleet
	if mode != "5" {
		first.grow(t, 1)
		groups = append(groups, []*capacityFleet{first})
	}
	if mode != "1" {
		var multiple []*capacityFleet
		for range 5 {
			f := newCapacityFleet(t, first)
			// Exercise the initial driver's newly signed enrollment before
			// its proof expires while the rest of the cohort is created.
			f.grow(t, 1)
			multiple = append(multiple, f)
		}
		groups = append(groups, multiple)
	}
	// Capacity trials provision up to 2,000 drivers plus panel operators
	// within one hour on a disposable database. Keep atomic admission on
	// with a supported signup budget for these fixture stores only.
	const signups = 2500
	if signups < account.MinKeyAccountsPerHour || signups > account.MaxConfiguredKeyAccountsPerHour {
		t.Fatal("fixture signup budget outside the supported range")
	}
	for _, fleets := range groups {
		count := len(fleets)
		for _, f := range fleets {
			f.x.accounts.Store.(*accountpg.PGStore).MaxAccountsPerHour = signups
			f.authorizeSetup(t)
		}
		for _, size := range []int{100, 500, 1000} {
			if selector != "" && selector != fmt.Sprint(size) {
				continue
			}
			// Provision at most two independent companies at a time. Within
			// one fleet all enrollment, assignment and trip writes stay serial.
			if count == 1 {
				fleets[0].grow(t, size)
			} else {
				for i := 0; i < count; i += 2 {
					ok := t.Run(fmt.Sprintf("prepare_%d_%d", size, i), func(t *testing.T) {
						for offset, f := range fleets[i:min(i+2, count)] {
							t.Run(fmt.Sprint(offset), func(t *testing.T) {
								t.Parallel()
								f.grow(t, size/count)
							})
						}
					})
					if !ok {
						t.FailNow()
					}
				}
			}
			router, public := capacityRouter(t, fleets, db)
			t.Run(fmt.Sprintf("%d_fleets_%d_clients", count, size), func(t *testing.T) {
				runFleetWave(t, fleets, db, router, public, false)
				if count == 1 && size == 500 {
					fleets[0].reconnectFence(t, router)
					runFleetWave(t, fleets, db, router, public, true)
				}
			})
		}
	}
}
