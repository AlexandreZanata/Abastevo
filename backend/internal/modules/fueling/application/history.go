package application

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"slices"
	"strconv"
	"strings"
	"unicode"
	"unicode/utf8"

	fleet "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/fleet/domain"
	meter "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/fleet/domain/meter"
	fuel "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/fueling/domain"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/kernel"
	access "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/orgaccess/application"
	organization "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/organization/application"
	review "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/review/domain"
)

const (
	// MaxHistoryLines bounds one batch (B-BR-EMP-831).
	MaxHistoryLines = 500
	// firstHistoryDay is the oldest day that a company can declare.
	firstHistoryDay = "2000-01-01"
	maxHistoryMilli = 1_000_000_000
	maxHistoryCents = 1_000_000_000_000
)

// HistoryPolicy is the right to import over the whole organization. A preview
// changes nothing and is still a command: it costs as much as a confirmation.
func HistoryPolicy(write bool) access.Policy {
	policy := access.Policy{Permission: "import.batch.run", Capability: "organizations", Effect: access.Read}
	if write {
		policy.Effect, policy.Fresh = access.OperationalWrite, true
	}
	return policy
}

// HistoryLine is one line of the sheet. Quantity and paid are whole mL and
// centavos. The reading is the text of the sheet with a decimal point, because
// only the vehicle says whether it is in kilometres or hours.
type HistoryLine struct {
	Line     int    `json:"line"`
	Vehicle  string `json:"vehicle"`
	Day      string `json:"day"`
	Clock    string `json:"time,omitempty"`
	Product  string `json:"product"`
	Quantity string `json:"quantity_milli"`
	Paid     string `json:"paid_centavos"`
	Fill     string `json:"fill"`
	Reading  string `json:"reading,omitempty"`
	Supplier string `json:"supplier_name,omitempty"`
	Note     string `json:"note,omitempty"`
}

// HistorySheet is what a person sends to preview or confirm. Digest is the
// SHA-256 of what the panel read; Pilot keeps plates out of the search.
type HistorySheet struct {
	Source string
	Digest string
	Lines  []HistoryLine
	Pilot  bool
}

// PayloadDigest identifies the request, so another content under the same
// operation is refused.
func (s HistorySheet) PayloadDigest() string {
	raw, _ := json.Marshal([]any{"fueling-history-v1", s.Source, s.Digest, s.Lines})
	return HistoryDigest(raw)
}

// HistoryDigest is the hash of a command or of a decision about it.
func HistoryDigest(raw []byte) string {
	sum := sha256.Sum256(raw)
	return hex.EncodeToString(sum[:])
}

// HistoryCode is why a line is refused, or what is said about an accepted one.
type HistoryCode string

const (
	HistoryVehicleUnknown      HistoryCode = "VEHICLE_UNKNOWN"
	HistoryVehicleAmbiguous    HistoryCode = "VEHICLE_AMBIGUOUS"
	HistoryVehicleDraft        HistoryCode = "VEHICLE_DRAFT"
	HistoryVehicleImplement    HistoryCode = "VEHICLE_IMPLEMENT"
	HistoryVehicleNotInCompany HistoryCode = "VEHICLE_NOT_IN_COMPANY"
	HistoryFuture              HistoryCode = "IN_THE_FUTURE"
	HistoryTooOld              HistoryCode = "TOO_OLD"
	HistoryPeriodLocked        HistoryCode = "PERIOD_LOCKED"
	HistoryProductUnknown      HistoryCode = "PRODUCT_UNKNOWN"
	HistoryProductNotAccepted  HistoryCode = "PRODUCT_NOT_ACCEPTED"
	HistoryQuantityInvalid     HistoryCode = "QUANTITY_INVALID"
	HistoryOverCapacity        HistoryCode = "OVER_CAPACITY"
	HistoryPaidInvalid         HistoryCode = "PAID_INVALID"
	HistoryReadingInvalid      HistoryCode = "READING_INVALID"
	HistoryPersonalNumber      HistoryCode = "PERSONAL_NUMBER"
	HistoryRepeatedLine        HistoryCode = "REPEATED_LINE"
	HistoryAlreadyImported     HistoryCode = "ALREADY_IMPORTED"
	HistoryAlreadyRecorded     HistoryCode = "ALREADY_RECORDED"
	HistoryAlreadyDispensed    HistoryCode = "ALREADY_DISPENSED"
	// HistoryReadingInDoubt is the only one that does not refuse the line.
	HistoryReadingInDoubt HistoryCode = "READING_IN_DOUBT"
)

