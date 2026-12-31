package adapters

import (
	"errors"
	"strings"
	"testing"
	"time"

	db "github.com/AlexandreZanata/brazil-fuel-prices/backend/db/queries/fiscal"
	app "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/fiscalissuance/application"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/fiscalissuance/domain/client"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/fiscalissuance/domain/dispatch"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/fiscalissuance/domain/event"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/fiscalissuance/domain/goods"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/platform/leancontract"
	"github.com/jackc/pgx/v5/pgtype"
)

func TestLeanFis2AllowanceTerm(t *testing.T) {
	type in struct {
		State, Plan         string
		CanWrite            bool
		Start, Stop, Access int64
	}
	type out struct {
		Enabled            bool
		Start, Stop, Limit int64
	}
	leancontract.Replay(t, "fis2/allowance-term", func(c in) out {
		u := allowance(app.Status{State: c.State, Plan: c.Plan, CanWrite: c.CanWrite, TermStart: c.Start, TermEnd: c.Stop, AccessEnd: c.Access})
		if u.Enabled != (u.Plan == c.Plan) {
			t.Error("a closed term names a plan")
		}
		return out{Enabled: u.Enabled, Start: u.TermStart, Stop: u.TermEnd, Limit: client.DocumentLimit(u.Plan)}
	})
}

func TestLeanFis2JournalCount(t *testing.T) {
	type in []struct {
		Kind, State      string
		Attempts, Oldest int64
	}
	type kind struct {
		Counts [6]int64
		Since  int64
	}
	read := func(c app.JournalCounts) kind {
		k := kind{Counts: [6]int64{c.Preparing, c.Sent, c.Review, c.Matched, c.Rejected, c.Abandoned}}
		if c.WaitingSince != nil {
			k.Since = c.WaitingSince.Unix()
		}
		return k
	}
	leancontract.Replay(t, "fis2/journal-count", func(c in) *[2]kind {
		var status app.JournalStatus
		for _, r := range c {
			row := db.FiscalJournalStatusRow{Kind: r.Kind, State: r.State, Attempts: r.Attempts,
				Oldest: pgtype.Timestamptz{Time: time.Unix(r.Oldest, 0), Valid: r.Oldest != 0}}
			if !countState(&status, row) {
				return nil
			}
		}
		return &[2]kind{read(status.Goods), read(status.Service)}
	})
}

// leanIDs stands for the small numbers of the cases. Zero is no attempt.
var leanIDs = []string{"", eventOne, eventTwo, eventThree, eventDocument}

func TestLeanFis2EventChain(t *testing.T) {
	type in struct {
		Rows []struct {
			ID, Sequence, Attempt int
			End                   bool
			Stage                 string
		}
		Own, Sequence, Supersedes int
		Letter                    bool
	}
	type out struct{ Last, LastSequence, Prior, Attempt int }
	number := func(id string) int {
		for i, v := range leanIDs {
			if v == id {
				return i
			}
		}
		return -1
	}
	leancontract.Replay(t, "fis2/event-chain", func(c in) *out {
		rows := make([]db.FiscalDocumentEventsRow, 0, len(c.Rows))
		for _, r := range c.Rows {
			rows = append(rows, chainRow(leanIDs[r.ID], map[bool]string{true: "END", false: "LETTER"}[r.End], r.Stage, r.Sequence, r.Attempt))
		}
		// Both ends of a document share one history.
		kinds := []event.Kind{event.Cancel, event.Replace}
		if c.Letter {
			kinds = []event.Kind{event.Correct}
		}
		var got *out
		for i, kind := range kinds {
			place, err := chainOf(rows, leanIDs[c.Own], EventRequest{Kind: kind, Sequence: c.Sequence}, leanIDs[c.Supersedes])
			if err != nil && !errors.Is(err, app.ErrConflict) {
				t.Error("unexpected refusal", err)
			}
			var next *out
			if err == nil {
				next = &out{number(place.last), place.lastSequence, number(place.prior), place.attempt}
			}
			if i > 0 && (next == nil) != (got == nil) {
				t.Error("cancellation and substitution differ")
			}
			got = next
		}
		return got
	})
}

