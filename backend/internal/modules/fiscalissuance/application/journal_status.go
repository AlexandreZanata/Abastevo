package application

import (
	"context"
	"time"
)

// DocumentUse is the document allowance of one verified test term
// (B-BR-FIS-245). Confirmed and pending together never pass the limit.
type DocumentUse struct {
	Enabled   bool   `json:"enabled"`
	Plan      string `json:"plan"`
	TermStart int64  `json:"term_start"`
	TermEnd   int64  `json:"term_end"`
	Limit     int64  `json:"limit"`
	Confirmed int64  `json:"confirmed"`
	Pending   int64  `json:"pending"`
}

// JournalCounts says how many attempts of one kind are in each public state.
type JournalCounts struct {
	Preparing int64 `json:"preparing"`
	Sent      int64 `json:"sent"`
	Review    int64 `json:"review"`
	Matched   int64 `json:"matched"`
	Rejected  int64 `json:"rejected"`
	Abandoned int64 `json:"abandoned"`
	// WaitingSince is the last change of the open attempt that waits longest.
	WaitingSince *time.Time `json:"waiting_since,omitempty"`
}

// JournalStatus is all that the serving application knows of the private
// journals (B-BR-FIS-246): counts and one instant, never a document.
type JournalStatus struct {
	Goods   JournalCounts `json:"goods"`
	Service JournalCounts `json:"service"`
	Term    DocumentUse   `json:"term"`
}

type JournalViewer interface {
	JournalStatus(context.Context, Principal) (JournalStatus, error)
}
