package backoffice

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"strings"
	"unicode"

	"github.com/go-chi/chi/v5"
	"github.com/jackc/pgx/v5"
	"golang.org/x/text/unicode/norm"

	accountpg "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/account/adapters"
	accountdomain "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/account/domain"
	adminhttp "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/admin/adapters/http"
	adminapp "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/admin/application"
	admindomain "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/admin/domain"
	forumpg "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/forum/adapters"
)

func (s Suite) registerNames(r chi.Router) {
	r.Post("/v1/admin/accounts/{id}/public-name/reset", s.resetPublicName)
}

var errReasonRepeatsName = errors.New("backoffice: the reason repeats the removed name")

// repeatsName reports whether the reason has the words of the name in a row,
// whatever the case, the spacing and the punctuation. A respelled name passes.
func repeatsName(reason, name string) bool {
	words := func(text string) string {
		return " " + strings.Join(strings.FieldsFunc(strings.ToLower(norm.NFC.String(text)), func(r rune) bool {
			return !unicode.IsLetter(r) && !unicode.IsMark(r) && !unicode.IsDigit(r)
		}), " ") + " "
	}
	return strings.Contains(words(reason), words(name))
}

// resetPublicName removes an app account's public name, takes it off its forum
// topics and audits it in one mutation (B-BR-BO-45..48). The removed
// name is never stored or answered.
func (s Suite) resetPublicName(w http.ResponseWriter, r *http.Request) {
	var dto struct {
		Reason string `json:"reason"`
	}
	m, ok := s.Admin.Command(w, r, "admin.account.public-name-reset", "account", &dto, func() string { return dto.Reason })
	if !ok {
		return
	}
	if !admindomain.ValidUUID(m.TargetID) {
		invalid(w, r)
		return
	}
	result, err := s.Admin.Service.Store.Mutate(r.Context(), m, func(ctx context.Context, tx pgx.Tx) (adminapp.MutationResult, []adminapp.AuditEvent, error) {
		removed, alias, err := accountpg.ResetPublicName(ctx, tx, m.TargetID)
		if err != nil {
			return adminapp.MutationResult{}, nil, err
		}
		// Nothing can clear the audit later (B-BR-BO-47).
		if repeatsName(m.Reason, removed) {
			return adminapp.MutationResult{}, nil, errReasonRepeatsName
		}
		// Topics never received the alias before, and it may be a chosen
		// login: only an opaque one signs them.
		signature := ""
		if accountdomain.IsGeneratedAlias(alias) {
			signature = alias
		}
		if err := forumpg.ResignTopics(ctx, tx, m.TargetID, removed, signature); err != nil {
			return adminapp.MutationResult{}, nil, err
		}
		body, err := json.Marshal(map[string]string{"account_id": m.TargetID, "alias": alias})
		if err != nil {
			return adminapp.MutationResult{}, nil, err
		}
		return adminapp.MutationResult{Status: http.StatusOK, Body: body}, []adminapp.AuditEvent{{
			Action: m.Action, TargetType: m.TargetType, TargetID: m.TargetID, Reason: m.Reason,
			Before: []byte(`{"had_public_name":true}`), After: []byte(`{"had_public_name":false}`),
		}}, nil
	})
	switch {
	case errors.Is(err, accountdomain.ErrAccountNotFound):
		adminhttp.WriteError(w, r, http.StatusNotFound, "admin.not-found")
	case errors.Is(err, accountdomain.ErrNoPublicName):
		adminhttp.WriteError(w, r, http.StatusConflict, "account.no-public-name")
	case errors.Is(err, errReasonRepeatsName):
		adminhttp.WriteError(w, r, http.StatusBadRequest, "account.reason-repeats-name")
	default:
		// Storage errors carry no detail to the panel and answer 503.
		s.Admin.FinishMutation(w, r, result, err, false)
	}
}
