package application

import (
	"errors"

	fleet "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/fleet/domain"
	fuel "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/fueling/domain"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/orgsync/protocol"
	exact "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/orgvalue/domain"
	review "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/review/domain"
)

const (
	CorrectOperation = "fueling.correct"
	CancelOperation  = "fueling.cancel"
)

// AuthorChange never replaces structural tags, a trip link or meter evidence.
// Document links are verified separately against the immutable fueling.
type AuthorChange struct {
	private
	Kind                    review.Kind
	Revision                int64
	Quantity, Paid          int64
	Fill, ReceiptID, Reason string
}

func ParseAuthorChange(op protocol.Operation) (AuthorChange, error) {
	v := op.Snapshot()
	if !op.SupportsSchema() || v.Entity.Type != EntityType || !canonicalID(v.Entity.ID) || v.Entity.ExpectedRevision == nil || *v.Entity.ExpectedRevision < 1 ||
		len(v.Attachments)+len(v.SoftReferences)+len(v.DependsOn) != 0 {
		return AuthorChange{}, ErrMalformed
	}
	change := AuthorChange{Revision: *v.Entity.ExpectedRevision}
	d := decoder{}
	switch v.Type {
	case CancelOperation:
		fields, ok := object(op.PayloadBytes(), []string{"reason"})
		if !ok {
			return AuthorChange{}, ErrMalformed
		}
		change.Kind = review.Cancel
		change.Reason = d.text(fields, "reason")
		if d.malformed || change.Reason != "" && !fleet.ValidReason(change.Reason) {
			return AuthorChange{}, ErrMalformed
		}
	case CorrectOperation:
		fields, ok := object(op.PayloadBytes(), []string{"quantity", "paid_total", "fill", "receipt_document_id"})
		if !ok {
			return AuthorChange{}, ErrMalformed
		}
		change.Kind = review.Resubmit
		quantity, qerr := exact.ParseQuantityMilli(d.text(fields, "quantity"))
		paid, perr := exact.ParseCentavos(d.text(fields, "paid_total"))
		fill, ferr := fuel.ParseFill(d.text(fields, "fill"))
		doc := d.optional(fields, "receipt_document_id")
		if d.malformed || qerr != nil || perr != nil || ferr != nil || doc != nil && !canonicalID(*doc) {
			return AuthorChange{}, ErrMalformed
		}
		change.Quantity, change.Paid, change.Fill = quantity, paid, string(fill)
		if doc != nil {
			change.ReceiptID = *doc
		}
	default:
		return AuthorChange{}, ErrMalformed
	}
	return change, nil
}

func (c AuthorChange) Next(history []review.Entry, facts review.Facts) (review.Entry, error) {
	if len(history) == 0 || c.Kind != review.Cancel && c.Kind != review.Resubmit {
		return review.Entry{}, review.ErrInvalid
	}
	if _, state, err := Standing(history); err != nil {
		return review.Entry{}, err
	} else if state == Voided {
		return review.Entry{}, review.ErrConflict
	}
	current, err := review.Replay(history)
	if err != nil {
		return review.Entry{}, ErrUnavailable
	}
	next, err := current.Apply(review.Command{Kind: c.Kind, Revision: c.Revision, Reason: c.Reason}, facts)
	// A reviewer can open or decide a revision while a device is offline.
	if errors.Is(err, review.ErrInvalidTransition) {
		return review.Entry{}, review.ErrConflict
	}
	if err != nil {
		return review.Entry{}, err
	}
	return next.History()[len(history)], nil
}
