package media

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"image"
	"image/color"
	"image/jpeg"
	"math/rand/v2"
	"testing"
)

// scene is a synthetic picture with soft areas, edges and a little grain, so
// that an encoder behaves on it as on a photo.
func scene(width, height int) *image.RGBA {
	random := rand.New(rand.NewPCG(7, 11))
	img := image.NewRGBA(image.Rect(0, 0, width, height))
	for y := range height {
		for x := range width {
			level := 40 + 120*x/width + 60*y/height
			if (x/23+y/31)%5 == 0 {
				level = 230 - level/2
			}
			level += random.IntN(17) - 8
			img.SetRGBA(x, y, color.RGBA{R: clamp(level), G: clamp(level * 3 / 4), B: clamp(255 - level), A: 0xff})
		}
	}
	return img
}

func clamp(level int) uint8 { return uint8(max(0, min(255, level))) }

func jpegOf(t *testing.T, img image.Image, quality int) []byte {
	t.Helper()
	out, err := encode(img, quality)
	if err != nil {
		t.Fatal(err)
	}
	return out
}

// B-BR-M08: fewer bytes, within the side, with the shape of the photo.
func TestCompactMakesAPhotoSmallerAndKeepsItsShape(t *testing.T) {
	for name, c := range map[string]struct{ width, height, wantWidth, wantHeight int }{
		"wide":            {1200, 600, 400, 200},
		"tall":            {600, 1200, 200, 400},
		"at the side":     {400, 300, 400, 300},
		"within the side": {200, 100, 200, 100},
		"one line":        {900, 1, 400, 1},
	} {
		in := jpegOf(t, scene(c.width, c.height), SanitizeQuality)
		out := Compact(in, 400, 20)
		if len(out) >= len(in) {
			t.Errorf("%s: %d bytes from %d", name, len(out), len(in))
		}
		dims, err := Inspect(out)
		if err != nil || dims != (Dims{c.wantWidth, c.wantHeight}) {
			t.Errorf("%s: %v %v", name, dims, err)
		}
		// Only what an encoder writes for pixels: no application data, no comment.
		for at := 2; at+3 < len(out) && out[at+1] != 0xDA; at += 2 + int(out[at+2])<<8 + int(out[at+3]) {
			if marker := out[at+1]; marker == 0xFE || marker >= 0xE0 && marker <= 0xEF {
				t.Errorf("%s: segment %#x", name, marker)
			}
		}
	}
}

// The picture stays where it was: a red left half and a blue right half.
func TestCompactShowsTheSamePicture(t *testing.T) {
	img := image.NewRGBA(image.Rect(0, 0, 1000, 500))
	for y := range 500 {
		for x := range 1000 {
			c := color.RGBA{R: 255, A: 255}
			if x >= 500 {
				c = color.RGBA{B: 255, A: 255}
			}
			img.SetRGBA(x, y, c)
		}
	}
	got, err := jpeg.Decode(bytes.NewReader(Compact(jpegOf(t, img, 95), 320, 20)))
	if err != nil {
		t.Fatal(err)
	}
	if bounds := got.Bounds(); bounds.Dx() != 320 || bounds.Dy() != 160 {
		t.Fatalf("size %v", bounds)
	}
	left, _, _, _ := got.At(40, 80).RGBA()
	_, _, right, _ := got.At(280, 80).RGBA()
	if left < 0xd000 || right < 0xd000 {
		t.Errorf("left red %#x, right blue %#x", left, right)
	}
}

// A second pass, for example of a photo that somebody downloaded and sent
// again, loses nothing more.
func TestCompactLeavesItsOwnResultAlone(t *testing.T) {
	for name, c := range map[string]struct{ width, height, quality int }{
		"shrunk":        {1200, 900, 20},
		"same size":     {380, 200, 20},
		"finer tables":  {1200, 900, 60},
		"coarse tables": {1200, 900, 5},
	} {
		once := Compact(jpegOf(t, scene(c.width, c.height), 92), 400, c.quality)
		if twice := Compact(once, 400, c.quality); !bytes.Equal(once, twice) {
			t.Errorf("%s: %d bytes, then %d", name, len(once), len(twice))
		}
	}
}

// Grain that was cut at black and white shrinks a little at every pass, so only
// the comparison of the tables keeps it as it is.
func TestCompactKeepsAPhotoThatIsAlreadyAsCoarse(t *testing.T) {
	random := rand.New(rand.NewPCG(1, 2))
	img := image.NewGray(image.Rect(0, 0, 256, 256))
	for i := range img.Pix {
		img.Pix[i] = uint8(255 * random.IntN(2))
	}
	for _, quality := range []int{10, 20} {
		in := jpegOf(t, img, quality)
		decoded, err := decode(in)
		if err != nil {
			t.Fatal(err)
		}
		if again := jpegOf(t, decoded, 20); quality == 20 && len(again) >= len(in) {
			t.Fatalf("the sample does not shrink: %d bytes, then %d", len(in), len(again))
		}
		if out := Compact(in, 256, 20); !bytes.Equal(out, in) {
			t.Errorf("quality %d was encoded again", quality)
		}
	}
	if out := Compact(jpegOf(t, img, 21), 256, 20); bytes.Equal(out, jpegOf(t, img, 21)) {
		t.Error("finer tables were taken for coarse ones")
	}
}

