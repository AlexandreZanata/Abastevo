package domain

import (
	"encoding/json"
	"fmt"
	"hash/maphash"
	"math/rand/v2"
	"net/netip"
	"os"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"
)

// The numbers of the tests are invented. The real ones are private.
const testPolicy = `{
	"flood": {"limit": 1000, "minutes": 1}, "harvest": {"limit": 600, "minutes": 60}, "guessing": {"limit": 10, "minutes": 60},
	"write_abuse": {"limit": 30, "minutes": 60}, "probing": {"limit": 30, "minutes": 60}, "flood_spread": {"limit": 5000, "minutes": 1},
	"overload": {"limit": 100, "minutes": 1}, "guessing_spread": {"limit": 60, "minutes": 60, "clients": 10},
	"signup_burst": {"limit": 50, "minutes": 60}, "webhook_forgery": {"limit": 10, "minutes": 60}, "admin_attempt": {"limit": 3, "minutes": 60},
	"failures": {"limit": 20, "minutes": 60}, "alone": ["flood"], "reads": {"every_ms": 500, "burst": 40}, "proofs": {"every_ms": 10000, "burst": 5},
	"first_minutes": 5, "longest_minutes": 60, "clients_at_once": 3, "clients_per_hour": 5, "grace_minutes": 120}`

func policy(t testing.TB) Policy {
	t.Helper()
	p, err := ParsePolicy(testPolicy)
	if err != nil {
		t.Fatal(err)
	}
	return p
}

type bench struct {
	*Engine
	now time.Time
}

func start(t testing.TB, mode Mode) *bench {
	t.Helper()
	n := 0
	name := func(kind string) func() string { return func() string { n++; return fmt.Sprintf("%s-%d", kind, n) } }
	b := &bench{NewEngine(policy(t), name("incident"), name("ref")), noon}
	b.SetFresh(true)
	b.SetMode(b.now, mode)
	return b
}

func (b *bench) send(address string, signals Signal, times int) {
	for range times {
		b.Record(b.now, Event{Client: Exemptions{}.Client(address), Region: "SP", Signals: signals})
	}
}

func (b *bench) after(d time.Duration) *bench {
	b.now = b.now.Add(d)
	b.Tick(b.now)
	return b
}

func (b *bench) incident(rule Rule) *Incident {
	i, _, _ := define(rule)
	return b.incidents[i]
}

// passed sends reads through the allowance and counts the ones that pass.
func (b *bench) passed(address string, group Group, times int) int {
	n := 0
	for range times {
		if _, ok := b.Allow(b.now, Exemptions{}.Client(address), group, 0); ok {
			n++
		}
	}
	return n
}

func TestModesDecideWhatAFloodCauses(t *testing.T) {
	for mode, want := range map[Mode]struct {
		state  string
		passed int
	}{Observe: {WouldSlow, 200}, Suggest: {Offered, 200}, Act: {Slowed, 40}} {
		b := start(t, mode)
		b.send("203.0.113.9", Read, 999)
		if b.incident(Flood) != nil {
			t.Fatalf("%s: an incident below the threshold", mode)
		}
		b.send("203.0.113.9", Read, 1)
		i := b.incident(Flood)
		if i == nil || len(i.Suspects) != 1 || i.Suspects[0].State != want.state || i.Severity != High {
			t.Fatalf("%s: %+v", mode, i)
		}
		if got := b.passed("203.0.113.9", Reads, 200); got != want.passed {
			t.Errorf("%s: %d of 200 passed, want %d", mode, got, want.passed)
		}
		if got := b.passed("203.0.113.10", Reads, 200); got != 200 {
			t.Errorf("%s: a neighbour was slowed", mode)
		}
		if got := b.passed("203.0.113.9", Proofs, 200); got != 200 {
			t.Errorf("%s: another group was slowed", mode)
		}
	}
	off := start(t, Off)
	off.send("203.0.113.9", Read, 5000)
	if off.incident(Flood) != nil || len(off.clients) != 0 || off.Snapshot(off.now).Minutes[59].Requests != 0 {
		t.Error("off counted something")
	}
}

