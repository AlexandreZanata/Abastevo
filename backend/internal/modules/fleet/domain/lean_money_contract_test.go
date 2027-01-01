package domain_test

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"testing"
	"time"

	fleet "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/fleet/domain"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/platform/leancontract"
)

// leanAt is a minute of the models: they count from this instant.
func leanAt(minute int64) time.Time {
	return time.Date(2026, 11, 14, 8, 0, 0, 0, time.UTC).Add(time.Duration(minute) * time.Minute)
}

func leanEnd(minute *int64) *time.Time {
	if minute == nil {
		return nil
	}
	at := leanAt(*minute)
	return &at
}

// leanID is empty for 0, as the models write a person or a mission that is not known.
func leanID(kind string, n int) string {
	if n == 0 {
		return ""
	}
	return fmt.Sprint(kind, n)
}

type leanPeriod struct {
	From int64
	To   *int64
}

func (p leanPeriod) assignment() fleet.AssignmentPeriod {
	return fleet.AssignmentPeriod{From: leanAt(p.From), To: leanEnd(p.To)}
}

func TestLeanContractFleetPage(t *testing.T) {
	type in struct {
		Whole   bool
		Periods []leanPeriod
	}
	leancontract.Replay(t, "money/fleet-page", func(c in) bool {
		periods := make([]fleet.AllocationPeriod, len(c.Periods))
		for i, p := range c.Periods {
			periods[i] = fleet.AllocationPeriod{From: leanAt(p.From), To: leanEnd(p.To)}
		}
		return fleet.ValidAllocationPage(periods, c.Whole) == nil
	})
}

func TestLeanContractFleetAssignment(t *testing.T) {
	type in struct {
		Role   fleet.AssignmentKind
		Period leanPeriod
		Now    int64
	}
	type out struct {
		Allowed bool
		Phase   fleet.AssignmentState
		Ended   *int64
	}
	leancontract.Replay(t, "money/fleet-assignment", func(c in) out {
		period := c.Period.assignment()
		got := out{Allowed: fleet.ValidNewAssignment(c.Role, period, leanAt(c.Now)) == nil,
			Phase: period.StateAt(leanAt(c.Now))}
		if ended, err := period.EndAt(leanAt(c.Now)); err == nil {
			if !ended.From.Equal(period.From) {
				t.Errorf("%+v: the start moved to %s", c, ended.From)
			}
			minute := int64(ended.To.Sub(leanAt(0)) / time.Minute)
			got.Ended = &minute
		}
		return got
	})
}

func TestLeanContractFleetAssignees(t *testing.T) {
	type in struct {
		Role      fleet.AssignmentKind
		Employees []string
	}
	leancontract.Replay(t, "money/fleet-assignees", func(c in) bool {
		return fleet.ValidAssignees(c.Role, c.Employees) == nil
	})
}

type leanReservation struct {
	ID, Employee, Mission int
	State                 fleet.ReservationState
	From, To, Tolerance   int64
	Confirmed             bool
	Ended                 *int64
}

func (r leanReservation) reservation(t *testing.T) fleet.Reservation {
	t.Helper()
	got := fleet.Reservation{State: r.State, Window: fleet.ReservationWindow{From: leanAt(r.From), To: leanAt(r.To)},
		Tolerance: time.Duration(r.Tolerance) * time.Minute, Confirmed: r.Confirmed, EndedAt: leanEnd(r.Ended)}
	if err := got.Validate(); err != nil {
		t.Fatalf("%+v: %v", r, err)
	}
	return got
}

func TestLeanContractFleetReservation(t *testing.T) {
	type in struct {
		Reservation leanReservation
		At, Now     int64
	}
	type out struct {
		State fleet.ReservationState
		Holds bool
	}
	leancontract.Replay(t, "money/fleet-reservation", func(c in) out {
		r := c.Reservation.reservation(t)
		return out{State: r.StateAt(leanAt(c.Now)), Holds: r.HoldsAt(leanAt(c.At), leanAt(c.Now))}
	})
}

