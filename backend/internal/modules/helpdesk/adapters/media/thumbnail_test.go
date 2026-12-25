package media

import (
	"bytes"
	"image"
	"image/color"
	"image/jpeg"
	"math/rand/v2"
	"testing"

	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/helpdesk/domain"
)

func small(t *testing.T, img image.Image) image.Image {
	t.Helper()
	out, ok := Thumbnail(img)
	if !ok {
		t.Fatal("no small copy")
	}
	if len(out) > domain.MaxThumbnailBytes {
		t.Fatalf("%d bytes", len(out))
	}
	decoded, err := jpeg.Decode(bytes.NewReader(out))
	if err != nil {
		t.Fatal(err)
	}
	return decoded
}

// B-BR-HELP-03: at most 320 px on the longest side, keeping the shape.
func TestTheSmallCopyKeepsTheShapeWithinItsBounds(t *testing.T) {
	for name, c := range map[string]struct{ width, height, wantWidth, wantHeight int }{
		"wide":           {2400, 1200, 320, 160},
		"tall":           {1080, 2400, 144, 320},
		"already small":  {40, 30, 40, 30},
		"at the bound":   {320, 320, 320, 320},
		"a single line":  {8192, 1, 320, 1},
		"a single point": {1, 1, 1, 1},
	} {
		got := small(t, image.NewGray(image.Rect(0, 0, c.width, c.height))).Bounds()
		if got.Dx() != c.wantWidth || got.Dy() != c.wantHeight {
			t.Errorf("%s: %dx%d, want %dx%d", name, got.Dx(), got.Dy(), c.wantWidth, c.wantHeight)
		}
	}
}

// The pixels stay where they were: a red left half and a blue right half, read
// from the planes a JPEG decodes to.
func TestTheSmallCopyShowsThePicture(t *testing.T) {
	img := image.NewRGBA(image.Rect(0, 0, 1000, 500))
	for x := range 1000 {
		for y := range 500 {
			c := color.RGBA{255, 0, 0, 255}
			if x >= 500 {
				c = color.RGBA{0, 0, 255, 255}
			}
			img.SetRGBA(x, y, c)
		}
	}
	var encoded bytes.Buffer
	if err := jpeg.Encode(&encoded, img, &jpeg.Options{Quality: 95}); err != nil {
		t.Fatal(err)
	}
	decoded, err := jpeg.Decode(&encoded)
	if err != nil {
		t.Fatal(err)
	}
	got := small(t, decoded)
	left, _, _, _ := got.At(40, 80).RGBA()
	_, _, right, _ := got.At(280, 80).RGBA()
	if left < 0xe000 || right < 0xe000 {
		t.Errorf("left red %#x, right blue %#x", left, right)
	}
}

// A picture that no encoder shrinks still fits, with less quality.
func TestTheSmallCopyOfNoiseStaysWithinItsBytes(t *testing.T) {
	random := rand.New(rand.NewPCG(1, 2))
	img := image.NewRGBA(image.Rect(0, 0, 320, 320))
	for i := range img.Pix {
		img.Pix[i] = byte(random.Uint32())
	}
	small(t, img)
}

// A picture whose copy cannot be made simply has none.
func TestPixelsThatCannotBeReadHaveNoSmallCopy(t *testing.T) {
	for name, img := range map[string]image.Image{
		"empty": image.NewGray(image.Rect(0, 0, 0, 0)),
		"short": &image.Gray{Pix: []byte{1}, Stride: 500, Rect: image.Rect(0, 0, 500, 500)},
	} {
		if out, ok := Thumbnail(img); ok || out != nil {
			t.Errorf("%s: %d bytes", name, len(out))
		}
	}
}
