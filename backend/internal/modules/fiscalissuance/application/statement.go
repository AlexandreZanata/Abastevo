package application

import (
	"context"
	"log/slog"

	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/fiscalissuance/domain/cash"
	audit "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/orgaudit/domain"
)

// StatementLine is private input only. Never return statement identifiers
// in responses, diagnostics or audit events. Confirmation also carries the
// reviewed ledger IDs and the source's version at comparison time.
type StatementLine struct {
	Reference  string `json:"reference"`
	Direction  string `json:"direction"`
	Amount     int64  `json:"amount_centavos"`
	EntryID    string `json:"entry_id,omitempty"`
	OriginalID string `json:"original_id,omitempty"`
	Revision   int64  `json:"revision,omitempty"`
}

func (StatementLine) String() string         { return "[private fiscal statement]" }
func (s StatementLine) GoString() string     { return s.String() }
func (s StatementLine) LogValue() slog.Value { return slog.StringValue(s.String()) }
func (s StatementLine) MarshalJSON() ([]byte, error) {
	return []byte(`"[private fiscal statement]"`), nil
}

func ValidStatement(lines []StatementLine, confirm bool) bool {
	if len(lines) == 0 || len(lines) > cash.StatementLimit {
		return false
	}
	references, originals := map[string]bool{}, map[string]bool{}
	revisions := map[string]int64{}
	for _, line := range lines {
		if !cashReference.MatchString(line.Reference) || references[line.Reference] || line.Amount < 1 || line.Amount > 1000000000000 || (line.Direction != "IN" && line.Direction != "OUT") {
			return false
		}
		references[line.Reference] = true
		if !confirm {
			if line.EntryID != "" || line.OriginalID != "" || line.Revision != 0 {
				return false
			}
			continue
		}
		if !audit.ValidID(line.EntryID) || !audit.ValidID(line.OriginalID) || line.EntryID == line.OriginalID || originals[line.OriginalID] || line.Revision < 1 || line.Revision >= 1<<53 {
			return false
		}
		if prev, ok := revisions[line.EntryID]; ok && prev != line.Revision {
			return false
		}
		revisions[line.EntryID] = line.Revision
		originals[line.OriginalID] = true
	}
	return true
}

type StatementResult struct {
	Status string     `json:"status"`
	Item   *CashItem  `json:"item,omitempty"`
	Event  *CashEvent `json:"event,omitempty"`
}
type StatementReview struct {
	Items []StatementResult `json:"items"`
}

// StatementWorkspace is deliberately outside the signed client's Operations.
type StatementWorkspace interface {
	CompareStatement(context.Context, Principal, string, []StatementLine) (StatementReview, error)
	ReconcileStatement(context.Context, Principal, string, []StatementLine) (bool, error)
}
