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
	// hidden follows the video sample inside mdat.
	hidden []byte
	// length, decode, header and edit replace the duration of one source.
	length, decode, header, edit int
	ftypTail                     []byte
	edtsTail, entryTail          [][]byte
	name                         []byte // compressor name of the video entry
	handlerName                  []byte
	stcoTail                     []byte
	sampleSize, chunkSamples     int
}

const frame = "frame-bytes"

func videoEntry(codec string, name []byte, tail ...[]byte) []byte {
	if name == nil {
		name = zeros(32)
	}
	return box(codec, append([][]byte{zeros(6), u16(1), zeros(16), u16(1080), u16(2400), zeros(14), name, u16(24), u16(0xffff),
		box("avcC", zeros(8))}, tail...)...)
}

type sampled struct {
	handler                     string
	entry, dataRef, handlerName []byte
	offset, size, chunkSamples  int
	length, decode, header      int // seconds
	edts, stcoTail              []byte
}

func track(t sampled) []byte {
	if t.chunkSamples == 0 {
		t.chunkSamples = 1
	}
	if t.dataRef == nil {
		t.dataRef = box("url ", u32(1))
	}
	if t.handlerName == nil {
		t.handlerName = zeros(1)
	}
	return box("trak", box("tkhd", zeros(20), u32(t.header*1000), zeros(60)), t.edts, box("mdia",
		box("mdhd", zeros(12), u32(1000), u32(t.length*1000), zeros(4)),
		box("hdlr", zeros(8), []byte(t.handler), zeros(12), t.handlerName),
		box("minf", box("vmhd", zeros(12)),
			box("dinf", box("dref", zeros(4), u32(1), t.dataRef)),
			box("stbl",
				box("stsd", zeros(4), u32(1), t.entry),
				box("stts", zeros(4), u32(1), u32(1), u32(t.decode*1000)),
				box("stsc", zeros(4), u32(1), u32(1), u32(t.chunkSamples), u32(1)),
				box("stsz", zeros(4), u32(t.size), u32(1)),
				box("stco", zeros(4), u32(1), u32(t.offset), t.stcoTail)))))
}

func or(value, fallback int) int {
	if value == 0 {
		return fallback
	}
	return value
}

func (m movie) bytes() []byte {
	m.seconds = or(m.seconds, 30)
	if m.codec == "" {
		m.codec = "avc1"
	}
	ftyp := box("ftyp", []byte("isom"), u32(0), []byte("mp42"), m.ftypTail)
	mdat := box("mdat", []byte(frame), m.hidden)
	offset := or(m.offset, len(ftyp)+8)
	var edts []byte
	if m.edit != 0 || m.edtsTail != nil {
		children := append([][]byte{box("elst", zeros(4), u32(1), u32(or(m.edit, m.seconds)*1000), u32(0), u32(1<<16))}, m.edtsTail...)
		edts = box("edts", children...)
	}
	moov := [][]byte{
		box("mvhd", zeros(4), zeros(8), u32(1000), u32(m.seconds*1000), zeros(80)),
		track(sampled{handler: "vide", entry: videoEntry(m.codec, m.name, m.entryTail...), dataRef: m.dataRef,
			handlerName: m.handlerName, offset: offset, size: or(m.sampleSize, len(frame)), chunkSamples: m.chunkSamples,
			length: or(m.length, m.seconds), decode: or(m.decode, m.seconds), header: or(m.header, m.seconds),
			edts: edts, stcoTail: m.stcoTail}),
	}
	moov = append(moov, m.moovTail...)
	out := bytes.Join([][]byte{ftyp, mdat, box("moov", moov...)}, nil)
	return append(out, bytes.Join(m.topTail, nil)...)
}

