package media

import (
	"bytes"
	"os"
	"testing"
)

// screen.mp4 is one second of a synthetic test picture and tone, made by
// ffmpeg with a title and a made-up location.
func TestARealFileLosesItsMetadataAndKeepsItsMedia(t *testing.T) {
	raw, err := os.ReadFile("testdata/screen.mp4")
	if err != nil {
		t.Fatal(err)
	}
	clean := bytes.Clone(raw)
	recording, err := SanitizeRecording(clean)
	if err != nil {
		t.Fatal(err)
	}
	if recording.Width != 96 || recording.Height != 160 || recording.DurationMillis < 900 || recording.DurationMillis > 1100 {
		t.Fatalf("recording %+v", recording)
	}
	if len(clean) != len(raw) {
		t.Fatalf("the file changed its length: %d to %d", len(raw), len(clean))
	}
	// ffmpeg writes a location as a binary "loci" box.
	for _, leak := range []string{"synthetic-title", "loci"} {
		if !bytes.Contains(raw, []byte(leak)) {
			t.Fatalf("the sample does not hold %q", leak)
		}
		if bytes.Contains(clean, []byte(leak)) {
			t.Errorf("%q survived", leak)
		}
	}
	// The index of this sample comes first, so the media is its whole tail.
	media := bytes.Index(raw, []byte("mdat"))
	if media < 0 || !bytes.Equal(clean[media:], raw[media:]) {
		t.Error("the coded media changed")
	}
}