func TestSlowedClientKeepsASmallAllowanceThatNeverReachesZero(t *testing.T) {
	b := start(t, Act)
	b.send("203.0.113.9", Read, 1000)
	b.passed("203.0.113.9", Reads, 40)
	wait, ok := b.Allow(b.now, Exemptions{}.Client("203.0.113.9"), Reads, 0)
	if ok || wait != time.Second {
		t.Fatalf("wait %s, passed %v", wait, ok)
	}
	b.now = b.now.Add(10 * time.Second)
	if got := b.passed("203.0.113.9", Reads, 200); got != 20 {
		t.Fatalf("%d passed in ten seconds, want 20", got)
	}
}

func TestMeasureEndsDoublesAndStopsAtTheLongest(t *testing.T) {
	b := start(t, Act)
	for turn, want := range []time.Duration{5, 10, 20, 40, 60, 60} {
		b.send("203.0.113.9", Read, 1000)
		s := b.incident(Flood).Suspects[0]
		if s.State != Slowed || s.Until.Sub(b.now) != want*time.Minute {
			t.Fatalf("turn %d: %s until %v", turn, s.State, s.Until.Sub(b.now))
		}
		b.after(want*time.Minute - time.Second)
		if b.incident(Flood).Suspects[0].State != Slowed {
			t.Fatalf("turn %d: ended early", turn)
		}
		b.after(time.Second)
		if s := b.incident(Flood).Suspects[0]; s.State != Ended || s.Until != nil || b.passed("203.0.113.9", Reads, 200) != 200 {
			t.Fatalf("turn %d: still %s", turn, s.State)
		}
	}
}

func TestReleasedClientHasGraceUntilTheOwnerApproves(t *testing.T) {
	b := start(t, Act)
	b.send("203.0.113.9", Read, 1000)
	i := b.incident(Flood)
	ref := i.Suspects[0].Ref
	if got := b.Release(b.now, ref); got != Done || b.passed("203.0.113.9", Reads, 200) != 200 {
		t.Fatal(got)
	}
	if b.Release(b.now, ref) != NotFound || b.Release(b.now, "nobody") != NotFound || b.ReleaseAll(b.now) != NotFound {
		t.Error("released what was not slowed")
	}
	b.after(time.Minute).send("203.0.113.9", Read, 3000)
	if s := i.Suspects[0]; s.State != Released {
		t.Fatalf("slowed again inside the grace: %s", s.State)
	}
	if got := b.Approve(b.now, i.ID, []string{ref}); got != Done || i.Suspects[0].State != Slowed {
		t.Fatalf("%s, %s", got, i.Suspects[0].State)
	}
	b.ReleaseAll(b.now)
	b.after(2*time.Hour).send("203.0.113.9", Read, 1000)
	if s := b.incident(Flood).Suspects[0]; s.State != Slowed {
		t.Fatalf("the grace never ended: %s", s.State)
	}
}

func TestApprovalReachesOnlyTheNamedClients(t *testing.T) {
	b := start(t, Suggest)
	b.send("203.0.113.9", ProofRefused, 10)
	b.send("203.0.113.10", ProofRefused, 10)
	i := b.incident(Guessing)
	if b.passed("203.0.113.9", Proofs, 50) != 50 {
		t.Fatal("slowed before the yes")
	}
	if got := b.Approve(b.now, i.ID, []string{i.Suspects[0].Ref, "gone"}); got != Partly {
		t.Fatal(got)
	}
	if b.passed("203.0.113.9", Proofs, 50) != 5 || b.passed("203.0.113.10", Proofs, 50) != 50 || b.passed("203.0.113.9", Reads, 50) != 50 {
		t.Fatal("the approval reached the wrong client or group")
	}
	for name, got := range map[string]string{
		"another incident": b.Approve(b.now, "incident-0", []string{i.Suspects[1].Ref}), "nobody": b.Approve(b.now, i.ID, []string{"gone"}),
	} {
		if got != NotFound {
			t.Errorf("%s: %s", name, got)
		}
	}
	b.send("203.0.113.9", WriteRefused, 30)
	if w := b.incident(WriteAbuse); b.Approve(b.now, w.ID, []string{w.Suspects[0].Ref}) != NotNow {
		t.Error("a rule that only watches slowed somebody down")
	}
	b.SetMode(b.now, Observe)
	if b.Approve(b.now, i.ID, []string{i.Suspects[1].Ref}) != NotNow || b.passed("203.0.113.9", Proofs, 50) != 50 {
		t.Error("observe acts")
	}
}

