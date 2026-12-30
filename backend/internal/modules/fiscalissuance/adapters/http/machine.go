package http

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	app "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/fiscalissuance/application"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/fiscalissuance/domain/client"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/fiscalissuance/domain/site"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/kernel"
	audit "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/orgaudit/domain"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/platform/httpapi"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/platform/orgapi"
	"github.com/go-chi/chi/v5"
)

// RegisterMachine deliberately bypasses cookie authentication. Each route
// requires a separate proof, even when the caller has a company session.
func RegisterMachine(r chi.Router, service app.ClientWorkspace, g orgapi.Gateway) error {
	if service == nil || !g.Enabled || !strings.HasPrefix(g.Origin, "https://") || len(g.CursorSecret) < 32 {
		return app.ErrUnavailable
	}
	for _, action := range []string{"overview/read", "report/read", stockPath, stockReadPath, client.StatusAction, "entries/post", "drafts/create", "cash/read", movementsPath, "cash/history", "cash/record", "cash/terms", "cash/schedule", "cash/agenda"} {
		r.Post("/v1/fiscal/organizations/{org_id}/"+action, func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set("Cache-Control", "private, no-store")
			w.Header().Set("Content-Type", "application/json")
			req, err := parseMachine(r, g.Origin, action)
			if err != nil {
				machineError(w, err)
				return
			}
			result, err := service.Execute(r.Context(), req, func(ctx context.Context, ops app.Operations, p app.Principal) ([]byte, error) {
				value, e := invoke(ctx, ops, p, req, g.CursorSecret)
				if e != nil {
					return nil, e
				}
				return json.Marshal(value)
			})
			if err != nil {
				machineError(w, err)
				return
			}
			meterHeaders(w, result.Usage, result.KeyEnd)
			w.WriteHeader(http.StatusOK)
			_, _ = w.Write(result.JSON)
		})
	}
	return nil
}

func parseMachine(r *http.Request, origin, action string) (app.SignedRequest, error) {
	req := app.SignedRequest{Origin: origin, Action: action}
	org, err := kernel.ParseOrgID(chi.URLParam(r, "org_id"))
	if err != nil {
		return req, orgapi.Malformed
	}
	req.Scope, err = kernel.NewOrgScope(org)
	if err != nil || r.URL.Path != req.Path() || r.URL.RawPath != "" || r.URL.RawQuery != "" || r.URL.ForceQuery || r.URL.Fragment != "" || "https://"+r.Host != origin {
		return req, orgapi.Malformed
	}
	for _, name := range []string{"Cookie", "Origin", "Content-Encoding", "X-HTTP-Method-Override"} {
		if len(r.Header.Values(name)) != 0 {
			return req, orgapi.Malformed
		}
	}
	if len(r.Header.Values("Content-Type")) != 1 || r.Header.Get("Content-Type") != "application/json" {
		return req, orgapi.Malformed
	}
	proof, ok := client.Parse(r.Header.Get("Authorization"))
	if !ok || len(r.Header.Values("Authorization")) != 1 {
		return req, app.ErrUnauthorized
	}
	req.Proof = proof
	req.Body, err = httpapi.ReadBody(r, client.MaxBody)
	if err != nil || !utf8.Valid(req.Body) || !json.Valid(req.Body) {
		return req, orgapi.Malformed
	}
	return req, nil
}

func meterHeaders(w http.ResponseWriter, u app.Usage, keyEnd int64) {
	w.Header().Set("X-Fiscal-Limit", strconv.FormatInt(u.Limit, 10))
	w.Header().Set("X-Fiscal-Used", strconv.FormatInt(u.Used, 10))
	w.Header().Set("X-Fiscal-Term-End", strconv.FormatInt(u.TermEnd, 10))
	w.Header().Set("X-Fiscal-Key-End", strconv.FormatInt(keyEnd, 10))
}

