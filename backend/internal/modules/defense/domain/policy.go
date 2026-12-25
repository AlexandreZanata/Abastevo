package domain

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"time"
)

// Outer limits of any containment (B-BR-DEF-07). The private policy moves
// inside them, so a typing mistake can neither shut people out nor last.
const (
	hardLongest  = 6 * time.Hour
	hardAtOnce   = 100
	hardPerHour  = 200
	maxLimit     = 10_000_000
	hardReadGap  = 500 * time.Millisecond // at least two reads a second in each share
	hardProofGap = time.Minute
	leastReads   = 30 // a normal screen still opens
	leastProofs  = 3
)

// leastLimit is the lowest threshold that a rule which can slow somebody down
// accepts: per minute for a flood and per hour for the others.
var leastLimit = map[Rule]int{Flood: 600, Harvest: 100, Guessing: 10}

// Threshold is when a rule fires.
type Threshold struct {
	Limit   int `json:"limit"`
	Minutes int `json:"minutes"`
	// Clients is how many different clients the count needs, for the rules that
	// count everybody.
	Clients int `json:"clients,omitempty"`
}

func (t Threshold) span() time.Duration { return time.Duration(t.Minutes) * time.Minute }

// Allowance is what each share of a slowed client keeps.
type Allowance struct {
	EveryMS int `json:"every_ms"`
	Burst   int `json:"burst"`
}

// Policy is the private part of the detection.
type Policy struct {
	limits    [len(definitions)]Threshold
	alone     [len(definitions)]bool
	allowance [groups]Allowance
	First     time.Duration
	Longest   time.Duration
	Grace     time.Duration
	AtOnce    int
	PerHour   int
}

// Limit is the threshold of a rule.
func (p Policy) Limit(rule Rule) Threshold {
	i, _, _ := define(rule)
	return p.limits[i]
}

// Alone reports whether the rule may contain without asking in mode act.
func (p Policy) Alone(rule Rule) bool {
	i, _, ok := define(rule)
	return ok && p.alone[i]
}

// ParsePolicy reads the policy. There is no default: a rule without a threshold
// is an error, never a rule that silently does not exist.
func ParsePolicy(raw string) (Policy, error) {
	var fields map[string]json.RawMessage
	if err := one(raw, &fields); err != nil {
		return Policy{}, errors.New("defense policy: not one JSON object")
	}
	take := func(name string, into any) error {
		value, ok := fields[name]
		if !ok {
			return fmt.Errorf("defense policy: %s is missing", name)
		}
		delete(fields, name)
		if err := one(string(value), into); err != nil {
			return fmt.Errorf("defense policy: %s is not valid", name)
		}
		return nil
	}
	var p Policy
	for i, d := range definitions {
		t := &p.limits[i]
		if err := take(string(d.rule), t); err != nil {
			return Policy{}, err
		}
		if t.Limit < 1 || t.Limit > maxLimit || t.Minutes < 1 || t.Minutes > 60 || t.Clients < 0 || t.Clients > 1000 ||
			t.Clients > 0 && d.rule != GuessingSpread {
			return Policy{}, fmt.Errorf("defense policy: %s is out of range", d.rule)
		}
		if least := leastLimit[d.rule]; least > 0 {
			per := 60
			if d.rule == Flood {
				per = 1
			}
			if t.Limit*per < least*t.Minutes {
				return Policy{}, fmt.Errorf("defense policy: %s would slow ordinary people down", d.rule)
			}
		}
	}
	var alone []Rule
	var first, longest, grace int
	for name, into := range map[string]any{
		"alone": &alone, "reads": &p.allowance[Reads], "proofs": &p.allowance[Proofs], "first_minutes": &first, "longest_minutes": &longest,
		"grace_minutes": &grace, "clients_at_once": &p.AtOnce, "clients_per_hour": &p.PerHour,
	} {
		if err := take(name, into); err != nil {
			return Policy{}, err
		}
	}
	for name := range fields {
		return Policy{}, fmt.Errorf("defense policy: %q is unknown", name[:min(len(name), 40)])
	}
	for _, rule := range alone {
		i, d, ok := define(rule)
		if !ok || d.group == NoGroup {
			return Policy{}, errors.New("defense policy: alone names a rule that cannot act")
		}
		p.alone[i] = true
	}
	p.First, p.Longest, p.Grace = time.Duration(first)*time.Minute, time.Duration(longest)*time.Minute, time.Duration(grace)*time.Minute
	reads, proofs := p.allowance[Reads], p.allowance[Proofs]
	switch {
	case reads.EveryMS < 1 || time.Duration(reads.EveryMS)*time.Millisecond > hardReadGap || reads.Burst < leastReads || reads.Burst > 10_000,
		proofs.EveryMS < 1 || time.Duration(proofs.EveryMS)*time.Millisecond > hardProofGap || proofs.Burst < leastProofs || proofs.Burst > 1000:
		return Policy{}, errors.New("defense policy: a slowed client would keep too little or too much")
	case first < 1 || p.First > p.Longest || p.Longest > hardLongest || grace < 10 || grace > 24*60:
		return Policy{}, errors.New("defense policy: a duration is out of range")
	case p.AtOnce < 1 || p.AtOnce > hardAtOnce || p.PerHour < 1 || p.PerHour > hardPerHour:
		return Policy{}, errors.New("defense policy: a limit of clients is out of range")
	}
	return p, nil
}

// one decodes exactly one JSON value without unknown fields.
func one(raw string, into any) error {
	d := json.NewDecoder(bytes.NewReader([]byte(raw)))
	d.DisallowUnknownFields()
	if err := d.Decode(into); err != nil {
		return err
	}
	if _, err := d.Token(); !errors.Is(err, io.EOF) {
		return errors.New("trailing data")
	}
	return nil
}

var errExemption = errors.New("defense: an exempt network is not an address or a small network")
