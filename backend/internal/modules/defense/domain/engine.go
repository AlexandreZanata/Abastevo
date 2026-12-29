package domain

import (
	"cmp"
	"hash/maphash"
	"math"
	"net/netip"
	"slices"
	"sync"
	"sync/atomic"
	"time"
)

const (
	maxClients = 16384 // near 8 MB with every list in use
	maxHolds   = 2000
	idle       = time.Hour
	regionSize = 16
	// shares bounds in how many parts the allowance of one address is divided.
	// Many people use the same mobile address, and most attackers do not look
	// like them (B-BR-DEF-04).
	shares = 8
	// renamed bounds the life of a random name.
	renamed = 24 * time.Hour
	// sampled clients are looked at to give up a place in a full table. The half
	// that was used last keeps its place.
	sampled = 16
)

// Event is what one finished request showed. Client is the zero value for an
// address without a rule of its own.
type Event struct {
	Client  netip.Prefix
	Region  string
	Signals Signal
	Record  uint64 // hash of the public record that was read
	Counted bool   // more about a request that has its own event
}

type client struct {
	seen    time.Time
	used    uint64 // its turn among all the requests, exact where the clock is not
	counts  [perClientRules]window
	records *sketch
	region  string
	ref     string // its random name in the incidents
	named   time.Time
	joined  [perClientRules]uint32 // serial of the last incident of each rule
}

// place is one kind of request of one client: a measure for reads says nothing
// about attempts to enter, and the other way round.
type place struct {
	client netip.Prefix
	group  Group
}

type share struct {
	program uint64
	taken   bool
	tokens  float64
	filled  time.Time
}

// hold is a client that is or was slowed. It outlives the measure to remember
// repeats and releases.
type hold struct {
	ref      string
	region   string
	rule     Rule
	since    time.Time
	until    time.Time // zero when the measure is over
	ended    time.Time
	released time.Time
	repeats  int
	shares   [shares]share
	refused  int
}

// Minute counts one minute of this process, for the graph and the diagnosis.
type Minute struct {
	Requests int `json:"requests"`
	Reads    int `json:"reads"`
	Slowed   int `json:"slowed"`
	Refused  int `json:"refused"`
	Busy     int `json:"busy"`
	Failed   int `json:"failed"`
}

// Engine counts, opens incidents and slows clients down. One mutex guards it:
// every call does a small bounded amount of work.
type Engine struct {
	policy Policy
	newID  func() string
	newRef func() string
	seed   maphash.Seed
	mode   atomic.Uint32 // read without the lock, so that off costs nothing

	mu        sync.Mutex
	fresh     bool
	clients   map[netip.Prefix]*client
	uses      uint64 // requests of clients so far
	holds     map[place]*hold
	hourly    window
	totals    [len(definitions)]window
	spread    sketch
	incidents [len(definitions)]*Incident // the newest of each rule
	replaced  []Incident                  // changed ones that left incidents
	peaks     [len(definitions)]peak
	minutes   [60]Minute
	minute    int64
	full      time.Time
	swept     time.Time
	written   time.Time // when the open incidents were last marked
	serial    uint32
}

type peak struct {
	percent int
	at      time.Time
}

// NewEngine starts at off. newID names incidents and newRef names clients;
// both are random.
func NewEngine(policy Policy, newID, newRef func() string) *Engine {
	return &Engine{policy: policy, newID: newID, newRef: newRef, seed: maphash.MakeSeed(),
		clients: map[netip.Prefix]*client{}, holds: map[place]*hold{}}
}

// Mode is the mode in force.
func (e *Engine) Mode() Mode { return Mode(e.mode.Load()) }

// SetMode changes the mode. Going down ends every measure; off also forgets
// every client, with its address.
func (e *Engine) SetMode(now time.Time, mode Mode) {
	e.mu.Lock()
	defer e.mu.Unlock()
	before := Mode(e.mode.Swap(uint32(mode)))
	if mode >= before {
		return
	}
	e.releaseAll(now, false)
	if mode == Off {
		for n, i := range e.incidents {
			if i != nil && i.Open() {
				i.close(now, SwitchOff)
			}
			e.forget(n)
		}
		clear(e.clients)
		clear(e.holds)
		e.totals, e.spread, e.hourly = [len(definitions)]window{}, sketch{}, window{}
	}
}

