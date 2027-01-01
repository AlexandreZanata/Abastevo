// Package http serves private Fiscal beta commands via the Empresas gateway.
package http

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"slices"
	"strings"
	"time"

	company "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/companysession/adapters/http"
	app "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/fiscalissuance/application"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/fiscalissuance/domain/cash"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/fiscalissuance/domain/ledger"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/fiscalissuance/domain/site"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/kernel"
	guarded "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/orgaccess/adapters/http"
	access "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/orgaccess/application"
	permissions "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/orgaccess/domain"
	organization "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/organization/adapters/http"
	org "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/organization/application"
	audit "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/orgaudit/domain"
	billing "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/orgbilling/application"
	capability "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/orgcapability/domain"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/platform/httpapi"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/platform/orgapi"
	"github.com/go-chi/chi/v5"
)

const prefix = "/v1/orgs/{org_id}/fiscal/"

type records struct {
	policy access.Policy
	// partial also lets a unit role in. Its transaction then proves which
	// establishments that role reaches (B-BR-FIS-207).
	partial bool
}

// partial names the operations that answer for one establishment. Everything
// else in this module belongs to the whole company.
var partial = []string{"establishments/read", "overview/read", "report/read", "stock/read", "stock/history", "entries/post", "drafts/create", "drafts/review",
	"cash/read", "cash/history", "cash/movements", "cash/record", "cash/compare", "cash/reconcile", "cash/terms", "cash/schedule", "cash/agenda"}

func (r records) Resolve(_ context.Context, scope kernel.OrgScope, _ access.Subject) (permissions.ResourceFacts, error) {
	return permissions.ResourceFacts{OrgID: scope.OrgID(), ID: scope.OrgID().String(), Collection: r.partial}, nil
}

func (r records) Check(_ context.Context, scope kernel.OrgScope, subject access.Subject, policy access.Policy, facts permissions.ResourceFacts, rules []permissions.Rule) error {
	if scope.Validate() != nil || scope != subject.Scope() || facts.Validate(scope) != nil || policy != r.policy || facts.OrgID != scope.OrgID() || facts.ID != scope.OrgID().String() || facts.Collection != r.partial || len(rules) == 0 {
		return access.ErrUnavailable
	}
	return nil
}

type overview struct {
	Cursor          string `json:"cursor,omitempty"`
	EstablishmentID string `json:"establishment_id,omitempty"`
}
type report app.ReportQuery

func (v *report) UnmarshalJSON(raw []byte) error {
	var parsed app.ReportQuery
	if httpapi.DecodeJSON(raw, &parsed) != nil ||
		(checkFields(raw, false, placed(parsed.EstablishmentID, "month")...) != nil &&
			checkFields(raw, false, placed(parsed.EstablishmentID, "month", "include_expenses")...) != nil) {
		return orgapi.Malformed
	}
	*v = report(parsed)
	return nil
}

func (report) Credentials() orgapi.Session { return orgapi.Session{} }

func (overview) Credentials() orgapi.Session { return orgapi.Session{} }

func (v *overview) UnmarshalJSON(b []byte) error {
	type plain overview
	if !bytes.HasPrefix(bytes.TrimSpace(b), []byte("{")) {
		return orgapi.Malformed
	}
	if err := httpapi.DecodeJSON(b, (*plain)(v)); err != nil {
		return err
	}
	return spelled(b, placeField)
}

type posting struct {
	orgapi.Command
	app.Input
}

// Go matches JSON names without regard to case. Refuse aliases of every
// field added after the first contract.
func postingAlias(key string) bool {
	for _, name := range []string{"expense_category", "corrects_id", "quantity_delta_milli", "value_delta_centavos", "occurred_on",
		"expected_acquired_quantity_milli", "expected_acquired_value_centavos", placeField, "destination_id"} {
		if key != name && strings.EqualFold(key, name) {
			return true
		}
	}
	return false
}

