// Package orgapi defines the shared, fail-closed organization HTTP boundary.
package orgapi

import (
	"errors"
	"net/http"
	"strconv"
	"time"

	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/platform/httpapi"
)

type Code string

const (
	Malformed                Code = "MALFORMED"
	Unauthenticated          Code = "UNAUTHENTICATED"
	NotFound                 Code = "NOT_FOUND"
	Forbidden                Code = "FORBIDDEN"
	MembershipSuspended      Code = "MEMBERSHIP_SUSPENDED"
	MembershipEnded          Code = "MEMBERSHIP_ENDED"
	OrgSuspended             Code = "ORG_SUSPENDED"
	OrgArchived              Code = "ORG_ARCHIVED"
	OrgHasOpenOperations     Code = "ORG_HAS_OPEN_OPERATIONS"
	OrgSetupIncomplete       Code = "ORG_SETUP_INCOMPLETE"
	FreshAuthRequired        Code = "FRESH_AUTH_REQUIRED"
	EntitlementRequired      Code = "ENTITLEMENT_REQUIRED"
	LimitReached             Code = "LIMIT_REACHED"
	Conflict                 Code = "CONFLICT"
	OperationReused          Code = "OPERATION_ID_REUSED"
	ValidationFailed         Code = "VALIDATION_FAILED"
	SelfApproval             Code = "SELF_APPROVAL"
	PeriodLocked             Code = "PERIOD_LOCKED"
	BudgetExceeded           Code = "BUDGET_EXCEEDED"
	LastOwner                Code = "LAST_OWNER"
	MergeConflict            Code = "MERGE_CONFLICT"
	DeviceRevoked            Code = "DEVICE_REVOKED"
	OpenResponsibilities     Code = "OPEN_RESPONSIBILITIES"
	LastUnit                 Code = "LAST_UNIT"
	StructureInUse           Code = "STRUCTURE_IN_USE"
	AssetIdentifierTaken     Code = "ASSET_IDENTIFIER_TAKEN"
	AssetHasOpenOperations   Code = "ASSET_HAS_OPEN_OPERATIONS"
	SupplierDocumentTaken    Code = "SUPPLIER_DOCUMENT_TAKEN"
	AssignmentOverlap        Code = "ASSIGNMENT_OVERLAP"
	ReservationConflict      Code = "RESERVATION_CONFLICT"
	MeterAlreadyInService    Code = "METER_ALREADY_IN_SERVICE"
	DuplicateReviewRequired  Code = "DUPLICATE_REVIEW_REQUIRED"
	OwnerRequiresPersonal    Code = "OWNER_REQUIRES_PERSONAL_ACCOUNT"
	TransferPending          Code = "TRANSFER_PENDING"
	EmployeeHasAccess        Code = "EMPLOYEE_HAS_ACCESS"
	TokenInvalid             Code = "TOKEN_INVALID"
	AlreadyMember            Code = "ALREADY_MEMBER"
	ManagedAccountRestricted Code = "MANAGED_ACCOUNT_RESTRICTED"
	RateLimited              Code = "RATE_LIMITED"
	Unavailable              Code = "UNAVAILABLE"
	// Export refusals (EMP-RPT-001, intelligence §10.11).
	ExportQueueFull         Code = "EXPORT_QUEUE_FULL"
	ExportNotReady          Code = "EXPORT_NOT_READY"
	ExportExpired           Code = "EXPORT_EXPIRED"
	ExportFormatUnavailable Code = "EXPORT_FORMAT_UNAVAILABLE"
	// Meter decision refusals (EMP-METER-004, fleet §10.5, EDR-187/189).
	ReadingAlreadySuperseded Code = "READING_ALREADY_SUPERSEDED"
	AmendmentRequired        Code = "AMENDMENT_REQUIRED"
	// Route and geofence refusals (EMP-GPS-013, EMP-ROUTE-002).
	RoutePointLimit         Code = "ROUTE_POINT_LIMIT"
	GeofenceInvalidGeometry Code = "GEOFENCE_INVALID_GEOMETRY"
	// F6 management, stock, maintenance, finding, and report refusals.
	MeterRequired        Code = "METER_REQUIRED"
	ReadingRequired      Code = "READING_REQUIRED"
	QuoteRequired        Code = "QUOTE_REQUIRED"
	QuoteExpired         Code = "QUOTE_EXPIRED"
	OverrunNotApproved   Code = "OVERRUN_NOT_APPROVED"
	HoldOpen             Code = "HOLD_OPEN"
	InvoiceRequired      Code = "INVOICE_REQUIRED"
	ControlDisabled      Code = "CONTROL_DISABLED"
	FindingClosed        Code = "FINDING_CLOSED"
	ExportTooLarge       Code = "EXPORT_TOO_LARGE"
	StockInsufficient    Code = "STOCK_INSUFFICIENT"
	StockProductMismatch Code = "STOCK_PRODUCT_MISMATCH"
	// Fiscal refusals the operator can solve (B-BR-FIS-148).
	StockChanged       Code = "STOCK_CHANGED"
	BankReferenceInUse Code = "BANK_REFERENCE_IN_USE"
	OpeningUnavailable Code = "OPENING_UNAVAILABLE"
	DraftReserved      Code = "DRAFT_RESERVED"
	// Fiscal establishments (B-BR-FIS-201, 202, 205 and 209).
	EstablishmentRequired        Code = "ESTABLISHMENT_REQUIRED"
	EstablishmentDefaultRequired Code = "ESTABLISHMENT_DEFAULT_REQUIRED"
	EstablishmentClosed          Code = "ESTABLISHMENT_CLOSED"
	EstablishmentPairRefused     Code = "ESTABLISHMENT_PAIR_REFUSED"
	PartyDocumentTaken           Code = "PARTY_DOCUMENT_TAKEN"
)

