package media

import (
	"encoding/binary"
	"image"
	"image/color"
)

// Compact makes the stored copy of a photo smaller (B-BR-M08): the longest side
// is at most side, and the picture is encoded once with quality. It reads a JPEG
// that was already sanitized, never the bytes of a sender. It answers the photo
// as it came when that is not larger, when it is already within side and encoded
// at least as coarsely, and when anything fails: compression refuses no photo.
func Compact(clean []byte, side, quality int) (out []byte) {
	defer func() {
		if recover() != nil {
			out = clean
		}
	}()
	img, err := decode(clean)
	if err != nil {
		return clean
	}
	if bounds := img.Bounds(); max(bounds.Dx(), bounds.Dy()) > side {
		pixels, readable := img.(image.RGBA64Image)
		if !readable {
			return clean
		}
		img = Shrink(pixels, side)
	} else if asCoarse(clean, quality) {
		return clean
	}
	small, err := encode(img, quality)
	if err != nil || len(small) >= len(clean) {
		return clean
	}
	return small
}

// asCoarse tells whether another pass at quality could only repeat the loss that
// the photo already has: no step of its brightness is finer than what the encoder
// uses at that quality.
func asCoarse(clean []byte, quality int) bool {
	sample, err := encode(image.NewGray(image.Rect(0, 0, 8, 8)), quality)
	if err != nil {
		return false
	}
	have, known := luminance(clean)
	want, read := luminance(sample)
	if !known || !read {
		return false
	}
	for i := range want {
		if have[i] < want[i] {
			return false
		}
	}
	return true
}

// luminance reads the quantization table that the first component of a baseline
// JPEG uses, in the order of the file.
func luminance(clean []byte) (table [64]uint16, ok bool) {
	var tables [4][64]uint16
	var defined [4]bool
	used := -1
	for at := 2; at+4 <= len(clean) && clean[at] == 0xFF; {
		marker, end := clean[at+1], at+2+int(binary.BigEndian.Uint16(clean[at+2:]))
		if end < at+4 || end > len(clean) {
			return table, false
		}
		body := clean[at+4 : end]
		at = end
		switch marker {
		case 0xDB:
			for len(body) > 0 {
				id, width := body[0]&0x0F, 1+int(body[0]>>4)
				if id > 3 || width > 2 || len(body) < 1+64*width {
					return table, false
				}
				for i := range 64 {
					if width == 1 {
						tables[id][i] = uint16(body[1+i])
					} else {
						tables[id][i] = binary.BigEndian.Uint16(body[1+2*i:])
					}
				}
				defined[id], body = true, body[1+64*width:]
			}
		case 0xC0, 0xC1:
			// Precision, height, width, count, then identifier, sampling and
			// table of the first component.
			if len(body) < 9 || body[8] > 3 {
				return table, false
			}
			used = int(body[8])
		case 0xDA:
			if used < 0 || !defined[used] {
				return table, false
			}
			return tables[used], true
		}
	}
	return table, false
}

// Shrink averages the pixels that each point of the copy covers, so that the
// longest side is at most side. A picture within it keeps its size.
func Shrink(src image.RGBA64Image, side int) *image.RGBA {
	bounds := src.Bounds()
	width, height := bounds.Dx(), bounds.Dy()
	w, h := width, height
	if longest := max(width, height); longest > side {
		w, h = max(1, width*side/longest), max(1, height*side/longest)
	}
	dst := image.NewRGBA(image.Rect(0, 0, w, h))
	for y := range h {
		top, bottom := bounds.Min.Y+y*height/h, bounds.Min.Y+(y+1)*height/h
		for x := range w {
			left, right := bounds.Min.X+x*width/w, bounds.Min.X+(x+1)*width/w
			var r, g, b, n uint64
			for sy := top; sy < bottom; sy++ {
				for sx := left; sx < right; sx++ {
					c := src.RGBA64At(sx, sy)
					r, g, b, n = r+uint64(c.R), g+uint64(c.G), b+uint64(c.B), n+1
				}
			}
			dst.SetRGBA(x, y, color.RGBA{R: uint8(r / n >> 8), G: uint8(g / n >> 8), B: uint8(b / n >> 8), A: 0xff})
		}
	}
	return dst
}