// HistoryProblem names one problem of one line. Other is the earlier line that
// a repeated one is similar to.
type HistoryProblem struct {
	Line  int         `json:"line"`
	Code  HistoryCode `json:"code"`
	Other int         `json:"other_line,omitempty"`
}

// HistoryVehicle is an asset found by one of its keys, with its life in the
// company. An empty day is not recorded.
type HistoryVehicle struct {
	ID, Plate, Number, Kind, State string
	Meter                          meter.Kind
	Acquired, Disposed             string
	// Limits is what the registered tanks accept and hold. An asset without a
	// registered tank has none, and then nothing is known about its fuel.
	Limits map[fuel.ProductCode]int64
}

func (v HistoryVehicle) inCompany(day string) bool {
	return (v.Acquired == "" || day >= v.Acquired) && (v.Disposed == "" || day <= v.Disposed)
}

// HistoryEntry is a line the server understood.
type HistoryEntry struct {
	Line int
	fuel.Supply
	Fill           string
	Meter          meter.Kind
	Reading        *int64
	Doubt          bool
	Supplier, Note string
}

// StoredSupply is a supply already recorded near an entry, and where.
type StoredSupply struct {
	fuel.Supply
	Code HistoryCode
}

// ReadingBounds are the nearest trusted readings around an entry, nil when
// there is none. Readings of different stretches are never compared; an empty
// one means that no meter was in service.
type ReadingBounds struct {
	Stretch      string
	Below, Above *int64
}

// HistoryClock is now in the zone of the company.
type HistoryClock struct {
	Today, Minute string
	Window        int64
}

// HistorySource reads the stored facts that judge a sheet, in one transaction.
type HistorySource interface {
	Clock(context.Context) (HistoryClock, error)
	LockedMonths(context.Context) (map[string]bool, error)
	Vehicles(ctx context.Context, plates, numbers []string) ([]HistoryVehicle, error)
	Nearby(context.Context, []HistoryEntry) (map[int][]StoredSupply, error)
	Bounds(context.Context, []HistoryEntry) (map[int]ReadingBounds, error)
}

// HistoryVerdict is the whole answer about a sheet.
type HistoryVerdict struct {
	Entries  []HistoryEntry
	Problems []HistoryProblem
}

// Proof changes when any outcome changes: which lines enter, for which
// vehicle, with which reading, and what is said about the others.
func (v HistoryVerdict) Proof(payload string) string {
	type entry struct {
		Line  int
		Asset string
		Doubt bool
	}
	entries := make([]entry, len(v.Entries))
	for i, e := range v.Entries {
		entries[i] = entry{e.Line, e.AssetID, e.Doubt}
	}
	raw, _ := json.Marshal([]any{payload, entries, v.Problems})
	return HistoryDigest(raw)
}

func (v HistoryVerdict) totals() (quantity, paid int64, doubts int) {
	for _, e := range v.Entries {
		quantity, paid = quantity+e.Quantity, paid+e.Paid
		if e.Doubt {
			doubts++
		}
	}
	return quantity, paid, doubts
}

// Preview is the verdict as the person reads it. The sums cannot overflow: 500
// lines of the largest values stay far below an int64.
func (v HistoryVerdict) Preview() HistoryPreview {
	quantity, paid, doubts := v.totals()
	refused := map[int]bool{}
	for _, p := range v.Problems {
		if p.Code != HistoryReadingInDoubt {
			refused[p.Line] = true
		}
	}
	return HistoryPreview{Accepted: len(v.Entries), Refused: len(refused), Doubts: doubts, Quantity: strconv.FormatInt(quantity, 10), Paid: strconv.FormatInt(paid, 10), Problems: v.Problems}
}

type HistoryPreview struct {
	Accepted int              `json:"accepted"`
	Refused  int              `json:"refused"`
	Doubts   int              `json:"doubts"`
	Quantity string           `json:"quantity_milli"`
	Paid     string           `json:"paid_centavos"`
	Problems []HistoryProblem `json:"problems"`
	Proof    string           `json:"-"`
}

