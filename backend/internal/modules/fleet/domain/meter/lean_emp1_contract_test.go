package meter_test

import (
	"errors"
	"fmt"
	"strconv"
	"strings"
	"testing"
	"time"

	fleet "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/fleet/domain"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/fleet/domain/meter"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/kernel"
	orgtime "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/orgtime/domain"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/platform/leancontract"
)

// The model is contracts/lean/Abastevo/Rules/Emp1Meter.lean. Organization 1
// asks; the instants of a series are seconds of one day.

func emp1Code(err error) string {
	for code, known := range map[string]error{"INVALID": meter.ErrInvalid, "SCOPE": meter.ErrScope,
		"READING_ALREADY_SUPERSEDED": meter.ErrAlreadySuperseded, "OPERATION_ID_REUSED": meter.ErrOperationReused} {
		if errors.Is(err, known) {
			return code
		}
	}
	return fmt.Sprint(err)
}

func emp1Text(t *testing.T, runs [][2]any) string {
	t.Helper()
	marks := map[string]string{"LETTER": "a", "WIDE": "漢", "SPACE": " ", "CONTROL": "\n", "BROKEN": "\xff"}
	var out strings.Builder
	for _, run := range runs {
		mark, known := marks[run[0].(string)]
		if !known {
			t.Fatalf("unknown mark %v", run)
		}
		out.WriteString(strings.Repeat(mark, int(run[1].(float64))))
	}
	return out.String()
}

func TestLeanEmp1MeterValue(t *testing.T) {
	type in struct {
		Kind          meter.Kind
		Form          meter.EntryForm
		Text, Minutes string
		Modulus       *int64
		Reason        [][2]any
	}
	leancontract.Replay(t, "emp1/meter-value", func(c in) string {
		if c.Reason != nil {
			missing, err := meter.NewMissing(emp1Text(t, c.Reason))
			if err != nil {
				return emp1Code(err)
			}
			if missing.Reason() != emp1Text(t, c.Reason) {
				t.Errorf("%+v: the reason was changed", c)
			}
			return "MISSING"
		}
		value, err := meter.ParseEntry(c.Kind, c.Form, c.Text, c.Minutes, c.Modulus)
		if err != nil {
			return emp1Code(err)
		}
		if value.Kind() != c.Kind {
			t.Errorf("%+v became a %s", c, value.Kind())
		}
		return strconv.FormatInt(value.Count(), 10)
	})
}

type emp1Ref struct {
	Org   int
	Known bool
}

// emp1Scoped builds a reference, or its zero value when nobody filled it in.
func emp1Scoped[T any](t *testing.T, r emp1Ref, build func(kernel.OrgScope, string) (T, error), id int) T {
	t.Helper()
	var out T
	if !r.Known {
		return out
	}
	out, err := build(scope(t, r.Org), uuid(id))
	if err != nil {
		t.Fatal(err)
	}
	return out
}

func TestLeanEmp1MeterReading(t *testing.T) {
	type in struct {
		Reading, Author, Operation emp1Ref
		Device, Capture, Photo     *emp1Ref
		CaptureKind                meter.CaptureKind
		Declared                   *bool
		Received                   bool
		Origin                     meter.Origin
		Method                     meter.Method
		State                      meter.State
		Kind, ValueKind            meter.Kind
		Count                      int64
		Modulus                    *int64
	}
	leancontract.Replay(t, "emp1/meter-reading", func(c in) string {
		draft := meter.ReadingInput{Origin: c.Origin, Method: c.Method, State: c.State}
		if c.Reading.Known {
			s := scope(t, c.Reading.Org)
			asset := emp1Must(fleet.NewAssetRef(s, emp1Must(fleet.ParseAssetID(uuid(10)))(t)))(t)
			owner := emp1Must(meter.NewMeterRef(s, asset, uuid(11), c.Kind, c.Modulus))(t)
			draft.Reference = emp1Must(meter.NewReadingRef(s, emp1Must(meter.NewSegmentRef(s, owner, uuid(12)))(t), uuid(20)))(t)
		}
		draft.Author = emp1Scoped(t, c.Author, meter.NewMembershipRef, 13)
		draft.Operation = emp1Scoped(t, c.Operation, meter.NewOperationRef, 30)
		if c.Device != nil {
			draft.Device = emp1Scoped(t, *c.Device, meter.NewDeviceRef, 14)
		}
		if c.Capture != nil {
			var source meter.CaptureSource
			if c.Capture.Known {
				// The constructor refuses an unknown kind before the reading does.
				var err error
				if source, err = meter.NewCaptureSource(scope(t, c.Capture.Org), c.CaptureKind, uuid(15)); err != nil {
					return emp1Code(err)
				}
			}
			draft.Capture = &source
		}
		if c.Photo != nil {
			photo := emp1Scoped(t, *c.Photo, meter.NewPhotoRef, 16)
			draft.Photo = &photo
		}
		draft.Value = emp1Must(meter.NewValue(c.ValueKind, c.Count, nil))(t)
		if c.Declared != nil {
			zone := "America/Cuiaba"
			if !*c.Declared {
				zone = "Mars/Olympus"
			}
			draft.Declared = &orgtime.Declaration{OccurredAt: emp1At(0), EntryZone: zone, DeviceOffsetSeconds: -14400}
		}
		if c.Received {
			draft.ReceivedAt = emp1At(10)
		}
		if _, err := meter.NewReading(scope(t, 1), draft); err != nil {
			return emp1Code(err)
		}
		return "OK"
	})
}

func emp1Must[T any](v T, err error) func(*testing.T) T {
	return func(t *testing.T) T {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
		return v
	}
}

func emp1At(seconds int64) time.Time {
	return time.Date(2026, 11, 14, 0, 0, 0, 0, time.UTC).Add(time.Duration(seconds) * time.Second)
}

