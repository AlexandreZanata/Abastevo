package http

import (
	"context"
	"encoding/json"

	app "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/fiscalissuance/application"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/fiscalissuance/domain/client"
	access "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/orgaccess/application"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/platform/httpapi"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/platform/orgapi"
	"github.com/go-chi/chi/v5"
)

// The gateway enforces a fresh authenticated command. Unlike cash/record,
// each reviewed account has its own revision, never a batch-wide version.
const reconcilePath = "cash/reconcile"

type statementCompare struct {
	Lines           []app.StatementLine `json:"lines"`
	EstablishmentID string              `json:"establishment_id,omitempty"`
}
type statementReconcile struct {
	orgapi.Command
	Lines []app.StatementLine `json:"lines"`
}

func (statementCompare) Credentials() orgapi.Session { return orgapi.Session{} }
func (statementCompare) MaxRequestBytes() int64      { return client.MaxBody }
func (statementReconcile) MaxRequestBytes() int64    { return client.MaxBody }

func (s *statementCompare) UnmarshalJSON(raw []byte) error {
	type plain statementCompare
	var parsed plain
	if len(raw) > client.MaxBody || httpapi.DecodeJSON(raw, &parsed) != nil || !statementFields(raw, parsed.Lines, false, placed(parsed.EstablishmentID)...) {
		return orgapi.Malformed
	}
	*s = statementCompare(parsed)
	return nil
}

func (s *statementReconcile) UnmarshalJSON(raw []byte) error {
	type plain statementReconcile
	var parsed plain
	if len(raw) > client.MaxBody || httpapi.DecodeJSON(raw, &parsed) != nil || !statementFields(raw, parsed.Lines, true) {
		return orgapi.Malformed
	}
	*s = statementReconcile(parsed)
	return nil
}

func statementFields(raw []byte, lines []app.StatementLine, confirm bool, extra ...string) bool {
	if !app.ValidStatement(lines, confirm) {
		return false
	}
	fields := append([]string{"lines"}, extra...)
	row := []string{"reference", "direction", "amount_centavos"}
	if confirm {
		fields = append(fields, "schema_version", "operation_id")
		row = append(row, "entry_id", "original_id", "revision")
	}
	var body struct {
		Lines []json.RawMessage `json:"lines"`
	}
	if checkFields(raw, false, fields...) != nil || json.Unmarshal(raw, &body) != nil || len(body.Lines) != len(lines) {
		return false
	}
	for _, line := range body.Lines {
		if checkFields(line, false, row...) != nil {
			return false
		}
	}
	return true
}

func registerStatement(router chi.Router, service app.StatementWorkspace, gateway orgapi.Gateway, auth access.Authorization) error {
	if err := register(router, "cash/compare", gateway, auth, app.CashPolicy(false), func(ctx context.Context, p app.Principal, in statementCompare) (any, error) {
		return service.CompareStatement(ctx, p, in.EstablishmentID, in.Lines)
	}); err != nil {
		return err
	}
	return register(router, reconcilePath, gateway, auth, app.CashPolicy(true), func(ctx context.Context, p app.Principal, in statementReconcile) (any, error) {
		replay, err := service.ReconcileStatement(ctx, p, in.OperationID, in.Lines)
		return receipt{in.OperationID, replay}, err
	})
}