func machineError(w http.ResponseWriter, err error) {
	var quota app.QuotaRefusal
	status, code := 503, "UNAVAILABLE"
	switch {
	case errors.Is(err, app.ErrUnauthorized):
		status, code = 401, "UNAUTHORIZED"
	case errors.Is(err, app.ErrForbidden), errors.Is(err, site.ErrWhole):
		status, code = 403, "FORBIDDEN"
	case errors.As(err, &quota):
		status, code = 429, "QUOTA_EXCEEDED"
		meterHeaders(w, quota.Usage, quota.KeyEnd)
		w.Header().Set("Retry-After", strconv.FormatInt(quota.RetryAfter(), 10))
	case errors.Is(err, app.ErrRate):
		status, code = 429, "RATE_LIMITED"
		w.Header().Set("Retry-After", "60")
	case errors.Is(err, app.ErrBusy):
		status, code = 429, "RATE_LIMITED"
		w.Header().Set("Retry-After", strconv.Itoa(int(busyRetry/time.Second)))
	default:
		// B-BR-FIS-148. Portal states stay private behind one FORBIDDEN.
		reported, _ := orgapi.Registered(mapped(err, ""))
		switch reported {
		case orgapi.Malformed:
			status, code = 400, string(reported)
		case orgapi.NotFound:
			status, code = 404, string(reported)
		case orgapi.Conflict, orgapi.OperationReused, orgapi.PeriodLocked, orgapi.StockInsufficient, orgapi.StockChanged,
			orgapi.OpeningUnavailable, orgapi.DraftReserved, orgapi.BankReferenceInUse, orgapi.EstablishmentRequired,
			orgapi.EstablishmentDefaultRequired, orgapi.EstablishmentClosed, orgapi.EstablishmentPairRefused:
			status, code = 409, string(reported)
		case orgapi.ValidationFailed, orgapi.StockProductMismatch:
			status, code = 422, string(reported)
		case orgapi.EntitlementRequired, orgapi.OrgArchived, orgapi.OrgSuspended, orgapi.OrgSetupIncomplete:
			status, code = 403, "FORBIDDEN"
		}
	}
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(map[string]string{"code": code})
}

type machineCursor struct {
	secret []byte
	hash   string
}

func (c machineCursor) open(token string, dst any) error {
	if token == "" {
		return nil
	}
	if len(token) > 2048 {
		return orgapi.Malformed
	}
	raw, err := httpapi.Open(c.secret, token, c.hash, time.Now())
	if err != nil || json.Unmarshal([]byte(raw), dst) != nil {
		return orgapi.Malformed
	}
	return nil
}
func (c machineCursor) seal(more bool, next any) (string, error) {
	if !more {
		return "", nil
	}
	raw, err := json.Marshal(next)
	if err != nil {
		return "", app.ErrUnavailable
	}
	return httpapi.Seal(c.secret, c.hash, string(raw), time.Now()), nil
}