func TestLeanContractFleetReservationStep(t *testing.T) {
	type in struct {
		State   fleet.ReservationState
		Command fleet.ReservationCommand
	}
	leancontract.Replay(t, "money/fleet-reservation-step", func(c in) fleet.ReservationState {
		next, err := fleet.ReservationTransition(c.State, c.Command)
		if (err == nil) != (next != "") {
			t.Errorf("%+v: %q with %v", c, next, err)
		}
		return next
	})
}

func TestLeanContractFleetStart(t *testing.T) {
	type fact struct {
		ID   int
		From int64
		To   *int64
	}
	type in struct {
		Life                            fleet.State
		Uses, Holds, Blocks, Checklists []fact
		Reservations                    []leanReservation
		Starter                         struct {
			Employee, Mission int
			Assigned          bool
		}
		At, Now int64
	}
	type out struct {
		Status fleet.Availability
		Code   fleet.HoldCode
	}
	leancontract.Replay(t, "money/fleet-start", func(c in) out {
		facts := fleet.AvailabilityFacts{Lifecycle: c.Life}
		for _, f := range c.Uses {
			facts.Uses = append(facts.Uses, fleet.UseFact{ID: leanID("use", f.ID), From: leanAt(f.From)})
		}
		for _, f := range c.Holds {
			facts.Holds = append(facts.Holds, fleet.HoldFact{ID: leanID("hold", f.ID), From: leanAt(f.From), To: leanEnd(f.To)})
		}
		for _, f := range c.Blocks {
			facts.Blocks = append(facts.Blocks, fleet.BlockFact{ID: leanID("block", f.ID), Reason: fleet.SafetyBlock,
				Period: fleet.AssignmentPeriod{From: leanAt(f.From), To: leanEnd(f.To)}})
		}
		for _, f := range c.Checklists {
			facts.Checklists = append(facts.Checklists,
				fleet.ChecklistBlockFact{ID: leanID("run", f.ID), From: leanAt(f.From), To: leanEnd(f.To)})
		}
		for _, r := range c.Reservations {
			facts.Reservations = append(facts.Reservations, fleet.ReservationFact{ID: leanID("reservation", r.ID),
				EmployeeID: leanID("employee", r.Employee), MissionID: leanID("mission", r.Mission), Reservation: r.reservation(t)})
		}
		starter := fleet.Starter{EmployeeID: leanID("employee", c.Starter.Employee), Assigned: c.Starter.Assigned,
			MissionID: leanID("mission", c.Starter.Mission)}
		got, err := fleet.DecideStart(facts, starter, leanAt(c.At), leanAt(c.Now))
		if err != nil {
			t.Fatalf("%+v: %v", c, err)
		}
		if got.Admitted != (got.Code == "") {
			t.Errorf("%+v: admitted %t with %q", c, got.Admitted, got.Code)
		}
		return out{Status: got.Assessment.Availability, Code: got.Code}
	})
}

func TestLeanContractAssetKey(t *testing.T) {
	type in struct {
		Plate bool
		Text  string
	}
	leancontract.Replay(t, "money/asset-key", func(c in) string {
		normalize := fleet.NormalizeFleetNumber
		if c.Plate {
			normalize = fleet.NormalizePlate
		}
		key, err := normalize(c.Text)
		if err != nil && key != "" {
			t.Errorf("%+v: refused with the key %q", c, key)
		}
		return key
	})
}

func TestLeanContractAssetDraft(t *testing.T) {
	type in struct{ Name, FleetNumber, Plate, Serial string }
	type out struct{ Fleet, Plate string }
	leancontract.Replay(t, "money/asset-draft", func(c in) *out {
		asset, err := fleet.NewDraft(leanAsset(t, "A"), fleet.Profile{Kind: fleet.Vehicle, Category: "CAT_A", Name: c.Name,
			FleetNumber: c.FleetNumber, Plate: c.Plate, SerialNumber: c.Serial, UsageBasis: fleet.Distance}, catalog{})
		if err != nil {
			return nil
		}
		got, err := asset.Snapshot(scope(t, "A"))
		if err != nil || got.State != fleet.Draft {
			t.Fatalf("%+v: %v %v", c, got.State, err)
		}
		return &out{Fleet: got.FleetKey, Plate: got.PlateKey}
	})
}

