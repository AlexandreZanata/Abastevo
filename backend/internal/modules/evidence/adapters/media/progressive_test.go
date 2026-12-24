package media

import (
	"encoding/binary"
	"errors"
	"testing"
)

// flatJPEG builds a four-channel Adobe JPEG with one flat DC scan and the
// given frame marker: 0xC0 is baseline, 0xC2 progressive.
func flatJPEG(marker byte, width, height int) []byte {
	segment := func(out []byte, code byte, body ...byte) []byte {
		out = append(out, 0xFF, code)
		out = binary.BigEndian.AppendUint16(out, uint16(len(body)+2))
		return append(out, body...)
	}
	out := []byte{0xFF, 0xD8}
	out = segment(out, 0xEE, 'A', 'd', 'o', 'b', 'e', 0, 100, 0, 0, 0, 0, 0)
	quant := make([]byte, 65)
	for i := 1; i < len(quant); i++ {
		quant[i] = 1
	}
	out = segment(out, 0xDB, quant...)
	frame := []byte{8}
	frame = binary.BigEndian.AppendUint16(frame, uint16(height))
	frame = binary.BigEndian.AppendUint16(frame, uint16(width))
	frame = append(frame, 4, 1, 0x11, 0, 2, 0x11, 0, 3, 0x11, 0, 4, 0x11, 0)
	out = segment(out, marker, frame...)
	// One Huffman code of one bit for the symbol 0, as DC and as AC table.
	for _, class := range []byte{0x00, 0x10} {
		table := make([]byte, 18)
		table[0], table[1] = class, 1
		out = segment(out, 0xC4, table...)
	}
	end, bits := byte(63), 2
	if marker == 0xC2 {
		end, bits = 0, 1
	}
	out = segment(out, 0xDA, 4, 1, 0, 2, 0, 3, 0, 4, 0, 0, end, 0)
	total := ((width + 7) / 8) * ((height + 7) / 8) * 4 * bits
	out = append(out, make([]byte, total/8)...)
	if rest := total % 8; rest != 0 {
		out = append(out, byte(0xFF>>rest))
	}
	return append(out, 0xFF, 0xD9)
}

// A progressive frame makes the decoder hold every coefficient of the image,
// about 2.5 times what the same picture costs as baseline.
func TestProgressiveFrameIsRefused(t *testing.T) {
	progressive := flatJPEG(0xC2, 64, 48)
	for name, inspect := range map[string]func([]byte) (Dims, error){"inspect": Inspect, "forward": InspectForward} {
		if _, err := inspect(progressive); !errors.Is(err, ErrInvalidImage) {
			t.Errorf("%s = %v, want ErrInvalidImage", name, err)
		}
	}
	if _, err := Sanitize(progressive); !errors.Is(err, ErrInvalidImage) {
		t.Errorf("sanitize = %v, want ErrInvalidImage", err)
	}
	if _, err := Sanitize(flatJPEG(0xC0, 64, 48)); err != nil {
		t.Fatalf("the same picture as baseline = %v", err)
	}
}