// SetFresh tells whether the mode was read a short time ago. Without a fresh
// reading nobody new is slowed.
func (e *Engine) SetFresh(fresh bool) {
	e.mu.Lock()
	defer e.mu.Unlock()
	e.fresh = fresh
}

// forget drops the newest incident of a rule, the only one with addresses. What
// was not stored yet still goes out.
func (e *Engine) forget(n int) {
	if i := e.incidents[n]; i != nil && i.dirty && len(e.replaced) < 100 {
		e.replaced = append(e.replaced, i.copy())
	}
	e.incidents[n] = nil
}

func (i *Incident) close(now time.Time, reason string) {
	i.Closed, i.Reason, i.dirty = now, reason, true
}

// Record counts one finished request.
func (e *Engine) Record(now time.Time, ev Event) {
	if e.Mode() == Off {
		return
	}
	e.mu.Lock()
	defer e.mu.Unlock()
	if e.Mode() == Off {
		return // it changed while this request waited
	}
	if len(ev.Region) > regionSize {
		ev.Region = "unknown"
	}
	m := e.thisMinute(now)
	if !ev.Counted {
		m.Requests++
	}
	if ev.Signals&Read != 0 {
		m.Reads++
	}
	if ev.Signals&RoomFull != 0 {
		m.Busy++
	}
	if ev.Signals&ServerFailed != 0 {
		m.Failed++
	}
	if ev.Signals&(ProofRefused|WriteRefused|UnknownRoute|WebhookRefused|AdminRefused) != 0 {
		m.Refused++
	}
	if ev.Signals == 0 {
		return
	}
	var c *client
	if ev.Client.IsValid() {
		c = e.client(now, ev.Client)
		c.region = ev.Region
	}
	for i, d := range definitions {
		if ev.Signals&d.signal == 0 || d.perClient && c == nil {
			continue
		}
		limit := e.policy.limits[i]
		total, enough := 0, true
		switch {
		case d.rule == Harvest:
			if c.records == nil {
				c.records = &sketch{}
			}
			if !c.records.add(now, limit.span(), ev.Record) {
				continue // seen before: the count is the same
			}
			total = e.count(now, i, c)
		case d.perClient:
			c.counts[i].add(now, limit.span(), 1)
			total = e.count(now, i, c)
		default:
			e.totals[i].add(now, limit.span(), 1)
			total = e.totals[i].total(now, limit.span())
			if limit.Clients > 0 {
				if ev.Client.IsValid() {
					e.spread.add(now, limit.span(), maphash.Comparable(e.seed, ev.Client))
				}
				enough = total < limit.Limit || e.spread.total(now, limit.span()) >= limit.Clients
			}
		}
		if percent := total * 100 / limit.Limit; percent > e.peaks[i].percent {
			e.peaks[i] = peak{percent, now}
		}
		if total >= limit.Limit && enough {
			e.fire(now, i, ev, c, total)
		}
	}
}

func (e *Engine) client(now time.Time, p netip.Prefix) *client {
	e.uses++
	if c := e.clients[p]; c != nil {
		c.seen, c.used = now, e.uses
		return c
	}
	if len(e.clients) >= maxClients {
		e.sweep(now, 10*time.Second)
		if len(e.clients) >= maxClients {
			e.full = now
			e.giveUp(now)
		}
	}
	c := &client{seen: now, used: e.uses}
	e.clients[p] = c
	return c
}

// giveUp forgets the least suspicious of a few random clients. Somebody who
// fills the table with harmless looking networks pushes out the same kind of
// client and not the one that is close to a threshold. A flood that has just
// begun looks harmless too, but it comes back all the time: only the half of the
// sample that was silent for longer can go.
func (e *Engine) giveUp(now time.Time) {
	type candidate struct {
		prefix netip.Prefix
		client *client
	}
	var room [sampled]candidate
	sample := room[:0]
	for p, c := range e.clients { // a map starts at a random place
		if sample = append(sample, candidate{p, c}); len(sample) == sampled {
			break
		}
	}
	slices.SortFunc(sample, func(a, b candidate) int { return cmp.Compare(a.client.used, b.client.used) })
	var chosen netip.Prefix
	least := math.MaxInt
	for _, s := range sample[:(len(sample)+1)/2] {
		if near := e.nearest(now, s.client); near < least {
			chosen, least = s.prefix, near
		}
	}
	delete(e.clients, chosen)
}

