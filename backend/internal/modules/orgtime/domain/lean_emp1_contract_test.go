package domain

import (
	"testing"
	"time"

	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/platform/leancontract"
)

// The model is contracts/lean/Abastevo/Rules/Emp1Fueling.lean: a declaration
// of a phone, first without a receipt and then with one of the server.
func TestLeanEmp1Declaration(t *testing.T) {
	type in struct {
		Declared struct {
			At        int64
			ZoneKnown bool
			Offset    int64
		}
		Received         int64
		OrganizationZone bool
	}
	type out struct{ Offline, Server bool }
	zone := func(known bool) string {
		if known {
			return "America/Cuiaba"
		}
		return "Mars/Olympus"
	}
	leancontract.Replay(t, "emp1/fueling-time", func(c in) out {
		sent := Declaration{OccurredAt: time.Unix(c.Declared.At, 0), EntryZone: zone(c.Declared.ZoneKnown),
			DeviceOffsetSeconds: c.Declared.Offset}
		kept, offline := ValidateDeclaration(sent)
		if offline == nil && (!kept.OccurredAt.Equal(sent.OccurredAt) || kept.EntryZone != sent.EntryZone ||
			kept.DeviceOffsetSeconds != sent.DeviceOffsetSeconds) {
			t.Errorf("%+v became %+v", sent, kept)
		}
		zones := ReportingZones{Organization: "UTC"}
		if !c.OrganizationZone {
			zones.Organization = zone(false)
		}
		record, server := Capture(sent, time.Unix(c.Received, 0), zones)
		if server == nil && (!record.OccurredAt.Equal(sent.OccurredAt) || record.EntryZone != sent.EntryZone ||
			record.DeviceOffsetSeconds != sent.DeviceOffsetSeconds || record.ReceivedAt.Unix() != c.Received) {
			t.Errorf("%+v was recorded as %+v", sent, record)
		}
		return out{Offline: offline == nil, Server: server == nil}
	})
}
