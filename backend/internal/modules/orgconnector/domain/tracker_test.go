package domain

import (
	"errors"
	"strings"
	"testing"
	"time"
)

func TestTrackerSettingsProtectDeviceIdentityAndCommunicationInterval(t *testing.T) {
	original := TrackerSettings{
		AssetID: "342e5b51-276b-466d-b6ef-ef968858636d",
		Label:   "Veículo 02", Provider: "fleet-gps", DeviceCode: "ABC-42.x_y", ExpectedSeconds: 3,
	}
	for _, edit := range []func(*TrackerSettings){
		func(a *TrackerSettings) { a.AssetID = "" },
		func(a *TrackerSettings) { a.DeviceCode = "ABC/42" },
		func(a *TrackerSettings) { a.DeviceCode = strings.Repeat("0", 65) },
		func(a *TrackerSettings) { a.DeviceCode = "-ABC" },
		func(a *TrackerSettings) { a.DeviceCode = "ábc" },
		func(a *TrackerSettings) { a.Label = " Name" },
		func(a *TrackerSettings) { a.Label = strings.Repeat("á", 51) },
		func(a *TrackerSettings) { a.Provider = "ABC" },
		func(a *TrackerSettings) { a.Provider = "gps--fleet" },
		func(a *TrackerSettings) { a.ExpectedSeconds = 2 },
		func(a *TrackerSettings) { a.ExpectedSeconds = 3601 },
	} {
		item := original
		edit(&item)
		if !errors.Is(item.Validate(), ErrInvalid) {
			t.Fatal("invalid tracker settings accepted")
		}
	}
	if err := original.Validate(); err != nil {
		t.Fatal(err)
	}
	next := original
	next.Label = "Renamed"
	next.ExpectedSeconds = 3600
	if err := original.CheckChange(next, true); err != nil {
		t.Fatal(err)
	}
	for _, edit := range []func(*TrackerSettings){
		func(a *TrackerSettings) { a.AssetID = "342e5b51-276b-466d-b6ef-ef968858636e" },
		func(a *TrackerSettings) { a.Provider = "other" },
		func(a *TrackerSettings) { a.DeviceCode = "OTHER" },
	} {
		item := original
		edit(&item)
		if err := original.CheckChange(item, false); err != nil {
			t.Fatal("pending registration cannot be corrected", err)
		}
		if !errors.Is(original.CheckChange(item, true), ErrConflict) {
			t.Fatal("changed identity on a bound tracker")
		}
	}
}

func TestTrackerReplacementRequiresDisabledCurrentConnectionAndDifferentEquipment(t *testing.T) {
	settings := TrackerSettings{AssetID: "342e5b51-276b-466d-b6ef-ef968858636d", Provider: "fleet-gps", DeviceCode: "T-1", Label: "T", ExpectedSeconds: 3}
	next := settings
	next.DeviceCode = "T-2"
	tracker := Tracker{TrackerSettings: settings, Connection: &Connection{Revision: 2, State: Disabled, ApprovalCurrent: true}}
	if err := tracker.CheckReplacement(next, 2); err != nil {
		t.Fatal(err)
	}
	for _, change := range []func(*Tracker, *TrackerSettings){
		func(a *Tracker, _ *TrackerSettings) { a.Connection = nil },
		func(a *Tracker, _ *TrackerSettings) { a.Connection.State = Active },
		func(a *Tracker, _ *TrackerSettings) { a.Connection.Revision++ },
		func(a *Tracker, _ *TrackerSettings) { a.Connection.ApprovalCurrent = false },
		func(_ *Tracker, b *TrackerSettings) { b.DeviceCode = settings.DeviceCode },
		func(_ *Tracker, b *TrackerSettings) { b.Provider = "other" },
		func(_ *Tracker, b *TrackerSettings) { b.AssetID = "342e5b51-276b-466d-b6ef-ef968858636e" },
	} {
		item, conn, edit := tracker, *tracker.Connection, next
		item.Connection = &conn
		change(&item, &edit)
		if !errors.Is(item.CheckReplacement(edit, 2), ErrConflict) {
			t.Fatal("unauthorized tracker replacement")
		}
	}
}

func TestTelematicsApprovalHasAnExclusiveExternalDeadline(t *testing.T) {
	start := time.Date(2026, 11, 1, 12, 30, 0, 0, time.UTC)
	id := "342e5b51-276b-466d-b6ef-ef968858636d"
	credential, err := NewCredentialRef(id)
	if err != nil {
		t.Fatal(err)
	}
	a := Approval{ID: id, Kind: Telematics, Resource: id, Provider: "fleet-gps", Revision: 1, Credential: credential,
		MaxBytes: 1024, MaxItems: 1, ReadyAt: start, Decision: "APPROVED"}
	if a.Check(Telematics, id, start.Add(time.Hour), true) != nil {
		t.Fatal("legacy approval stopped working")
	}
	a.ExpiresAt = start.Add(time.Minute)
	if a.Check(Telematics, id, a.ExpiresAt.Add(-time.Nanosecond), true) != nil {
		t.Fatal("early expiry")
	}
	for _, at := range []time.Time{a.ExpiresAt, a.ExpiresAt.Add(time.Hour)} {
		for _, activate := range []bool{false, true} {
			if !errors.Is(a.Check(Telematics, id, at, activate), ErrDenied) {
				t.Fatal("expired approval admitted")
			}
		}
	}
}