// nearest is how near the client is to a threshold, in thousandths.
func (e *Engine) nearest(now time.Time, c *client) int {
	near := 0
	for i := range perClientRules {
		near = max(near, e.count(now, i, c)*1000/e.policy.limits[i].Limit)
	}
	return near
}

func (e *Engine) count(now time.Time, n int, c *client) int {
	span := e.policy.limits[n].span()
	if definitions[n].rule != Harvest {
		return c.counts[n].total(now, span)
	}
	if c.records == nil {
		return 0
	}
	return c.records.total(now, span)
}

// sweep forgets the clients that were silent for an hour, at most once per
// pause because it walks the whole table.
func (e *Engine) sweep(now time.Time, pause time.Duration) {
	if since := now.Sub(e.swept); since >= 0 && since < pause {
		return
	}
	e.swept = now
	for p, c := range e.clients {
		if since := now.Sub(c.seen); since >= idle || since < 0 {
			delete(e.clients, p)
		}
	}
}

func (e *Engine) fire(now time.Time, n int, ev Event, c *client, total int) {
	d, limit := definitions[n], e.policy.limits[n]
	i := e.incidents[n]
	switch {
	case i != nil && i.Open():
	case i != nil && now.Sub(i.Closed) >= 0 && now.Sub(i.Closed) < reuse && now.Sub(i.Opened) < longestWave:
		i.Closed, i.Reason = time.Time{}, ""
		i.Reopened++
		i.dirty = true
	default:
		e.forget(n)
		e.serial++
		i = &Incident{ID: e.newID(), Rule: d.rule, Severity: d.severity, Opened: now, Limit: limit.Limit, Minutes: limit.Minutes, Regions: map[string]int{}, serial: e.serial, dirty: true}
		e.incidents[n] = i
	}
	i.Last = now
	if total > i.Count {
		// A count that only grows is not worth a write each time.
		i.dirty = i.dirty || total >= i.Count+i.Count/10+1
		i.Count = total
	}
	if !i.raisedMany && total >= manyTimes*limit.Limit {
		i.raisedMany, i.dirty = true, true
		i.raise()
	}
	if !d.perClient {
		return
	}
	s := i.suspect(ev.Client)
	if s == nil {
		i.dirty = true
		if s = e.join(now, n, i, ev.Client, c); s == nil {
			if e.Mode() == Act && e.policy.alone[n] {
				i.reachLimit()
			}
			return
		}
	} else if c.joined[n] != i.serial {
		c.joined[n] = i.serial // back after the table forgot it
		if c.ref == "" {
			c.ref, c.named = s.Ref, i.Opened
		}
	}
	s.Last, s.Count = now, max(s.Count, total)
	if d.group == NoGroup {
		return
	}
	before := s.State
	if h := e.holds[place{ev.Client, d.group}]; h != nil && h.slows(now) {
		if s.State != Slowed {
			until := h.until
			s.State, s.Until = Slowed, &until
		}
	} else if h != nil && !h.released.IsZero() && now.Sub(h.released) < e.policy.Grace {
		s.State = Released
	} else if mode := e.Mode(); mode == Observe {
		s.State = WouldSlow
	} else if mode == Act && e.policy.alone[n] {
		e.slow(now, i, s, d)
	} else if s.State != NoRoom {
		s.State = Offered
	}
	i.dirty = i.dirty || s.State != before
}

// join puts a client in the list. It counts once in each incident and keeps
// its name when it leaves the list and comes back.
func (e *Engine) join(now time.Time, n int, i *Incident, p netip.Prefix, c *client) *Suspect {
	if c.joined[n] != i.serial {
		c.joined[n] = i.serial
		i.count(c.region)
		if c.ref == "" {
			c.ref, c.named = e.known(now, p)
		}
		if c.ref == "" || now.Sub(c.named) >= renamed {
			c.ref, c.named = e.newRef(), now
		}
	}
	return i.list(Suspect{Ref: c.ref, Region: c.region, First: now, Last: now, State: Watched, client: p})
}

