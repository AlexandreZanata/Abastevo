package http

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/jackc/pgx/v5"

	adminhttp "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/admin/adapters/http"
	adminapp "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/admin/application"
	admindomain "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/admin/domain"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/helpdesk/adapters"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/helpdesk/application"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/helpdesk/domain"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/platform/httpapi"
)

// Audit actions of the support routes (B-BR-BO-55). The record and the stored
// command result carry identifiers and states, never the message text.
const (
	actionReply   = "admin.helpdesk.reply"
	actionResolve = "admin.helpdesk.resolve"
	actionClose   = "admin.helpdesk.close"
	actionFile    = "admin.helpdesk.file"

	targetReport = "helpdesk_report"
	targetFile   = "helpdesk_file"
)

// SupportStore is what the support routes need of the store. The methods that
// take a transaction run inside the audited one.
type SupportStore interface {
	Queue(ctx context.Context, status domain.Status, after *application.Position, limit int) ([]application.Report, error)
	SupportReport(ctx context.Context, reportID string) (application.Report, error)
	Answer(ctx context.Context, tx pgx.Tx, a adapters.SupportAnswer, notify func(context.Context, pgx.Tx, adapters.ReplyNotice) error) (domain.Status, error)
	Decide(ctx context.Context, tx pgx.Tx, reportID string, event domain.Event, now time.Time) (domain.Status, error)
	AttachedFile(ctx context.Context, tx pgx.Tx, fileID string) (application.StoredFile, error)
}

// Admin mounts the support routes. Register them behind the middleware of the
// administration, which checks the session and the permission of each route.
type Admin struct {
	Admin   *adminhttp.Handler
	Store   SupportStore
	Service *application.Service
	// Notify records the owner's notice in the reply's transaction
	// (B-BR-HELP-07).
	Notify       func(ctx context.Context, tx pgx.Tx, notice adapters.ReplyNotice) error
	CursorSecret []byte

	downloads places
}

// NewAdmin gives the administration its own download places.
func NewAdmin(surface *adminhttp.Handler, store SupportStore, service *application.Service,
	notify func(context.Context, pgx.Tx, adapters.ReplyNotice) error, cursorSecret []byte) *Admin {
	return &Admin{
		Admin: surface, Store: store, Service: service, Notify: notify, CursorSecret: cursorSecret,
		downloads: newPlaces(adminDownloads),
	}
}

// RegisterRoutes mounts the routes on r.
func (a *Admin) RegisterRoutes(r chi.Router) {
	r.Get("/v1/admin/helpdesk/reports", a.available(a.queue))
	r.Get("/v1/admin/helpdesk/reports/{id}", a.available(a.report))
	r.Post("/v1/admin/helpdesk/reports/{id}/reply", a.available(a.reply))
	r.Post("/v1/admin/helpdesk/reports/{id}/resolve", a.available(a.decide(actionResolve, domain.SupportResolved)))
	r.Post("/v1/admin/helpdesk/reports/{id}/close", a.available(a.decide(actionClose, domain.SupportClosed)))
	r.Post("/v1/admin/helpdesk/files/{id}/open", a.available(a.openFile))
	r.Get("/v1/admin/helpdesk/files/{id}/content", a.available(a.content))
}

func (a *Admin) available(next http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if !a.Service.Available() {
			closed(w, r)
			return
		}
		next(w, r)
	}
}

// closed answers while the helpdesk is switched off or every download place is
// taken. Neither is a failure, so it writes nothing to the log.
func closed(w http.ResponseWriter, r *http.Request) {
	httpapi.NoteExpected(r.Context())
	adminhttp.WriteError(w, r, http.StatusServiceUnavailable, "helpdesk.unavailable")
}

// refuse answers in the shape of the administration.
func refuse(w http.ResponseWriter, r *http.Request, err error) {
	status, code := refusal(err)
	if status == http.StatusServiceUnavailable {
		httpapi.NoteFailure(r.Context(), err)
	}
	adminhttp.WriteError(w, r, status, "helpdesk."+code)
}

// actor names who acts, as the audit and the messages keep it.
func actor(ctx context.Context) string {
	session, ok := adminhttp.SessionFromContext(ctx)
	if !ok {
		return ""
	}
	if session.Owner() {
		return "owner"
	}
	return "member:" + session.MemberID
}

type adminSummaryJSON struct {
	ID            string  `json:"id"`
	Number        int64   `json:"number"`
	Category      string  `json:"category"`
	Subject       string  `json:"subject"`
	Status        string  `json:"status"`
	PublicName    *string `json:"public_name"`
	MessageCount  int     `json:"message_count"`
	CreatedAt     string  `json:"created_at"`
	LastMessageAt string  `json:"last_message_at"`
}

// adminQueueItemJSON is one row of the queue, with its last message and since
// when it is in its state, which orders the queue (B-BR-BO-53).
type adminQueueItemJSON struct {
	adminSummaryJSON
	lastMessageJSON
	WaitingSince string `json:"waiting_since"`
}