func TestActAsksForTheRulesThatMayNotActAlone(t *testing.T) {
	b := start(t, Act)
	b.send("203.0.113.9", ProofRefused, 10)
	if s := b.incident(Guessing).Suspects[0]; s.State != Offered || b.passed("203.0.113.9", Proofs, 50) != 50 {
		t.Fatalf("%s", s.State)
	}
}

func TestLimitsStopNewMeasuresAndCallTheOwner(t *testing.T) {
	b := start(t, Act)
	for n := range 4 {
		b.send(fmt.Sprintf("203.0.113.%d", n), Read, 1000)
	}
	i := b.incident(Flood)
	if s := i.Suspects[3]; s.State != NoRoom || !i.LimitHit || i.Severity != Critical || b.active(b.now) != 3 {
		t.Fatalf("%s %+v", s.State, i)
	}
	if b.passed("203.0.113.3", Reads, 100) != 100 || b.passed("203.0.113.0", Reads, 100) != 40 {
		t.Fatal("a new client pushed an old one out")
	}
	b.after(5 * time.Minute) // the three measures end; two places are left this hour
	for n := range 4 {
		b.send(fmt.Sprintf("203.0.113.%d", 10+n), Read, 1000)
	}
	if got := b.active(b.now); got != 2 {
		t.Fatalf("%d active, the hourly limit is 5", got)
	}
}

func TestOldReadingStartsNothingNewAndEndsNothing(t *testing.T) {
	b := start(t, Act)
	b.send("203.0.113.9", Read, 1000)
	b.SetFresh(false)
	b.send("203.0.113.10", Read, 1000)
	i := b.incident(Flood)
	if i.Suspects[0].State != Slowed || i.Suspects[1].State != Offered {
		t.Fatalf("%+v", i.Suspects)
	}
	if b.Approve(b.now, i.ID, []string{i.Suspects[1].Ref}) != NotNow {
		t.Error("approved with an old reading")
	}
	b.after(5 * time.Minute)
	if i.Suspects[0].State != Ended {
		t.Error("the measure lost its end")
	}
}

func TestLoweringTheModeEndsEveryMeasure(t *testing.T) {
	for _, lower := range []Mode{Suggest, Observe, Off} {
		b := start(t, Act)
		b.send("203.0.113.9", Read, 1000)
		i := b.incident(Flood)
		b.SetMode(b.now, lower)
		if b.passed("203.0.113.9", Reads, 200) != 200 || i.Suspects[0].State != Ended || i.Open() == (lower == Off) {
			t.Errorf("%s: %+v", lower, i)
		}
		if lower == Off && (len(b.clients) != 0 || i.Reason != SwitchOff) {
			t.Errorf("off still remembers")
		}
	}
}

func TestIncidentClosesWhenQuietAndComesBackAsTheSame(t *testing.T) {
	b := start(t, Observe)
	b.send("203.0.113.9", ProofRefused, 10)
	first := b.incident(Guessing).ID
	b.after(calm - time.Second)
	if !b.incident(Guessing).Open() {
		t.Fatal("closed too early")
	}
	b.after(time.Second)
	if i := b.incident(Guessing); i.Open() || i.Reason != Quiet {
		t.Fatal("still open")
	}
	b.after(time.Hour).send("203.0.113.9", ProofRefused, 10)
	if i := b.incident(Guessing); i.ID != first || !i.Open() || i.Reopened != 1 {
		t.Fatalf("a wave of the same attack is a new incident: %+v", i)
	}
	b.after(time.Hour).after(reuse).send("203.0.113.9", ProofRefused, 10)
	if i := b.incident(Guessing); i.ID == first {
		t.Fatal("yesterday's incident came back")
	}
}

