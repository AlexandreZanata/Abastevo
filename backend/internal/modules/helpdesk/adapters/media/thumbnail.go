package media

import (
	"bytes"
	"image"
	"image/jpeg"

	evidencemedia "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/evidence/adapters/media"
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
	small := evidencemedia.Shrink(pixels, domain.MaxThumbnailSide)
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