// known is the name that another incident gave to a client that the table forgot.
func (e *Engine) known(now time.Time, p netip.Prefix) (string, time.Time) {
	for _, i := range e.incidents {
		if i == nil || !i.Open() && now.Sub(i.Closed) >= reuse {
			continue
		}
		if s := i.suspect(p); s != nil {
			return s.Ref, i.Opened
		}
	}
	return "", time.Time{}
}

func (h *hold) slows(now time.Time) bool { return !h.until.IsZero() && now.Before(h.until) }

// slow starts a measure, or says why it cannot.
func (e *Engine) slow(now time.Time, i *Incident, s *Suspect, d definition) bool {
	at, before := place{s.client, d.group}, s.State
	defer func() { i.dirty = i.dirty || s.State != before || s.State == Slowed }()
	h := e.holds[at]
	if h != nil && !h.until.IsZero() && !h.slows(now) {
		e.end(h.until, at, h, Ended) // over, but no cycle came since
	}
	refuse := func() bool {
		s.State = NoRoom
		i.reachLimit()
		return false
	}
	switch {
	case !e.fresh:
		s.State = Offered
		return false
	case h == nil && len(e.holds) >= maxHolds, e.active(now) >= min(e.policy.AtOnce, hardAtOnce), e.hourly.total(now, time.Hour) >= min(e.policy.PerHour, hardPerHour):
		return refuse()
	}
	if h == nil {
		h = &hold{}
		e.holds[at] = h
	} else if !h.ended.IsZero() && now.Sub(h.ended) < reuse {
		h.repeats++
	} else {
		h.repeats = 0
	}
	length := e.policy.First
	for range min(h.repeats, 10) {
		length *= 2
	}
	h.ref, h.region, h.rule = s.Ref, s.Region, d.rule
	h.since, h.until, h.ended, h.released = now, now.Add(min(length, e.policy.Longest, hardLongest)), time.Time{}, time.Time{}
	h.refused = 0
	for n := range h.shares {
		h.shares[n] = share{tokens: float64(e.policy.allowance[d.group].Burst), filled: now}
	}
	e.hourly.add(now, time.Hour, 1)
	until := h.until
	s.State, s.Until = Slowed, &until
	return true
}

// share is the part of one program.
func (h *hold) share(program uint64) *share {
	for n := range h.shares {
		s := &h.shares[n]
		if !s.taken {
			s.program, s.taken = program, true
		}
		if s.program == program {
			return s
		}
	}
	return &h.shares[program%shares]
}

func (e *Engine) active(now time.Time) int {
	n := 0
	for _, h := range e.holds {
		if h.slows(now) {
			n++
		}
	}
	return n
}

// Allow takes one request of a slowed client from its small allowance. It
// answers how long to wait when nothing is left. Everybody else passes.
// program is a hash of what the client says that it is: it only names one of the
// shares, for as long as the measure.
func (e *Engine) Allow(now time.Time, p netip.Prefix, group Group, program uint64) (time.Duration, bool) {
	if group == NoGroup || !p.IsValid() || e.Mode() < Suggest {
		return 0, true
	}
	e.mu.Lock()
	defer e.mu.Unlock()
	h := e.holds[place{p, group}]
	if h == nil || !h.slows(now) {
		return 0, true
	}
	s := h.share(program)
	a := e.policy.allowance[group]
	every := time.Duration(a.EveryMS) * time.Millisecond
	if passed := now.Sub(s.filled); passed > 0 {
		s.tokens = min(float64(a.Burst), s.tokens+float64(passed)/float64(every))
	}
	s.filled = now
	if s.tokens >= 1 {
		s.tokens--
		return 0, true
	}
	h.refused++
	e.thisMinute(now).Slowed++
	return max(time.Second, time.Duration((1-s.tokens)*float64(every))), false
}

