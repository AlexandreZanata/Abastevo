// Package backoffice composes the admin screens that cross modules: moderation
// (B-BR-BO-20..23), station requests (B-BR-BO-30..37), the company list
// (B-BR-EMP-686..689), the public-name reset (B-BR-BO-45..49), the review of
// coin visits (B-BR-COIN-11, -13), the state of the data sources
// (B-BR-HEALTH-10) and the pending counts.
// Permissions, sessions and audit belong to the admin module.
package backoffice

import (
	"context"
	"encoding/hex"
	"net/http"
	"strings"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/jackc/pgx/v5/pgxpool"

	views "github.com/AlexandreZanata/brazil-fuel-prices/backend/db/queries/backoffice"
	adminhttp "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/admin/adapters/http"
	adminapp "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/admin/application"
	admindomain "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/admin/domain"
	coinsapp "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/coins/application"
	helpdeskpg "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/helpdesk/adapters"
)

// Suite serves the cross-module admin screens.
type Suite struct {
	Pool         *pgxpool.Pool
	Admin        *adminhttp.Handler
	CursorSecret []byte
	// Documents is absent without object storage: openings answer 503.
	Documents DocumentBytes
	// Companies mounts the company list together with Abastevo Empresas.
	Companies bool
	// Coins decides visits; without it the coin routes do not exist.
	Coins *coinsapp.Service
	// CoinPhotos is absent without object storage: openings answer 503.
	CoinPhotos CoinPhotos
}

// RegisterRoutes mounts the screens behind the admin middleware.
func (s Suite) RegisterRoutes(router chi.Router) {
	router.Group(func(r chi.Router) {
		r.Use(s.Admin.AdminMiddleware()...)
		s.registerModeration(r)
		s.registerNames(r)
		s.registerStations(r)
		s.registerSources(r)
		s.registerModules(r)
		if s.Companies {
			s.registerCompanies(r)
		}
		if s.Coins != nil {
			s.registerCoins(r)
		}
	})
}

// Pending lists the counts of the start screen, each behind its power.
func (s Suite) Pending() []adminhttp.PendingWork {
	q := views.New(s.Pool)
	return []adminhttp.PendingWork{
		{Area: "moderation", Need: admindomain.ModerationRead, Count: s.openCases},
		{Area: "helpdesk", Need: admindomain.HelpdeskRead, Count: count(helpdeskpg.Store{Pool: s.Pool}.WaitingCount)},
		{Area: "station-claims", Need: admindomain.ClaimsRead, Count: count(q.CountReadyStationClaims)},
		{Area: "contributors", Need: admindomain.ContributorsRead, Count: count(q.CountPendingContributors)},
		{Area: "forum-comments", Need: admindomain.ForumComments, Count: count(q.CountPendingForumComments)},
		{Area: "forum-topics", Need: admindomain.ForumPublish, Count: count(q.CountPendingForumTopics)},
		{Area: "forum-agenda", Need: admindomain.ForumRead, Count: count(q.CountForumAgendaProblems)},
		{Area: "pilots", Need: admindomain.CompaniesRead, Count: count(q.CountWaitingPilots)},
		{Area: "coin-reviews", Need: admindomain.CoinsReview, Count: count(q.CountWaitingCoinReviews), Due: count(dueCoinReviews(q))},
		{Area: "sources", Need: admindomain.SourcesRead, Count: s.sourcesThatNeedAPerson},
	}
}

func count[N int32 | int64](query func(context.Context) (N, error)) func(context.Context) (int, error) {
	return func(ctx context.Context) (int, error) {
		n, err := query(ctx)
		return int(n), err
	}
}

func (s Suite) openCases(ctx context.Context) (int, error) {
	rows, err := views.New(s.Pool).CountOpenCases(ctx)
	total := 0
	for _, row := range rows {
		total += int(row.Open)
	}
	return total, err
}

// actor names who decided in the records of other modules. The audit of the
// admin module links the same session.
func actor(session adminapp.Session) string {
	if session.Owner() {
		return "owner"
	}
	return "member:" + session.MemberID
}

func uid(raw string) pgtype.UUID {
	var id pgtype.UUID
	if admindomain.ValidUUID(raw) {
		_ = id.Scan(raw)
	}
	return id
}

func idText(id pgtype.UUID) string {
	if !id.Valid {
		return ""
	}
	raw := hex.EncodeToString(id.Bytes[:])
	return strings.Join([]string{raw[:8], raw[8:12], raw[12:16], raw[16:20], raw[20:]}, "-")
}

func timeOrNil(at pgtype.Timestamptz) *time.Time {
	if !at.Valid {
		return nil
	}
	utc := at.Time.UTC()
	return &utc
}

func unavailable(w http.ResponseWriter, r *http.Request) {
	adminhttp.WriteError(w, r, http.StatusServiceUnavailable, "admin.unavailable")
}

func invalid(w http.ResponseWriter, r *http.Request) {
	adminhttp.WriteError(w, r, http.StatusBadRequest, "admin.invalid")
}
