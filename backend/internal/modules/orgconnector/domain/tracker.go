package domain

import (
	"regexp"
	"time"
)

// DeviceCode is a provider's operational equipment identifier, never a secret.
var deviceCode = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._-]{0,63}$`)

type TrackerSettings struct {
	AssetID, Label, Provider, DeviceCode string
	ExpectedSeconds                      int32
}

func (s TrackerSettings) Validate() error {
	if !validID(s.AssetID) || !ValidLabel(s.Label) || len(s.Provider) > 64 ||
		!providerCode.MatchString(s.Provider) || !deviceCode.MatchString(s.DeviceCode) ||
		s.ExpectedSeconds < 3 || s.ExpectedSeconds > 3600 {
		return ErrInvalid
	}
	return nil
}

func (s TrackerSettings) CheckChange(next TrackerSettings, bound bool) error {
	if bound && (s.AssetID != next.AssetID || s.Provider != next.Provider || s.DeviceCode != next.DeviceCode) {
		return ErrConflict
	}
	return next.Validate()
}

type Tracker struct {
	TrackerSettings
	ID, AssetLabel string
	BindingToken   string
	Revision       int64
	ChangedAt      time.Time
	LastReceivedAt *time.Time
	Connection     *Connection
}

// CheckReplacement protects the original equipment and its receipts. The new
// registration inherits the disabled connection, never a different scope.
func (t Tracker) CheckReplacement(next TrackerSettings, expectedConnection int64) error {
	c := t.Connection
	if c == nil || c.State != Disabled || !c.ApprovalCurrent || c.Revision != expectedConnection ||
		t.AssetID != next.AssetID || t.Provider != next.Provider || t.DeviceCode == next.DeviceCode {
		return ErrConflict
	}
	return next.Validate()
}
