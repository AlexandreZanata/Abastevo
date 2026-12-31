package domain_test

import (
	"errors"
	"fmt"
	"strconv"
	"strings"
	"testing"
	"time"

	fleet "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/fleet/domain"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/fleet/domain/meter"
	fuel "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/fueling/domain"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/kernel"
	orgtime "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/orgtime/domain"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/platform/leancontract"
)

// The model is contracts/lean/Abastevo/Rules/Emp1Fueling.lean. Organization 1 asks.

func emp1Code(err error) string {
	for code, known := range map[string]error{"INVALID": fuel.ErrInvalid, "SCOPE": fuel.ErrScope,
		"PRODUCT_UNIT_MISMATCH": fuel.ErrUnitMismatch} {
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

func emp1Must[T any](t *testing.T, v T, err error) T {
	t.Helper()
	if err != nil {
		t.Fatal(err)
	}
	return v
}

func TestLeanEmp1FuelingCatalog(t *testing.T) {
	if len(fuel.Products()) != 9 {
		t.Errorf("%d products", len(fuel.Products()))
	}
	leancontract.Replay(t, "emp1/fueling-catalog", func(c struct{ Code string }) string {
		p, err := fuel.Lookup(fuel.ProductCode(c.Code))
		shared, known := fuel.Catalog{}.Product(c.Code)
		if known != (err == nil) || known && (shared.Code != c.Code || shared.Unit != p.Unit()) {
			t.Errorf("%q is another product for the fleet", c.Code)
		}
		if err != nil {
			return "UNKNOWN"
		}
		return fmt.Sprintf("%s %s %s %s %s", p.Code(), p.Category(), p.Unit(), p.StorageUnit(), p.Family())
	})
}

func TestLeanEmp1FuelingAmounts(t *testing.T) {
	type in struct {
		Paid            string
		Discount, Price *string
		PriceText       [][2]any
	}
	type out struct {
		Answer          string
		Paid            int64
		Discount, Price *int64
	}
	leancontract.Replay(t, "emp1/fueling-amounts", func(c in) out {
		var note *string
		if c.PriceText != nil {
			text := emp1Text(t, c.PriceText)
			note = &text
		}
		a, err := fuel.NewAmounts(c.Paid, c.Discount, c.Price, note)
		if err != nil {
			return out{Answer: emp1Code(err)}
		}
		got := a.Snapshot()
		if (got.SourcePriceText == nil) != (note == nil) || note != nil && *got.SourcePriceText != *note {
			t.Errorf("%+v: the text of the price was changed", c)
		}
		return out{Answer: "OK", Paid: got.Paid, Discount: got.Discount, Price: got.UnitPrice}
	})
}

type emp1Ref struct {
	Org, ID int
	Known   bool
}

// emp1Scoped builds a reference, or its zero value when nobody filled it in.
func emp1Scoped[T any](t *testing.T, r emp1Ref, build func(kernel.OrgScope, string) (T, error)) T {
	t.Helper()
	var out T
	if !r.Known {
		return out
	}
	out, err := build(scope(t, r.Org), uuid(40+r.ID))
	return emp1Must(t, out, err)
}

func emp1Optional[T any](t *testing.T, r *emp1Ref, build func(kernel.OrgScope, string) (T, error)) *T {
	t.Helper()
	if r == nil {
		return nil
	}
	out := emp1Scoped(t, *r, build)
	return &out
}

func (r emp1Ref) asset(t *testing.T) fleet.AssetRef {
	t.Helper()
	if !r.Known {
		return fleet.AssetRef{}
	}
	return asset(t, scope(t, r.Org), 20+r.ID)
}

// emp1OfAsset builds a tank or a group of tanks of one vehicle.
func emp1OfAsset[T any](t *testing.T, r *emp1Ref, build func(kernel.OrgScope, fleet.AssetRef, string) (T, error)) *T {
	t.Helper()
	if r == nil {
		return nil
	}
	return emp1Optional(t, r, func(s kernel.OrgScope, id string) (T, error) { return build(s, r.asset(t), id) })
}

type emp1Draft struct {
	Reference, Responsible, Author, Asset emp1Ref
	Declared                              *struct {
		At        int64
		ZoneKnown bool
		Offset    int64
	}
	Quantity, Amounts                    bool
	Fill                                 fuel.Fill
	Payer                                fuel.Payer
	Payment                              fuel.PaymentMethod
	Origin                               *fuel.Origin
	Observed                             string
	Reading, Tank, Group, Trip, Supplier *emp1Ref
	Place                                fuel.PlaceKind
	PlaceRef                             *emp1Ref
	PlaceName                            [][2]any
}

func (c emp1Draft) observation(t *testing.T) (fuel.Observation, error) {
	t.Helper()
	switch c.Observed {
	case "MISSING":
		missing, err := meter.NewMissing("Display inaccessible")
		return fuel.Missing(emp1Must(t, missing, err))
	case "READING":
		var reading meter.ReadingRef
		if c.Reading.Known {
			s := scope(t, c.Reading.Org)
			owner, err := meter.NewMeterRef(s, c.Reading.asset(t), uuid(30), meter.Odometer, nil)
			segment, err2 := meter.NewSegmentRef(s, emp1Must(t, owner, err), uuid(31))
			built, err3 := meter.NewReadingRef(s, emp1Must(t, segment, err2), uuid(32))
			reading = emp1Must(t, built, err3)
		}
		return fuel.Observed(reading)
	}
	return fuel.Observation{}, nil
}

func (c emp1Draft) place(t *testing.T) (*fuel.Establishment, error) {
	t.Helper()
	var out fuel.Establishment
	var err error
	switch c.Place {
	case "":
		return nil, nil
	case fuel.CatalogStation:
		station := fuel.PublicStationRef{}
		if c.PlaceRef.Known {
			built, err := fuel.NewPublicStationRef(uuid(50))
			station = emp1Must(t, built, err)
		}
		out, err = fuel.AtStation(station)
	case fuel.OrganizationSupplier:
		out, err = fuel.AtSupplier(emp1Scoped(t, *c.PlaceRef, fuel.NewSupplierRef))
	case fuel.SourceInternalTank:
		out, err = fuel.AtInternalTank(emp1Scoped(t, *c.PlaceRef, fuel.NewInternalSourceTankRef))
	case fuel.NotFound:
		out, err = fuel.AtNamedPlace(emp1Text(t, c.PlaceName))
	default:
		t.Fatalf("unknown place %q", c.Place)
	}
	return &out, err
}

func (c emp1Draft) input(t *testing.T) (fuel.CandidateInput, error) {
	t.Helper()
	in := candidateInput(t, scope(t, 1))
	in.Reference = emp1Scoped(t, c.Reference, fuel.NewFuelingRef)
	in.Responsible = emp1Scoped(t, c.Responsible, fuel.NewEmployeeRef)
	in.Author, in.Asset = emp1Scoped(t, c.Author, fuel.NewMembershipRef), c.Asset.asset(t)
	in.Declared = nil
	if d := c.Declared; d != nil {
		zone := "America/Cuiaba"
		if !d.ZoneKnown {
			zone = "Mars/Olympus"
		}
		in.Declared = &orgtime.Declaration{OccurredAt: time.Unix(d.At, 0), EntryZone: zone, DeviceOffsetSeconds: d.Offset}
	}
	if !c.Quantity {
		in.Quantity = fuel.Quantity{}
	}
	if !c.Amounts {
		in.Amounts = fuel.Amounts{}
	}
	in.Fill, in.Payer, in.Payment, in.Origin = c.Fill, c.Payer, c.Payment, c.Origin
	in.Tank = emp1OfAsset(t, c.Tank, fuel.NewDestinationTankRef)
	in.TankGroup = emp1OfAsset(t, c.Group, fuel.NewTankGroupRef)
	in.Trip = emp1Optional(t, c.Trip, fuel.NewTripRef)
	in.ContractedSupplier = emp1Optional(t, c.Supplier, fuel.NewSupplierRef)
	var err error
	if in.Observation, err = c.observation(t); err != nil {
		return in, err
	}
	in.Establishment, err = c.place(t)
	return in, err
}

func TestLeanEmp1FuelingCandidate(t *testing.T) {
	leancontract.Replay(t, "emp1/fueling-candidate", func(c emp1Draft) string {
		in, err := c.input(t)
		if err != nil {
			// A part of its own kind refuses a wrong value before the candidate sees it.
			return emp1Code(err)
		}
		candidate, err := fuel.NewCandidate(scope(t, 1), in)
		if err != nil {
			return emp1Code(err)
		}
		kept := candidate.Snapshot()
		if kept.Fill != c.Fill || kept.Payer != c.Payer || kept.Payment != c.Payment ||
			(kept.Establishment == nil) != (c.Place == "") ||
			(kept.ContractedSupplier == nil) != (c.Supplier == nil) || (kept.Trip == nil) != (c.Trip == nil) ||
			(kept.Observation.Reading() == nil) != (c.Observed != "READING") {
			t.Errorf("%+v: the candidate says something else", c)
		}
		if p := kept.Establishment; p != nil && (p.Kind() != c.Place ||
			(p.Station() != nil) != (c.Place == fuel.CatalogStation) ||
			(p.Supplier() != nil) != (c.Place == fuel.OrganizationSupplier) || p.Name() != emp1Text(t, c.PlaceName)) {
			t.Errorf("%+v: the place is another one", c)
		}
		if alone, err := c.Fill.Effective(); err != nil || alone != candidate.EffectiveFill() {
			t.Errorf("%s counts as %s alone and as %s in a fueling: %v", c.Fill, alone, candidate.EffectiveFill(), err)
		}
		return "OK " + string(candidate.EffectiveFill())
	})
}

func TestLeanEmp1FuelingIssuer(t *testing.T) {
	type in struct {
		Document emp1Ref
		Revision int64
		Name     [][2]any
	}
	leancontract.Replay(t, "emp1/fueling-issuer", func(c in) string {
		name := emp1Text(t, c.Name)
		p, err := fuel.NewIssuerProjection(scope(t, 1), emp1Scoped(t, c.Document, fuel.NewDocumentRef), c.Revision, name)
		if err != nil {
			return emp1Code(err)
		}
		if p.Revision() != c.Revision || p.Label() != name {
			t.Errorf("%+v: the issuer was changed", c)
		}
		return "OK"
	})
}

func TestLeanEmp1FuelingTotal(t *testing.T) {
	type item struct {
		Product fuel.ProductCode
		Amount  int64
	}
	type out struct {
		Products []string
		Total    string
	}
	leancontract.Replay(t, "emp1/fueling-total", func(c []item) out {
		var list []fuel.Quantity
		for _, i := range c {
			p, err := fuel.Lookup(i.Product)
			q, err2 := fuel.NewQuantity(i.Product, emp1Must(t, p, err).Unit(), strconv.FormatInt(i.Amount, 10))
			list = append(list, emp1Must(t, q, err2))
		}
		groups, err := fuel.SumByProduct(list)
		got := out{Products: []string{}, Total: "NONE"}
		for _, g := range emp1Must(t, groups, err) {
			got.Products = append(got.Products, fmt.Sprintf("%s %s", g.Product(), g.Amount()))
		}
		if total, err := fuel.SumCompatible(list); err == nil {
			got.Total = fmt.Sprintf("%s %s %s", total.Category(), total.Unit(), total.Amount())
		}
		return got
	})
}
