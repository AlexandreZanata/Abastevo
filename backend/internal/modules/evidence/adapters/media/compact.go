package media

import (
	"encoding/binary"
	"image"
	"image/color"
)

// What strong compression does to each kind of stored photo (B-BR-M08): the
// longest side in pixels and the JPEG quality. compact_measure_test.go measures
// them. The digest of a stored driver photo is also how a photo removed by
// moderation is recognized, so another number for that kind would let the ones
// removed until then come back.
const (
	PricePhotoSide, PricePhotoQuality   = 1600, 20
	DriverPhotoSide, DriverPhotoQuality = 512, 20
	HelpPictureSide, HelpPictureQuality = 2048, 20
)

// CompactPricePhoto is Compact for the sanitized copy of a price photo.
func CompactPricePhoto(clean []byte) []byte {
	return Compact(clean, PricePhotoSide, PricePhotoQuality)
}

// CompactDriverPhoto is Compact for the public photo of a driver.
func CompactDriverPhoto(clean []byte) []byte {
	return Compact(clean, DriverPhotoSide, DriverPhotoQuality)
}

// CompactHelpPicture is Compact for a picture of a help report.
func CompactHelpPicture(clean []byte) []byte {
	return Compact(clean, HelpPictureSide, HelpPictureQuality)
}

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
		img = average(pixels, side)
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

// average shrinks a picture until its longest side is side. Every point of the
// copy takes each pixel by the exact part of it that it covers, because small
// text breaks when some strokes weigh more than others. It counts in whole
// numbers, so the same photo gives the same bytes on every machine, and it holds
// one row at a time.
func average(src image.RGBA64Image, side int) *image.RGBA {
	bounds := src.Bounds()
	width, height := bounds.Dx(), bounds.Dy()
	longest := max(width, height)
	w, h := max(1, width*side/longest), max(1, height*side/longest)
	dst := image.NewRGBA(image.Rect(0, 0, w, h))
	line, total := make([]uint64, 3*w), make([]uint64, 3*w)
	// Lengths are in parts of a pixel: one pixel has w parts across and h parts
	// down, and one point of the copy has width and height of them.
	row := 0
	for y := range height {
		clear(line)
		column := 0
		for x := range width {
			c := src.RGBA64At(bounds.Min.X+x, bounds.Min.Y+y)
			for from, end := x*w, (x+1)*w; from < end; {
				until := min(end, (column+1)*width)
				share := uint64(until - from)
				line[3*column] += share * uint64(c.R)
				line[3*column+1] += share * uint64(c.G)
				line[3*column+2] += share * uint64(c.B)
				if from = until; from == (column+1)*width {
					column++
				}
			}
		}
		for from, end := y*h, (y+1)*h; from < end; {
			until := min(end, (row+1)*height)
			for i, sum := range line {
				total[i] += uint64(until-from) * sum
			}
			if from = until; from == (row+1)*height {
				whole := uint64(width) * uint64(height) * 0xffff
				level := func(i int) uint8 { return uint8((total[i]*0xff + whole/2) / whole) }
				for x := range w {
					dst.SetRGBA(x, row, color.RGBA{R: level(3 * x), G: level(3*x + 1), B: level(3*x + 2), A: 0xff})
				}
				clear(total)
				row++
			}
		}
	}
	return dst
}
