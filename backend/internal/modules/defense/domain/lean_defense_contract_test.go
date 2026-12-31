package domain

import (
	"encoding/json"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/platform/leancontract"
)

// leanPolicy is a valid policy with the numbers of a case.
func leanPolicy(t *testing.T, alone string, reads, proofs Allowance, first, longest, grace, atOnce, perHour int) Policy {
	t.Helper()
	p, err := ParsePolicy(fmt.Sprintf(`{
	"flood": {"limit": 600, "minutes": 1}, "harvest": {"limit": 100, "minutes": 60}, "guessing": {"limit": 10, "minutes": 60},
	"write_abuse": {"limit": 20, "minutes": 60}, "probing": {"limit": 20, "minutes": 60}, "flood_spread": {"limit": 5000000, "minutes": 1},
	"overload": {"limit": 50, "minutes": 1}, "guessing_spread": {"limit": 100000, "minutes": 60, "clients": 5}, "signup_burst": {"limit": 50, "minutes": 60},
	"webhook_forgery": {"limit": 10, "minutes": 60}, "admin_attempt": {"limit": 3, "minutes": 60}, "failures": {"limit": 20, "minutes": 60},
	"alone": [%s], "reads": {"every_ms": %d, "burst": %d}, "proofs": {"every_ms": %d, "burst": %d},
	"first_minutes": %d, "longest_minutes": %d, "grace_minutes": %d, "clients_at_once": %d, "clients_per_hour": %d}`,
		alone, reads.EveryMS, reads.Burst, proofs.EveryMS, proofs.Burst, first, longest, grace, atOnce, perHour))
	if err != nil {
		t.Fatal(err)
	}
	return p
}

// attacked is an engine that is attacked through its public methods, with the
// names that the owner would see.
type attacked struct {
	*Engine
	refs      map[int]string // of a client, the newest
	incidents map[Rule]string
}

func attack(t *testing.T, policy Policy) *attacked {
	t.Helper()
	n := 0
	name := func() string { n++; return fmt.Sprintf("name-%d", n) }
	a := &attacked{NewEngine(policy, name, name), map[int]string{}, map[Rule]string{}}
	a.SetFresh(true)
	return a
}

func leanAddress(client int) string { return fmt.Sprintf("203.0.113.%d", client) }

// pass makes a client pass the threshold of reads or of proofs.
func (a *attacked) pass(now time.Time, client int, reads bool) Rule {
	rule, signal, times := Guessing, ProofRefused, 10
	if reads {
		rule, signal, times = Flood, Read, 600
	}
	p := Exemptions{}.Client(leanAddress(client))
	for range times {
		a.Record(now, Event{Client: p, Region: "SP", Signals: signal})
	}
	for _, i := range a.Changes() {
		if i.Open() {
			a.incidents[i.Rule] = i.ID
		}
	}
	for _, s := range a.Addresses() {
		if s.Address == leanAddress(client)+"/32" {
			a.refs[client] = s.Ref
		}
	}
	return rule
}

// B-BR-DEF-03, -07, -08 and -18: contracts/lean/Abastevo/Rules/DefenseMeasure.lean.
func TestLeanDefenseMeasure(t *testing.T) {
	type event struct {
		At     int
		Do     string
		Client int
		Reads  bool
		Mode   string
	}
	type in struct {
		First, Longest, Grace int
		AtOnce                int  `json:"at_once"`
		PerHour               int  `json:"per_hour"`
		AloneProofs           bool `json:"alone_proofs"`
		Events                []event
	}
	leancontract.Replay(t, "defense/measure", func(c in) []string {
		alone := `"flood"`
		if c.AloneProofs {
			alone += `, "guessing"`
		}
		a := attack(t, leanPolicy(t, alone, Allowance{200, 100}, Allowance{10000, 5}, c.First, c.Longest, c.Grace, c.AtOnce, c.PerHour))
		var out []string
		for _, e := range c.Events {
			now := noon.Add(time.Duration(e.At) * time.Minute)
			var line []string
			switch e.Do {
			case "attack":
				a.pass(now, e.Client, e.Reads)
			case "approve":
				rule := a.pass(now, e.Client, e.Reads)
				line = append(line, a.Approve(now, a.incidents[rule], []string{a.refs[e.Client]}))
			case "release":
				line = append(line, a.Release(now, a.refs[e.Client]))
			case "release_all":
				line = append(line, a.ReleaseAll(now))
			case "tick":
				a.Tick(now)
			case "mode":
				mode, _ := ParseMode(e.Mode)
				a.SetMode(now, mode)
			case "fresh", "old":
				a.SetFresh(e.Do == "fresh")
			default:
				t.Fatalf("no event %q", e.Do)
			}
			holds := a.Snapshot(now).Holds
			for client := 1; client <= 3; client++ {
				for _, group := range []struct {
					rule Rule
					name string
				}{{Flood, "reads"}, {Guessing, "proofs"}} {
					for _, h := range holds {
						if h.Rule == group.rule && h.Ref == a.refs[client] {
							line = append(line, fmt.Sprintf("%d %s %d", client, group.name, int(h.Until.Sub(now)/time.Minute)))
						}
					}
				}
			}
			out = append(out, strings.Join(line, " | "))
		}
		return out
	})
}

