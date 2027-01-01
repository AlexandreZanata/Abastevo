package application

import (
	"context"
	"strings"
	"time"
	"unicode"

	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/kernel"
)

type TyreCommand struct {
	Kind      string `json:"kind"`
	CostCents int64  `json:"cost_cents"`
}

type TyreEntry struct {
	Kind        string    `json:"kind"`
	CostCents   int64     `json:"cost_cents"`
	AssetID     string    `json:"asset_id"`
	Position    string    `json:"position"`
	WorkOrderID string    `json:"work_order_id"`
	At          time.Time `json:"at"`
}

// ComponentLine belongs to an order. Its analytical cost is independent
// of the amount charged by the supplier and is never posted again.
type ComponentLine struct {
	TyreEntry
	ID            string `json:"component_id"`
	Serial        string `json:"serial_number"`
	ComponentKind string `json:"component_kind"`
}

type TyreHistory struct {
	ComponentKind string      `json:"component_kind,omitempty"`
	UsageStatus   string      `json:"usage_status,omitempty"`
	Seconds       *int64      `json:"usage_s,omitempty"`
	Enabled       bool        `json:"enabled"`
	Serial        string      `json:"serial_number"`
	ID            string      `json:"component_id,omitempty"`
	Revision      int64       `json:"revision"`
	State         string      `json:"state"`
	AssetID       string      `json:"asset_id"`
	Position      string      `json:"position"`
	Events        []TyreEntry `json:"events"`
	CostCents     int64       `json:"cost_cents"`
	Metres        *int64      `json:"distance_m,omitempty"`
}
type UsageInterval struct {
	Asset      string
	Start, End time.Time
}

// TyreLabel normalizes identifiers before both lookup and position checks.
func TyreLabel(s string, max int) string {
	if strings.IndexFunc(s, unicode.IsControl) >= 0 {
		return ""
	}
	s = strings.ToUpper(strings.Join(strings.Fields(s), " "))
	if len([]rune(s)) > max {
		return ""
	}
	return s
}

func (h *TyreHistory) Apply(e TyreEntry) error {
	if e.Kind == "RETREAD" && h.ComponentKind != "" && h.ComponentKind != "TYRE" {
		return ErrInvalid
	}
	if h.State == "SCRAPPED" || e.AssetID == "" || e.CostCents < 0 || e.CostCents > 1e12 || h.CostCents > 9007199254740991-e.CostCents || e.At.IsZero() ||
		len(h.Events) > 0 && e.At.Before(h.Events[len(h.Events)-1].At) {
		return ErrInvalid
	}
	installed := h.State == "INSTALLED"
	same := h.AssetID == e.AssetID
	switch e.Kind {
	case "INSTALL":
		if installed || e.Position == "" {
			return ErrInvalid
		}
		h.State = "INSTALLED"
	case "ROTATE", "TRANSFER":
		if !installed || same != (e.Kind == "ROTATE") || e.Position == "" || same && e.Position == h.Position {
			return ErrInvalid
		}
	case "REMOVE":
		if !installed || !same || e.Position != "" {
			return ErrInvalid
		}
		h.State = "REMOVED"
	case "RETREAD", "SCRAP":
		if h.State != "REMOVED" || !same || e.Position != "" {
			return ErrInvalid
		}
		if e.Kind == "SCRAP" {
			h.State = "SCRAPPED"
		}
	default:
		return ErrInvalid
	}
	h.AssetID = e.AssetID
	h.Position = e.Position
	h.Events = append(h.Events, e)
	h.CostCents += e.CostCents
	h.Revision++
	return nil
}

// Spans keeps rotations on one continuous odometer. A transfer ends the
// previous installation at precisely the instant the next one starts.
func (h TyreHistory) Spans(now time.Time) []UsageInterval {
	var spans []UsageInterval
	for _, e := range h.Events {
		if e.Kind == "REMOVE" || e.Kind == "TRANSFER" {
			spans[len(spans)-1].End = e.At
		}
		if e.Kind == "INSTALL" || e.Kind == "TRANSFER" {
			spans = append(spans, UsageInterval{e.AssetID, e.At, now})
		}
	}
	return spans
}
func (s Service) TrackedComponent(ctx context.Context, scope kernel.OrgScope, actor Actor, member, serial string, tyre bool) (TyreHistory, error) {
	if !s.ready() {
		return TyreHistory{}, ErrUnavailable
	}
	normalized := TyreLabel(serial, 120)
	if serial != "" && normalized == "" {
		return TyreHistory{}, ErrInvalid
	}
	return s.Repository.TrackedComponent(ctx, scope, actor, member, normalized, tyre)
}