// A nil pointer must mean an omitted field. Treating explicit null or
// empty product links as omission would collapse distinct request bodies
// into the same audit receipt.
func (v *posting) UnmarshalJSON(raw []byte) error {
	type plain posting
	var parsed plain
	if err := httpapi.DecodeJSON(raw, &parsed); err != nil {
		return err
	}
	var fields map[string]json.RawMessage
	if err := json.Unmarshal(raw, &fields); err != nil {
		return err
	}
	if parsed.Kind == app.Commercial {
		keys := placed(parsed.EstablishmentID, "schema_version", "operation_id", "kind", "document")
		if parsed.OccurredOn != "" {
			keys = append(keys, "occurred_on")
		}
		if checkFields(raw, false, keys...) != nil || !commercialFields(fields["document"]) {
			return orgapi.Malformed
		}
	} else if _, present := fields["document"]; present || parsed.Document != nil {
		return orgapi.Malformed
	}
	if parsed.Kind.QuantityReturn() {
		required := placed(parsed.EstablishmentID, "schema_version", "operation_id", "kind", "corrects_id", "quantity_milli", "expected_revision")
		if parsed.OccurredOn != "" {
			required = append(required, "occurred_on")
		}
		if checkFields(raw, false, required...) != nil {
			return orgapi.Malformed
		}
	}
	if parsed.Kind == ledger.Correction {
		required := []string{"schema_version", "operation_id", "kind", "corrects_id", "quantity_delta_milli", "value_delta_centavos", "expected_revision"}
		if parsed.OccurredOn != "" {
			required = append(required, "occurred_on")
		}
		if parsed.AcquiredQuantity != nil || parsed.AcquiredValue != nil {
			required = append(required, "expected_acquired_quantity_milli", "expected_acquired_value_centavos")
		}
		required = placed(parsed.EstablishmentID, required...)
		if checkFields(raw, false, required...) != nil {
			return orgapi.Malformed
		}
	}
	for key, value := range fields {
		if bytes.Equal(value, []byte("null")) || postingAlias(key) {
			return orgapi.Malformed
		}
		switch key {
		case "expense_category":
			if parsed.Kind != ledger.Expense || parsed.ExpenseCategory == "" {
				return orgapi.Malformed
			}
		case "corrects_id", "quantity_delta_milli", "value_delta_centavos", "expected_acquired_quantity_milli", "expected_acquired_value_centavos":
			if parsed.Kind != ledger.Correction && !(parsed.Kind.QuantityReturn() && key == "corrects_id") {
				return orgapi.Malformed
			}
		case "sku", "unit", "original_id", "occurred_on", placeField, "destination_id":
			if bytes.Equal(value, []byte(`""`)) {
				return orgapi.Malformed
			}
		}
	}
	*v = posting(parsed)
	return nil
}

// Nested money fields must be present even at zero. Matching JSON keys
// case-insensitively could collapse distinct bodies into a single receipt.
func commercialFields(raw []byte) bool {
	if checkFields(raw, false, "model", "external_number", "discount_centavos", "freight_centavos", "items", "payments") != nil {
		return false
	}
	var nested struct{ Items, Payments []json.RawMessage }
	if json.Unmarshal(raw, &nested) != nil {
		return false
	}
	for _, line := range nested.Items {
		if checkFields(line, false, "sku", "unit", "quantity_milli", "amount_centavos") != nil {
			return false
		}
	}
	for _, payment := range nested.Payments {
		if checkFields(payment, false, "method", "amount_centavos") != nil {
			return false
		}
	}
	return true
}

type draft struct {
	orgapi.Command
	app.Prepare
}

func (v *draft) UnmarshalJSON(raw []byte) error {
	type wire draft
	var parsed wire
	if err := httpapi.DecodeJSON(raw, &parsed); err != nil {
		return err
	}
	var fields map[string]json.RawMessage
	if err := json.Unmarshal(raw, &fields); err != nil {
		return err
	}
	for key := range fields {
		// Null and empty would otherwise share a receipt with an omission.
		if strings.EqualFold(key, "replaces_id") && (key != "replaces_id" || parsed.ReplacesID == "") {
			return orgapi.Malformed
		}
	}
	*v = draft(parsed)
	return nil
}

type checkout struct {
	orgapi.Command
	Plan string `json:"plan"`
}
type receipt struct {
	ID       string `json:"operation_id"`
	Replayed bool   `json:"replayed"`
}

