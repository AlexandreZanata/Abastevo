package adapters

import (
	"context"
	"encoding/hex"
	"encoding/json"
	"net"
	"regexp"
	"strconv"
	"strings"
	"testing"

	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/platform/leancontract"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgproto3"
	"github.com/jackc/pgx/v5/pgxpool"
)

const leanDriver, leanCar = "7b0e2a54-0000-4000-8000-000000000301", "7b0e2a54-0000-4000-8000-000000000302"

type leanCell struct {
	oid   uint32
	value string
}

// leanLedger is a pool over a server that knows only the statements of one
// report and answers them from the given records: no database.
func leanLedger(t *testing.T, records *[][]leanCell) *pgxpool.Pool {
	t.Helper()
	const boolean, number, text, moment, id, document = 16, 20, 25, 1184, 2950, 3802
	const written = "2026-12-01 12:00:00+00"
	name, totals := regexp.MustCompile(`-- name: (\w+)`), regexp.MustCompile(`'\\x([0-9a-f]+)'`)
	answer := func(query string) [][]leanCell {
		found := name.FindStringSubmatch(query)
		if found == nil {
			return nil
		}
		switch found[1] {
		case "LockLiveAccount":
			return [][]leanCell{{{id, leanDriver}}}
		case "LockLedgerOwner":
			return [][]leanCell{{{number, "1"}}}
		case "LockReport", "LedgerFingerprint":
			return [][]leanCell{{{text, "same"}}}
		case "BaseLedgerUpdated":
			return [][]leanCell{{{moment, written}}}
		case "ReportRows":
			return *records
		case "UpsertReport":
			raw, err := hex.DecodeString(totals.FindStringSubmatch(query)[1])
			if err != nil {
				t.Error(err)
			}
			return [][]leanCell{{{document, string(raw)}, {number, "1"}, {moment, written}, {moment, written}}}
		case "EnsureLedgerConsent", "GetReport":
			return nil
		}
		t.Errorf("unexpected statement %s", found[1])
		return nil
	}
	config, err := pgxpool.ParseConfig("postgres://nobody@127.0.0.1:1/none?sslmode=disable")
	if err != nil {
		t.Fatal(err)
	}
	config.ConnConfig.DefaultQueryExecMode = pgx.QueryExecModeSimpleProtocol
	config.ConnConfig.DialFunc = func(context.Context, string, string) (net.Conn, error) {
		client, server := net.Pipe()
		go func() {
			defer server.Close()
			backend := pgproto3.NewBackend(server, server)
			if _, err := backend.ReceiveStartupMessage(); err != nil {
				return
			}
			backend.Send(&pgproto3.AuthenticationOk{})
			for _, setting := range [][2]string{{"standard_conforming_strings", "on"}, {"client_encoding", "UTF8"}} {
				backend.Send(&pgproto3.ParameterStatus{Name: setting[0], Value: setting[1]})
			}
			status := byte('I')
			for {
				backend.Send(&pgproto3.ReadyForQuery{TxStatus: status})
				if backend.Flush() != nil {
					return
				}
				message, err := backend.Receive()
				if err != nil {
					return
				}
				query, is := message.(*pgproto3.Query)
				if !is {
					return
				}
				switch query.String {
				case "begin":
					status = 'T'
				case "commit", "rollback":
					status = 'I'
				}
				for i, row := range answer(query.String) {
					fields, values := make([]pgproto3.FieldDescription, len(row)), make([][]byte, len(row))
					for j, cell := range row {
						fields[j] = pgproto3.FieldDescription{Name: []byte("c"), DataTypeOID: cell.oid, DataTypeSize: -1, TypeModifier: -1}
						values[j] = []byte(cell.value)
					}
					if i == 0 {
						backend.Send(&pgproto3.RowDescription{Fields: fields})
					}
					backend.Send(&pgproto3.DataRow{Values: values})
				}
				backend.Send(&pgproto3.CommandComplete{CommandTag: []byte(strings.ToUpper(query.String[:min(6, len(query.String))]))})
			}
		}()
		return client, nil
	}
	pool, err := pgxpool.NewWithConfig(t.Context(), config)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(pool.Close)
	return pool
}

// The model is Month in contracts/lean/Abastevo/Rules/VehiclesMetrics.lean (B-BR-EV-18).
func TestLeanVehiclesMonthCost(t *testing.T) {
	var records [][]leanCell
	store := NewStore(leanLedger(t, &records))
	type in struct {
		Fuels          []int64
		Charges        []*int64
		Fees, Expenses int64
		Metres         int64
		NoOdometer     bool `json:"no_odometer"`
		Gap, Segment   bool
	}
	type out struct {
		Cost   string `json:"cost"`
		Shared bool   `json:"shared"`
	}
	leancontract.Replay(t, "vehicles/month-cost", func(c in) out {
		records = nil
		last := len(c.Fuels) + len(c.Charges) - 1
		add := func(dataset string, payload map[string]any) {
			at, segment, gap := len(records), "1", "f"
			if dataset != "expense" {
				payload["odometer_metres"] = 1000000
				if at == last {
					payload["odometer_metres"] = 1000000 + c.Metres
					if c.NoOdometer {
						delete(payload, "odometer_metres")
					}
					if c.Segment {
						segment = "2"
					}
					if c.Gap {
						gap = "t"
					}
				}
			}
			raw, err := json.Marshal(payload)
			if err != nil {
				t.Fatal(err)
			}
			records = append(records, []leanCell{{25, dataset}, {2950, leanDriver}, {2950, leanCar},
				{1184, "2026-12-0" + strconv.Itoa(at+1) + " 12:00:00+00"}, {3802, string(raw)}, {20, segment}, {16, gap}})
		}
		var fuels, charges int64
		for _, cents := range c.Fuels {
			fuels += cents
			add("refuel", map[string]any{"total_centavos": cents, "quantity_milli": 30000, "fill": "full", "fuel": "GASOLINE_REGULAR", "unit": "L"})
		}
		for i, cents := range c.Charges {
			payload := map[string]any{"energy_wh": 20000}
			if cents != nil {
				charges += *cents
				payload["total_centavos"] = *cents
			}
			if i == 0 && c.Fees > 0 {
				payload["fees_centavos"] = c.Fees
			}
			add("charge", payload)
		}
		if c.Expenses > 0 {
			add("expense", map[string]any{"amount_centavos": c.Expenses, "category": "PARKING"})
		}
		report, err := store.BuildReport(t.Context(), leanDriver, 2026, 12, "America/Sao_Paulo")
		if err != nil {
			t.Fatal(err)
		}
		totals := report.Totals
		if totals.PurchaseCentavos != fuels || totals.ChargeCostCentavos != charges || totals.ExpenseCentavos != c.Expenses ||
			totals.ByVehicle[leanCar] != fuels+charges+c.Expenses {
			t.Errorf("%+v: an amount is counted twice or lost: %+v", c, totals)
		}
		const both = "phev-shared-distance"
		if (totals.Coverage[leanCar] == both) != (totals.EnergyCoverage[leanCar] == both) {
			t.Errorf("%+v: the distance is given to one source: %+v", c, totals)
		}
		return out{Cost: totals.CombinedCostPerKm[leanCar], Shared: totals.Coverage[leanCar] == both}
	})
}
