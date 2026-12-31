package domain

import (
	"fmt"
	"testing"
	"time"
)

// These are the ways around the engine that the review of 2026-12-25 found.

// B-BR-DEF-04: people behind one mobile address do not share the queue of
// another program at the same address.
func TestNeighbourOnTheSameAddressKeepsReading(t *testing.T) {
	b := start(t, Act)
	b.send("203.0.113.9", Read, 1000)
	client := Exemptions{}.Client("203.0.113.9")
	attacker, neighbour, everybody := 0, 0, 0
	for second := range 60 {
		now := b.now.Add(time.Duration(second) * time.Second)
		for range 50 {
			if _, ok := b.Allow(now, client, Reads, 1); ok {
				attacker++
			}
		}
		// The two numbers are the same when only a few of their bits count.
		if _, ok := b.Allow(now, client, Reads, 1+shares); ok {
			neighbour++
		}
	}
	if attacker > 40+2*60 || neighbour != 60 {
		t.Fatalf("the attacker got %d reads and the neighbour %d of 60", attacker, neighbour)
	}
	// Pretending to be many programs has a ceiling too.
	b = start(t, Act)
	b.send("203.0.113.9", Read, 1000)
	for n := range 5000 {
		if _, ok := b.Allow(b.now, client, Reads, uint64(n)); ok {
			everybody++
		}
	}
	if everybody != shares*40 {
		t.Fatalf("%d reads at once", everybody)
	}
}

// Filling the table with one request from each of many networks does not hide
// a client that comes later.
func TestFullTableStillSeesANewFlood(t *testing.T) {
	b := start(t, Act)
	fill := func(from, to int) {
		for n := from; n < to; n++ {
			b.send(fmt.Sprintf("2001:db8:%x:%x::1", n>>16, n&0xffff), UnknownRoute, 1)
		}
	}
	fill(0, maxClients)
	for n := range 1000 {
		b.send("203.0.113.9", Read, 1)
		fill(maxClients+n, maxClients+n+1)
	}
	if len(b.clients) != maxClients || b.passed("203.0.113.9", Reads, 100) != 40 {
		t.Fatalf("%d clients, and the flood is not slowed", len(b.clients))
	}
}

// networks sends one request from each of many different networks.
func (b *bench) networks(from, count int, signal Signal) {
	for n := from; n < from+count; n++ {
		b.send(fmt.Sprintf("2001:db8:%x:%x::1", n>>16, n&0xffff), signal, 1)
	}
}

// B-BR-DEF-07: a flood is the furthest from every threshold while it is young.
// Many new networks between two of its reads do not make the table forget it.
func TestFullTableDoesNotForgetAYoungFlood(t *testing.T) {
	for name, signal := range map[string]Signal{"an unknown route": UnknownRoute, "a refused proof": ProofRefused} {
		b := start(t, Act)
		b.networks(0, maxClients, signal)
		for n := range 40 {
			b.send("203.0.113.9", Read, 1)
			b.networks(maxClients+n*400, 400, signal)
		}
		b.send("203.0.113.9", Read, 960)
		if len(b.clients) != maxClients || b.passed("203.0.113.9", Reads, 100) != 40 {
			t.Errorf("%s: %d clients, and the flood is not slowed", name, len(b.clients))
		}
	}
}

// B-BR-DEF-07: nor do they hide a client that comes back rarely and is nearer
// to a threshold than they are.
func TestFullTableDoesNotForgetASlowGuesser(t *testing.T) {
	b := start(t, Observe)
	b.networks(0, maxClients, UnknownRoute)
	for n := range 10 {
		b.send("203.0.113.9", ProofRefused, 1)
		b.networks(maxClients+n*2000, 2000, UnknownRoute)
	}
	if i := b.incident(Guessing); i == nil || i.Clients != 1 || len(b.clients) != maxClients {
		t.Fatalf("%d clients, and the guesser is hidden: %+v", len(b.clients), i)
	}
}

