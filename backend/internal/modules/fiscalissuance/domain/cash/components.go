package cash

import "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/fiscalissuance/domain/ledger"

// Components keeps the principal cleared separate from the observed flow.
// A zero value identifies an ordinary settlement without an adjustment.
type Components struct {
	Principal int64  `json:"principal_centavos"`
	Interest  int64  `json:"interest_centavos"`
	Discount  int64  `json:"discount_centavos"`
	Fee       int64  `json:"fee_centavos"`
	Reason    string `json:"write_off_reason,omitempty"`
}

func (c Components) Bank(direction string) (int64, error) {
	if !amountValid(c.Principal) || c.Reason != "" || c.Interest < 0 || c.Interest > ledger.MaxValueCentavos ||
		c.Discount < 0 || c.Discount > c.Principal || c.Fee < 0 || c.Fee > ledger.MaxValueCentavos {
		return 0, ErrInvalid
	}
	total := c.Principal + c.Interest - c.Discount
	switch direction {
	case "IN":
		total -= c.Fee
	case "OUT":
		total += c.Fee
	default:
		return 0, ErrInvalid
	}
	if !amountValid(total) {
		return 0, ErrInvalid
	}
	return total, nil
}

// Settle allocates one bank leg under a previously reviewed account revision.
func (a Account) Settle(c Components, ref, method string, total, revision int64) (Event, error) {
	bank, err := c.Bank(a.direction())
	if err != nil || !amountValid(total) || bank > total {
		return Event{}, ErrInvalid
	}
	e, err := Apply(a, Command{Kind: "SETTLE", Amount: c.Principal, Digest: ref, Method: method, Revision: revision})
	if err != nil {
		return Event{}, err
	}
	e.Amount, e.Components = bank, c
	if bank < total {
		e.Total = total
	}
	return e, nil
}

func (c Components) writeOff(direction string) bool {
	return amountValid(c.Principal) && c.Interest == 0 && c.Discount == 0 && c.Fee == 0 &&
		(direction == "IN" && c.Reason == "UNCOLLECTIBLE" || direction == "OUT" && c.Reason == "FORGIVEN")
}

func (a Account) WriteOff(amount int64, reason string, revision int64) (Event, error) {
	p, err := a.Position()
	if err != nil {
		return Event{}, err
	}
	c := Components{Principal: amount, Reason: reason}
	if !c.writeOff(a.direction()) {
		return Event{}, ErrInvalid
	}
	if revision != a.Revision || revision > maxRevision-2 || a.ActiveWriteOffs != 0 || p.State == "OVERPAID" || p.Balance != amount {
		return Event{}, ErrConflict
	}
	return Event{Kind: "WRITE_OFF", Method: "OTHER", Direction: p.Direction, Components: c}, nil
}

// A write-off cannot be matched, refunded or used to reverse an earlier
// payment. Restore the obligation before correcting it.
func (a Account) undoWriteOff(c Command) (Event, error) {
	o := c.Original
	if c.Kind != "REVERSE" || o == nil || o.Reversed || a.ActiveWriteOffs != 1 {
		return Event{}, ErrConflict
	}
	if o.Direction != a.direction() || !o.Components.writeOff(o.Direction) || o.Components.Principal > a.Paid ||
		o.Matched || o.Method != "OTHER" || o.Total != 0 || o.Amount != 0 || o.Digest != "" {
		return Event{}, ErrUnavailable
	}
	return Event{Kind: "REVERSE", Method: "OTHER", Direction: opposite(o.Direction), Components: o.Components}, nil
}

func (e Event) principal() (int64, error) {
	if e.Components == (Components{}) {
		return e.Amount, nil
	}
	bank, err := e.Components.Bank(e.Direction)
	if e.Kind != "SETTLE" || err != nil || bank != e.Amount {
		return 0, ErrUnavailable
	}
	return e.Components.Principal, nil
}
