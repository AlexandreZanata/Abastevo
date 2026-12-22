package application

import (
	"context"

	expense "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/expense/domain"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/kernel"
	organization "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/organization/application"
	audit "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/orgaudit/domain"
	review "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/review/domain"
)

// The places among which the company amount of an expense is divided
// (EMP-EXP-006). SplitEnd gives it back to the recorded place.
const (
	SplitCostCentre = "COST_CENTRE"
	SplitAsset      = "ASSET"
	SplitEnd        = "NONE"

	minSplitParts, maxSplitParts = 2, 50
)

type SplitPart struct {
	TargetID string `json:"target_id"`
	Amount   string `json:"amount_centavos"`
}

// SplitInput names the review entry and the split version on screen, 0 for an
// expense that was never divided.
type SplitInput struct {
	ExpectedSequence, ExpectedVersion int64
	Dimension                         string
	Parts                             []SplitPart
	Reason                            string
}

type Place struct {
	ID   string `json:"id"`
	Name string `json:"name"`
	Code string `json:"code"`
}

type SplitPartView struct {
	SplitPart
	Name string `json:"name"`
	Code string `json:"code"`
}

type SplitVersion struct {
	Version    int64           `json:"split_version"`
	Dimension  string          `json:"dimension"`
	Amount     string          `json:"amount_centavos"`
	Reason     string          `json:"reason"`
	RecordedAt string          `json:"recorded_at"`
	InEffect   bool            `json:"in_effect"`
	Parts      []SplitPartView `json:"parts"`
	sequence   int64
}

// NewSplitVersion keeps the review entry that a stored version divided.
func NewSplitVersion(sequence int64, v SplitVersion) SplitVersion {
	v.sequence, v.Parts = sequence, []SplitPartView{}
	return v
}

// SplitView is what the company divides. Amount is the approved company amount
// and is empty while the expense is not approved.
type SplitView struct {
	ExpenseID  string         `json:"expense_id"`
	State      review.State   `json:"state"`
	Sequence   int64          `json:"sequence"`
	Version    int64          `json:"split_version"`
	Amount     string         `json:"amount_centavos,omitempty"`
	Asset      Place          `json:"asset"`
	CostCentre *Place         `json:"cost_centre,omitempty"`
	Versions   []SplitVersion `json:"versions"`
}

type SplitService interface {
	ReadSplit(ctx context.Context, scope kernel.OrgScope, actor organization.CompanyActor, member, id string) (SplitView, error)
	SaveSplit(ctx context.Context, scope kernel.OrgScope, actor organization.CompanyActor, member, id, operation string, input SplitInput) (version int64, replayed bool, err error)
}

// ViewSplit marks the version in effect: the last one, while the approval that
// it divided is still the last review entry (B-BR-EMP-803).
func ViewSplit(id string, head ReviewEntry, versions []SplitVersion) SplitView {
	view := SplitView{ExpenseID: id, State: head.State, Sequence: head.Sequence, Versions: versions}
	if head.State == review.Approved {
		if view.Amount = head.Approved; view.Amount == "" {
			view.Amount = head.Company
		}
	}
	if last := len(versions) - 1; last >= 0 {
		view.Version = versions[last].Version
		versions[last].InEffect = view.Amount != "" && versions[last].sequence == head.Sequence && versions[last].Dimension != SplitEnd
	}
	return view
}

// inEffect is the version that the figures use now, if any.
func (v SplitView) inEffect() bool {
	return len(v.Versions) > 0 && v.Versions[len(v.Versions)-1].InEffect
}

// Admit answers the amount that is divided and each part, in centavos. The sum
// is exact or the split is refused (B-BR-EMP-801). What is wrong by itself comes
// before a stale screen, and a stale screen before a sum that no longer fits.
func (v SplitView) Admit(in SplitInput) (total int64, parts []int64, err error) {
	wanted := in.Dimension == SplitCostCentre || in.Dimension == SplitAsset
	if in.Reason == "" || !noteValid(in.Reason) || !wanted && (in.Dimension != SplitEnd || len(in.Parts) != 0) ||
		wanted && (len(in.Parts) < minSplitParts || len(in.Parts) > maxSplitParts) {
		return 0, nil, review.ErrInvalid
	}
	seen, sum := make(map[string]bool, len(in.Parts)), int64(0)
	for _, part := range in.Parts {
		amount, err := expense.NewAmounts(&part.Amount, &part.Amount)
		if err != nil || amount.CompanyCentavos() < 1 || !audit.ValidID(part.TargetID) || seen[part.TargetID] {
			return 0, nil, review.ErrInvalid
		}
		seen[part.TargetID] = true
		parts = append(parts, amount.CompanyCentavos())
		sum += amount.CompanyCentavos()
	}
	if in.ExpectedSequence != v.Sequence || in.ExpectedVersion != v.Version || v.Amount == "" || !wanted && !v.inEffect() {
		return 0, nil, review.ErrConflict
	}
	amount, err := expense.NewAmounts(&v.Amount, &v.Amount)
	if err != nil {
		return 0, nil, ErrUnavailable
	}
	if total = amount.CompanyCentavos(); wanted && sum != total {
		return 0, nil, review.ErrInvalid
	}
	return total, parts, nil
}