func TestWavesOfSeveralDaysAreNotOneIncident(t *testing.T) {
	b := start(t, Observe)
	b.send("203.0.113.9", ProofRefused, 10)
	first := b.incident(Guessing).ID
	for range 4 {
		b.after(calm).after(5*time.Hour).send("203.0.113.9", ProofRefused, 10)
		if b.incident(Guessing).ID != first {
			t.Fatal("a new incident on the same day")
		}
	}
	b.after(calm).after(5*time.Hour).send("203.0.113.9", ProofRefused, 10)
	if b.incident(Guessing).ID == first {
		t.Fatal("the incident of yesterday goes on for ever")
	}
}

// More clients than the list holds, one after the other: the names that the
// owner saw still work and nobody counts twice.
func TestClientsBeyondTheListKeepTheirNames(t *testing.T) {
	b := start(t, Suggest)
	const many = maxSuspects + 10
	for turn := range 5 {
		for n := range many {
			b.send(fmt.Sprintf("203.0.113.%d", n), ProofRefused, 10)
		}
		if i := b.incident(Guessing); i.Clients != many || i.Regions["SP"] != many {
			t.Fatalf("turn %d: %d clients for %d", turn, i.Clients, many)
		}
	}
	i := b.incident(Guessing)
	seen := []string{i.Suspects[0].Ref, i.Suspects[1].Ref}
	addresses := []string{i.Suspects[0].client.Addr().String(), i.Suspects[1].client.Addr().String()}
	for n := range many {
		b.send(fmt.Sprintf("203.0.113.%d", n), ProofRefused, 1)
	}
	if got := b.Approve(b.now, i.ID, seen); got != Done {
		t.Fatalf("the approval of what the owner saw: %s", got)
	}
	for _, address := range addresses {
		if b.passed(address, Proofs, 50) != 5 {
			t.Errorf("%s is not slowed", address)
		}
	}
}

func TestMeasuresOfTwoGroupsLiveTogether(t *testing.T) {
	b := start(t, Act)
	b.send("203.0.113.9", ProofRefused, 10)
	i := b.incident(Guessing)
	if got := b.Approve(b.now, i.ID, []string{i.Suspects[0].Ref}); got != Done {
		t.Fatal(got)
	}
	b.send("203.0.113.9", Read, 1000)
	if b.passed("203.0.113.9", Proofs, 50) != 5 || b.passed("203.0.113.9", Reads, 200) != 40 {
		t.Fatal("one measure took the place of the other")
	}
	if n := len(b.Snapshot(b.now).Holds); n != 2 {
		t.Fatalf("%d measures", n)
	}
	// The owner releases a client, not half of one.
	if b.Release(b.now, i.Suspects[0].Ref) != Done || b.passed("203.0.113.9", Proofs, 50) != 50 || b.passed("203.0.113.9", Reads, 200) != 200 {
		t.Fatal("still slowed")
	}
}

// The next request arrives before the next cycle: the measure still counts as
// a repeat.
func TestSteadyAttackGetsLongerMeasures(t *testing.T) {
	b := start(t, Act)
	b.send("203.0.113.9", Read, 1000)
	for turn, want := range []time.Duration{10, 20, 40, 60, 60} {
		b.now = b.incident(Flood).Suspects[0].Until.Add(time.Millisecond)
		b.send("203.0.113.9", Read, 1000)
		if s := b.incident(Flood).Suspects[0]; s.State != Slowed || s.Until.Sub(b.now) != want*time.Minute {
			t.Fatalf("turn %d: %s for %v", turn, s.State, s.Until.Sub(b.now))
		}
	}
}

// A database that closed the incident of a process it lost learns that it goes
// on, and the backoffice sees the last sign.
func TestOpenIncidentIsWrittenAgainEveryMinute(t *testing.T) {
	b := start(t, Observe)
	b.send("203.0.113.9", Read, 2500)
	steady := func(minutes int) (written int) {
		for range 6 * minutes {
			b.after(10*time.Second).send("203.0.113.9", Read, 200) // it goes on without growing
			written += len(b.Changes())
		}
		return written
	}
	steady(2)
	if got := steady(5); got != 5 {
		t.Fatalf("written %d times in five minutes", got)
	}
	b.after(calm).Changes()
	if b.after(2 * time.Minute); len(b.Changes()) != 0 {
		t.Fatal("a closed incident is written again")
	}
}