func adminSummary(r application.Report) adminSummaryJSON {
	return adminSummaryJSON{
		ID: r.ID, Number: r.Number, Category: string(r.Category), Subject: r.Subject, Status: string(r.Status),
		PublicName: nameOrNil(r.PublicName), MessageCount: r.MessageCount,
		CreatedAt: stamp(r.CreatedAt), LastMessageAt: stamp(r.LastMessageAt),
	}
}

type adminMessageJSON struct {
	messageJSON
	Actor string `json:"actor"`
}

type adminReportJSON struct {
	adminSummaryJSON
	AppVersion  string             `json:"app_version"`
	OSVersion   string             `json:"os_version"`
	DeviceModel string             `json:"device_model"`
	ClosedAt    *string            `json:"closed_at"`
	Messages    []adminMessageJSON `json:"messages"`
	Allowed     []string           `json:"allowed"`
}

func (a *Admin) queue(w http.ResponseWriter, r *http.Request) {
	query := r.URL.Query()
	status := domain.Status(query.Get("status"))
	if status == "" {
		status = domain.WaitingSupport
	}
	limit, err := httpapi.ParseLimit(query.Get("limit"))
	switch status {
	case domain.WaitingSupport, domain.WaitingUser, domain.Resolved, domain.Closed:
	default:
		err = application.ErrInvalid
	}
	filter := httpapi.FilterHash("helpdesk-queue-v1", string(status))
	var after *application.Position
	if cursor := query.Get("cursor"); err == nil && cursor != "" {
		var ok bool
		if after, ok = open(a.CursorSecret, cursor, filter); !ok {
			err = application.ErrInvalid
		}
	}
	if err != nil {
		refuse(w, r, application.ErrInvalid)
		return
	}
	reports, err := a.Store.Queue(r.Context(), status, after, limit+1)
	if err != nil {
		refuse(w, r, err)
		return
	}
	answer := struct {
		Items      []adminQueueItemJSON `json:"items"`
		NextCursor string               `json:"next_cursor"`
	}{Items: []adminQueueItemJSON{}}
	if len(reports) > limit {
		reports = reports[:limit]
		last := reports[limit-1]
		answer.NextCursor = seal(a.CursorSecret, filter, application.Position{At: last.WaitingSince, ID: last.ID})
	}
	for _, item := range reports {
		answer.Items = append(answer.Items, adminQueueItemJSON{
			adminSummaryJSON: adminSummary(item), lastMessageJSON: lastMessage(item), WaitingSince: stamp(item.WaitingSince),
		})
	}
	adminhttp.WriteJSON(w, http.StatusOK, answer)
}

// allowed lists what this person can do with the report now.
func allowed(ctx context.Context, status domain.Status) []string {
	out := []string{}
	session, ok := adminhttp.SessionFromContext(ctx)
	if !ok || !session.Allows(admindomain.HelpdeskReply) {
		return out
	}
	for _, action := range []struct {
		name  string
		event domain.Event
	}{{"reply", domain.SupportReplied}, {"resolve", domain.SupportResolved}, {"close", domain.SupportClosed}} {
		if _, err := domain.Next(status, action.event); err == nil {
			out = append(out, action.name)
		}
	}
	return out
}

func (a *Admin) report(w http.ResponseWriter, r *http.Request) {
	id, ok := application.UUID(chi.URLParam(r, "id"))
	if !ok {
		refuse(w, r, application.ErrNotFound)
		return
	}
	got, err := a.Store.SupportReport(r.Context(), id)
	if err != nil {
		refuse(w, r, err)
		return
	}
	answer := adminReportJSON{
		adminSummaryJSON: adminSummary(got), AppVersion: got.AppVersion, OSVersion: got.OSVersion,
		DeviceModel: got.DeviceModel, ClosedAt: stampOrNil(got.ClosedAt), Messages: []adminMessageJSON{},
		Allowed: allowed(r.Context(), got.Status),
	}
	for _, m := range got.Messages {
		answer.Messages = append(answer.Messages, adminMessageJSON{messageJSON: message(m, file), Actor: m.Actor})
	}
	adminhttp.WriteJSON(w, http.StatusOK, answer)
}

// command runs one audited change of a report and answers its new state.
func (a *Admin) command(w http.ResponseWriter, r *http.Request, m adminapp.Mutation,
	change func(ctx context.Context, tx pgx.Tx, reportID string) (domain.Status, error)) {
	id, ok := application.UUID(m.TargetID)
	if !ok {
		refuse(w, r, application.ErrNotFound)
		return
	}
	result, err := a.Admin.Service.Store.Mutate(r.Context(), m, func(ctx context.Context, tx pgx.Tx) (adminapp.MutationResult, []adminapp.AuditEvent, error) {
		status, err := change(ctx, tx, id)
		if err != nil {
			return adminapp.MutationResult{}, nil, err
		}
		body, err := json.Marshal(map[string]any{"id": id, "status": status})
		if err != nil {
			return adminapp.MutationResult{}, nil, err
		}
		return adminapp.MutationResult{Status: http.StatusOK, Body: body}, []adminapp.AuditEvent{{
			Action: m.Action, TargetType: m.TargetType, TargetID: id, Reason: m.Reason, After: body,
		}}, nil
	})
	a.finish(w, r, result, err)
}