type emp1Reading struct {
	ID, Op              int
	Value, At, Received int64
	Here, Valid         bool
}

func (c emp1Reading) reading(t *testing.T, s kernel.OrgScope, seg meter.SegmentRef) meter.Reading {
	t.Helper()
	if !c.Here {
		seg = emp1Must(meter.NewSegmentRef(s, seg.Meter(), uuid(99)))(t)
	}
	state := meter.Valid
	if !c.Valid {
		state = meter.Suspect
	}
	draft := reading(t, s, seg, c.ID, c.Op, c.Value, "2026-11-14T00:00:00Z", state).Snapshot()
	draft.Declared.OccurredAt, draft.ReceivedAt = emp1At(c.At), emp1At(c.Received)
	return emp1Must(meter.NewReading(s, draft))(t)
}

func TestLeanEmp1MeterSeries(t *testing.T) {
	type step struct {
		Do                   string
		Reading              emp1Reading
		Fact, FactOp, Target int
		Reason               [][2]any
	}
	type in struct {
		Opening emp1Reading
		Steps   []step
		Times   []int64
	}
	type out struct{ Answers, States, Latest, Usages []string }
	s := scope(t, 1)
	seg := segment(t, s, meter.Odometer)
	number := func(r *meter.Reading) string {
		if r == nil {
			return "-"
		}
		n, err := strconv.ParseInt(r.Snapshot().Reference.ID()[34:], 16, 32)
		if err != nil {
			t.Fatal(err)
		}
		return fmt.Sprint(n)
	}
	leancontract.Replay(t, "emp1/meter-series", func(c in) out {
		got := out{Answers: []string{}, States: []string{}, Latest: []string{}, Usages: []string{}}
		series := emp1Must(meter.NewSeries(s, seg, c.Opening.reading(t, s, seg)))(t)
		for _, x := range c.Steps {
			var next meter.Series
			var err error
			why := fact(t, s, x.Fact, x.FactOp)
			why.Reason = emp1Text(t, x.Reason)
			switch goal := emp1Must(meter.NewReadingRef(s, seg, uuid(x.Target)))(t); x.Do {
			case "APPEND":
				next, err = series.Append(s, x.Reading.reading(t, s, seg))
			case "VOID":
				next, err = series.Void(s, goal, why)
			case "SUPERSEDE":
				next, err = series.Supersede(s, goal, x.Reading.reading(t, s, seg), why)
			default:
				t.Fatalf("unknown step %q", x.Do)
			}
			if err != nil {
				got.Answers = append(got.Answers, emp1Code(err))
				continue
			}
			series = next
			got.Answers = append(got.Answers, "OK")
		}
		// Ordered has every reading; the case lists them as they came.
		all := emp1Must(series.Ordered(s))(t)
		states := map[string]string{}
		for _, r := range all {
			states[number(&r)] = string(emp1Must(series.State(s, r.Snapshot().Reference))(t))
		}
		for _, x := range append([]step{{Reading: c.Opening}}, c.Steps...) {
			id := fmt.Sprint(x.Reading.ID)
			if state, there := states[id]; there {
				got.States = append(got.States, id+" "+state)
				delete(states, id)
			}
		}
		for _, at := range c.Times {
			got.Latest = append(got.Latest, number(emp1Must(series.Latest(s, emp1At(at)))(t)))
			for _, end := range []int64{0, 10, 50} {
				use, err := series.Usage(s, emp1At(at), emp1At(end))
				answer := emp1Code(err)
				if err == nil {
					delta, known := use.Delta()
					answer = use.Reason() + " " + number(use.From()) + " " + number(use.To())
					if known {
						answer = fmt.Sprintf("%d %s %s", delta, number(use.From()), number(use.To()))
					}
				}
				got.Usages = append(got.Usages, answer)
			}
		}
		return got
	})
}

// The model of the capture is contracts/lean/Abastevo/Rules/Emp1Source.lean.
func TestLeanEmp1MeterCapture(t *testing.T) {
	type in struct {
		Device, Capture   *emp1Ref
		CaptureKind       meter.CaptureKind
		Author, Operation emp1Ref
	}
	s := scope(t, 1)
	base := reading(t, s, segment(t, s, meter.Odometer), 20, 30, 10, "2026-11-02T00:00:00Z", meter.Valid).Snapshot()
	leancontract.Replay(t, "emp1/meter-capture", func(c in) string {
		draft := base
		draft.Author = emp1Scoped(t, c.Author, meter.NewMembershipRef, 13)
		draft.Operation = emp1Scoped(t, c.Operation, meter.NewOperationRef, 30)
		draft.Device, draft.Capture = meter.DeviceRef{}, nil
		if c.Device != nil {
			draft.Device = emp1Scoped(t, *c.Device, meter.NewDeviceRef, 14)
		}
		if c.Capture != nil {
			var source meter.CaptureSource
			if c.Capture.Known {
				var err error
				if source, err = meter.NewCaptureSource(scope(t, c.Capture.Org), c.CaptureKind, uuid(15)); err != nil {
					return emp1Code(err)
				}
			}
			draft.Capture = &source
		}
		r, err := meter.NewReading(s, draft)
		if err != nil {
			return emp1Code(err)
		}
		id := uuid(14)
		if c.Capture != nil {
			id = uuid(15)
		}
		if source := r.CaptureSource(); source.ID() != id || source.OrganizationID() != s.OrgID() {
			t.Errorf("%+v: another source was stored", c)
		}
		if again, err := meter.NewReading(s, r.Snapshot()); err != nil || again.CaptureSource() != r.CaptureSource() {
			t.Errorf("%+v: the source changed on the way back: %v", c, err)
		}
		return string(r.CaptureSource().Kind())
	})
}
