package application

import (
	"encoding/hex"
	"strings"
)

type WatchTrip struct {
	TripID   string
	Revision int64
}

// AlertRequest is independent of roster and replay cursors. Known lists
// reflect immutable, authorized facts held in memory by this panel only.
type AlertRequest struct {
	Skip     bool
	Revision string
	Known    []string
}

type AlertWindow struct {
	Cases           map[string]string
	Alerts          []AlertView
	AlertIDs        []string
	AlertRevision   string
	AlertsUnchanged bool
}

func validFingerprint(s string) bool {
	if s == "" {
		return true
	}
	if len(s) != 64 || strings.ToLower(s) != s {
		return false
	}
	_, err := hex.DecodeString(s)
	return err == nil
}

func (r AlertRequest) Validate() error {
	if !validFingerprint(r.Revision) || len(r.Known) > 100 || (r.Skip && (r.Revision != "" || len(r.Known) > 0)) || len(r.Known) > 0 && r.Revision == "" {
		return ErrMalformed
	}
	seen := map[string]bool{}
	for _, id := range r.Known {
		if !canonicalID(id) || seen[id] {
			return ErrMalformed
		}
		seen[id] = true
	}
	return nil
}