// firstSample is where the media of a built movie begins.
const firstSample = 28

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
			track(sampled{handler: "meta", entry: box("mett", place), offset: firstSample, size: len(frame)}),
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
			track(sampled{handler: "soun", entry: box("mp4a", zeros(28)), offset: firstSample, size: len(frame)}),
			track(sampled{handler: "soun", entry: box("mp4a", zeros(28)), offset: firstSample, size: len(frame)}),
		}}.bytes(), ErrCodec},
		"audio-only": {bytes.Replace(bytes.Clone(valid), []byte("vide"), []byte("soun"), 1), ErrCodec},
	} {
		if _, err := SanitizeRecording(c.raw); !errors.Is(err, c.want) {
			t.Errorf("%s: %v want %v", name, err, c.want)
		}
	}
}

// B-BR-HELP-04, ADR-035: bytes that no kept track plays never leave the
// server, whether they were appended to the media or belonged to a track that
// is dropped.
func TestMediaThatNothingPlaysIsZeroed(t *testing.T) {
	place, archive := []byte("+12.3456-055.7000/"), []byte("PK\x03\x04 synthetic archive PK\x05\x06")
	raw := movie{
		hidden: append(bytes.Clone(place), archive...),
		moovTail: [][]byte{track(sampled{handler: "meta", entry: box("mett", zeros(4)),
			offset: firstSample + len(frame), size: len(place)})},
	}.bytes()
	clean := bytes.Clone(raw)
	if _, err := SanitizeRecording(clean); err != nil {
		t.Fatal(err)
	}
	if len(clean) != len(raw) {
		t.Fatal("the layout moved")
	}
	if bytes.Contains(clean, place) || bytes.Contains(clean, archive) || bytes.Contains(clean, []byte("PK")) {
		t.Fatal("unplayed media survived")
	}
	if !bytes.Equal(clean[firstSample:firstSample+len(frame)], []byte(frame)) {
		t.Fatal("the video sample changed")
	}
}

func TestKeptBoxesCarryNothingElse(t *testing.T) {
	secret := []byte("synthetic-hidden-payload")
	name := append([]byte{24}, secret...)
	name = append(name, zeros(32-len(name))...)
	for where, m := range map[string]movie{
		"edit list sibling":   {edtsTail: [][]byte{box("zzzz", secret)}},
		"sample entry child":  {entryTail: [][]byte{box("uuid", secret)}},
		"second aspect ratio": {entryTail: [][]byte{box("pasp", zeros(8)), box("pasp", secret[:8])}},
		"oversized colour":    {entryTail: [][]byte{box("colr", bytes.Repeat(secret, 200))}},
		"compressor name":     {name: name},
		"handler name":        {handlerName: append(bytes.Clone(secret), 0)},
		"tail of a table":     {stcoTail: secret},
	} {
		raw := m.bytes()
		clean := bytes.Clone(raw)
		if _, err := SanitizeRecording(clean); err != nil {
			t.Errorf("%s: %v", where, err)
			continue
		}
		if len(clean) != len(raw) || bytes.Contains(clean, secret[:8]) {
			t.Errorf("%s: the payload survived", where)
		}
		if _, err := SanitizeRecording(clean); err != nil {
			t.Errorf("%s: sanitized output refused: %v", where, err)
		}
	}
}

func TestHiddenLengthAndShapeAreRefused(t *testing.T) {
	for name, c := range map[string]struct {
		m    movie
		want error
	}{
		"second media box":       {movie{topTail: [][]byte{box("mdat", []byte("PK\x03\x04"))}}, ErrContainer},
		"oversized file type":    {movie{ftypTail: zeros(64)}, ErrContainer},
		"long by media header":   {movie{length: 3600}, ErrDuration},
		"long by sample times":   {movie{decode: 3600}, ErrDuration},
		"long by track header":   {movie{header: 3600}, ErrDuration},
		"long by edit list":      {movie{edit: 3600}, ErrDuration},
		"sample past the media":  {movie{sampleSize: 4096}, ErrContainer},
		"samples without a size": {movie{chunkSamples: 2}, ErrContainer},
	} {
		if _, err := SanitizeRecording(c.m.bytes()); !errors.Is(err, c.want) {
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
	f.Add(movie{edit: 30, entryTail: [][]byte{box("pasp", zeros(8))}, hidden: []byte("hidden")}.bytes())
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