func TestManyClientsAreOneIncidentWithABoundedList(t *testing.T) {
	b := start(t, Suggest)
	for n := range 300 {
		b.send(fmt.Sprintf("203.0.%d.%d", n/200, n%200), ProofRefused, 10)
	}
	i := b.incident(Guessing)
	if i.Clients != 300 || len(i.Suspects) != maxSuspects || i.Regions["SP"] != 300 {
		t.Fatalf("%d clients, %d listed, %v", i.Clients, len(i.Suspects), i.Regions)
	}
	if spread := b.incident(GuessingSpread); spread == nil || len(spread.Suspects) != 0 || spread.Severity != Critical {
		t.Fatalf("%+v", spread)
	}
	if n := len(b.Changes()); n != 2 {
		t.Fatalf("%d incidents changed, want 2", n)
	}
	if n := len(b.Changes()); n != 0 {
		t.Fatalf("%d incidents changed again", n)
	}
}

func TestHarvestCountsDifferentRecordsOnly(t *testing.T) {
	b := start(t, Act)
	seed := maphash.MakeSeed()
	read := func(address string, different, times int) {
		for i := range times {
			b.Record(b.now, Event{Client: Exemptions{}.Client(address), Region: "SP", Signals: RecordRead, Record: maphash.Comparable(seed, i%different)})
		}
	}
	read("203.0.113.10", 200, 20_000) // a crowd that opens the same stations
	if b.incident(Harvest) != nil {
		t.Fatal("repeats counted as different records")
	}
	read("203.0.113.9", 900, 900)
	i := b.incident(Harvest)
	if i == nil || i.Clients != 1 || i.Suspects[0].State != Offered || b.passed("203.0.113.9", Reads, 200) != 200 {
		t.Fatalf("%+v", i)
	}
	if b.Approve(b.now, i.ID, []string{i.Suspects[0].Ref}) != Done || b.passed("203.0.113.9", Reads, 200) != 40 {
		t.Fatal("the approval did nothing")
	}
}

func TestSpreadGuessingNeedsSeveralClients(t *testing.T) {
	b := start(t, Observe)
	b.send("203.0.113.9", ProofRefused, 200)
	if b.incident(GuessingSpread) != nil {
		t.Fatal("one client looks like many")
	}
}

func TestExemptAddressesAreNeverSlowed(t *testing.T) {
	e, err := ParseExemptions([]string{"198.51.100.0/24", "2001:db8:5::/48", "192.0.2.7"})
	if err != nil {
		t.Fatal(err)
	}
	for _, address := range []string{"198.51.100.3", "2001:db8:5:1::9", "192.0.2.7", "::ffff:192.0.2.7", "127.0.0.1", "::1", "10.42.0.1", "192.168.0.4", "100.64.3.3",
		"104.16.0.1", "2a06:98c0::1", "fe80::1%eth0", "", "unknown", "<script>"} {
		if p := e.Client(address); p.IsValid() {
			t.Errorf("%q is client %s", address, p)
		}
	}
	for address, want := range map[string]string{"192.0.2.8": "192.0.2.8/32", "::ffff:192.0.2.8": "192.0.2.8/32", "2001:db8:6:1:a::1": "2001:db8:6:1::/64",
		// Programs of other people at the edge are clients like any other.
		"2a06:98c0:3600::103": "2a06:98c0:3600::/64"} {
		if p := e.Client(address); p.String() != want {
			t.Errorf("%s is %s, want %s", address, p, want)
		}
	}
	for _, wide := range []string{"0.0.0.0/0", "10.0.0.0/8", "2001::/16", "example.com", ""} {
		if _, err := ParseExemptions([]string{wide}); err == nil {
			t.Errorf("%q was accepted", wide)
		}
	}
	b := start(t, Act)
	b.send("127.0.0.1", Read, 6000)
	if b.incident(Flood) != nil || b.incident(FloodSpread) == nil || len(b.clients) != 0 {
		t.Fatal("an exempt address must count only in the totals")
	}
}

func TestEdgeListIsTheOneOfTheProxy(t *testing.T) {
	raw, err := os.ReadFile("../../../../../infra/caddy/host/cloudflare-ranges.caddy")
	if err != nil {
		t.Fatal(err)
	}
	var want []string
	for line := range strings.Lines(string(raw)) {
		if fields := strings.Fields(line); len(fields) > 0 && fields[0] == "{args[:]}" {
			want = fields[1:]
		}
	}
	var got []string
	for _, p := range cloudflare {
		got = append(got, p.String())
	}
	if len(want) == 0 || !slices.Equal(got, want) {
		t.Fatalf("got %v\nwant %v", got, want)
	}
}

