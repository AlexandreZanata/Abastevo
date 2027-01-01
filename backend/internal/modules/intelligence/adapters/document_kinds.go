package adapters

import (
	"context"
	"errors"
	"strings"
	"unicode"
	"unicode/utf8"

	q "github.com/AlexandreZanata/brazil-fuel-prices/backend/db/queries/intelligence"
	app "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/intelligence/application"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/kernel"
	"github.com/jackc/pgx/v5"
)

// The company names the documents it chooses to track. Legacy registrations
// retain their original kind and warning window until the company opts in.
func documentKind(raw string) bool {
	return raw != "" && raw == strings.TrimSpace(raw) && utf8.RuneCountInString(raw) <= 64 && !strings.ContainsFunc(raw, unicode.IsControl)
}

func (s *Store) DocumentKinds(ctx context.Context, scope kernel.OrgScope, actor app.Actor, member string) ([]app.DocumentKind, error) {
	org := scope.OrgID().String()
	return withOrgReadTx(ctx, s, scope, actor, member, org, app.PlanPolicy(false), false, func(tx pgx.Tx) ([]app.DocumentKind, error) {
		rows, err := q.New(tx).DocumentKinds(ctx, org)
		if err != nil {
			return nil, err
		}
		out := make([]app.DocumentKind, 0, len(rows))
		for _, row := range rows {
			out = append(out, app.DocumentKind{Kind: row.ItemKind, LeadDays: int(row.LeadDays), Enabled: row.Enabled, Blocking: row.Blocking, Revision: row.Revision})
		}
		return out, nil
	})
}

func changeDocumentKind(ctx context.Context, tx pgx.Tx, org string, in app.SavePlanInput) (map[string]any, error) {
	if !documentKind(in.ItemKind) || in.SubjectID != "" || in.PlanID != "" || in.OccurrenceID != "" || in.ComplianceItemID != "" {
		return nil, app.ErrInvalid
	}
	db := q.New(tx)
	current, err := db.DocumentKindChoice(ctx, q.DocumentKindChoiceParams{OrgID: org, ItemKind: in.ItemKind})
	if err != nil && !errors.Is(err, pgx.ErrNoRows) {
		return nil, err
	}
	if current.Revision != in.KindRevision {
		return nil, app.ErrConflict
	}
	enabled := in.Action == "CONFIGURE_DOCUMENT_KIND"
	days := in.LeadDays
	if !enabled {
		if !current.Enabled {
			return nil, app.ErrConflict
		}
		days = int(current.LeadDays)
	}
	if days < 1 || days > 180 {
		return nil, app.ErrInvalid
	}
	return map[string]any{"document_kind": in.ItemKind, "item_kind": in.ItemKind, "revision": current.Revision + 1,
		"enabled": enabled, "lead_days": days, "blocking": enabled && in.Blocking}, nil
}