func (a *Admin) finish(w http.ResponseWriter, r *http.Request, result adminapp.MutationResult, err error) {
	if errors.Is(err, application.ErrNotFound) || errors.Is(err, application.ErrConflict) {
		refuse(w, r, err)
		return
	}
	a.Admin.FinishMutation(w, r, result, err, false)
}

func (a *Admin) reply(w http.ResponseWriter, r *http.Request) {
	var dto struct {
		Reason  string `json:"reason"`
		Body    string `json:"body"`
		Resolve *bool  `json:"resolve"`
	}
	m, ok := a.Admin.Command(w, r, actionReply, targetReport, &dto, func() string { return dto.Reason })
	if !ok {
		return
	}
	body, err := domain.CleanBody(dto.Body)
	if err != nil || dto.Resolve == nil {
		refuse(w, r, application.ErrInvalid)
		return
	}
	messageID, err := a.Service.NewID()
	if err != nil {
		refuse(w, r, err)
		return
	}
	token, err := a.Service.NewID()
	if err != nil {
		refuse(w, r, err)
		return
	}
	a.command(w, r, m, func(ctx context.Context, tx pgx.Tx, reportID string) (domain.Status, error) {
		return a.Store.Answer(ctx, tx, adapters.SupportAnswer{
			ReportID: reportID, MessageID: messageID, Token: token, Actor: actor(ctx), Body: body,
			Resolve: *dto.Resolve, Now: time.Now(),
		}, a.Notify)
	})
}

func (a *Admin) decide(action string, event domain.Event) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		var dto struct {
			Reason string `json:"reason"`
		}
		m, ok := a.Admin.Command(w, r, action, targetReport, &dto, func() string { return dto.Reason })
		if !ok {
			return
		}
		a.command(w, r, m, func(ctx context.Context, tx pgx.Tx, reportID string) (domain.Status, error) {
			return a.Store.Decide(ctx, tx, reportID, event, time.Now())
		})
	}
}

// openFile audits the opening before any address exists (B-BR-HELP-04). The
// stored result holds no address, so a replay gives none.
func (a *Admin) openFile(w http.ResponseWriter, r *http.Request) {
	var dto struct {
		Reason string `json:"reason"`
	}
	m, ok := a.Admin.Command(w, r, actionFile, targetFile, &dto, func() string { return dto.Reason })
	if !ok {
		return
	}
	id, ok := application.UUID(m.TargetID)
	if !ok {
		refuse(w, r, application.ErrNotFound)
		return
	}
	result, err := a.Admin.Service.Store.Mutate(r.Context(), m, func(ctx context.Context, tx pgx.Tx) (adminapp.MutationResult, []adminapp.AuditEvent, error) {
		file, err := a.Store.AttachedFile(ctx, tx, id)
		if err != nil {
			return adminapp.MutationResult{}, nil, err
		}
		opened, err := json.Marshal(map[string]any{"file_id": id, "report_id": file.ReportID})
		if err != nil {
			return adminapp.MutationResult{}, nil, err
		}
		return adminapp.MutationResult{Status: http.StatusOK, Body: opened}, []adminapp.AuditEvent{{
			Action: m.Action, TargetType: m.TargetType, TargetID: id, Reason: m.Reason, After: opened,
		}}, nil
	})
	if err != nil || result.Status != http.StatusOK {
		a.finish(w, r, result, err)
		return
	}
	if result.Replayed {
		// A repeated key wrote no audit record, so it gives no address.
		a.Admin.FinishMutation(w, r, result, admindomain.ErrConflict, false)
		return
	}
	link := a.Service.AdminLink(id, actor(r.Context()))
	adminhttp.WriteJSON(w, http.StatusOK, linkJSON{URL: link.URL, ExpiresAt: stamp(link.ExpiresAt)})
}

func (a *Admin) content(w http.ResponseWriter, r *http.Request) {
	id, ok := application.UUID(chi.URLParam(r, "id"))
	if !ok {
		refuse(w, r, application.ErrNotFound)
		return
	}
	release, ok := a.downloads.take(r.Context())
	if !ok {
		retryAfter(w, placeWait)
		closed(w, r)
		return
	}
	defer release()
	query := r.URL.Query()
	content, err := a.Service.AdminContent(r.Context(), id, actor(r.Context()), query.Get("expires"), query.Get("token"))
	if err != nil {
		refuse(w, r, err)
		return
	}
	send(w, r, a.Service, content, func(w http.ResponseWriter, r *http.Request, err error) { refuse(w, r, err) })
}
