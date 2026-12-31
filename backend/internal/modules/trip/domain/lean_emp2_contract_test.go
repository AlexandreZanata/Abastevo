package domain_test

import (
	"errors"
	"fmt"
	"reflect"
	"strings"
	"testing"
	"time"

	fleet "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/fleet/domain"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/fleet/domain/meter"
	orgtime "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/orgtime/domain"
	trip "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/trip/domain"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/platform/leancontract"
)

// The models are in contracts/lean/Abastevo/Rules/Emp2Trip.lean.

type emp2Ref struct{ Organization, ID int }

type emp2Evidence struct {
	Stated                           bool
	Organization, Asset, ID, Segment int
	Value                            int64
}

type emp2Declared struct {
	Seconds, Nanos, Offset int64
	Zone                   string
}

type emp2Clock struct {
	Boot   string
	Millis int64
}

type emp2Start struct {
	Reference, Author, Asset, Driver *emp2Ref
	Departure                        *emp2Evidence
	Declared                         *emp2Declared
	Clock                            *emp2Clock
	OrganizationZone                 string
	UnitZone                         *string
}

type emp2Finish struct {
	Author   *emp2Ref
	Final    *emp2Evidence
	Declared *emp2Declared
	Clock    *emp2Clock
}

type emp2Trip struct {
	State                       trip.State
	Asset, Driver               int
	Day                         int64
	Zone, Source                string
	Usage, Elapsed, Refusal     string
	EndDay                      *int64
	Midnight, EntryZone, Offset *bool
}

func (r *emp2Ref) member(t *testing.T) trip.MembershipRef {
	if r == nil {
		return trip.MembershipRef{}
	}
	return must(trip.NewMembershipRef(scope(t, r.Organization), uuid(40+r.ID)))
}

func (r *emp2Ref) asset(t *testing.T) fleet.AssetRef {
	if r == nil {
		return fleet.AssetRef{}
	}
	return assetRef(t, scope(t, r.Organization), 20+r.ID)
}

func (e *emp2Evidence) observation(t *testing.T) trip.MeterObservation {
	if e == nil {
		return trip.MeterObservation{}
	}
	if e.Stated {
		return must(trip.AbsentReading(must(meter.NewMissing("Odometer not readable"))))
	}
	s := scope(t, e.Organization)
	return observed(t, readingRef(t, s, assetRef(t, s, 20+e.Asset), 51, 60+e.Segment, 70+e.ID, meter.Odometer), e.Value)
}

func (d *emp2Declared) declaration() *orgtime.Declaration {
	if d == nil {
		return nil
	}
	return &orgtime.Declaration{OccurredAt: time.Unix(d.Seconds, d.Nanos), EntryZone: d.Zone, DeviceOffsetSeconds: d.Offset}
}

// clock is the count of the device. One that the constructor refuses reaches
// the trip as the zero value, which the trip has to refuse again.
func (c *emp2Clock) clock(t *testing.T) *trip.RunClock {
	if c == nil {
		return nil
	}
	out, err := trip.NewRunClock(c.Boot, c.Millis)
	if err != nil && !errors.Is(err, trip.ErrInvalid) {
		t.Fatal(err)
	}
	return &out
}

func (i emp2Start) begin(t *testing.T) (trip.Trip, error) {
	in := trip.StartInput{Author: i.Author.member(t), Asset: i.Asset.asset(t), Departure: i.Departure.observation(t),
		Declared: i.Declared.declaration(), Clock: i.Clock.clock(t),
		Zones: orgtime.ReportingZones{Organization: i.OrganizationZone, Unit: i.UnitZone}}
	if i.Reference != nil {
		in.Reference = must(trip.NewTripRef(scope(t, i.Reference.Organization), uuid(10+i.Reference.ID)))
	}
	if i.Driver != nil {
		in.Driver = must(trip.NewEmployeeRef(scope(t, i.Driver.Organization), uuid(30+i.Driver.ID)))
	}
	return trip.Start(scope(t, 1), in)
}

func emp2Refusal(t *testing.T, err error) string {
	var incomplete *trip.IncompleteError
	if errors.As(err, &incomplete) {
		names := []string{}
		for _, one := range incomplete.Missing() {
			names = append(names, string(one))
		}
		return strings.Join(names, ",")
	}
	return leanRefusal(t, err)
}

func emp2Day(t *testing.T, day string) int64 {
	at, err := time.Parse(time.DateOnly, day)
	if err != nil {
		t.Fatal(err)
	}
	return at.Unix() / 86400
}

