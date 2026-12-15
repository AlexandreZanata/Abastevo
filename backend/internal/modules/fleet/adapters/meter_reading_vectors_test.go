package adapters

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"os"
	"strings"
	"testing"

	meter "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/fleet/domain/meter"
	syncapp "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/orgsync/application"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/orgsync/protocol"
)

// B-BR-EMP-643: the exact meter.reading.record bytes the Android producer
// signs. Every OK row is read by the real intake parser with the row's
// fields; every refused row is refused with the same class.
const (
	readingCorpusPath = "../../../../../contracts/testdata/enterprise/meter/meter-reading-record-v1.psv"
	readingCorpusHash = "681a470f080133a0b5d798da3f4ceddc5d4e03fceadcdf8541535c07ed9b5e4d"
)

func TestSharedMeterReadingRecordVectors(t *testing.T) {
	raw, err := os.ReadFile(readingCorpusPath)
	if err != nil {
		t.Fatal(err)
	}
	if fmt.Sprintf("%x", sha256.Sum256(raw)) != readingCorpusHash {
		t.Fatal("meter reading corpus hash changed")
	}
	lines := strings.Split(strings.TrimSuffix(string(raw), "\n"), "\n")
	if lines[0] != "id|args|expected|bytes_hex" || len(lines) != 13 {
		t.Fatal("meter reading corpus shape", len(lines))
	}
	binding, err := protocol.NewBinding("9e5b0000-0000-4000-8000-000000009501", "https://api.example.invalid", "9e5b0000-0000-4000-8000-000000009502")
	if err != nil {
		t.Fatal(err)
	}
	for _, line := range lines[1:] {
		cols := strings.Split(line, "|")
		if len(cols) != 4 {
			t.Fatal("malformed row", line)
		}
		t.Run(cols[0], func(t *testing.T) {
			args := map[string]string{}
			for _, field := range strings.Split(cols[1], ";") {
				key, value, _ := strings.Cut(field, "=")
				args[key] = value
			}
			data, err := hex.DecodeString(cols[3])
			if err != nil {
				t.Fatal(err)
			}
			// An accepted row is the complete signed operation; a refused one is a
			// well-formed envelope without its digest.
			read := protocol.Seal
			if cols[2] == "OK" {
				read = protocol.ParseOperation
			}
			op, err := read(data, binding)
			if err != nil || cols[2] == "OK" && !bytes.Equal(op.CanonicalBytes(), data) {
				t.Fatal("rows must be canonical envelopes", err)
			}
			command, err := meterIntakePayload(op)
			switch cols[2] {
			case "OK":
				if err != nil {
					t.Fatal("produced operation refused by the intake", err)
				}
				in, err := command.Snapshot()
				if err != nil || in.OperationID != args["op"] || in.ReadingID != args["reading"] || in.AssetID != args["asset"] || in.MeterID != args["meter"] || in.SegmentID != args["segment"] ||
					string(in.Value.Kind()) != args["kind"] || fmt.Sprint(in.Value.Count()) != args["value"] || in.Origin != meter.Standalone || in.Method != meter.Typed {
					t.Fatalf("decoded reading differs: %+v %v", args, err)
				}
			case "MALFORMED":
				if !errors.Is(err, meter.ErrInvalid) {
					t.Fatal("expected a malformed reading, got", err)
				}
			case "UNSUPPORTED":
				if !errors.Is(err, syncapp.ErrUnavailable) {
					t.Fatal("expected a retained later form, got", err)
				}
			default:
				t.Fatal("unknown outcome", cols[2])
			}
		})
	}
}
