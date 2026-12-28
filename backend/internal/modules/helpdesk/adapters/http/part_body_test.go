package http

import (
	"bytes"
	"errors"
	"io"
	"net/http"
	"testing"
	"testing/iotest"

	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/helpdesk/application"
)

// B-BR-HELP-05: size the admitted upload from the trusted reservation, even
// when no Content-Length is available. Invalid parts never reach storage.
func TestPartBody(t *testing.T) {
	full := bytes.Repeat([]byte{0x91}, partBytes)
	for _, tt := range []struct {
		name   string
		length int64
		body   io.Reader
		want   error
	}{
		{"whole", partBytes, bytes.NewReader(full), nil},
		{"short last", 11, iotest.OneByteReader(bytes.NewReader(full[:11])), nil},
		{"data and EOF", 64, iotest.DataErrReader(bytes.NewReader(full[:64])), nil},
		{"empty reservation", 0, nil, application.ErrInvalid},
		{"oversized reservation", partBytes + 1, nil, application.ErrInvalid},
		{"negative reservation", -1, nil, application.ErrInvalid},
		{"empty", 1, bytes.NewReader(nil), application.ErrInvalid},
		{"truncated", 32, bytes.NewReader(full[:31]), application.ErrInvalid},
		{"extra", 4, bytes.NewReader(full[:5]), application.ErrInvalid},
		{"full for a short part", 4, bytes.NewReader(full), application.ErrInvalid},
		{"above cap", partBytes, io.MultiReader(bytes.NewReader(full), bytes.NewReader(full)), application.ErrTooLarge},
		{"above cap for short part", 1, io.MultiReader(bytes.NewReader(full), bytes.NewReader(full)), application.ErrTooLarge},
		{"read error", 13, io.MultiReader(bytes.NewReader(full[:13]), iotest.ErrReader(io.ErrUnexpectedEOF)), application.ErrInvalid},
		{"http limit", 5, http.MaxBytesReader(nil, io.NopCloser(bytes.NewReader(full)), 5), application.ErrTooLarge},
	} {
		t.Run(tt.name, func(t *testing.T) {
			got, err := readPartBody(tt.body, tt.length)
			if !errors.Is(err, tt.want) {
				t.Fatalf("got %v, want %v", err, tt.want)
			}
			if tt.want == nil && !bytes.Equal(got, full[:tt.length]) {
				t.Fatal("part data changed")
			}
			if tt.want != nil && got != nil {
				t.Fatal("returned an invalid part")
			}
		})
	}
}
func TestOnePrivateBufferPerPart(t *testing.T) {
	full := make([]byte, partBytes)
	var input bytes.Reader
	var part, previous []byte
	count := testing.AllocsPerRun(8, func() {
		input.Reset(full)
		var err error
		previous = part
		part, err = readPartBody(&input, partBytes)
		if err != nil {
			t.Fatal(err)
		}
	})
	if count > 4 {
		t.Fatalf("full part used %.1f allocations, want at most four", count)
	}
	part[0] = 1
	if previous[0] != 0 || full[0] != 0 {
		t.Fatal("distinct uploads share data")
	}
}
func BenchmarkPartBody(b *testing.B) {
	full := make([]byte, partBytes)
	var input bytes.Reader
	b.ReportAllocs()
	b.SetBytes(partBytes)
	for b.Loop() {
		input.Reset(full)
		body, err := readPartBody(&input, partBytes)
		if err != nil || len(body) != partBytes {
			b.Fatal("invalid part")
		}
	}
}

func TestShortReservationStopsAtTheOverrunByte(t *testing.T) {
	input := bytes.NewReader(make([]byte, partBytes+8))
	data, err := readPartBody(input, 1)
	if err != application.ErrTooLarge || data != nil || input.Len() != 7 {
		t.Fatalf("excess read: %v, remaining %d", err, input.Len())
	}
}
