package application

import (
	"context"
	"log/slog"

	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/fiscalissuance/domain/review"
)

// DraftReview is a transient ledger read available only to company sessions.
type DraftReview struct {
	DraftID string `json:"draft_id"`
	review.Facts
}

type ServiceReview struct {
	DraftID  string   `json:"draft_id"`
	SaleID   string   `json:"sale_id"`
	Amount   int64    `json:"amount_centavos"`
	Day      string   `json:"review_day"`
	Issuance string   `json:"issuance"`
	Findings []string `json:"findings"`
}

func (ServiceReview) String() string         { return "[private fiscal review]" }
func (s ServiceReview) GoString() string     { return s.String() }
func (s ServiceReview) LogValue() slog.Value { return slog.StringValue(s.String()) }

type DraftReviewer interface {
	PreviewService(context.Context, Principal, DPSPreviewRequest) (DPSPreview, error)
	ReviewService(context.Context, Principal, DraftReview) (ServiceReview, error)
}