// HistoryBatch is a stored batch. The days and sums stay after it is undone.
type HistoryBatch struct {
	ID         string       `json:"import_id"`
	Source     string       `json:"source"`
	Digest     string       `json:"content_sha256"`
	ImportedAt string       `json:"imported_at"`
	ImportedBy string       `json:"imported_by"`
	Lines      int64        `json:"lines"`
	Vehicles   int64        `json:"vehicles"`
	Doubts     int64        `json:"doubts"`
	FirstDay   string       `json:"first_day"`
	LastDay    string       `json:"last_day"`
	Quantity   string       `json:"quantity_milli"`
	Paid       string       `json:"paid_centavos"`
	Undone     *HistoryUndo `json:"undone,omitempty"`
}

type HistoryUndo struct {
	Reason string `json:"reason"`
	At     string `json:"undone_at"`
	By     string `json:"undone_by"`
}

// HistoryRow is one stored line. Reading is in the base unit of its meter.
type HistoryRow struct {
	Line       int    `json:"line"`
	AssetID    string `json:"asset_id"`
	Vehicle    string `json:"vehicle"`
	Identifier string `json:"identifier"`
	Day        string `json:"day"`
	Clock      string `json:"time,omitempty"`
	Product    string `json:"product"`
	Quantity   int64  `json:"quantity_milli"`
	Paid       int64  `json:"paid_centavos"`
	Fill       string `json:"fill"`
	Meter      string `json:"meter_kind,omitempty"`
	Reading    *int64 `json:"reading,omitempty"`
	Doubt      bool   `json:"reading_in_doubt"`
	Supplier   string `json:"supplier_name,omitempty"`
	Note       string `json:"note,omitempty"`
}

type HistoryPage struct {
	Items  []HistoryBatch
	NextID string
}

type HistoryView struct {
	Batch HistoryBatch
	Rows  []HistoryRow
	// NextLine is the last line of a page that has another one after it.
	NextLine int
}

// HistoryService imports declared fuelings (EMP-IMPORT-004). The batch has the
// identity of the operation that stored it.
type HistoryService interface {
	PreviewHistory(context.Context, kernel.OrgScope, organization.CompanyActor, string, HistorySheet) (HistoryPreview, error)
	ConfirmHistory(ctx context.Context, scope kernel.OrgScope, actor organization.CompanyActor, member, operation, proof string, sheet HistorySheet) (HistoryBatch, bool, error)
	UndoHistory(ctx context.Context, scope kernel.OrgScope, actor organization.CompanyActor, member, batch, operation, reason string) (HistoryBatch, bool, error)
	ListHistory(ctx context.Context, scope kernel.OrgScope, actor organization.CompanyActor, member, after string, limit int) (HistoryPage, error)
	ReadHistory(ctx context.Context, scope kernel.OrgScope, actor organization.CompanyActor, member, batch string, after, limit int) (HistoryView, error)
}

// HistoryText accepts one line of text of at most limit characters.
func HistoryText(raw string, limit int, required bool) bool {
	return utf8.ValidString(raw) && utf8.RuneCountInString(raw) <= limit && !strings.ContainsFunc(raw, unicode.IsControl) &&
		(strings.TrimSpace(raw) != "" || raw == "" && !required)
}

func historyNumber(raw string) (int64, bool) {
	n, err := strconv.ParseInt(raw, 10, 64)
	return n, err == nil && n >= 0 && strconv.FormatInt(n, 10) == raw
}

// Validate refuses what the panel never sends. What a person can write wrong in
// a sheet is a problem of its line instead.
func (s HistorySheet) Validate() error {
	if s.Source != "FILE" && s.Source != "PASTED" || len(s.Digest) != sha256.Size*2 || strings.Trim(s.Digest, "0123456789abcdef") != "" ||
		len(s.Lines) == 0 || len(s.Lines) > MaxHistoryLines {
		return review.ErrInvalid
	}
	last := 0
	for _, l := range s.Lines {
		_, whenErr := fuel.NewMoment(l.Day, l.Clock)
		_, quantity := historyNumber(l.Quantity)
		_, paid := historyNumber(l.Paid)
		if l.Line <= last || l.Line > 1_000_000 || whenErr != nil || !quantity || !paid ||
			!slices.Contains([]string{"FULL", "PARTIAL", "UNKNOWN"}, l.Fill) || !HistoryText(l.Vehicle, 64, true) || !HistoryText(l.Product, 64, true) ||
			!HistoryText(l.Reading, 32, false) || !HistoryText(l.Supplier, 120, false) || !HistoryText(l.Note, 280, false) {
			return review.ErrInvalid
		}
		last = l.Line
	}
	return nil
}