// leanAsset is an asset of organization A or B.
func leanAsset(t *testing.T, organization string) fleet.AssetRef {
	t.Helper()
	id, err := fleet.ParseAssetID("7b0e2a54-0000-4000-8000-000000000011")
	if err != nil {
		t.Fatal(err)
	}
	asset, err := fleet.NewAssetRef(scope(t, organization), id)
	if err != nil {
		t.Fatal(err)
	}
	return asset
}

func TestLeanContractAssetActivation(t *testing.T) {
	type in struct {
		Kind   fleet.Kind
		Tanks  int
		Unit   string
		Meters []struct{ Own, InService bool }
	}
	owner := map[bool]string{true: "A", false: "B"}
	leancontract.Replay(t, "money/asset-activation", func(c in) string {
		profile := fleet.Profile{Kind: c.Kind, Category: "CAT_A", Name: "Asset", FleetNumber: "T-12",
			UsageBasis: fleet.Distance}
		for range c.Tanks {
			tank, err := fleet.NewTank(catalog{}, fleet.Main, "60000", []string{"LIQUID_A"})
			if err != nil {
				t.Fatal(err)
			}
			profile.Tanks = append(profile.Tanks, tank)
		}
		asset, err := fleet.NewDraft(leanAsset(t, "A"), profile, catalog{})
		if err != nil {
			t.Fatalf("%+v: %v", c, err)
		}
		facts := fleet.ActivationFacts{}
		if c.Unit != "" {
			unit, err := fleet.NewUnitRef(scope(t, owner[c.Unit == "OWN"]), "7b0e2a54-0000-4000-8000-000000000021")
			if err != nil {
				t.Fatal(err)
			}
			facts.Unit = &unit
		}
		for _, m := range c.Meters {
			meter, err := fleet.NewMeterFact(leanAsset(t, owner[m.Own]), "7b0e2a54-0000-4000-8000-000000000031", m.InService)
			if err != nil {
				t.Fatal(err)
			}
			facts.Meters = append(facts.Meters, meter)
		}
		var missing *fleet.ActivationError
		switch err := asset.CheckActivation(scope(t, "A"), facts); {
		case err == nil:
			return "READY"
		case errors.Is(err, fleet.ErrScope):
			return "FOREIGN"
		case errors.As(err, &missing):
			names := make([]string, len(missing.Missing()))
			for i, name := range missing.Missing() {
				names[i] = string(name)
			}
			return strings.Join(names, ",")
		default:
			return err.Error()
		}
	})
}

// leanProducts is the catalog of the model.
type leanProducts map[string]fleet.Unit

func (p leanProducts) Product(code string) (fleet.ProductDescriptor, bool) {
	unit, ok := p[code]
	return fleet.ProductDescriptor{Code: code, Unit: unit}, ok
}

func TestLeanContractTank(t *testing.T) {
	type in struct {
		Capacity int64
		Products []string
	}
	type out struct {
		Unit     fleet.Unit
		Products []string
	}
	products := leanProducts{"CNG": fleet.CubicMetre, "DIESEL_S10": fleet.Liter, "ELECTRICITY": fleet.KilowattHour,
		"ETHANOL": fleet.Liter, "GASOLINE": fleet.Liter}
	leancontract.Replay(t, "money/tank", func(c in) *out {
		tank, err := fleet.NewTank(products, fleet.Main, strconv.FormatInt(c.Capacity, 10), c.Products)
		if err != nil {
			return nil
		}
		got := tank.Snapshot()
		if got.Capacity != c.Capacity {
			t.Errorf("%+v: the capacity became %d", c, got.Capacity)
		}
		return &out{Unit: got.Unit, Products: got.Products}
	})
}