// Tick ends what is over. Call it every few seconds.
func (e *Engine) Tick(now time.Time) {
	e.mu.Lock()
	defer e.mu.Unlock()
	e.thisMinute(now)
	for at, h := range e.holds {
		switch {
		case !h.until.IsZero() && !now.Before(h.until):
			e.end(now, at, h, Ended)
		case h.until.IsZero() && now.Sub(h.ended) >= max(reuse, e.policy.Grace):
			delete(e.holds, at)
		}
	}
	again := now.Sub(e.written) >= time.Minute || now.Before(e.written)
	if again {
		e.written = now
	}
	for n, i := range e.incidents {
		if i == nil {
			continue
		}
		if !i.Open() {
			if now.Sub(i.Closed) >= reuse {
				e.forget(n) // nothing opens it again
			}
			continue
		}
		// A steady attack changes nothing else, and the database may have
		// closed the incident while it was away.
		i.dirty = i.dirty || again
		if now.Sub(i.Last) < calm && !now.Before(i.Last) {
			continue
		}
		if !slices.ContainsFunc(i.Suspects, func(s Suspect) bool { return s.State == Slowed }) {
			i.close(now, Quiet)
		}
	}
	for n := range e.peaks {
		if now.Sub(e.peaks[n].at) >= 24*time.Hour {
			e.peaks[n] = peak{}
		}
	}
	e.sweep(now, time.Minute)
}

// end stops one measure and writes it wherever the client appears.
func (e *Engine) end(now time.Time, at place, h *hold, state string) {
	h.until, h.ended = time.Time{}, now
	if state == Released {
		h.released = now
	}
	for n, i := range e.incidents {
		if i == nil || definitions[n].group != at.group {
			continue
		}
		if s := i.suspect(at.client); s != nil && s.State == Slowed {
			s.State, s.Until, i.dirty = state, nil, true
		}
	}
}

func (e *Engine) releaseAll(now time.Time, forgive bool) int {
	n := 0
	for at, h := range e.holds {
		if !h.until.IsZero() {
			state := Ended
			if forgive {
				state = Released
			}
			e.end(now, at, h, state)
			n++
		}
	}
	return n
}

// Results of an order.
const (
	Done     = "done"
	Partly   = "partly"
	NotFound = "not_found" // the client or the incident is gone
	NotNow   = "not_now"   // the mode, a limit or an old reading forbids it
)

// Approve slows the named clients of an incident: the ones that the owner saw
// and no others (B-BR-DEF-18).
func (e *Engine) Approve(now time.Time, incident string, refs []string) string {
	e.mu.Lock()
	defer e.mu.Unlock()
	n := slices.IndexFunc(e.incidents[:], func(i *Incident) bool { return i != nil && i.ID == incident && i.Open() })
	if n < 0 {
		return NotFound
	}
	if e.Mode() < Suggest || definitions[n].group == NoGroup || !e.fresh {
		return NotNow
	}
	i, slowed, found := e.incidents[n], 0, 0
	for _, ref := range refs[:min(len(refs), maxSuspects)] {
		s := i.byRef(ref)
		if s == nil {
			s = e.recall(now, n, i, ref)
		}
		if s == nil {
			continue
		}
		found++
		if h := e.holds[place{s.client, definitions[n].group}]; h != nil && h.slows(now) || e.slow(now, i, s, definitions[n]) {
			slowed++
		}
	}
	switch {
	case found == 0:
		return NotFound
	case slowed == 0:
		return NotNow
	case slowed < len(refs):
		return Partly
	}
	return Done
}

// recall finds a client of the incident that left the list after the owner saw
// it.
func (e *Engine) recall(now time.Time, n int, i *Incident, ref string) *Suspect {
	for p, c := range e.clients {
		if c.ref != ref || c.joined[n] != i.serial {
			continue
		}
		s := e.join(c.seen, n, i, p, c)
		if s != nil {
			s.Count = e.count(now, n, c)
		}
		return s
	}
	return nil
}