func TestCompactNeverReturnsMoreBytes(t *testing.T) {
	flat := image.NewGray(image.Rect(0, 0, 16, 16))
	for i := range flat.Pix {
		flat.Pix[i] = 128
	}
	long := image.NewGray(image.Rect(0, 0, 420, 8))
	for name, img := range map[string]image.Image{
		"one point": scene(1, 1), "flat": flat, "a gray strip over the side": long, "small": scene(9, 9),
	} {
		for _, quality := range []int{SanitizeQuality, 20, 3} {
			in := jpegOf(t, img, quality)
			out := Compact(in, 400, 20)
			if len(out) > len(in) || len(out) == len(in) && !bytes.Equal(out, in) {
				t.Errorf("%s at %d: %d bytes from %d", name, quality, len(out), len(in))
			}
		}
	}
}

// Compression never refuses a photo and never damages one: what it cannot read
// goes on as it came.
func TestCompactReturnsWhatItCannotRead(t *testing.T) {
	whole := jpegOf(t, scene(600, 300), 85)
	for name, in := range map[string][]byte{
		"nothing": nil, "text": []byte("not a picture"), "cut": whole[:len(whole)/2],
		"trailing data": append(bytes.Clone(whole), "tail"...),
		"too large":     withPatchedDimensions(t, whole, 9000, 9000),
	} {
		if out := Compact(in, 400, 20); !bytes.Equal(out, in) {
			t.Errorf("%s: %d bytes from %d", name, len(out), len(in))
		}
	}
}

// The brightness of a phone's JPEG may use any of the four tables.
func TestLuminanceFollowsTheTableOfTheFrame(t *testing.T) {
	in := jpegOf(t, scene(32, 32), 50)
	want, ok := luminance(in)
	// The first entries of the table that the format suggests, at quality 50.
	if !ok || !bytes.Equal([]byte{byte(want[0]), byte(want[1]), byte(want[2]), byte(want[3])}, []byte{16, 11, 12, 14}) {
		t.Fatalf("%v %v", ok, want)
	}
	swapped := bytes.Clone(in)
	tables := bytes.Index(swapped, []byte{0xFF, 0xDB}) + 4
	swapped[tables], swapped[tables+65] = 1, 0
	frame := bytes.Index(swapped, []byte{0xFF, 0xC0})
	for component := range 3 {
		swapped[frame+12+3*component] ^= 1
	}
	if _, err := decode(swapped); err != nil {
		t.Fatal(err)
	}
	if got, ok := luminance(swapped); !ok || got != want {
		t.Errorf("%v %v", ok, got)
	}
	for name, broken := range map[string][]byte{
		"nothing": nil, "no frame": in[:tables], "text": []byte("not a picture"), "cut table": in[:tables+20],
	} {
		if _, ok := luminance(broken); ok {
			t.Errorf("%s has a table", name)
		}
	}
}

// Thin strokes are what small text is made of. Each keeps its weight when the
// picture shrinks a little, wherever it lies, and white paper stays white.
func TestCompactWeighsEveryPixelTheSame(t *testing.T) {
	const width, side, pitch = 1200, 1024, 20
	img := image.NewGray(image.Rect(0, 0, width, 40))
	for i := range img.Pix {
		img.Pix[i] = 255
		if i%width%pitch == pitch/2 {
			img.Pix[i] = 0
		}
	}
	for name, turned := range map[string]bool{"lines across": false, "lines down": true} {
		src := image.Image(img)
		if turned {
			flipped := image.NewGray(image.Rect(0, 0, 40, width))
			for i, level := range img.Pix {
				flipped.SetGray(i/width, i%width, color.Gray{Y: level})
			}
			src = flipped
		}
		small := average(src.(image.RGBA64Image), side)
		at := func(i int) int {
			if turned {
				return int(small.RGBAAt(10, i).R)
			}
			return int(small.RGBAAt(i, 10).R)
		}
		for line := range width / pitch {
			middle, ink := (line*pitch+pitch/2)*side/width, 0
			for i := middle - 3; i <= middle+4; i++ {
				ink += 255 - at(i)
			}
			if want := 255 * side / width; ink < want-3 || ink > want+3 {
				t.Fatalf("%s: line %d weighs %d, want %d", name, line, ink, want)
			}
		}
		if at(0) != 255 || at(side-1) != 255 {
			t.Errorf("%s: paper is %d and %d", name, at(0), at(side-1))
		}
	}
}

// Moderation recognizes a removed driver photo by the digest of the stored bytes
// (B-BR-DRIVER-PHOTO-03). If this fails after a change of the numbers, of the
// averaging or of the Go version, photos that were removed while the compression
// was on would be accepted again: settle that before writing the new digest here.
func TestCompactDriverPhotoWritesTheBytesOfEarlierReleases(t *testing.T) {
	img := image.NewRGBA(image.Rect(0, 0, 700, 650))
	for y := range 650 {
		for x := range 700 {
			img.SetRGBA(x, y, color.RGBA{R: uint8(x / 3), G: uint8(y / 3), B: uint8(x * y / 1999), A: 255})
		}
	}
	const want = "f647b83ce20ebe93d8cb701b7f2b735e0ae140e55b7d26f5c888bb89489efdc2"
	sum := sha256.Sum256(CompactDriverPhoto(jpegOf(t, img, 90)))
	if got := hex.EncodeToString(sum[:]); got != want {
		t.Errorf("digest %s, want %s", got, want)
	}
}