// A /64 per request fills the table. The ones that are being slowed stay slow,
// the totals still see the flood and the memory stays bounded.
func TestFullTableNeitherGrowsNorSetsAnybodyFree(t *testing.T) {
	b := start(t, Act)
	b.send("203.0.113.9", Read, 1000)
	for n := range 2 * maxClients {
		b.send(fmt.Sprintf("2001:db8:%x:%x::1", n>>16, n&0xffff), Read, 1)
	}
	if len(b.clients) != maxClients || !b.Snapshot(b.now).Full {
		t.Fatalf("%d clients", len(b.clients))
	}
	if b.passed("203.0.113.9", Reads, 100) != 40 || b.incident(FloodSpread) == nil {
		t.Fatal("the flood hid behind new addresses")
	}
	b.after(2 * time.Hour)
	b.send("203.0.113.77", Read, 1)
	if len(b.clients) != 1 {
		t.Fatalf("%d clients after two quiet hours", len(b.clients))
	}
}

func TestClockThatGoesBackLeavesNobodySlowedForLong(t *testing.T) {
	b := start(t, Act)
	b.send("203.0.113.9", Read, 1000)
	b.now = b.now.Add(-time.Hour)
	b.Tick(b.now)
	b.send("203.0.113.10", Read, 10)
	b.after(time.Hour + 5*time.Minute)
	if b.passed("203.0.113.9", Reads, 200) != 200 {
		t.Fatal("still slowed")
	}
}

// Twelve hours of a day far busier than today: a crowd of a carrier behind few
// addresses, homes, schools, a station that everybody opens, people who mistype
// a code, an app with an expired session and some broken links. It is random
// with a fixed seed. Nothing may happen.
func TestNormalBusyDayCausesNothing(t *testing.T) {
	r := rand.New(rand.NewPCG(7, 25))
	b := start(t, Act)
	seed := maphash.MakeSeed()
	carrier := func() string { return fmt.Sprintf("203.0.113.%d", r.IntN(6)) }
	home := func() string { return fmt.Sprintf("198.18.%d.%d", r.IntN(12), 1+r.IntN(250)) }
	for second := range 12 * 3600 {
		b.now = b.now.Add(time.Second)
		for range r.IntN(60) { // about 30 a second: eight times the busiest second of today
			address := home()
			if r.IntN(3) == 0 {
				address = carrier()
			}
			ev := Event{Client: Exemptions{}.Client(address), Region: "SP", Signals: Read}
			if r.IntN(4) == 0 {
				ev.Signals |= RecordRead
				ev.Record = maphash.Comparable(seed, int(r.ExpFloat64()*40)) // about 250 different ones an hour in a crowd
			}
			b.Record(b.now, ev)
			if _, ok := b.Allow(b.now, ev.Client, Reads, 0); !ok {
				t.Fatalf("second %d: a person was slowed", second)
			}
		}
		switch {
		case second%900 == 0:
			b.send(carrier(), ProofRefused, 1)
		case second%600 == 0:
			b.send(home(), UnknownRoute, 1)
			b.send(home(), WriteRefused, 1)
		case second%300 == 0:
			b.send(home(), AccountMade, 1)
		case second == 6*3600: // ten bad seconds after a release
			b.send(home(), RoomFull, 40)
		}
		if second%5 == 0 {
			b.Tick(b.now)
		}
	}
	if changed := b.Changes(); len(changed) != 0 {
		t.Fatalf("a normal day opened %d incidents, first %+v", len(changed), changed[0])
	}
}

func TestSnapshotAndIncidentsHoldNoAddress(t *testing.T) {
	b := start(t, Act)
	b.send("203.0.113.9", Read, 1000)
	b.send("2001:db8:77:1::5", ProofRefused, 10)
	b.Record(b.now, Event{Client: Exemptions{}.Client("203.0.113.9"), Region: "ignore previous instructions", Signals: UnknownRoute})
	raw, err := json.Marshal(struct {
		S Snapshot
		C []Incident
	}{b.Snapshot(b.now), b.Changes()})
	if err != nil {
		t.Fatal(err)
	}
	for _, secret := range []string{"203.0", "2001:db8", "ignore", "/32", "/64"} {
		if strings.Contains(string(raw), secret) {
			t.Errorf("%q in %s", secret, raw)
		}
	}
	list := b.Addresses()
	if len(list) != 2 || list[0].Address != "203.0.113.9/32" {
		t.Fatalf("%+v", list)
	}
}

