package application

import (
	"context"
	"strconv"
	"testing"
	"time"

	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/defense/domain"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/platform/leancontract"
)

func leanMode(t *testing.T, name string) domain.Mode {
	t.Helper()
	mode, ok := domain.ParseMode(name)
	if !ok {
		t.Fatalf("no mode %q", name)
	}
	return mode
}

// stopping answers the stop command with the revision of the case, or with a
// lost database.
type stopping struct {
	*base
	stored *int64
}

func (s stopping) StopEverywhere(context.Context) (int64, error) {
	if s.stored == nil {
		return 0, errDown
	}
	return *s.stored, nil
}

// B-BR-DEF-02, -10 and -18: contracts/lean/Abastevo/Rules/DefenseSwitch.lean.
func TestLeanDefenseSwitch(t *testing.T) {
	type event struct {
		Do       string
		Mode     string
		Revision int64
		Stored   *int64
	}
	type in struct {
		Ceiling string
		Events  []event
	}
	leancontract.Replay(t, "defense/switch", func(c in) []string {
		p := newProcess(t, leanMode(t, c.Ceiling), domain.Off)
		var out []string
		for _, e := range c.Events {
			p.Store = stopping{p.base, e.Stored}
			p.down, p.reading = e.Do == "lost", nil
			if e.Mode != "" {
				p.base.settings = Settings{Mode: leanMode(t, e.Mode), Revision: e.Revision}
			}
			switch e.Do {
			case "failed":
				p.Failed()
			case "stop":
				if p.Stop(context.Background()) != (e.Stored != nil) {
					t.Fatal("the stop said the wrong thing about the database")
				}
			case "read", "lost":
				p.after(CycleEvery)
			case "crossed":
				p.reading = func() { p.Stop(context.Background()) }
				p.after(CycleEvery)
			default:
				t.Fatalf("no event %q", e.Do)
			}
			mode, why, _ := p.State()
			if p.Engine.Mode() != mode {
				t.Fatalf("the engine is in %v and the process says %v", p.Engine.Mode(), mode)
			}
			out = append(out, mode.String()+" "+why)
		}
		return out
	})
}

// ledger answers a reservation the way a case says.
type ledger struct {
	*desk
	reserve  map[string]string
	attempts [][3]int64
}

func number(t *testing.T, name string) int64 {
	t.Helper()
	n, err := strconv.ParseInt(name, 10, 64)
	if err != nil {
		t.Fatal(err)
	}
	return n
}

// asked is a provider of a case. Its name is its place in the list.
type asked struct {
	fakeAdvisor
	worst    float64
	calls    int
	prepared bool
}

func (a *asked) Ceilings() (float64, float64, int) { return 1, 1, a.calls }
func (a *asked) Prepare(facts []byte) ([]byte, float64, error) {
	if !a.prepared {
		return nil, 0, errDown
	}
	return facts, a.worst, nil
}

// B-BR-DEF-01, -13 and -14: contracts/lean/Abastevo/Rules/DefenseAsk.lean. The
// ceiling itself is one statement of the database, in
// adapters/store_integration_test.go.
func TestLeanDefenseAsk(t *testing.T) {
	type provider struct {
		Resting, Prepared bool
		Failures, Calls   int
		Worst             int64
		Reserve, Reply    string
		Spent             *int64
	}
	type in struct {
		Owner     bool
		Providers []provider
	}
	type out struct {
		Answer      *int64
		Failure     string
		Attempts    [][3]int64
		Asked       []int64
		Corrections []int64
		Rests       []int64
	}
	leancontract.Replay(t, "defense/ask", func(c in) out {
		d := &ledger{desk: &desk{}, reserve: map[string]string{}, attempts: [][3]int64{}}
		k, now := newKeeper(d.desk, nil)
		k.Store, k.trouble = reserving{d, t}, map[string]trouble{}
		var advisors []*asked
		for i, p := range c.Providers {
			a := &asked{fakeAdvisor{name: strconv.Itoa(i), answer: good, spent: -1}, float64(p.Worst) / 1e6, p.Calls, p.Prepared}
			switch p.Reply {
			case "outside":
				a.answer.Advice = "attack_back"
			case "failed":
				a.err = coded("provider_down")
			}
			if p.Spent != nil {
				a.spent = float64(*p.Spent) / 1e6
			}
			state := trouble{failures: p.Failures}
			if p.Resting {
				state = trouble{until: now.Add(time.Second)}
			}
			k.trouble[a.name] = state
			d.reserve[a.name] = p.Reserve
			advisors, k.Advisors = append(advisors, a), append(k.Advisors, a)
		}
		answer, name, failure := k.ask(context.Background(), example, c.Owner)
		got := out{Failure: failure, Attempts: d.attempts, Asked: []int64{}, Corrections: append([]int64{}, d.settled...), Rests: []int64{}}
		if failure == "" {
			n := number(t, name)
			got.Answer = &n
		} else if answer != (domain.Answer{}) || name != "" {
			t.Fatalf("a failure brought %+v from %q", answer, name)
		}
		for i, a := range advisors {
			if len(a.asked) > 1 {
				t.Fatalf("provider %d was asked %d times", i, len(a.asked))
			}
			if len(a.asked) == 1 {
				got.Asked = append(got.Asked, int64(i))
			}
			if !c.Providers[i].Resting && now.Before(k.trouble[a.name].until) {
				got.Rests = append(got.Rests, int64(i))
			}
		}
		return got
	})
}

type reserving struct {
	*ledger
	t *testing.T
}

func (r reserving) Reserve(_ context.Context, asked Reservation) (time.Time, bool, error) {
	if asked.DailyMicro != 1_000_000 || asked.MonthlyMicro != 1_000_000 {
		r.t.Fatalf("the ceilings of the provider did not reach the database: %+v", asked)
	}
	r.attempts = append(r.attempts, [3]int64{number(r.t, asked.Provider), asked.WorstMicro, int64(asked.Calls)})
	if r.reserve[asked.Provider] == "lost" {
		return time.Time{}, false, errDown
	}
	return time.Now(), r.reserve[asked.Provider] == "granted", nil
}
