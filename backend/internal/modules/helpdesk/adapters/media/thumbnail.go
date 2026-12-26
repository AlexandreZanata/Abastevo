package media

import (
	"bytes"
	"image"
	"image/color"
	"image/jpeg"

	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/helpdesk/domain"
)

// Thumbnail writes the small copy of the decoded pixels of a picture: a JPEG
// within domain.MaxThumbnailSide and domain.MaxThumbnailBytes (B-BR-HELP-03).
// It reads no encoded byte. It answers false when the copy cannot be made,
// which never refuses the picture.
func Thumbnail(img image.Image) (out []byte, ok bool) {
	defer func() {
		if recover() != nil {
			out, ok = nil, false
		}
	}()
	pixels, readable := img.(image.RGBA64Image)
	if !readable || img.Bounds().Empty() {
		return nil, false
	}
	small := shrink(pixels, domain.MaxThumbnailSide)
	for _, quality := range []int{80, 60, 40, 20} {
		var encoded bytes.Buffer
		if err := jpeg.Encode(&encoded, small, &jpeg.Options{Quality: quality}); err != nil {
			return nil, false
		}
		if encoded.Len() <= domain.MaxThumbnailBytes {
			return encoded.Bytes(), true
		}
	}
	return nil, false
}

// shrink averages the pixels that each point of the copy covers, so that the
// longest side is at most side. A picture within it keeps its size.
func shrink(src image.RGBA64Image, side int) *image.RGBA {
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