func TestAFullListOfSlowedClientsCallsTheOwner(t *testing.T) {
	b := start(t, Act)
	b.policy.AtOnce, b.policy.PerHour = hardAtOnce, hardPerHour
	for n := range maxSuspects + 1 {
		b.send(fmt.Sprintf("203.0.113.%d", n), Read, 1000)
	}
	if i := b.incident(Flood); !i.LimitHit || i.Severity != Critical || i.Clients != maxSuspects+1 {
		t.Fatalf("%v %s %d", i.LimitHit, i.Severity, i.Clients)
	}
}

// The table forgets a client after an hour without a request, and the incident
// does not: it comes back with the same name for every rule.
func TestAClientThatComesBackKeepsItsName(t *testing.T) {
	b := start(t, Suggest)
	b.send("203.0.113.9", Read, 1000)
	name := b.incident(Flood).Suspects[0].Ref
	for _, first := range []Signal{ProofRefused, Read} {
		b.after(calm).after(2 * time.Hour)
		if len(b.clients) != 0 {
			t.Fatal("the table did not forget it")
		}
		b.send("203.0.113.9", first, 1000)
		b.send("203.0.113.9", Read|ProofRefused, 1000)
		for _, rule := range []Rule{Flood, Guessing} {
			if i := b.incident(rule); len(i.Suspects) != 1 || i.Suspects[0].Ref != name {
				t.Fatalf("%s: %+v", rule, i.Suspects)
			}
		}
	}
}

// B-BR-DEF-08: one release ends every measure of a client, also when a new day
// gave it another name.
func TestReleaseDoesNotLeaveHalfOfAClientSlow(t *testing.T) {
	b := start(t, Act)
	b.send("203.0.113.9", Read, 1000)
	client := Exemptions{}.Client("203.0.113.9")
	b.holds[place{client, Proofs}] = &hold{ref: "another", rule: Guessing, since: b.now, until: b.now.Add(time.Hour)}
	if b.Release(b.now, b.incident(Flood).Suspects[0].Ref) != Done || len(b.Snapshot(b.now).Holds) != 0 {
		t.Fatalf("%+v", b.Snapshot(b.now).Holds)
	}
}

// At a limit nothing new happens: the incident is not written in each cycle.
func TestALimitIsNotWrittenInEachCycle(t *testing.T) {
	b := start(t, Act)
	b.policy.AtOnce = 1
	b.send("203.0.113.1", Read, 1000)
	b.send("203.0.113.2", Read, 1000)
	b.Changes()
	written := 0
	for range 30 {
		b.after(10*time.Second).send("203.0.113.2", Read, 200)
		written += len(b.Changes())
	}
	if written > 6 {
		t.Fatalf("written %d times in five minutes", written)
	}
}

// An account made at an entry belongs to a request that was counted.
func TestAnAccountIsNotAnotherRequest(t *testing.T) {
	b := start(t, Observe)
	b.Record(b.now, Event{Region: "SP"})
	b.Record(b.now, Event{Region: "unknown", Signals: AccountMade, Counted: true})
	if minutes := b.Snapshot(b.now).Minutes; minutes[len(minutes)-1].Requests != 1 {
		t.Fatalf("%+v", minutes[len(minutes)-1])
	}
}

// B-BR-DEF-12: an address leaves the memory with the incident that needed it.
func TestAddressesAreForgottenSomeHoursAfterTheIncident(t *testing.T) {
	b := start(t, Observe)
	b.send("203.0.113.9", Read, 1000)
	b.after(calm)
	b.after(reuse - time.Second)
	if list := b.Addresses(); len(list) != 1 || list[0].Address != "203.0.113.9/32" {
		t.Fatalf("%+v", list)
	}
	b.after(time.Second)
	if list := b.Addresses(); len(list) != 0 || b.incident(Flood) != nil {
		t.Fatalf("still in memory: %+v", list)
	}
	// Its last state was not stored yet, and it is not lost.
	if last := b.Changes(); len(last) != 1 || last[0].Reason != Quiet || len(last[0].Suspects) != 1 {
		t.Fatalf("%+v", last)
	}
}

