package media

import (
	"bytes"
	"encoding/binary"
	"errors"
	"testing"
)

func box(kind string, payload ...[]byte) []byte {
	body := bytes.Join(payload, nil)
	out := binary.BigEndian.AppendUint32(nil, uint32(8+len(body)))
	return append(append(out, kind...), body...)
}

func u16(v int) []byte   { return binary.BigEndian.AppendUint16(nil, uint16(v)) }
func u32(v int) []byte   { return binary.BigEndian.AppendUint32(nil, uint32(v)) }
func zeros(n int) []byte { return make([]byte, n) }

type movie struct {
	seconds  int
	codec    string
	dataRef  []byte
	moovTail [][]byte
	topTail  [][]byte
	offset   int // 0 means inside mdat
}

func videoEntry(codec string) []byte {
	return box(codec, zeros(6), u16(1), zeros(16), u16(1080), u16(2400), zeros(50), box("avcC", zeros(8)))
}

func track(handler string, entry []byte, offset int, dataRef []byte) []byte {
	return box("trak", box("tkhd", zeros(84)), box("mdia",
		box("mdhd", zeros(24)),
		box("hdlr", zeros(8), []byte(handler), zeros(13)),
		box("minf", box("vmhd", zeros(12)),
			box("dinf", box("dref", zeros(4), u32(1), dataRef)),
			box("stbl",
				box("stsd", zeros(4), u32(1), entry),
				box("stts", zeros(8)), box("stsc", zeros(8)), box("stsz", zeros(12)),
				box("stco", zeros(4), u32(1), u32(offset))))))
}

func (m movie) bytes() []byte {
	if m.seconds == 0 {
		m.seconds = 30
	}
	if m.codec == "" {
		m.codec = "avc1"
	}
	if m.dataRef == nil {
		m.dataRef = box("url ", u32(1))
	}
	ftyp := box("ftyp", []byte("isom"), u32(0), []byte("mp42"))
	mdat := box("mdat", []byte("frame-bytes"))
	offset := m.offset
	if offset == 0 {
		offset = len(ftyp) + 8
	}
	moov := [][]byte{
		box("mvhd", zeros(4), zeros(8), u32(1000), u32(m.seconds*1000), zeros(80)),
		track("vide", videoEntry(m.codec), offset, m.dataRef),
	}
	moov = append(moov, m.moovTail...)
	out := bytes.Join([][]byte{ftyp, mdat, box("moov", moov...)}, nil)
	return append(out, bytes.Join(m.topTail, nil)...)
}

func TestRecordingAccepted(t *testing.T) {
	raw := movie{}.bytes()
	clean := bytes.Clone(raw)
	info, err := SanitizeRecording(clean)
	if err != nil {
		t.Fatal(err)
	}
	if info.Width != 1080 || info.Height != 2400 || info.DurationMillis != 30000 {
		t.Fatalf("info %+v", info)
	}
	if !bytes.Equal(raw, clean) {
		t.Fatal("a file without metadata must not change")
	}
}

func TestMetadataIsBlankedInPlace(t *testing.T) {
	place := []byte("+12.3456-055.7000/")
	raw := movie{
		moovTail: [][]byte{
			box("udta", box("\xa9xyz", place)),
			box("meta", place),
			track("meta", box("mett", place), 28, box("url ", u32(1))),
		},
		topTail: [][]byte{box("uuid", place)},
	}.bytes()
	clean := bytes.Clone(raw)
	if _, err := SanitizeRecording(clean); err != nil {
		t.Fatal(err)
	}
	if len(clean) != len(raw) || bytes.Contains(clean, place) || bytes.Contains(clean, []byte("udta")) {
		t.Fatal("metadata survived or the layout moved")
	}
	if _, err := SanitizeRecording(clean); err != nil {
		t.Fatalf("sanitized output must stay valid: %v", err)
	}
}

func TestRecordingRefused(t *testing.T) {
	valid := movie{}.bytes()
	external := box("url ", u32(0), []byte("http://attacker.example/x\x00"))
	for name, c := range map[string]struct {
		raw  []byte
		want error
	}{
		"empty":           {nil, ErrContainer},
		"jpeg":            {[]byte{0xff, 0xd8, 0xff, 0xd9, 0, 0, 0, 0}, ErrContainer},
		"trailing-bytes":  {append(bytes.Clone(valid), "PK\x03\x04"...), ErrContainer},
		"truncated":       {valid[:len(valid)-3], ErrContainer},
		"size-zero":       {append(bytes.Clone(valid), 0, 0, 0, 0, 'm', 'd', 'a', 't'), ErrContainer},
		"size-overflow":   {append(bytes.Clone(valid), 0, 0, 0, 1, 'm', 'd', 'a', 't', 0xff, 0xff, 0xff, 0xff, 0xff, 0xff, 0xff, 0xff), ErrContainer},
		"unknown-top":     {append(bytes.Clone(valid), box("zip ", []byte("x"))...), ErrContainer},
		"fragmented":      {append(bytes.Clone(valid), box("moof", zeros(4))...), ErrContainer},
		"fragment-header": {movie{moovTail: [][]byte{box("mvex", zeros(8))}}.bytes(), ErrContainer},
		"second-moov":     {append(bytes.Clone(valid), box("moov", zeros(8))...), ErrContainer},
		"external-data":   {movie{dataRef: external}.bytes(), ErrContainer},
		"offset-outside":  {movie{offset: 4}.bytes(), ErrContainer},
		"other-codec":     {movie{codec: "mp4v"}.bytes(), ErrCodec},
		"encrypted":       {movie{codec: "encv"}.bytes(), ErrCodec},
		"too-long":        {movie{seconds: 92}.bytes(), ErrDuration},
		"two-sounds": {movie{moovTail: [][]byte{
			track("soun", box("mp4a", zeros(28)), 28, box("url ", u32(1))),
			track("soun", box("mp4a", zeros(28)), 28, box("url ", u32(1))),
		}}.bytes(), ErrCodec},
		"audio-only": {bytes.Replace(bytes.Clone(valid), []byte("vide"), []byte("soun"), 1), ErrCodec},
	} {
		if _, err := SanitizeRecording(c.raw); !errors.Is(err, c.want) {
			t.Errorf("%s: %v want %v", name, err, c.want)
		}
	}
}

func TestBoxFloodIsRefused(t *testing.T) {
	raw := movie{}.bytes()
	for i := 0; i < maxBoxes; i++ {
		raw = append(raw, box("free")...)
	}
	if _, err := SanitizeRecording(raw); !errors.Is(err, ErrContainer) {
		t.Fatal(err)
	}
}

func FuzzSanitizeRecording(f *testing.F) {
	f.Add(movie{}.bytes())
	f.Add(movie{moovTail: [][]byte{box("udta", zeros(4))}}.bytes())
	f.Fuzz(func(t *testing.T, raw []byte) {
		size := len(raw)
		if _, err := SanitizeRecording(raw); err == nil {
			// Whatever passes once passes again: blanking never breaks it.
			if _, err := SanitizeRecording(raw); err != nil || len(raw) != size {
				t.Fatalf("sanitized output refused: %v", err)
			}
		}
	})
}