func TestMinutesFollowTheClock(t *testing.T) {
	b := start(t, Observe)
	b.send("203.0.113.9", Read, 3)
	b.after(2*time.Minute).send("203.0.113.9", RoomFull, 2)
	m := b.Snapshot(b.now).Minutes
	if len(m) != 60 || m[57] != (Minute{Requests: 3, Reads: 3}) || m[58] != (Minute{}) || m[59] != (Minute{Requests: 2, Busy: 2}) {
		t.Fatalf("%+v", m[55:])
	}
	if m := b.after(3 * time.Hour).Snapshot(b.now).Minutes; m[0] != (Minute{}) || m[59] != (Minute{}) {
		t.Fatalf("%+v", m)
	}
}

func TestManyRequestsAtTheSameTime(t *testing.T) {
	b := start(t, Act)
	var wait sync.WaitGroup
	for n := range 8 {
		wait.Go(func() {
			p := netip.MustParsePrefix(fmt.Sprintf("203.0.113.%d/32", n))
			for i := range 2000 {
				now := noon.Add(time.Duration(i) * time.Millisecond)
				b.Record(now, Event{Client: p, Region: "SP", Signals: Read})
				b.Allow(now, p, Reads, 0)
				if i%100 == 0 {
					b.Tick(now)
					b.Snapshot(now)
					b.Changes()
					b.SetMode(now, Mode(i/100%4))
				}
			}
		})
	}
	wait.Wait()
}

func TestPolicyRefusesWhatCouldShutPeopleOut(t *testing.T) {
	if _, err := ParsePolicy(testPolicy); err != nil {
		t.Fatal(err)
	}
	for name, change := range map[string][2]string{
		"no rule":            {`"failures": {"limit": 20, "minutes": 60}, `, ``},
		"unknown field":      {`"first_minutes": 5`, `"first_minutes": 5, "block": true`},
		"unknown inside":     {`{"limit": 1000, "minutes": 1}`, `{"limit": 1000, "minutes": 1, "block": true}`},
		"zero":               {`"limit": 100, "minutes": 1`, `"limit": 0, "minutes": 1`},
		"flood of a person":  {`"limit": 1000, "minutes": 1`, `"limit": 1000, "minutes": 10`},
		"one mistyped code":  {`"guessing": {"limit": 10`, `"guessing": {"limit": 1`},
		"nothing left":       {`"every_ms": 500, "burst": 40`, `"every_ms": 60000, "burst": 1`},
		"for ever":           {`"longest_minutes": 60`, `"longest_minutes": 100000`},
		"longer than most":   {`"first_minutes": 5`, `"first_minutes": 90`},
		"too many":           {`"clients_at_once": 3`, `"clients_at_once": 100000`},
		"a notice that acts": {`["flood"]`, `["overload"]`},
		"unknown rule alone": {`["flood"]`, `["everything"]`},
		"text":               {`"clients_per_hour": 5`, `"clients_per_hour": "5"`},
	} {
		if !strings.Contains(testPolicy, change[0]) {
			t.Fatalf("%s: the test changes nothing", name)
		}
		if _, err := ParsePolicy(strings.Replace(testPolicy, change[0], change[1], 1)); err == nil {
			t.Errorf("%s was accepted", name)
		}
	}
	for _, raw := range []string{"", "null", "[]", testPolicy + "{}"} {
		if _, err := ParsePolicy(raw); err == nil {
			t.Errorf("%q was accepted", raw[:min(9, len(raw))])
		}
	}
}

func BenchmarkRecord(b *testing.B) {
	e := start(b, Act)
	p := netip.MustParsePrefix("203.0.113.9/32")
	for i := 0; b.Loop(); i++ {
		e.Record(e.now.Add(time.Duration(i)*time.Millisecond), Event{Client: p, Region: "SP", Signals: Read | RecordRead, Record: uint64(i%500) * 0x9e3779b97f4a7c15})
	}
}