// The database keeps the counters under the issuer key. Here a map with the
// same keys stands for it.
func TestLeanFis2JournalNumber(t *testing.T) {
	type in struct {
		First, FirstLot int64
		Asks            []struct {
			Model       string
			Series      int
			Number, Lot int64
		}
	}
	type series struct {
		issuer string
		number int
	}
	leancontract.Replay(t, "fis2/journal-number", func(c in) []bool {
		numbers, lots, got := map[series]int64{}, map[string]int64{}, []bool{}
		for _, a := range c.Asks {
			source := nfeSource{CNPJ: "ZZTEST00000101"}
			source.Input.Model = a.Model
			issuer := source.issuer()
			key := series{issuer, a.Series}
			if _, ok := lots[issuer]; !ok {
				lots[issuer] = c.FirstLot
			}
			if _, ok := numbers[key]; !ok {
				numbers[key] = c.First
			}
			ok := goods.Numbering{FirstNumber: c.First, Number: a.Number, FirstLot: c.FirstLot, Lot: a.Lot}.Next(numbers[key], lots[issuer])
			if ok {
				numbers[key]++
				lots[issuer]++
			}
			got = append(got, ok)
		}
		return got
	})
}

func TestLeanFis2JournalDeadline(t *testing.T) {
	type in struct {
		Journal, Action string
		Checks          int32
		Expires, Closes int64
	}
	at := time.Unix(1800000000, 0)
	leancontract.Replay(t, "fis2/journal-deadline", func(c in) int64 {
		action, expires := dispatch.Action(c.Action), at.Unix()+c.Expires
		var until time.Time
		switch c.Journal {
		case "DPS":
			var j dpsJob
			j.row.RecordedAt.Time, j.row.Checks, j.source.Approval.Expires = at, c.Checks, expires
			until = j.deadline(action)
		case "NFE":
			var j nfeJob
			j.row.RecordedAt.Time, j.row.Checks, j.source.Approval.Expires = at, c.Checks, expires
			until = j.deadline(action)
		case "EVENT":
			var j eventJob
			j.row.RecordedAt.Time, j.row.Checks, j.source.Approval.Expires = at, c.Checks, expires
			j.source.Rule.Window = 10 * time.Minute
			j.source.Original.AuthorizedAt = at.Add(time.Duration(c.Closes)*time.Second - j.source.Rule.Window)
			until = j.deadline(action)
		}
		return int64(until.Sub(at) / time.Second)
	})
}

func TestLeanFis2JournalApproval(t *testing.T) {
	type in struct {
		Journal, Supersedes        string
		Independent                bool
		Left, First, FirstLot, Lot int64
		Number                     int64
	}
	now, hash := time.Unix(1800000000, 0), strings.Repeat("a", 64)
	named := map[string]string{"": "", "OWN": eventOne, "DOCUMENT": eventDocument, "ANOTHER": eventTwo}
	leancontract.Replay(t, "fis2/journal-approval", func(c in) bool {
		actor := eventThree
		if !c.Independent {
			actor = eventTwo
		}
		switch supersedes := named[c.Supersedes]; c.Journal {
		case "DPS":
			return DPSApproval{OperationID: eventOne, ReviewerID: eventTwo, PreviewHash: hash, LeafHash: hash, FirstNumber: c.First,
				Expires: now.Unix() + c.Left, Supersedes: supersedes}.valid(actor, c.Number, now)
		case "NFE":
			return NFeApproval{OperationID: eventOne, ReviewerID: eventTwo, PreviewHash: hash, LeafHash: hash, FirstNumber: c.First,
				FirstLot: c.FirstLot, Lot: c.Lot, Expires: now.Unix() + c.Left, Supersedes: supersedes}.valid(actor, int(c.Number), now)
		}
		return EventApproval{OperationID: eventOne, DocumentID: eventDocument, ReviewerID: eventTwo, PreviewHash: hash, LeafHash: hash,
			Expires: now.Unix() + c.Left, Supersedes: named[c.Supersedes]}.valid(actor, now)
	})
}

func TestLeanFis2JournalCommand(t *testing.T) {
	type in struct {
		Verb, Reason string
		Revision     int
		Separate     bool
	}
	leancontract.Replay(t, "fis2/journal-command", func(c in) bool {
		command := JournalCommand{CommandID: eventTwo, OperationID: eventOne, Reason: c.Reason, Revision: c.Revision}
		if !c.Separate {
			command.CommandID = eventOne
		}
		return command.valid(map[string][]string{"abandon": abandonReasons, "reopen": reopenReasons}[c.Verb])
	})
}

func TestLeanFis2SeriesAccount(t *testing.T) {
	type in struct{ First, Last, Reserved, Used, Unused int64 }
	leancontract.Replay(t, "fis2/series-account", func(c in) *int64 {
		s, err := series(eventDocument, 1, c.First, c.Last, c.Reserved, c.Used, c.Unused, nil)
		if err != nil {
			return nil
		}
		if s.First != c.First || s.Last != c.Last || s.Reserved != c.Reserved || s.Used != c.Used || s.Unused != c.Unused {
			t.Error("the report changed a count")
		}
		return &s.Open
	})
}
