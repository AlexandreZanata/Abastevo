package application

import (
	"bytes"
	"image"
	"image/color"
	"image/jpeg"
	"testing"
)

func TestPhotoPreservesPixelsAndDropsMetadata(t *testing.T) {
	img := image.NewRGBA(image.Rect(0, 0, 45, 33))
	for y := range 33 {
		for x := range 45 {
			img.Set(x, y, color.RGBA{R: uint8(x * 7), G: uint8(y * 6), B: 90, A: 255})
		}
	}
	var b bytes.Buffer
	if err := jpeg.Encode(&b, img, &jpeg.Options{Quality: 95}); err != nil {
		t.Fatal(err)
	}
	clean := b.Bytes()
	meta := []byte{0xff, 0xe1, 0, 8, 'E', 'x', 'i', 'f', 0, 0, 0xff, 0xfe, 0, 5, 'x', 'y', 'z'}
	in := append(append(append([]byte{}, clean[:2]...), meta...), clean[2:]...)
	got, err := SanitizeJPEG(in)
	if err != nil || !bytes.Equal(got, clean) {
		t.Fatalf("metadata or pixel stream changed: %v", err)
	}
	for _, bad := range [][]byte{nil, []byte("not jpeg"), clean[:len(clean)-1], append(append([]byte{}, clean...), 0), {255, 216, 255, 225, 255, 255}, {255, 216, 255, 218, 0, 0}, bytes.Repeat([]byte{1}, 524289)} {
		if _, err := SanitizeJPEG(bad); err == nil {
			t.Fatal("invalid image accepted")
		}
	}
	b.Reset()
	if err := jpeg.Encode(&b, image.NewGray(image.Rect(0, 0, 1025, 20)), nil); err != nil {
		t.Fatal(err)
	}
	if _, err := SanitizeJPEG(b.Bytes()); err == nil {
		t.Fatal("oversized dimensions accepted")
	}
}