func invoke(ctx context.Context, ops app.Operations, p app.Principal, req app.SignedRequest, secret []byte) (any, error) {
	raw := req.Body
	cursor := func(filter string) machineCursor {
		return machineCursor{secret, httpapi.FilterHash("fiscal.machine.v1", req.Origin, req.Path(), req.Proof.Client, filter)}
	}
	valid := func(cmd orgapi.Command) bool {
		return cmd.SchemaVersion == 1 && audit.ValidID(cmd.OperationID) && cmd.Session == (orgapi.Session{})
	}
	switch req.Action {
	case "overview/read":
		var in overview
		var pos app.Position
		if httpapi.DecodeJSON(raw, &in) != nil || checkFields(raw, true, placed(in.EstablishmentID)...) != nil {
			return nil, orgapi.Malformed
		}
		c := cursor(placeFilter("", in.EstablishmentID))
		if c.open(in.Cursor, &pos) != nil {
			return nil, orgapi.Malformed
		}
		v, err := ops.Read(ctx, p, in.EstablishmentID, pos)
		if err != nil {
			return nil, err
		}
		token, err := c.seal(v.More, v.Next)
		return map[string]any{"items": v.Items, "entries": v.Entries, "drafts": v.Drafts, "more": v.More, "next_cursor": token}, err
	case client.StatusAction:
		var in operationRead
		if httpapi.DecodeJSON(raw, &in) != nil {
			return nil, orgapi.Malformed
		}
		return ops.OperationStatus(ctx, p, in.OperationID)
	case stockReadPath:
		var in stockRead
		if httpapi.DecodeJSON(raw, &in) != nil {
			return nil, orgapi.Malformed
		}
		return ops.StockRead(ctx, p, in.StockLookup)
	case stockPath:
		var in stockHistory
		if httpapi.DecodeJSON(raw, &in) != nil {
			return nil, orgapi.Malformed
		}
		c := cursor(in.filter())
		var from int64
		if c.open(in.Cursor, &from) != nil {
			return nil, orgapi.Malformed
		}
		page, err := ops.StockHistory(ctx, p, in.query(from))
		if err != nil {
			return nil, err
		}
		page.Cursor, err = c.seal(page.More, page.Next)
		return page, err
	case "report/read":
		var in report
		if httpapi.DecodeJSON(raw, &in) != nil {
			return nil, orgapi.Malformed
		}
		return ops.Report(ctx, p, app.ReportQuery(in))
	case "entries/post":
		var in posting
		if httpapi.DecodeJSON(raw, &in) != nil || !valid(in.Command) || in.Revision != nil || !machinePostingFields(raw) {
			return nil, orgapi.Malformed
		}
		replay, err := ops.Post(ctx, p, in.OperationID, in.Input)
		return receipt{in.OperationID, replay}, err
	case "drafts/create":
		var in draft
		if httpapi.DecodeJSON(raw, &in) != nil || !valid(in.Command) {
			return nil, orgapi.Malformed
		}
		keys := []string{"schema_version", "operation_id", "sale_id", "model"}
		if in.ReplacesID != "" {
			keys = append(keys, "replaces_id")
		}
		if checkFields(raw, false, keys...) != nil {
			return nil, orgapi.Malformed
		}
		replay, err := ops.PrepareDraft(ctx, p, in.OperationID, in.Prepare)
		return receipt{in.OperationID, replay}, err
	case "cash/terms":
		var in cashTerms
		if httpapi.DecodeJSON(raw, &in) != nil {
			return nil, orgapi.Malformed
		}
		return ops.Terms(ctx, p, in.EntryID)
	case "cash/schedule":
		var in cashSchedule
		if httpapi.DecodeJSON(raw, &in) != nil || !valid(in.Command) || in.Revision == nil {
			return nil, orgapi.Malformed
		}
		replay, err := ops.RecordSchedule(ctx, p, in.OperationID, *in.Revision, in.ScheduleInput)
		return receipt{in.OperationID, replay}, err
	case "cash/agenda":
		var in cashAgenda
		var pos app.AgendaPosition
		if httpapi.DecodeJSON(raw, &in) != nil {
			return nil, orgapi.Malformed
		}
		c := cursor(in.filter())
		if c.open(in.Cursor, &pos) != nil {
			return nil, orgapi.Malformed
		}
		v, err := ops.Agenda(ctx, p, in.AgendaQuery, pos)
		if err != nil {
			return nil, err
		}
		v.Cursor, err = c.seal(v.More, v.Next)
		return v, err
	case "cash/record":
		var in cashRecord
		if httpapi.DecodeJSON(raw, &in) != nil || !valid(in.Command) || in.Revision == nil || in.Kind == "ALLOCATE" || in.Kind == "WRITE_OFF" {
			return nil, orgapi.Malformed
		}
		replay, err := ops.RecordCash(ctx, p, in.OperationID, *in.Revision, in.CashInput)
		return receipt{in.OperationID, replay}, err
	case movementsPath:
		var in movementsRequest
		var pos app.CashPosition
		if httpapi.DecodeJSON(raw, &in) != nil {
			return nil, orgapi.Malformed
		}
		c := cursor(in.filter())
		if c.open(in.Cursor, &pos) != nil {
			return nil, orgapi.Malformed
		}
		v, err := ops.CashMovements(ctx, p, in.MovementFilter, pos)
		if err != nil {
			return nil, err
		}
		v.Cursor, err = c.seal(v.More, v.Next)
		return v, err
	case "cash/read":
		var in cashOverview
		var pos app.CashPosition
		if httpapi.DecodeJSON(raw, &in) != nil {
			return nil, orgapi.Malformed
		}
		c := cursor(in.filter())
		if c.open(in.Cursor, &pos) != nil {
			return nil, orgapi.Malformed
		}
		v, err := ops.CashRead(ctx, p, in.CashQuery, pos)
		if err != nil {
			return nil, err
		}
		v.Cursor, err = c.seal(v.More, v.Next)
		return v, err
	case "cash/history":
		var in cashHistory
		var pos app.CashPosition
		if httpapi.DecodeJSON(raw, &in) != nil {
			return nil, orgapi.Malformed
		}
		c := cursor(in.EntryID)
		if c.open(in.Cursor, &pos) != nil {
			return nil, orgapi.Malformed
		}
		v, err := ops.CashHistory(ctx, p, in.EntryID, pos)
		if err != nil {
			return nil, err
		}
		v.Cursor, err = c.seal(v.More, v.Next)
		return v, err
	}
	return nil, app.ErrForbidden
}

// posting also serves the web gateway. Do not let its session fields,
// even empty ones, enter the signed command vocabulary.
func machinePostingFields(raw []byte) bool {
	var fields map[string]json.RawMessage
	if json.Unmarshal(raw, &fields) != nil {
		return false
	}
	for key := range fields {
		switch key {
		case "schema_version", "operation_id", "kind", "sku", "unit", "quantity_milli", "amount_centavos", "original_id", "expected_revision", "expense_category",
			"corrects_id", "quantity_delta_milli", "value_delta_centavos", "occurred_on", "expected_acquired_quantity_milli", "expected_acquired_value_centavos", placeField, "destination_id":
		default:
			return false
		}
	}
	return true
}
