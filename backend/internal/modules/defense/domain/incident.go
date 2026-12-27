package domain

import (
	"net/netip"
	"time"
)

// States of a client inside an incident.
const (
	WouldSlow = "would_slow" // mode observe: what the defence would have done
	Offered   = "offered"    // waits for the owner
	Slowed    = "slowed"
	Ended     = "ended" // the measure is over
	Released  = "released"
	NoRoom    = "no_room" // a limit of the defence was reached
	Watched   = "watched" // the rule only watches
)

// Reasons for closing an incident.
const (
	Quiet     = "quiet"
	SwitchOff = "off"
	Restart   = "restart" // the process is gone; the worker writes this one
)

const (
	maxSuspects = 50
	// reuse keeps a wave of attacks one incident and one notice.
	reuse = 6 * time.Hour
	// longestWave ends the reuse, so that a wave of today is told again.
	longestWave = 24 * time.Hour
	// calm is how long a rule stays silent before its incident closes.
	calm = 15 * time.Minute
	// manyTimes the threshold raises the severity one step.
	manyTimes = 5
)

// Suspect is one client of an incident. It has a random name; the address
// stays in the unexported field and only the local command reads it.
type Suspect struct {
	Ref    string     `json:"ref"`
	Region string     `json:"region"`
	Count  int        `json:"count"`
	State  string     `json:"state"`
	First  time.Time  `json:"first"`
	Last   time.Time  `json:"last"`
	Until  *time.Time `json:"until,omitempty"`
	client netip.Prefix
}

// Incident is one rule firing, from the first time to a quiet end.
type Incident struct {
	ID         string
	Rule       Rule
	Severity   Severity
	Opened     time.Time
	Last       time.Time
	Closed     time.Time // zero while open
	Reason     string    // why it closed
	Reopened   int
	Count      int // the highest count
	Limit      int
	Minutes    int
	Clients    int // different clients that joined
	Regions    map[string]int
	Suspects   []Suspect
	LimitHit   bool
	raisedMany bool
	dirty      bool
	serial     uint32 // number inside this process
}

// Open reports whether the incident goes on.
func (i *Incident) Open() bool { return i.Closed.IsZero() }

func (i *Incident) raise() {
	if i.Severity < Critical {
		i.Severity++
	}
}

// reachLimit records that the defence cannot do more alone: it needs the owner.
func (i *Incident) reachLimit() {
	if !i.LimitHit {
		i.LimitHit, i.dirty = true, true
		i.raise()
	}
}

func (i *Incident) suspect(client netip.Prefix) *Suspect {
	for n := range i.Suspects {
		if i.Suspects[n].client == client {
			return &i.Suspects[n]
		}
	}
	return nil
}

func (i *Incident) byRef(ref string) *Suspect {
	for n := range i.Suspects {
		if i.Suspects[n].Ref == ref {
			return &i.Suspects[n]
		}
	}
	return nil
}

// count adds a client to the totals.
func (i *Incident) count(region string) {
	i.Clients++
	if len(i.Regions) < 40 || i.Regions[region] > 0 {
		i.Regions[region]++
	}
}

// list shows a client. A full list gives up its oldest entry that is not being
// slowed; the totals still count everybody.
func (i *Incident) list(s Suspect) *Suspect {
	if len(i.Suspects) < maxSuspects {
		i.Suspects = append(i.Suspects, s)
		return &i.Suspects[len(i.Suspects)-1]
	}
	oldest := -1
	for n := range i.Suspects {
		if i.Suspects[n].State != Slowed && (oldest < 0 || i.Suspects[n].Last.Before(i.Suspects[oldest].Last)) {
			oldest = n
		}
	}
	if oldest < 0 {
		return nil
	}
	i.Suspects[oldest] = s
	return &i.Suspects[oldest]
}

// copy is for the world outside the engine, which gets no address.
func (i *Incident) copy() Incident {
	out := *i
	out.Suspects = append([]Suspect(nil), i.Suspects...)
	for n := range out.Suspects {
		out.Suspects[n].client = netip.Prefix{}
	}
	out.Regions = map[string]int{}
	for k, v := range i.Regions {
		out.Regions[k] = v
	}
	return out
}
