package backoffice

import (
	"context"
	"errors"
	"net/http"
	"slices"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/go-chi/chi/v5"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
	"golang.org/x/text/unicode/norm"

	views "github.com/AlexandreZanata/brazil-fuel-prices/backend/db/queries/backoffice"
	adminhttp "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/admin/adapters/http"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/platform/httpapi"
)

const (
	// companyStep is how many places of the index one query reads.
	companyStep = 50
	// companyReach bounds how many companies one request opens (B-BR-EMP-687).
	companyReach = 200
	// maxCompanyName is the longest declared name.
	maxCompanyName = 120
)

var companyStates = []string{"PENDING_SETUP", "ACTIVE", "SUSPENDED", "ARCHIVED", "CLOSED"}

// companyView is everything the panel learns about a company (B-BR-EMP-686).
type companyView struct {
	ID               string    `json:"organization_id"`
	Name             string    `json:"name"`
	State            string    `json:"state"`
	SuspensionReason string    `json:"suspension_reason"`
	DataMode         string    `json:"data_mode"`
	AwaitingApproval bool      `json:"awaiting_approval"`
	Revision         int64     `json:"revision"`
	CreatedAt        time.Time `json:"created_at"`
	ActiveMembers    int64     `json:"active_members"`
	AssetsInUse      int64     `json:"assets_in_use"`
}

type companyFilter struct {
	state, name string
	limit       int
}

type companyPlace struct {
	at pgtype.Timestamptz
	id pgtype.UUID
}

func (s Suite) registerCompanies(r chi.Router) {
	r.Get("/v1/admin/organizations", s.listCompanies)
}

func (s Suite) listCompanies(w http.ResponseWriter, r *http.Request) {
	params := r.URL.Query()
	state, name := params.Get("state"), params.Get("name")
	limit, err := httpapi.ParseLimit(params.Get("limit"))
	if err != nil || state != "" && !slices.Contains(companyStates, state) || !validCompanyText(name) {
		invalid(w, r)
		return
	}
	filter := companyFilter{state: state, name: foldName(name), limit: limit}
	hash := httpapi.FilterHash("admin-companies-v1", filter.state, filter.name)
	at, id, ok := s.position(params.Get("cursor"), hash, time.Now().Add(time.Hour))
	if !ok {
		invalid(w, r)
		return
	}
	items, last, err := s.companies(r.Context(), filter, companyPlace{pgtype.Timestamptz{Time: at, Valid: true}, id})
	if err != nil {
		failed(w, r, err)
		return
	}
	next := ""
	if last != nil {
		next = s.nextPosition(hash, last.at, last.id)
	}
	adminhttp.WriteJSON(w, http.StatusOK, map[string]any{"items": items, "next_cursor": next})
}

// companies walks the index and opens each company in its own scope. The last
// place is set only when the index has at least one more company. One snapshot
// serves the whole page, so the state of the index is the state of the root.
func (s Suite) companies(ctx context.Context, filter companyFilter, from companyPlace) ([]companyView, *companyPlace, error) {
	items := []companyView{}
	var next *companyPlace
	err := pgx.BeginTxFunc(ctx, s.Pool, pgx.TxOptions{IsoLevel: pgx.RepeatableRead, AccessMode: pgx.ReadOnly}, func(tx pgx.Tx) error {
		q := views.New(tx)
		for opened := 0; ; {
			rows, err := companyPage(ctx, q, filter.state, from)
			if err != nil {
				return err
			}
			for _, row := range rows {
				if len(items) == filter.limit || opened == companyReach {
					next = &from
					return nil
				}
				item, found, err := openCompany(ctx, tx, q, row, filter.name)
				if err != nil {
					return err
				}
				if found {
					items = append(items, item)
				}
				from = companyPlace{row.RequestedAt, row.OrgID}
				opened++
			}
			if len(rows) < companyStep {
				return nil
			}
		}
	})
	if err != nil {
		return nil, nil, err
	}
	return items, next, nil
}

func companyPage(ctx context.Context, q *views.Queries, state string, from companyPlace) ([]views.OrgPlatformIndex, error) {
	if state == "" {
		return q.Companies(ctx, views.CompaniesParams{BeforeAt: from.at, BeforeID: from.id, PageLimit: companyStep})
	}
	return q.CompaniesInState(ctx, views.CompaniesInStateParams{State: state, BeforeAt: from.at, BeforeID: from.id, PageLimit: companyStep})
}

// openCompany reads one company inside its own row security scope, which ends
// with the transaction (B-BR-EMP-689). A company of the index that its own
// scope does not show is a failure, never a silent gap.
func openCompany(ctx context.Context, tx pgx.Tx, q *views.Queries, row views.OrgPlatformIndex, name string) (companyView, bool, error) {
	id := idText(row.OrgID)
	if _, err := tx.Exec(ctx, `SELECT set_config('anpfuel.org_id',$1,true)`, id); err != nil {
		return companyView{}, false, err
	}
	root, err := q.Company(ctx, row.OrgID)
	if errors.Is(err, pgx.ErrNoRows) {
		return companyView{}, false, causeCompany
	}
	if err != nil {
		return companyView{}, false, err
	}
	if !strings.Contains(foldName(root.DisplayName), name) {
		return companyView{}, false, nil
	}
	size, err := q.CompanySize(ctx, row.OrgID)
	if err != nil {
		return companyView{}, false, err
	}
	mode := "SYNTHETIC"
	if row.Pilot {
		mode = "PILOT"
	}
	return companyView{
		ID: id, Name: root.DisplayName, State: row.State, SuspensionReason: root.SuspensionReason, DataMode: mode,
		AwaitingApproval: row.Pilot && !row.Approved && row.State == "PENDING_SETUP",
		Revision:         root.Revision, CreatedAt: root.CreatedAt.Time.UTC(), ActiveMembers: size.ActiveMembers, AssetsInUse: size.AssetsInUse,
	}, true, nil
}

func validCompanyText(raw string) bool {
	return utf8.ValidString(raw) && utf8.RuneCountInString(raw) <= maxCompanyName && !strings.ContainsFunc(raw, unicode.IsControl)
}

// foldName makes names comparable without case, accents or repeated spaces.
func foldName(raw string) string {
	var folded strings.Builder
	for _, r := range norm.NFD.String(raw) {
		if !unicode.Is(unicode.Mn, r) {
			folded.WriteRune(unicode.ToLower(r))
		}
	}
	return strings.Join(strings.Fields(folded.String()), " ")
}