func (code Code) Error() string { return string(code) }

var statuses = map[Code]int{
	Malformed: 400, Unauthenticated: 401, NotFound: 404,
	Forbidden: 403, MembershipSuspended: 403, MembershipEnded: 403, OrgSuspended: 403, OrgArchived: 403,
	FreshAuthRequired: 401, EntitlementRequired: 403, LimitReached: 403,
	DeviceRevoked: 403,
	Conflict:      409, OrgHasOpenOperations: 409, OperationReused: 409, SelfApproval: 409, PeriodLocked: 409, BudgetExceeded: 409, LastOwner: 409, MergeConflict: 409, OpenResponsibilities: 409,
	ValidationFailed: 422, RateLimited: 429, Unavailable: 503,
	LastUnit: 409, StructureInUse: 409, AssetIdentifierTaken: 409, SupplierDocumentTaken: 409, AssetHasOpenOperations: 409, AssignmentOverlap: 409, ReservationConflict: 409, MeterAlreadyInService: 409, DuplicateReviewRequired: 409,
	OrgSetupIncomplete:    409,
	OwnerRequiresPersonal: 409,
	TransferPending:       409,
	EmployeeHasAccess:     409,
	TokenInvalid:          404, AlreadyMember: 409, ManagedAccountRestricted: 403,
	ExportQueueFull: 429, ExportNotReady: 409, ExportExpired: 410, ExportFormatUnavailable: 422, ExportTooLarge: 422,
	ReadingAlreadySuperseded: 409, AmendmentRequired: 409,
	RoutePointLimit: 422, GeofenceInvalidGeometry: 422,
	MeterRequired: 422, ReadingRequired: 422, QuoteRequired: 409, QuoteExpired: 409, OverrunNotApproved: 409,
	HoldOpen: 409, InvoiceRequired: 409, ControlDisabled: 409, FindingClosed: 409,
	StockInsufficient: 409, StockProductMismatch: 422,
	StockChanged: 409, BankReferenceInUse: 409, OpeningUnavailable: 409, DraftReserved: 409, PartyDocumentTaken: 409,
	EstablishmentRequired: 409, EstablishmentDefaultRequired: 409, EstablishmentClosed: 409, EstablishmentPairRefused: 409,
}

type organizationOpenOperations struct {
	trips, agreements int64
	fiscalRenews      bool
}

func (organizationOpenOperations) Error() string { return string(OrgHasOpenOperations) }
func (organizationOpenOperations) Unwrap() error { return OrgHasOpenOperations }

func OrganizationOpenOperations(trips, agreements int64, fiscalRenews bool) error {
	return organizationOpenOperations{trips: trips, agreements: agreements, fiscalRenews: fiscalRenews}
}

type permissionFailure struct{ key string }

type setupFailure struct{ fields []string }

type fieldFailure struct{ field, reason string }

func (fieldFailure) Error() string { return string(ValidationFailed) }
func (fieldFailure) Unwrap() error { return ValidationFailed }