func Register(r chi.Router, service app.Workspace, cookies company.Handler, gateway orgapi.Gateway, auth access.Authorization) error {
	if service == nil || auth.Structure != nil {
		return app.ErrUnavailable
	}
	router, gateway, err := organization.CompanyEntry(r, cookies, gateway)
	if err != nil {
		return err
	}
	if err := registerEstablishments(router, service, gateway, auth); err != nil {
		return err
	}
	if err := registerStock(router, service, gateway, auth); err != nil {
		return err
	}
	if err := registerProducts(router, service, gateway, auth); err != nil {
		return err
	}
	if err := registerCodes(router, service, gateway, auth); err != nil {
		return err
	}
	if err := registerParties(router, service, gateway, auth); err != nil {
		return err
	}
	if err := registerClients(router, service, gateway, auth); err != nil {
		return err
	}
	if err := registerSchedules(router, service, gateway, auth); err != nil {
		return err
	}
	if err := registerStatement(router, service, gateway, auth); err != nil {
		return err
	}
	if err := registerCash(router, service, gateway, auth); err != nil {
		return err
	}
	if err := registerJournal(router, service, gateway, auth); err != nil {
		return err
	}
	if err := register(router, "overview/read", gateway, auth, app.Policy(false), func(ctx context.Context, p app.Principal, in overview) (any, error) {
		principal := orgapi.Principal{Scope: p.Scope, MembershipID: p.Member, Actor: orgapi.Actor{AccountID: p.Actor.AccountID}}
		const route = prefix + "overview/read"
		filter := placeFilter("fiscal.v1", in.EstablishmentID)
		raw, err := gateway.OpenCursor(principal, route, filter, in.Cursor)
		if err != nil {
			return nil, orgapi.Malformed
		}
		var pos app.Position
		if raw != "" && json.Unmarshal([]byte(raw), &pos) != nil {
			return nil, orgapi.Malformed
		}
		v, err := service.Read(ctx, p, in.EstablishmentID, pos)
		if err != nil || !v.More {
			return v, err
		}
		key, err := json.Marshal(v.Next)
		if err != nil {
			return nil, app.ErrUnavailable
		}
		v.Cursor, err = gateway.SealCursor(principal, route, filter, string(key))
		return v, err
	}); err != nil {
		return err
	}
	if err := register(router, "report/read", gateway, auth, app.Policy(false), func(ctx context.Context, p app.Principal, in report) (any, error) {
		return service.Report(ctx, p, app.ReportQuery(in))
	}); err != nil {
		return err
	}
	if err := register(router, "entries/post", gateway, auth, app.Policy(true), func(ctx context.Context, p app.Principal, in posting) (any, error) {
		if in.Revision != nil {
			return nil, app.ErrInvalid
		}
		again, err := service.Post(ctx, p, in.OperationID, in.Input)
		return receipt{in.OperationID, again}, err
	}); err != nil {
		return err
	}
	if err := register(router, "drafts/review", gateway, auth, app.Policy(false), func(ctx context.Context, p app.Principal, in draftReview) (any, error) {
		return service.ReviewService(ctx, p, app.DraftReview(in))
	}); err != nil {
		return err
	}
	if err := register(router, "drafts/goods-preview", gateway, auth, app.Policy(false), func(ctx context.Context, p app.Principal, in goodsPreview) (any, error) {
		return service.PreviewGoods(ctx, p, app.GoodsPreviewRequest(in))
	}); err != nil {
		return err
	}
	if err := register(router, "drafts/preview", gateway, auth, app.Policy(false), func(ctx context.Context, p app.Principal, in draftPreview) (any, error) {
		return service.PreviewService(ctx, p, app.DPSPreviewRequest(in))
	}); err != nil {
		return err
	}
	if err := register(router, "drafts/create", gateway, auth, app.Policy(true), func(ctx context.Context, p app.Principal, in draft) (any, error) {
		if in.Revision != nil {
			return nil, app.ErrInvalid
		}
		again, err := service.PrepareDraft(ctx, p, in.OperationID, in.Prepare)
		return receipt{in.OperationID, again}, err
	}); err != nil {
		return err
	}
	return register(router, "checkout/start", gateway, auth, billing.SelectVehiclesPolicy(), func(ctx context.Context, p app.Principal, in checkout) (any, error) {
		if in.Revision != nil {
			return nil, app.ErrInvalid
		}
		url, err := service.Checkout(ctx, p, in.OperationID, in.Plan)
		return map[string]string{"url": url}, err
	})
}

func register[T orgapi.Request](router chi.Router, path string, gateway orgapi.Gateway, auth access.Authorization, policy access.Policy, run func(context.Context, app.Principal, T) (any, error)) error {
	resource := records{policy, slices.Contains(partial, path)}
	auth.Records = resource
	return guarded.Register(router, prefix+path, gateway, orgapi.Rule{Permission: string(policy.Permission), Write: policy.Effect.Write(), Fresh: policy.Fresh, RequireRevision: policy == app.CashPolicy(true) && path != reconcilePath, CompanyOnly: true, Success: http.StatusOK}, auth, policy, resource, func(ctx context.Context, p orgapi.Principal, _ access.Decision, v T) (any, error) {
		actor, err := organization.CurrentCompanyActor(ctx)
		if err != nil {
			return nil, orgapi.Unauthenticated
		}
		out, err := run(ctx, app.Principal{Scope: p.Scope, Actor: actor, Member: p.MembershipID}, v)
		return out, mapped(err, string(policy.Permission))
	})
}

// busyRetry spaces the next read after B-BR-FIS-192 refused one.
const busyRetry = 2 * time.Second