// B-BR-DEF-04: contracts/lean/Abastevo/Rules/DefenseShare.lean.
func TestLeanDefenseShare(t *testing.T) {
	type in struct {
		Reads                 bool
		Every, Burst, Minutes int
		Requests              [][3]int // milliseconds, program, times
	}
	leancontract.Replay(t, "defense/share", func(c in) []string {
		reads, proofs, group := Allowance{c.Every, c.Burst}, Allowance{10000, 5}, Reads
		if !c.Reads {
			reads, proofs, group = Allowance{200, 100}, reads, Proofs
		}
		a := attack(t, leanPolicy(t, `"flood", "guessing"`, reads, proofs, c.Minutes, c.Minutes, 60, 2, 4))
		a.SetMode(noon, Act)
		a.pass(noon, 1, c.Reads)
		client := Exemptions{}.Client(leanAddress(1))
		var out []string
		for _, r := range c.Requests {
			passed, last := 0, time.Duration(0)
			for range r[2] {
				if wait, ok := a.Allow(noon.Add(time.Duration(r[0])*time.Millisecond), client, group, uint64(r[1])); ok {
					passed++
				} else {
					last = wait
				}
			}
			out = append(out, fmt.Sprintf("%d %d", passed, last.Milliseconds()))
		}
		return out
	})
}

// B-BR-DEF-04 and -06: contracts/lean/Abastevo/Rules/DefenseClient.lean.
func TestLeanDefenseClient(t *testing.T) {
	type in struct {
		Address string
		Listed  []string
	}
	leancontract.Replay(t, "defense/client", func(c in) string {
		e, err := ParseExemptions(c.Listed)
		if err != nil {
			return "refused"
		}
		p := e.Client(c.Address)
		if !p.IsValid() {
			return ""
		}
		return fmt.Sprintf("%x/%d", p.Addr().AsSlice(), p.Bits())
	})
}

// B-BR-DEF-04, -07 and -09: contracts/lean/Abastevo/Rules/DefensePolicy.lean.
func TestLeanDefensePolicy(t *testing.T) {
	type in struct {
		Flood, Harvest, Guessing, Other, Spread [3]int // limit, minutes, clients
		Alone                                   []string
		Reads, Proofs                           [2]int
		First, Longest, Grace                   int
		AtOnce                                  int `json:"at_once"`
		PerHour                                 int `json:"per_hour"`
	}
	leancontract.Replay(t, "defense/policy", func(c in) bool {
		fields := map[string]any{"alone": c.Alone, "first_minutes": c.First, "longest_minutes": c.Longest, "grace_minutes": c.Grace,
			"clients_at_once": c.AtOnce, "clients_per_hour": c.PerHour,
			"reads": Allowance{c.Reads[0], c.Reads[1]}, "proofs": Allowance{c.Proofs[0], c.Proofs[1]}}
		numbers := map[Rule][3]int{Flood: c.Flood, Harvest: c.Harvest, Guessing: c.Guessing, GuessingSpread: c.Spread, WriteAbuse: c.Other}
		for _, rule := range Rules() {
			n, ok := numbers[rule]
			if !ok {
				n = [3]int{20, 60, 0}
			}
			fields[string(rule)] = Threshold{n[0], n[1], n[2]}
		}
		raw, err := json.Marshal(fields)
		if err != nil {
			t.Fatal(err)
		}
		_, err = ParsePolicy(string(raw))
		return err == nil
	})
}