// JudgeHistory decides every line of a sheet against the stored facts
// (B-BR-EMP-832..835). It writes nothing, so the preview and the confirmation
// are the same decision.
func JudgeHistory(ctx context.Context, source HistorySource, sheet HistorySheet) (HistoryVerdict, error) {
	if err := sheet.Validate(); err != nil {
		return HistoryVerdict{}, err
	}
	clock, err := source.Clock(ctx)
	if err != nil {
		return HistoryVerdict{}, err
	}
	now, err := fuel.NewMoment(clock.Today, clock.Minute)
	if err != nil || clock.Window <= 0 {
		return HistoryVerdict{}, ErrUnavailable
	}
	locked, err := source.LockedMonths(ctx)
	if err != nil {
		return HistoryVerdict{}, err
	}
	find, err := historyVehicles(ctx, source, sheet)
	if err != nil {
		return HistoryVerdict{}, err
	}
	entries, problems := make([]HistoryEntry, 0, len(sheet.Lines)), []HistoryProblem{}
	for _, l := range sheet.Lines {
		entry, codes := historyEntry(l, find, now, locked)
		if len(codes) == 0 {
			entries = append(entries, entry)
		}
		for _, code := range codes {
			problems = append(problems, HistoryProblem{Line: l.Line, Code: code})
		}
	}
	stored, err := source.Nearby(ctx, entries)
	if err != nil {
		return HistoryVerdict{}, err
	}
	accepted := entries[:0:0]
	for _, e := range entries {
		problem := HistoryProblem{Line: e.Line}
		if i := slices.IndexFunc(stored[e.Line], func(s StoredSupply) bool { return e.Similar(s.Supply, clock.Window) }); i >= 0 {
			problem.Code = stored[e.Line][i].Code
		} else if i := slices.IndexFunc(accepted, func(earlier HistoryEntry) bool { return e.Similar(earlier.Supply, clock.Window) }); i >= 0 {
			problem.Code, problem.Other = HistoryRepeatedLine, accepted[i].Line
		} else {
			accepted = append(accepted, e)
			continue
		}
		problems = append(problems, problem)
	}
	doubts, err := doubtReadings(ctx, source, accepted)
	if err != nil {
		return HistoryVerdict{}, err
	}
	problems = append(problems, doubts...)
	slices.SortStableFunc(problems, func(a, b HistoryProblem) int { return a.Line - b.Line })
	return HistoryVerdict{Entries: accepted, Problems: problems}, nil
}

// historyVehicles reads every vehicle the sheet can mean at once and returns
// the search of one text among them.
func historyVehicles(ctx context.Context, source HistorySource, sheet HistorySheet) (func(text string) []HistoryVehicle, error) {
	keys := func(text string) (plate, number string) {
		if !sheet.Pilot {
			plate, _ = fleet.NormalizePlate(text)
		}
		number, _ = fleet.NormalizeFleetNumber(text)
		return plate, number
	}
	var plates, numbers []string
	for _, l := range sheet.Lines {
		plate, number := keys(l.Vehicle)
		if plate != "" {
			plates = append(plates, plate)
		}
		if number != "" {
			numbers = append(numbers, number)
		}
	}
	for _, list := range []*[]string{&plates, &numbers} {
		slices.Sort(*list)
		*list = slices.Compact(*list)
	}
	vehicles, err := source.Vehicles(ctx, plates, numbers)
	return func(text string) []HistoryVehicle {
		plate, number := keys(text)
		var found []HistoryVehicle
		for _, v := range vehicles {
			if plate != "" && v.Plate == plate || number != "" && v.Number == number {
				found = append(found, v)
			}
		}
		return found
	}, err
}

// historyVehicle picks the vehicle that was in the company on that day.
func historyVehicle(found []HistoryVehicle, day string) (HistoryVehicle, HistoryCode) {
	if len(found) == 0 {
		return HistoryVehicle{}, HistoryVehicleUnknown
	}
	for _, step := range []struct {
		code HistoryCode
		keep func(HistoryVehicle) bool
	}{
		{HistoryVehicleDraft, func(v HistoryVehicle) bool { return v.State != string(fleet.Draft) }},
		{HistoryVehicleImplement, func(v HistoryVehicle) bool { return v.Kind != string(fleet.Implement) }},
		{HistoryVehicleNotInCompany, func(v HistoryVehicle) bool { return v.inCompany(day) }},
	} {
		kept := found[:0:0]
		for _, v := range found {
			if step.keep(v) {
				kept = append(kept, v)
			}
		}
		if len(kept) == 0 {
			return HistoryVehicle{}, step.code
		}
		found = kept
	}
	if len(found) > 1 {
		return HistoryVehicle{}, HistoryVehicleAmbiguous
	}
	return found[0], ""
}