func mapped(err error, permission string) error {
	var rtc app.RTCMissing
	switch {
	case err == nil:
		return nil
	case errors.Is(err, orgapi.Malformed):
		return orgapi.Malformed
	case errors.Is(err, app.ErrBusy):
		return &orgapi.RateLimitError{RetryAfter: busyRetry}
	case errors.Is(err, app.ErrAfterToday):
		return orgapi.EntryDayValidation("occurred_on", "AFTER_TODAY")
	case errors.Is(err, app.ErrTooEarly):
		return orgapi.EntryDayValidation("occurred_on", "TOO_EARLY")
	case errors.Is(err, app.ErrPeriodLocked):
		return orgapi.PeriodLocked
	case errors.Is(err, app.ErrScenarioPeriod):
		return orgapi.GoodsPreviewValidation("issued_at", "OUTSIDE_SCENARIO_PERIOD")
	case errors.Is(err, app.ErrConsumerRequired):
		return orgapi.GoodsPreviewValidation("consumer_document", "REQUIRED_FROM_BRL_1000")
	case errors.Is(err, app.ErrConsumerDocument):
		return orgapi.GoodsPreviewValidation("consumer_document", "INVALID_DOCUMENT")
	case errors.Is(err, app.ErrPartyDiffers):
		return orgapi.PartyValidation("buyer", "DIFFERS_FROM_PARTY")
	case errors.Is(err, app.ErrPartyErased):
		return orgapi.PartyValidation("buyer", "PARTY_ERASED")
	case errors.Is(err, app.ErrPartySupplier):
		return orgapi.PartyValidation("supplier_id", "NOT_MATCHING")
	case errors.As(err, &rtc):
		return orgapi.IncompleteRTC(rtc.Fields)
	case errors.Is(err, app.ErrInvalid), errors.Is(err, ledger.ErrInvalid), errors.Is(err, cash.ErrInvalid):
		return orgapi.ValidationFailed
	// These come first because most of them are also conflicts (B-BR-FIS-148).
	case errors.Is(err, ledger.ErrInsufficientStock):
		return orgapi.StockInsufficient
	case errors.Is(err, ledger.ErrStale):
		return orgapi.StockChanged
	case errors.Is(err, app.ErrUnit):
		return orgapi.StockProductMismatch
	case errors.Is(err, app.ErrOpening):
		return orgapi.OpeningUnavailable
	case errors.Is(err, app.ErrPartyDocument):
		return orgapi.PartyDocumentTaken
	case errors.Is(err, app.ErrDraftReserved):
		return orgapi.DraftReserved
	case errors.Is(err, cash.ErrReference):
		return orgapi.BankReferenceInUse
	case errors.Is(err, site.ErrRequired):
		return orgapi.EstablishmentRequired
	case errors.Is(err, site.ErrUndecided):
		return orgapi.EstablishmentDefaultRequired
	case errors.Is(err, site.ErrClosed):
		return orgapi.EstablishmentClosed
	case errors.Is(err, site.ErrPair):
		return orgapi.EstablishmentPairRefused
	case errors.Is(err, site.ErrWhole):
		return orgapi.MissingPermission(permission)
	case errors.Is(err, app.ErrConflict), errors.Is(err, cash.ErrConflict), errors.Is(err, site.ErrDecided):
		return orgapi.Conflict
	case errors.Is(err, app.ErrMissing), errors.Is(err, site.ErrUnknown), errors.Is(err, org.ErrNotFound), errors.Is(err, access.ErrNoMembership):
		return orgapi.NotFound
	case errors.Is(err, audit.ErrReused):
		return orgapi.OperationReused
	case errors.Is(err, app.ErrLegalDenied):
		return orgapi.MissingPermission("org.legal_entity.manage")
	case errors.Is(err, app.ErrCashDenied):
		return orgapi.MissingPermission(string(app.CashPolicy(true).Permission))
	case errors.Is(err, app.ErrDocumentDenied):
		return orgapi.MissingPermission(string(app.DocumentPolicy(app.PrepareDocument).Permission))
	case errors.Is(err, permissions.ErrPermissionDenied):
		return orgapi.MissingPermission(permission)
	case errors.Is(err, access.ErrUnauthenticated), errors.Is(err, org.ErrUnauthenticated):
		return orgapi.Unauthenticated
	case errors.Is(err, access.ErrFreshAuthRequired):
		return orgapi.FreshAuthRequired
	case errors.Is(err, access.ErrOrgArchived):
		return orgapi.OrgArchived
	case errors.Is(err, access.ErrOrgSuspended):
		return orgapi.OrgSuspended
	case errors.Is(err, access.ErrSetupIncomplete):
		return orgapi.OrgSetupIncomplete
	case errors.Is(err, access.ErrEntitlementRequired), errors.Is(err, capability.ErrEntitlementRequired):
		return orgapi.EntitlementRequired
	default:
		return orgapi.Unavailable
	}
}