// Release ends every measure of one client. It is not slowed again for some
// hours unless the owner approves it.
func (e *Engine) Release(now time.Time, ref string) string {
	e.mu.Lock()
	defer e.mu.Unlock()
	var client netip.Prefix
	for at, h := range e.holds {
		if h.ref == ref && !h.until.IsZero() {
			client = at.client
		}
	}
	if !client.IsValid() {
		return NotFound
	}
	// The measure of the other group can have an older name of the same client.
	for _, group := range []Group{Reads, Proofs} {
		at := place{client, group}
		if h := e.holds[at]; h != nil && !h.until.IsZero() {
			e.end(now, at, h, Released)
		}
	}
	return Done
}

// ReleaseAll ends every measure the same way.
func (e *Engine) ReleaseAll(now time.Time) string {
	e.mu.Lock()
	defer e.mu.Unlock()
	if e.releaseAll(now, true) == 0 {
		return NotFound
	}
	return Done
}

// Changes takes the incidents that changed since the last call.
func (e *Engine) Changes() []Incident {
	e.mu.Lock()
	defer e.mu.Unlock()
	out := e.replaced
	e.replaced = nil
	for _, i := range e.incidents {
		if i != nil && i.dirty {
			i.dirty = false
			out = append(out, i.copy())
		}
	}
	return out
}

// Hold is one measure in force, without an address.
type Hold struct {
	Ref     string    `json:"ref"`
	Region  string    `json:"region"`
	Rule    Rule      `json:"rule"`
	Since   time.Time `json:"since"`
	Until   time.Time `json:"until"`
	Refused int       `json:"refused"`
}

// Peak is how close a rule came to its threshold in the last day.
type Peak struct {
	Rule    Rule `json:"rule"`
	Percent int  `json:"percent"`
	Alone   bool `json:"alone"`
}

// Snapshot is the whole visible state of one process.
type Snapshot struct {
	Minutes  []Minute `json:"minutes"` // the last hour, oldest first
	Holds    []Hold   `json:"holds"`
	Peaks    []Peak   `json:"peaks"`
	Clients  int      `json:"clients"`
	Full     bool     `json:"full"` // the table of clients had no place lately
	OpenHere int      `json:"open"`
}

// Snapshot reads the state.
func (e *Engine) Snapshot(now time.Time) Snapshot {
	e.mu.Lock()
	defer e.mu.Unlock()
	out := Snapshot{Clients: len(e.clients), Full: !e.full.IsZero() && now.Sub(e.full) < idle, Holds: []Hold{}}
	e.thisMinute(now)
	for i := range e.minutes {
		out.Minutes = append(out.Minutes, e.minutes[(e.minute+1+int64(i))%60])
	}
	for _, h := range e.holds {
		if h.slows(now) {
			out.Holds = append(out.Holds, Hold{h.ref, h.region, h.rule, h.since, h.until, h.refused})
		}
	}
	slices.SortFunc(out.Holds, func(a, b Hold) int {
		return cmp.Or(a.Since.Compare(b.Since), cmp.Compare(a.Ref, b.Ref), cmp.Compare(a.Rule, b.Rule))
	})
	for n, d := range definitions {
		out.Peaks = append(out.Peaks, Peak{d.rule, e.peaks[n].percent, e.policy.alone[n]})
		if i := e.incidents[n]; i != nil && i.Open() {
			out.OpenHere++
		}
	}
	return out
}

// Address is one slowed or suspected client with its address.
type Address struct {
	Ref, Address, Region, State string
	Rule                        Rule
	Count                       int
}

// Addresses is for the local command only: nothing else may show an address
// (B-BR-DEF-12).
func (e *Engine) Addresses() []Address {
	e.mu.Lock()
	defer e.mu.Unlock()
	var out []Address
	for _, i := range e.incidents {
		if i == nil {
			continue
		}
		for _, s := range i.Suspects {
			out = append(out, Address{s.Ref, s.client.String(), s.Region, s.State, i.Rule, s.Count})
		}
	}
	return out
}

func (e *Engine) thisMinute(now time.Time) *Minute {
	n := now.Unix() / 60
	if n != e.minute {
		if gone := n - e.minute; gone < 0 || gone >= 60 {
			e.minutes = [60]Minute{}
		} else {
			for i := e.minute + 1; i <= n; i++ {
				e.minutes[i%60] = Minute{}
			}
		}
		e.minute = n
	}
	return &e.minutes[n%60]
}
