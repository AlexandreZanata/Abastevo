package application

import (
	"context"
	"time"

	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/coins/domain"
)

// MaxExportRows bounds each list of the data export. At 100 coins a week it
// covers years, and it keeps the archive inside its size limit. Truncated says
// when a list was cut.
const MaxExportRows = 1000

// ExportVisit is one visit with the location band that was kept.
type ExportVisit struct {
	VisitView
	Presence       domain.Presence `json:"presence"`
	ExternalCamera bool            `json:"external_camera"`
}

// AccountData is the program part of the account's data export
// (B-BR-COIN-20). It leaves out the review flags, which would show how the
// sample of B-BR-COIN-10 is drawn, and the digest of the installation, of which
// it gives the time.
type AccountData struct {
	Policy          string        `json:"policy"`
	Membership      Membership    `json:"membership"`
	TermsAcceptedAt time.Time     `json:"terms_accepted_at"`
	LeftAt          *time.Time    `json:"left_at"`
	Balance         int           `json:"balance"`
	Installations   []time.Time   `json:"installations"`
	Ledger          []LedgerEntry `json:"ledger"`
	Visits          []ExportVisit `json:"visits"`
	Truncated       bool          `json:"truncated"`
}

// AccountData reads what the program keeps about the account of a
// contributor. It has no session check: only the export worker, which already
// holds an authorized request, may call it. Nil means no program data.
func (s *Service) AccountData(ctx context.Context, contributorID string) (*AccountData, error) {
	if !s.ready() {
		return nil, domain.ErrUnavailable
	}
	if !domain.ValidID(contributorID) {
		return nil, domain.ErrInvalid
	}
	return s.Store.AccountData(ctx, contributorID, s.now())
}