func emp2View(t *testing.T, tr trip.Trip, tolerance int64) emp2Trip {
	number := func(id string, base int) int {
		for n := range 10 {
			if uuid(base+n) == id {
				return n
			}
		}
		t.Fatal("a reference that the case did not give")
		return 0
	}
	out := emp2Trip{State: tr.State(), Asset: number(tr.Asset().ID().Value(), 20), Driver: number(tr.Driver().ID(), 30),
		Day: emp2Day(t, tr.Reporting().Day), Zone: tr.Reporting().Zone, Source: tr.Reporting().Source}
	usage := tr.MeterUsage()
	out.Usage = fmt.Sprint(usage.Status(), " ", usage.Reason())
	if delta, ok := usage.Delta(); ok {
		out.Usage = fmt.Sprint(usage.Status(), " ", delta)
	}
	elapsed, err := tr.Elapsed(tolerance)
	seconds, nanos, has := elapsed.Duration()
	switch {
	case err != nil:
		out.Elapsed = leanRefusal(t, err)
	case has:
		out.Elapsed = fmt.Sprint(elapsed.Status(), " ", seconds, " ", nanos)
	case elapsed.Status() == trip.ElapsedGap:
		out.Elapsed = fmt.Sprint(elapsed.Status(), " ", elapsed.Gap())
	default:
		out.Elapsed = string(elapsed.Status())
	}
	if crossing := tr.Crossing(); crossing.Finished() {
		end, midnight, zone, offset := emp2Day(t, crossing.EndDay()), crossing.CrossesMidnight(), crossing.EntryZoneChanged(), crossing.OffsetChanged()
		out.EndDay, out.Midnight, out.EntryZone, out.Offset = &end, &midnight, &zone, &offset
		if crossing.Day() != tr.Reporting().Day {
			t.Error("the crossing names another day of the trip")
		}
	}
	return out
}

func TestLeanEmp2TripStart(t *testing.T) {
	defer guard(t)
	leancontract.Replay(t, "emp2/trip-start", func(c emp2Start) emp2Trip {
		tr, err := c.begin(t)
		if err != nil {
			if !reflect.DeepEqual(tr, trip.Trip{}) {
				t.Error("a refused start returned a trip")
			}
			return emp2Trip{Refusal: emp2Refusal(t, err)}
		}
		if got := tr.Started().Declared(); !got.OccurredAt.Equal(time.Unix(c.Declared.Seconds, c.Declared.Nanos)) ||
			got.EntryZone != c.Declared.Zone || got.DeviceOffsetSeconds != c.Declared.Offset {
			t.Errorf("the start did not keep its declaration: %+v", c.Declared)
		}
		return emp2View(t, tr, 0)
	})
}

func TestLeanEmp2TripFinish(t *testing.T) {
	defer guard(t)
	type in struct {
		Start        emp2Start
		Prior        string
		Organization int
		Finish       emp2Finish
		Tolerance    int64
	}
	type out struct {
		Refusal string
		Trip    emp2Trip
	}
	finish := func(tr trip.Trip, organization int, f emp2Finish) (trip.Trip, error) {
		return tr.Finish(scope(t, organization), trip.FinishInput{Author: f.Author.member(t), Final: f.Final.observation(t),
			Declared: f.Declared.declaration(), Clock: f.Clock.clock(t)})
	}
	leancontract.Replay(t, "emp2/trip-finish", func(c in) out {
		tr := must(c.Start.begin(t))
		change := trip.LifecycleInput{Author: c.Start.Author.member(t), Expected: 1, Declared: c.Start.Declared.declaration(), Reason: text("Reason")}
		switch c.Prior {
		case "PAUSE":
			change.Reason = nil
			tr = must(tr.Pause(scope(t, 1), change))
		case "CANCEL":
			tr = must(tr.Cancel(scope(t, 1), change))
		case "FINISH":
			later := *c.Start.Declared
			later.Seconds += 3600
			tr = must(finish(tr, 1, emp2Finish{Author: c.Start.Author, Declared: &later,
				Final: &emp2Evidence{Organization: 1, Asset: 3, ID: 2, Segment: 1, Value: 1500}}))
		}
		before := tr
		after, err := finish(tr, c.Organization, c.Finish)
		if !reflect.DeepEqual(tr, before) {
			t.Error("a finish changed the trip that it was given")
		}
		if err != nil {
			if !reflect.DeepEqual(after, trip.Trip{}) {
				t.Error("a refused finish returned a trip")
			}
			return out{Refusal: emp2Refusal(t, err), Trip: emp2View(t, tr, c.Tolerance)}
		}
		if after.Reference() != tr.Reference() || !reflect.DeepEqual(after.Started(), tr.Started()) {
			t.Error("a finish changed the identity or the start of the trip")
		}
		if ended, ok := after.Finished(); !ok || ended.Declared().EntryZone != c.Finish.Declared.Zone ||
			ended.Declared().DeviceOffsetSeconds != c.Finish.Declared.Offset || !ended.Declared().OccurredAt.Equal(time.Unix(c.Finish.Declared.Seconds, c.Finish.Declared.Nanos)) {
			t.Errorf("the finish did not keep its declaration: %+v", c.Finish.Declared)
		}
		return out{Trip: emp2View(t, after, c.Tolerance)}
	})
}
