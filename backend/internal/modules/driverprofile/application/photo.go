package application

import (
	"bytes"
	"encoding/binary"
	"errors"
	"image/jpeg"
)

const MaxPhotoBytes = 512 << 10
const maxSide = 1024

var ErrPhoto = errors.New("invalid driver photo")

// SanitizeJPEG accepts one upright, baseline grayscale or YCbCr scan.
// Drop APP (including EXIF, XMP and ICC) and comment segments. Preserving
// the validated quantized image avoids a second generation of JPEG loss.
func SanitizeJPEG(in []byte) ([]byte, error) {
	if len(in) > MaxPhotoBytes || !bytes.HasPrefix(in, []byte{0xff, 0xd8}) {
		return nil, ErrPhoto
	}
	out := make([]byte, 2, len(in))
	copy(out, in[:2])
	in = in[2:]
	frame := false
	for len(in) >= 4 && in[0] == 0xff {
		marker := in[1]
		size := 2 + int(binary.BigEndian.Uint16(in[2:]))
		if size < 4 || size > len(in) {
			return nil, ErrPhoto
		}
		segment := in[:size]
		in = in[size:]
		switch {
		case marker >= 0xe0 && marker <= 0xef || marker == 0xfe:
			continue
		case marker == 0xc0:
			if frame || size < 10 || (segment[9] != 1 && segment[9] != 3) {
				return nil, ErrPhoto
			}
			frame = true
		case marker == 0xc4 || marker == 0xdb || marker == 0xdd: // Huffman, quantization, restart interval.
		case marker == 0xda:
			if !frame || !singleScan(in) {
				return nil, ErrPhoto
			}
			out = append(out, segment...)
			out = append(out, in...)
			cfg, err := jpeg.DecodeConfig(bytes.NewReader(out))
			if err != nil || cfg.Width < 1 || cfg.Height < 1 || cfg.Width > maxSide || cfg.Height > maxSide {
				return nil, ErrPhoto
			}
			if _, err = jpeg.Decode(bytes.NewReader(out)); err != nil {
				return nil, ErrPhoto
			}
			return out, nil
		default:
			return nil, ErrPhoto
		}
		out = append(out, segment...)
	}
	return nil, ErrPhoto
}

// Reject appended payloads and additional scans. After SOS only a stuffed
// FF or a restart marker may interrupt the entropy stream before EOI.
func singleScan(scan []byte) bool {
	for {
		i := bytes.IndexByte(scan, 0xff)
		if i < 0 || i+1 >= len(scan) {
			return false
		}
		code := scan[i+1]
		scan = scan[i+2:]
		if code == 0xd9 {
			return len(scan) == 0
		}
		if code != 0 && (code < 0xd0 || code > 0xd7) {
			return false
		}
	}
}
