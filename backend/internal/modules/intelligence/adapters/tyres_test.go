package adapters

import (
	"context"
	"testing"
	"time"

	fleet "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/fleet/application"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/fleet/domain/meter"
	app "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/intelligence/application"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/kernel"
	"github.com/jackc/pgx/v5"
)

type tyreReadings struct {
	calls   []string
	missing bool
}

func (f *tyreReadings) UsageRangesTx(_ context.Context, _ pgx.Tx, _ kernel.OrgScope, asset string, kind meter.Kind, windows []fleet.MeterWindow) ([]fleet.MeterUsage, error) {
	f.calls = append(f.calls, asset)
	var out []fleet.MeterUsage
	for _, w := range windows {
		if !w.ObservedOnly {
			return nil, meter.ErrInvalid
		}
		metres := int64(w.To.Sub(w.From)/time.Minute) * 1000
		if asset == "A" {
			metres *= 2
		}
		a, b := w.From.String(), w.To.String()
		if f.missing && asset == "B" {
			b = a
		}
		out = append(out, fleet.MeterUsage{AssetID: asset, Kind: kind, From: w.From, To: w.To, Usage: metres, Start: &fleet.MeterUsageAnchor{ReadingID: a, OccurredAt: w.From}, End: &fleet.MeterUsageAnchor{ReadingID: b, OccurredAt: w.To}})
	}
	return out, nil
}

func TestTyreTransferReadsEachAssetOnceAndSkipsTimeOffVehicle(t *testing.T) {
	at := time.Now().UTC()
	var h app.TyreHistory
	for i, v := range [][3]string{{"INSTALL", "B", "L1"}, {"ROTATE", "B", "R1"}, {"TRANSFER", "A", "L1"}, {"REMOVE", "A", ""}, {"RETREAD", "A", ""}, {"INSTALL", "A", "R2"}, {"REMOVE", "A", ""}} {
		if err := h.Apply(app.TyreEntry{Kind: v[0], AssetID: v[1], Position: v[2], At: at.Add(time.Duration(i) * time.Minute)}); err != nil {
			t.Fatal(err)
		}
	}
	for _, missing := range []bool{false, true} {
		read := &tyreReadings{missing: missing}
		m, err := tyreMetres(t.Context(), nil, read, kernel.OrgScope{}, h.Spans(at.Add(time.Hour)))
		if err != nil || missing != (m == nil) || m != nil && *m != 6000 {
			t.Fatalf("incorrect distance %v %v", m, err)
		}
		if len(read.calls) != 2 || read.calls[0] != "A" || read.calls[1] != "B" {
			t.Fatal("unstable order or repeated meter history", read.calls)
		}
	}
}