// SettingsValidation returns frozen field/range codes, never submitted values.
// The panel translates these codes to the precise allowed range.
func SettingsValidation(field string) error {
	code := ""
	switch field {
	case "time_zone":
		code = "IANA_TIME_ZONE_REQUIRED"
	case "consumption_display":
		code = "KM_PER_L_OR_L_PER_100KM"
	case "approval_levels_default":
		code = "RANGE_1_3"
	case "closure_period_days":
		code = "RANGE_7_90"
	case "policies.intake_window_days":
		code = "RANGE_0_60"
	case "policies.clock_skew_limit_seconds":
		code = "RANGE_0_9223372036854775807"
	case "policies.delegation_maximum_days":
		code = "RANGE_1_180"
	case "policies.invitation_validity_days":
		code = "RANGE_1_30"
	case "policies.activation_validity_hours":
		code = "RANGE_1_168"
	case "reason":
		code = "LENGTH_1_120"
	case "responsibilities.review_fallback.primary", "responsibilities.review_fallback.substitute", "responsibilities.platform_notices.primary", "responsibilities.platform_notices.substitute", "responsibilities.data_protection.primary", "responsibilities.data_protection.substitute", "responsibilities.billing.primary", "responsibilities.billing.substitute":
		code = "DISTINCT_SCOPED_MEMBER_OR_EMPTY"
	default:
		return Unavailable
	}
	return fieldFailure{field, code}
}

// TrackingPolicyValidation exposes only the frozen tracking policy fields and
// codes (B-BR-EMP-468), never a submitted value.
func TrackingPolicyValidation(field, reason string) error {
	switch field + ":" + reason {
	case "policy:OFF_OPTIONAL_OR_EXPECTED", "notice_version:REQUIRED_WHEN_ENABLED", "notice_version:ABSENT_WHEN_OFF", "notice_version:NOTICE_VERSION_FORMAT",
		"notice_in_force_at:REQUIRED_WHEN_ENABLED", "notice_in_force_at:ABSENT_WHEN_OFF", "notice_in_force_at:NOT_IN_FORCE":
		return fieldFailure{field, reason}
	}
	return Unavailable
}

// DelegationValidation exposes only the frozen refusals of a new delegation
// (B-BR-EMP-720, B-BR-EMP-722), never the person or the limit.
func DelegationValidation(field, reason string) error {
	switch field + ":" + reason {
	case "valid_to:BEYOND_MAXIMUM", "membership_id:SELF", "membership_id:NOT_ACTIVE":
		return fieldFailure{field, reason}
	}
	return Unavailable
}

// EntryDayValidation exposes only the frozen refusals of the day of a payment,
// an advance, a return (B-BR-EMP-846) or a Fiscal record (B-BR-FIS-145), never
// the day itself.
func EntryDayValidation(field, reason string) error {
	switch field {
	case "given_on", "returned_on", "paid_on", "occurred_on":
		if reason == "AFTER_TODAY" || reason == "TOO_EARLY" {
			return fieldFailure{field, reason}
		}
	}
	return Unavailable
}

// GoodsPreviewValidation exposes the closed refusals of the merchandise
// rehearsal (B-BR-FIS-100/101), never a date, a document or an amount.
func GoodsPreviewValidation(field, reason string) error {
	switch field + ":" + reason {
	case "issued_at:OUTSIDE_SCENARIO_PERIOD", "consumer_document:REQUIRED_FROM_BRL_1000", "consumer_document:INVALID_DOCUMENT":
		return fieldFailure{field, reason}
	}
	return Unavailable
}

// PartyValidation exposes the closed refusals of a chosen or saved party
// (B-BR-FIS-230/234), never a value of the person.
func PartyValidation(field, reason string) error {
	switch field + ":" + reason {
	case "buyer:DIFFERS_FROM_PARTY", "buyer:PARTY_ERASED", "supplier_id:NOT_MATCHING":
		return fieldFailure{field, reason}
	}
	return Unavailable
}

// UnitDuplicate accepts only the source-owned active uniqueness fields.
func UnitDuplicate(field string) error {
	if field != "name" && field != "code" {
		return Unavailable
	}
	return fieldFailure{field, "DUPLICATE"}
}

type missingFieldsFailure struct{ fields []string }

func (missingFieldsFailure) Error() string { return string(ValidationFailed) }
func (missingFieldsFailure) Unwrap() error { return ValidationFailed }

// IncompleteAsset accepts only source-owned activation checklist selectors.
// Meter-provider unavailability is not evidence of a missing meter.
func IncompleteAsset(fields []string) error {
	if len(fields) == 0 || len(fields) > 3 {
		return Unavailable
	}
	seen := map[string]bool{}
	for _, field := range fields {
		switch field {
		case "unit_id", "tanks", "meters":
		default:
			return Unavailable
		}
		if seen[field] {
			return Unavailable
		}
		seen[field] = true
	}
	return missingFieldsFailure{append([]string(nil), fields...)}
}

