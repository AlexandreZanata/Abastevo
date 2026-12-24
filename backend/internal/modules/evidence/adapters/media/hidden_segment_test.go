package media

import (
	"bytes"
	"encoding/binary"
	"errors"
	"image/jpeg"
	"testing"
)

// wrapped hides raw[from:to] in what reads as a segment with a length after
// the given marker. The decoder treats FF 00 as stray data and parses the body.
func wrapped(raw []byte, marker byte, from, to int) []byte {
	out := append([]byte{}, raw[:from]...)
	out = append(out, 0xFF, marker)
	out = binary.BigEndian.AppendUint16(out, uint16(to-from+2))
	out = append(out, raw[from:to]...)
	return append(out, raw[to:]...)
}

func assertRefused(t *testing.T, raw []byte) {
	t.Helper()
	calls := map[string]func([]byte) error{
		"inspect":          func(b []byte) error { _, err := Inspect(b); return err },
		"forward":          func(b []byte) error { _, err := InspectForward(b); return err },
		"sanitize":         func(b []byte) error { _, err := Sanitize(b); return err },
		"sanitize forward": func(b []byte) error { _, err := SanitizeForward(b); return err },
	}
	for name, call := range calls {
		if err := call(raw); !errors.Is(err, ErrInvalidImage) {
			t.Errorf("%s = %v, want ErrInvalidImage", name, err)
		}
	}
}

func TestProgressiveFrameHiddenFromTheWalkIsRefused(t *testing.T) {
	progressive := flatJPEG(0xC2, 64, 48)
	from := bytes.Index(progressive, []byte{0xFF, 0xC2})
	to := from + 2 + int(binary.BigEndian.Uint16(progressive[from+2:]))
	hidden := wrapped(progressive, 0x00, from, to)
	if _, err := jpeg.Decode(bytes.NewReader(hidden)); err != nil {
		t.Fatalf("the decoder must read the hidden frame, got %v", err)
	}
	assertRefused(t, hidden)
}

func TestScanHiddenFromTheWalkIsRefused(t *testing.T) {
	baseline := flatJPEG(0xC0, 64, 48)
	from, to := bytes.Index(baseline, []byte{0xFF, 0xDA}), len(baseline)-2
	scan := append([]byte{}, baseline[from:to]...)
	twice := append(append(append([]byte{}, baseline[:to]...), scan...), 0xFF, 0xD9)
	hidden := wrapped(twice, 0x00, from, to)
	if _, err := jpeg.Decode(bytes.NewReader(hidden)); err != nil {
		t.Fatalf("the decoder must run the hidden scan, got %v", err)
	}
	assertRefused(t, hidden)
}

// No marker below SOF0 names a segment the decoder accepts, and SOI has no
// length, so the walk must not skip bytes after any of them.
func TestSegmentTheDecoderDoesNotSkipIsRefused(t *testing.T) {
	baseline := flatJPEG(0xC0, 64, 48)
	from := bytes.Index(baseline, []byte{0xFF, 0xDB})
	for marker := 0; marker < 0xC0; marker++ {
		assertRefused(t, wrapped(baseline, byte(marker), from, from))
	}
	assertRefused(t, wrapped(baseline, 0xD8, from, from))
}