// historyEntry reads one line by itself and names everything wrong with it.
func historyEntry(l HistoryLine, find func(string) []HistoryVehicle, now fuel.Moment, locked map[string]bool) (HistoryEntry, []HistoryCode) {
	var codes []HistoryCode
	refuse := func(when bool, code HistoryCode) {
		if when {
			codes = append(codes, code)
		}
	}
	at, _ := fuel.NewMoment(l.Day, l.Clock)
	quantity, _ := historyNumber(l.Quantity)
	paid, _ := historyNumber(l.Paid)
	vehicle, missing := historyVehicle(find(l.Vehicle), l.Day)
	refuse(missing != "", missing)
	refuse(at.After(now), HistoryFuture)
	refuse(l.Day < firstHistoryDay, HistoryTooOld)
	refuse(locked[at.Month()], HistoryPeriodLocked)
	product, err := fuel.Lookup(fuel.ProductCode(l.Product))
	known := err == nil && product.Unit() == fleet.Liter
	refuse(!known, HistoryProductUnknown)
	possible := quantity > 0 && quantity <= maxHistoryMilli
	refuse(!possible, HistoryQuantityInvalid)
	if known && missing == "" && len(vehicle.Limits) > 0 {
		limit, accepted := vehicle.Limits[product.Code()]
		refuse(!accepted, HistoryProductNotAccepted)
		refuse(accepted && possible && quantity > limit, HistoryOverCapacity)
	}
	refuse(paid <= 0 || paid > maxHistoryCents, HistoryPaidInvalid)
	refuse(kernel.HasCPFShapedToken(l.Supplier) || kernel.HasCPFShapedToken(l.Note), HistoryPersonalNumber)
	entry := HistoryEntry{Line: l.Line, Supply: fuel.Supply{AssetID: vehicle.ID, Product: product.Code(), At: at, Quantity: quantity, Paid: paid},
		Fill: l.Fill, Supplier: strings.TrimSpace(l.Supplier), Note: strings.TrimSpace(l.Note)}
	if l.Reading != "" && missing == "" {
		value, err := fuel.HistoryReading(vehicle.Meter, l.Reading)
		refuse(err != nil, HistoryReadingInvalid)
		entry.Meter, entry.Reading = vehicle.Meter, &value
	}
	return entry, codes
}

// doubtReadings marks the readings that contradict the stored ones or each
// other (B-BR-EMP-835) and returns what to say about them.
func doubtReadings(ctx context.Context, source HistorySource, entries []HistoryEntry) ([]HistoryProblem, error) {
	var declared []HistoryEntry
	for _, e := range entries {
		if e.Reading != nil {
			declared = append(declared, e)
		}
	}
	bounds, err := source.Bounds(ctx, declared)
	if err != nil {
		return nil, err
	}
	type stretch struct {
		asset, name string
		kind        meter.Kind
	}
	groups := map[stretch][]int{}
	var problems []HistoryProblem
	doubt := func(i int) {
		entries[i].Doubt = true
		problems = append(problems, HistoryProblem{Line: entries[i].Line, Code: HistoryReadingInDoubt})
	}
	for i, e := range entries {
		if e.Reading == nil {
			continue
		}
		b, ok := bounds[e.Line]
		if !ok {
			return nil, ErrUnavailable
		}
		if b.Stretch == "" || b.Below != nil && *e.Reading < *b.Below || b.Above != nil && *e.Reading > *b.Above {
			doubt(i)
			continue
		}
		key := stretch{e.AssetID, b.Stretch, e.Meter}
		groups[key] = append(groups[key], i)
	}
	for _, group := range groups {
		points := make([]fuel.ReadingPoint, len(group))
		for n, i := range group {
			points[n] = fuel.ReadingPoint{At: entries[i].At, Value: *entries[i].Reading}
		}
		for n, trusted := range fuel.TrustedReadings(points) {
			if !trusted {
				doubt(group[n])
			}
		}
	}
	slices.SortFunc(problems, func(a, b HistoryProblem) int { return a.Line - b.Line })
	return problems, nil
}