// IncompleteRTC names the missing codes of the IBS and CBS group of a service
// rehearsal (B-BR-FIS-104), never a code.
func IncompleteRTC(fields []string) error {
	seen := map[string]bool{}
	for _, field := range fields {
		switch field {
		case "nbs", "operation", "cst", "classification":
		default:
			return Unavailable
		}
		if seen[field] {
			return Unavailable
		}
		seen[field] = true
	}
	if len(seen) == 0 {
		return Unavailable
	}
	return missingFieldsFailure{append([]string(nil), fields...)}
}

type assetOpenOperationsFailure struct{ kinds []string }

func (assetOpenOperationsFailure) Error() string { return string(AssetHasOpenOperations) }
func (assetOpenOperationsFailure) Unwrap() error { return AssetHasOpenOperations }

// AssetOpenOperations accepts only the source-owned BR-FLEET-010 work kinds,
// each at most once; never a trip, work order or other record identity.
func AssetOpenOperations(kinds []string) error {
	if len(kinds) == 0 || len(kinds) > 2 {
		return Unavailable
	}
	seen := map[string]bool{}
	for _, kind := range kinds {
		if kind != "TRIP" && kind != "WORK_ORDER" || seen[kind] {
			return Unavailable
		}
		seen[kind] = true
	}
	return assetOpenOperationsFailure{append([]string(nil), kinds...)}
}

type reservationConflictFailure struct{ from, to string }

func (reservationConflictFailure) Error() string { return string(ReservationConflict) }
func (reservationConflictFailure) Unwrap() error { return ReservationConflict }

// ReservationWindowConflict reports the conflicting window of B-BR-EMP-295
// and nothing else: its start and, when it has one, its end, as exact UTC
// instants; never an identifier, person, purpose, reason or record kind.
func ReservationWindowConflict(from time.Time, to *time.Time) error {
	if from.IsZero() || from.Nanosecond()%1000 != 0 || to != nil && (!to.After(from) || to.Nanosecond()%1000 != 0) {
		return Unavailable
	}
	failure := reservationConflictFailure{from: from.UTC().Format(time.RFC3339Nano)}
	if to != nil {
		failure.to = to.UTC().Format(time.RFC3339Nano)
	}
	return failure
}

type budgetFailure struct{ detail httpapi.Detail }

func (budgetFailure) Error() string { return string(BudgetExceeded) }
func (budgetFailure) Unwrap() error { return BudgetExceeded }

// BudgetOverrun says who can pass the budget (B-BR-EMP-795). Only the first
// two states carry the lines, for a person who may decide.
func BudgetOverrun(state string, facts *httpapi.BudgetOverrun) error {
	switch state {
	case "AVAILABLE", "ABOVE_MAXIMUM":
		if facts == nil || facts.PolicyRevision < 1 || len(facts.Lines) == 0 {
			return BudgetExceeded
		}
	case "OTHER_PERSON":
		facts = nil
	default:
		return BudgetExceeded
	}
	return budgetFailure{httpapi.Detail{Field: "budget_exception", Code: state, Budget: facts}}
}

// EmployeeRegistrationDuplicate has no caller-selected field or private value.
func EmployeeRegistrationDuplicate() error { return fieldFailure{"registration_number", "DUPLICATE"} }

// StructureCounts contains category totals, never source records or identities.
type StructureCounts struct{ Assets, Employees, Budgets, Operations int64 }
type structureFailure struct{ counts StructureCounts }

func (structureFailure) Error() string { return string(StructureInUse) }
func (structureFailure) Unwrap() error { return StructureInUse }
func StructureInUseCounts(v StructureCounts) error {
	if v.Assets < 0 || v.Employees < 0 || v.Budgets < 0 || v.Operations < 0 || v == (StructureCounts{}) {
		return Unavailable
	}
	return structureFailure{v}
}

// IdentifierValidation exposes only registered source fields and reason codes.
// Raw identifiers and provider/SQL text are never accepted as details.
func IdentifierValidation(field, reason string) error {
	if field != "identifier" && field != "cnpj" {
		return Unavailable
	}
	switch reason {
	case "INVALID_CPF", "INVALID_CNPJ", "DUPLICATE":
	default:
		return Unavailable
	}
	return fieldFailure{field, reason}
}

func (setupFailure) Error() string { return string(OrgSetupIncomplete) }
func (setupFailure) Unwrap() error { return OrgSetupIncomplete }