func TestLeanContractAssetLifecycle(t *testing.T) {
	type in struct {
		From    fleet.State
		Command fleet.LifecycleCommand
	}
	type out struct {
		To               fleet.State
		Reason, OpenWork bool
	}
	leancontract.Replay(t, "money/asset-lifecycle", func(c in) out {
		to, err := fleet.Transition(c.From, c.Command)
		if (err == nil) != (to != "") {
			t.Errorf("%+v: %q with %v", c, to, err)
		}
		return out{To: to, Reason: fleet.RequiresReason(c.Command), OpenWork: fleet.ChecksOpenWork(c.Command)}
	})
}

func TestLeanContractTenure(t *testing.T) {
	type in struct {
		Kind                  fleet.TenureKind
		Supplier              int
		Contract, ExpectedEnd bool
	}
	leancontract.Replay(t, "money/tenure", func(c in) bool {
		tenure := fleet.Tenure{Kind: c.Kind, SupplierID: leanID("supplier", c.Supplier)}
		if c.Contract {
			tenure.ContractReference = "Contract 1"
		}
		if c.ExpectedEnd {
			tenure.ExpectedEnd = "2027-11-14"
		}
		_, err := fleet.NewTenure(tenure)
		return err == nil
	})
}

func TestLeanContractAttachmentKinds(t *testing.T) {
	type in struct{ Part, Powered fleet.Kind }
	type out struct{ Attaches, PartIsMain bool }
	leancontract.Replay(t, "money/attachment-kinds", func(c in) out {
		return out{Attaches: fleet.ValidAttachmentKinds(c.Part, c.Powered) == nil,
			PartIsMain: fleet.MainAssetAllowed(c.Part) == nil}
	})
}

func TestLeanContractDetach(t *testing.T) {
	type in struct {
		Period leanPeriod
		End    *int64
		Now    int64
	}
	leancontract.Replay(t, "money/detach", func(c in) *int64 {
		got, err := fleet.DetachAt(c.Period.assignment(), leanEnd(c.End), leanAt(c.Now))
		if err != nil {
			return nil
		}
		if !got.From.Equal(leanAt(c.Period.From)) || got.To == nil {
			t.Fatalf("%+v: %+v", c, got)
		}
		minute := int64(got.To.Sub(leanAt(0)) / time.Minute)
		return &minute
	})
}

func TestLeanContractSupplierDocument(t *testing.T) {
	type out struct{ Kind, Document string }
	leancontract.Replay(t, "money/supplier-document", func(text string) *out {
		kind, document, err := fleet.SupplierDocument(text)
		if err != nil {
			return nil
		}
		return &out{Kind: kind, Document: document}
	})
}

// BR-FLEET-006: the expected consumption of an asset is a reference. Only the asset register reads it, so no
// figure can be filled with it. A comparison that needs it is added here on purpose.
func TestExpectedConsumptionIsReadOnlyByTheAssetRegister(t *testing.T) {
	names := regexp.MustCompile(`org_asset_expected|AssetExpected|ExpectedConsumption|ExpectedSnapshot|` +
		`Profile\.Expected\b`)
	register := regexp.MustCompile(`^(internal/modules/fleet/(domain/asset|application/assets|adapters/codec|` +
		`adapters/http/assets(_json)?)\.go|db/queries/fleet/assets\.sql(\.go)?)$`)
	const backend = "../../../.."
	readers := 0
	for _, root := range []string{"internal", "cmd", "db/queries"} {
		err := filepath.WalkDir(filepath.Join(backend, root), func(path string, entry fs.DirEntry, err error) error {
			if err != nil || entry.IsDir() || strings.HasSuffix(path, "_test.go") ||
				filepath.Ext(path) != ".go" && filepath.Ext(path) != ".sql" {
				return err
			}
			text, err := os.ReadFile(path)
			if err != nil || !names.Match(text) {
				return err
			}
			name, err := filepath.Rel(backend, path)
			if register.MatchString(filepath.ToSlash(name)) {
				readers++
			} else {
				t.Errorf("%s reads the expected consumption of an asset", name)
			}
			return err
		})
		if err != nil {
			t.Fatal(err)
		}
	}
	if readers != 7 {
		t.Fatalf("%d of the 7 files of the asset register name it: the search no longer finds it", readers)
	}
}