// A request that was on its way when the owner said off leaves nothing behind.
func TestOffForgetsTheRequestThatWaited(t *testing.T) {
	b := start(t, Observe)
	b.mu.Lock()
	recorded := make(chan struct{})
	go func() {
		defer close(recorded)
		b.send("203.0.113.9", Read, 1)
	}()
	time.Sleep(50 * time.Millisecond) // it waits for the lock by now
	b.mode.Store(uint32(Off))
	b.mu.Unlock()
	<-recorded
	if len(b.clients) != 0 {
		t.Fatal("a client was counted after off")
	}
}

func TestOffForgetsEveryAddress(t *testing.T) {
	b := start(t, Suggest)
	b.send("203.0.113.9", Read|ProofRefused, 1000)
	first := b.incident(Flood)
	b.SetMode(b.now, Off)
	if list := b.Addresses(); len(list) != 0 {
		t.Fatalf("still in memory: %+v", list)
	}
	stored := b.Changes()
	if len(stored) != 2 {
		t.Fatalf("%d incidents to store", len(stored))
	}
	for _, i := range stored {
		if i.Reason != SwitchOff || len(i.Suspects) != 1 || i.Suspects[0].Ref == "" || i.Suspects[0].client.IsValid() {
			t.Errorf("%+v", i)
		}
	}
	// What comes after off is another incident, about clients that it saw.
	b.SetMode(b.now, Suggest)
	b.send("203.0.113.9", Read, 1000)
	if i := b.incident(Flood); i == first || i.ID == first.ID || len(i.Suspects) != 1 || !i.Suspects[0].client.IsValid() {
		t.Fatalf("%+v", i)
	}
}

// All candidates fit in one sample. A client's first read can be further
// from its threshold than one event of another kind. Keep the latest
// observation for the next admission, then allow it to compete normally.
// A client is safe while it is among those seen last, not only for one turn. It
// can go when the others came back and it did not.
func TestFullTableKeepsAClientWhileItComesBack(t *testing.T) {
	b := start(t, Act)
	for n := range sampled - 1 {
		b.send(fmt.Sprintf("203.0.113.%d", n+1), UnknownRoute, 1)
	}
	const reader = "198.51.100.11"
	key := Exemptions{}.Client(reader)
	b.send(reader, Read, 1)
	b.giveUp(b.now)
	if len(b.clients) != sampled-1 || b.clients[key] == nil {
		t.Fatal("immediate eviction lost the latest observation")
	}
	b.send(reader, Read, 1)
	b.giveUp(b.now)
	if len(b.clients) != sampled-2 || b.clients[key] == nil {
		t.Fatal("a repeat was evicted on the very next admission")
	}
	b.send("198.51.100.12", UnknownRoute, 1)
	b.giveUp(b.now)
	if len(b.clients) != sampled-2 || b.clients[key] == nil {
		t.Fatal("one newer client was enough to lose the reader")
	}
	for prefix := range b.clients {
		if prefix != key {
			b.send(prefix.Addr().String(), UnknownRoute, 1)
		}
	}
	b.giveUp(b.now)
	if len(b.clients) != sampled-3 || b.clients[key] != nil {
		t.Fatal("the silent client remained protected")
	}
}

func TestIdleAndOffForgetTheClient(t *testing.T) {
	b := start(t, Act)
	b.send("203.0.113.9", Read, 1)
	b.after(idle)
	if len(b.clients) != 0 {
		t.Fatal("the idle sweep retained the last client")
	}
	b.send("203.0.113.9", Read, 1)
	b.SetMode(b.now, Off)
	if len(b.clients) != 0 {
		t.Fatal("switching off retained the last client")
	}
}