// IncompleteSetup accepts source checklist keys only, never free text or
// resource identifiers. The caller cannot mutate a recorded error afterward.
func IncompleteSetup(fields []string) error {
	if len(fields) == 0 || len(fields) > 5 {
		return Unavailable
	}
	seen := map[string]bool{}
	for _, field := range fields {
		switch field {
		case "name", "time_zone", "active_unit", "active_owner", "terms":
		default:
			return Unavailable
		}
		if seen[field] {
			return Unavailable
		}
		seen[field] = true
	}
	return setupFailure{append([]string(nil), fields...)}
}

func (e permissionFailure) Error() string { return string(Forbidden) }
func (e permissionFailure) Unwrap() error { return Forbidden }

// MissingPermission accepts a canonical source key, never request data. AUTH
// supplies only the registered key carried by a bounded permission denial.
func MissingPermission(key string) error {
	if len(key) > 128 || !permissionPattern.MatchString(key) {
		return Unavailable
	}
	return permissionFailure{key: key}
}

// Registered returns the bare registered code carried by err, without any
// wrapping text, so a module can keep a refusal's status but not its detail.
func Registered(err error) (Code, bool) {
	var reported Code
	if errors.As(err, &reported) {
		if _, known := statuses[reported]; known {
			return reported, true
		}
	}
	return "", false
}

// WriteError emits registered codes and static text. Raw provider errors stay private.
func WriteError(w http.ResponseWriter, r *http.Request, err error) {
	code := Unavailable
	if reported, ok := Registered(err); ok {
		code = reported
	}
	recordCode(r, code)
	var limited *RateLimitError
	if code == RateLimited && errors.As(err, &limited) && limited != nil && limited.RetryAfter > 0 {
		seconds := limited.RetryAfter / time.Second
		if limited.RetryAfter%time.Second != 0 {
			seconds++
		}
		w.Header().Set("Retry-After", strconv.FormatInt(int64(seconds), 10))
	}
	w.Header().Del("ETag")
	var details []httpapi.Detail
	var denied permissionFailure
	if code == Forbidden && errors.As(err, &denied) {
		details = []httpapi.Detail{{Field: "permission", Code: denied.key}}
	}
	var setup setupFailure
	if code == OrgSetupIncomplete && errors.As(err, &setup) {
		for _, field := range setup.fields {
			details = append(details, httpapi.Detail{Field: field, Code: "REQUIRED"})
		}
	}
	var field fieldFailure
	if code == ValidationFailed && errors.As(err, &field) {
		details = []httpapi.Detail{{Field: field.field, Code: field.reason}}
	}
	var missing missingFieldsFailure
	if code == ValidationFailed && errors.As(err, &missing) {
		for _, field := range missing.fields {
			details = append(details, httpapi.Detail{Field: field, Code: "REQUIRED"})
		}
	}
	var openOrg organizationOpenOperations
	if code == OrgHasOpenOperations && errors.As(err, &openOrg) {
		if openOrg.trips > 0 {
			details = append(details, httpapi.Detail{Field: "trips", Code: "IN_USE", Count: strconv.FormatInt(openOrg.trips, 10)})
		}
		if openOrg.agreements > 0 {
			details = append(details, httpapi.Detail{Field: "agreements", Code: "IN_USE", Count: strconv.FormatInt(openOrg.agreements, 10)})
		}
		if openOrg.fiscalRenews {
			details = append(details, httpapi.Detail{Field: "fiscal_subscription", Code: "IN_USE"})
		}
	}
	var open assetOpenOperationsFailure
	if code == AssetHasOpenOperations && errors.As(err, &open) {
		for _, kind := range open.kinds {
			details = append(details, httpapi.Detail{Field: "open_operations", Code: kind})
		}
	}
	var window reservationConflictFailure
	if code == ReservationConflict && errors.As(err, &window) {
		details = append(details, httpapi.Detail{Field: "conflict_window", Code: "STARTS_AT", Instant: window.from})
		if window.to != "" {
			details = append(details, httpapi.Detail{Field: "conflict_window", Code: "ENDS_AT", Instant: window.to})
		}
	}
	var budget budgetFailure
	if code == BudgetExceeded && errors.As(err, &budget) {
		details = []httpapi.Detail{budget.detail}
	}
	var structure structureFailure
	if code == StructureInUse && errors.As(err, &structure) {
		counts := structure.counts
		for _, category := range []struct {
			field string
			count int64
		}{{"active_assets", counts.Assets}, {"active_employees", counts.Employees}, {"open_budgets", counts.Budgets}, {"open_operations", counts.Operations}} {
			details = append(details, httpapi.Detail{Field: category.field, Code: "IN_USE", Count: strconv.FormatInt(category.count, 10)})
		}
	}
	httpapi.WriteError(w, r, statuses[code], string(code), "Organization request unavailable or refused", details)
}
