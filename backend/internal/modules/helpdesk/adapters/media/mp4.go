// Package media checks helpdesk recordings (ADR-035). It reads the MP4 box
// structure and never decodes audio or video.
package media

import (
	"cmp"
	"encoding/binary"
	"errors"
	"slices"

	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/helpdesk/domain"
)

var (
	ErrContainer = errors.New("media: unexpected recording layout")
	ErrCodec     = errors.New("media: unsupported recording codec")
	ErrDuration  = errors.New("media: recording longer than allowed")
)

const (
	maxBoxes     = 512
	maxDimension = 4096
	// Encoders round the last frame up; one second of slack keeps a
	// recording that stopped at the limit.
	maxMillis = int64(domain.MaxRecordingDuration/1e6) + 1000
	// maxFileType holds the brands of a real recorder several times over.
	maxFileType = 64
	// maxSamples is far above what the longest recording holds.
	maxSamples = 1 << 18
	maxEdits   = 64
	// maxUnits keeps the arithmetic of durations inside 64 bits.
	maxUnits = uint64(1) << 40
)

// What a sample entry may carry beside its fixed fields, with the most bytes
// of each. A codec configuration over its bound refuses the file, because it
// cannot play without it; anything else is blanked.
var (
	videoExtensions = map[string]int{
		"avcC": 4096, "hvcC": 4096, "pasp": 8, "colr": 4096, "btrt": 12, "clap": 32,
		"fiel": 2, "gama": 4, "mdcv": 24, "clli": 4, "dvcC": 24, "dvvC": 24,
	}
	audioExtensions    = map[string]int{"esds": 1024, "btrt": 12, "chan": 1024, "wave": 1024}
	codecConfiguration = map[string]bool{"avcC": true, "hvcC": true, "esds": true}
	// QuickTime repeats the format and ends with an empty box of no kind. A
	// wave inside a wave is not listed, so it is blanked.
	waveExtensions = map[string]int{"frma": 4, "mp4a": 4, "esds": 1024, "\x00\x00\x00\x00": 0}
)

// Recording describes an accepted file.
type Recording struct {
	Width, Height  int
	DurationMillis int64
}

type span struct{ start, end int }

type walker struct {
	raw   []byte
	boxes int
	media span // the one mdat payload
	// quickTime is set by the file type and changes how sound is described.
	quickTime bool
	// drop and scrub are applied only once the whole file passed.
	drop       []node
	scrub      []span
	tracks     []*tables
	movieScale uint64
	// movieUnits are the durations declared in the time scale of the movie.
	movieUnits []uint64
	info       Recording
	videos     int
	sounds     int
	headers    int
}

type node struct {
	kind  string
	start int
	body  int
	end   int
}

// tables locate every byte and instant of one kept track.
type tables struct {
	scale, declared uint64
	sizes           []byte // one size per sample, when they differ
	size            uint64 // otherwise the size of each
	count           int
	chunks          []uint64
	runs            []byte // first chunk, samples per chunk, description
	decode          uint64 // sum of the sample durations
	shift           uint64 // largest delay of a composed frame
}

// header reads the box that starts at from and ends at or before to.
func (w *walker) header(from, to int) (node, error) {
	if w.boxes++; w.boxes > maxBoxes || to-from < 8 {
		return node{}, ErrContainer
	}
	size := uint64(binary.BigEndian.Uint32(w.raw[from:]))
	header := 8
	if size == 1 {
		if to-from < 16 {
			return node{}, ErrContainer
		}
		size, header = binary.BigEndian.Uint64(w.raw[from+8:]), 16
	}
	if size < uint64(header) || size > uint64(to-from) {
		return node{}, ErrContainer
	}
	return node{kind: string(w.raw[from+4 : from+8]), start: from, body: from + header, end: from + int(size)}, nil
}

// children splits raw[from:to] into boxes that cover it exactly.
func (w *walker) children(from, to int) ([]node, error) {
	var out []node
	for from < to {
		b, err := w.header(from, to)
		if err != nil {
			return nil, err
		}
		out = append(out, b)
		from = b.end
	}
	return out, nil
}

// zero marks raw[from:to] to be cleared.
func (w *walker) zero(from, to int) {
	if from < to {
		w.scrub = append(w.scrub, span{from, to})
	}
}

// fixed marks what follows the length bytes that a box of this kind holds.
func (w *walker) fixed(b node, length int) error {
	if b.end-b.body < length {
		return ErrContainer
	}
	w.zero(b.body+length, b.end)
	return nil
}

// table checks a full box of count rows after head bytes and returns the rows.
func (w *walker) table(b node, head, width int) ([]byte, int, error) {
	p := w.raw[b.body:b.end]
	if len(p) < head {
		return nil, 0, ErrContainer
	}
	count := uint64(binary.BigEndian.Uint32(p[head-4:]))
	if count > uint64(len(p)-head)/uint64(width) {
		return nil, 0, ErrContainer
	}
	rows := p[head : head+int(count)*width]
	return rows, int(count), w.fixed(b, head+len(rows))
}

// blank turns a box into free space of the same length, so no offset moves.
func (w *walker) blank(b node) {
	copy(w.raw[b.start+4:b.start+8], "free")
	clear(w.raw[b.body:b.end])
}

// SanitizeRecording validates one MP4 and clears, in place, every byte that is
// not needed to play it: location, device and track metadata, and media that
// no kept track names. Nothing moves and the length stays the same.
func SanitizeRecording(raw []byte) (Recording, error) {
	w := &walker{raw: raw}
	top, err := w.children(0, len(raw))
	if err != nil {
		return Recording{}, err
	}
	if len(top) == 0 || top[0].kind != "ftyp" || top[0].end-top[0].body > maxFileType {
		return Recording{}, ErrContainer
	}
	brand := raw[top[0].body:top[0].end]
	w.quickTime = len(brand) >= 4 && string(brand[:4]) == "qt  "
	var moov []node
	media := 0
	for i, b := range top {
		switch b.kind {
		case "ftyp":
			if i != 0 {
				return Recording{}, ErrContainer
			}
		case "moov":
			moov = append(moov, b)
		case "mdat":
			media++
			w.media = span{b.body, b.end}
		case "free", "skip", "wide", "uuid", "meta", "udta":
			w.drop = append(w.drop, b)
		default:
			return Recording{}, ErrContainer
		}
	}
	if len(moov) != 1 || media != 1 {
		return Recording{}, ErrContainer
	}
	if err := w.movie(moov[0]); err != nil {
		return Recording{}, err
	}
	if w.headers != 1 {
		return Recording{}, ErrContainer
	}
	if w.videos != 1 || w.sounds > 1 {
		return Recording{}, ErrCodec
	}
	played, err := w.played()
	if err != nil {
		return Recording{}, err
	}
	if err := w.duration(); err != nil {
		return Recording{}, err
	}
	// Nothing changes until the whole file passed.
	for _, s := range w.scrub {
		clear(raw[s.start:s.end])
	}
	for _, b := range w.drop {
		w.blank(b)
	}
	w.clearUnplayed(played)
	return w.info, nil
}

// clearUnplayed clears the media between the ranges that the tracks play.
func (w *walker) clearUnplayed(played []span) {
	slices.SortFunc(played, func(a, b span) int { return cmp.Compare(a.start, b.start) })
	at := w.media.start
	for _, s := range played {
		if s.start > at {
			clear(w.raw[at:s.start])
		}
		at = max(at, s.end)
	}
	clear(w.raw[at:w.media.end])
}

// played lists the ranges of the media that the kept tracks name, each of them
// inside the one media box.
func (w *walker) played() ([]span, error) {
	var out []span
	for _, t := range w.tracks {
		if len(t.chunks) == 0 {
			if t.count != 0 || len(t.runs) != 0 {
				return nil, ErrContainer
			}
			continue
		}
		if len(t.runs) == 0 || binary.BigEndian.Uint32(t.runs) != 1 {
			return nil, ErrContainer
		}
		sample := 0
		for at := 0; at < len(t.runs); at += 12 {
			first := int(binary.BigEndian.Uint32(t.runs[at:]))
			per := int(binary.BigEndian.Uint32(t.runs[at+4:]))
			next := len(t.chunks) + 1
			if at+12 < len(t.runs) {
				next = int(binary.BigEndian.Uint32(t.runs[at+12:]))
			}
			if next <= first || next > len(t.chunks)+1 || per == 0 || binary.BigEndian.Uint32(t.runs[at+8:]) != 1 {
				return nil, ErrContainer
			}
			for chunk := first; chunk < next; chunk++ {
				if per > t.count-sample {
					return nil, ErrContainer
				}
				length := t.size * uint64(per)
				if t.size == 0 {
					for i := sample; i < sample+per; i++ {
						length += uint64(binary.BigEndian.Uint32(t.sizes[4*i:]))
					}
				}
				sample += per
				offset := t.chunks[chunk-1]
				if offset < uint64(w.media.start) || offset > uint64(w.media.end) || length > uint64(w.media.end)-offset {
					return nil, ErrContainer
				}
				out = append(out, span{int(offset), int(offset + length)})
			}
		}
		if sample != t.count {
			return nil, ErrContainer
		}
	}
	return out, nil
}

// duration takes the longest of every place that says how long the recording
// plays, since players do not agree on which one to believe.
func (w *walker) duration() error {
	longest := uint64(0)
	add := func(units, scale uint64) error {
		if scale == 0 {
			return ErrContainer
		}
		if units > maxUnits || units*1000/scale > uint64(maxMillis) {
			return ErrDuration
		}
		longest = max(longest, units*1000/scale)
		return nil
	}
	for _, units := range w.movieUnits {
		if err := add(units, w.movieScale); err != nil {
			return err
		}
	}
	for _, t := range w.tracks {
		for _, units := range []uint64{t.declared, t.decode + t.shift} {
			if err := add(units, t.scale); err != nil {
				return err
			}
		}
	}
	w.info.DurationMillis = int64(longest)
	return nil
}

func (w *walker) movie(moov node) error {
	inner, err := w.children(moov.body, moov.end)
	if err != nil {
		return err
	}
	for _, b := range inner {
		switch b.kind {
		case "mvhd":
			w.headers++
			if err := w.movieHeader(b); err != nil {
				return err
			}
		case "trak":
			if err := w.track(b); err != nil {
				return err
			}
		case "mvex", "cmov":
			return ErrContainer
		default:
			w.drop = append(w.drop, b)
		}
	}
	return nil
}

// times reads the version of a header box and returns the bytes that its two
// instants and its duration take, which are wider in version 1.
func (w *walker) times(b node) (instants, duration int, err error) {
	if b.end-b.body < 4 || w.raw[b.body] > 1 {
		return 0, 0, ErrContainer
	}
	if w.raw[b.body] == 1 {
		return 16, 8, nil
	}
	return 8, 4, nil
}

func number(p []byte, width int) uint64 {
	if width == 8 {
		return binary.BigEndian.Uint64(p)
	}
	return uint64(binary.BigEndian.Uint32(p))
}

// known is the duration in a header, unless every bit says it is unknown.
func known(p []byte, width int) uint64 {
	if value := number(p, width); value != ^uint64(0)>>(64-8*width) {
		return value
	}
	return 0
}

// movieHeader reads mvhd: version and flags, instants, time scale, duration,
// rate, volume, reserved, matrix, pre-defined and next track.
func (w *walker) movieHeader(b node) error {
	instants, width, err := w.times(b)
	if err != nil {
		return err
	}
	scale := 4 + instants
	rate := scale + 4 + width
	if err := w.fixed(b, rate+80); err != nil {
		return err
	}
	p := w.raw[b.body:b.end]
	w.movieScale = uint64(binary.BigEndian.Uint32(p[scale:]))
	// An unknown duration of the whole movie reads as too long.
	w.movieUnits = append(w.movieUnits, number(p[scale+4:], width))
	// The instants of creation are metadata; the rest is reserved.
	w.zero(b.body+1, b.body+scale)
	w.zero(b.body+rate+6, b.body+rate+16)
	w.zero(b.body+rate+52, b.body+rate+76)
	return nil
}

// trackHeader reads tkhd: version and flags, instants, track, reserved,
// duration, reserved, layer, group, volume, reserved, matrix and size.
func (w *walker) trackHeader(b node) error {
	instants, width, err := w.times(b)
	if err != nil {
		return err
	}
	duration := 4 + instants + 8
	rest := duration + width
	if err := w.fixed(b, rest+60); err != nil {
		return err
	}
	w.movieUnits = append(w.movieUnits, known(w.raw[b.body+duration:], width))
	w.zero(b.body+4, b.body+4+instants)
	w.zero(b.body+duration-4, b.body+duration)
	w.zero(b.body+rest, b.body+rest+8)
	w.zero(b.body+rest+14, b.body+rest+16)
	return nil
}

// mediaHeader reads mdhd: version and flags, instants, time scale, duration,
// language and pre-defined.
func (w *walker) mediaHeader(b node, t *tables) error {
	instants, width, err := w.times(b)
	if err != nil {
		return err
	}
	scale := 4 + instants
	language := scale + 4 + width
	if err := w.fixed(b, language+4); err != nil {
		return err
	}
	t.scale = uint64(binary.BigEndian.Uint32(w.raw[b.body+scale:]))
	t.declared = known(w.raw[b.body+scale+4:], width)
	w.zero(b.body+1, b.body+scale)
	w.zero(b.body+language+2, b.body+language+4)
	return nil
}

// edits keeps the edit list and counts how long it makes the track play.
func (w *walker) edits(edts node) error {
	inner, err := w.children(edts.body, edts.end)
	if err != nil {
		return err
	}
	lists := 0
	for _, b := range inner {
		if b.kind != "elst" {
			w.drop = append(w.drop, b)
			continue
		}
		_, width, err := w.times(b)
		if err != nil {
			return err
		}
		// Each row is a duration, a media time of the same width and a rate.
		row := 2*width + 4
		rows, count, err := w.table(b, 8, row)
		if err != nil {
			return err
		}
		if lists++; lists > 1 || count > maxEdits {
			return ErrContainer
		}
		total := uint64(0)
		for at := 0; at < len(rows); at += row {
			units := number(rows[at:], width)
			if units > maxUnits {
				return ErrDuration
			}
			total += units
		}
		w.movieUnits = append(w.movieUnits, total)
	}
	return nil
}

// track keeps video and sound tracks and drops every other kind whole.
func (w *walker) track(trak node) error {
	inner, err := w.children(trak.body, trak.end)
	if err != nil {
		return err
	}
	var mdia, tkhd, edts, extra []node
	for _, b := range inner {
		switch b.kind {
		case "mdia":
			mdia = append(mdia, b)
		case "tkhd":
			tkhd = append(tkhd, b)
		case "edts":
			edts = append(edts, b)
		default:
			extra = append(extra, b)
		}
	}
	if len(mdia) != 1 {
		return ErrContainer
	}
	parts, err := w.children(mdia[0].body, mdia[0].end)
	if err != nil {
		return err
	}
	handler := ""
	var hdlr, mdhd, minf []node
	for _, b := range parts {
		switch b.kind {
		case "hdlr":
			if handler != "" || b.end-b.body < 24 {
				return ErrContainer
			}
			handler, hdlr = string(w.raw[b.body+8:b.body+12]), append(hdlr, b)
		case "minf":
			minf = append(minf, b)
		case "mdhd":
			mdhd = append(mdhd, b)
		default:
			extra = append(extra, b)
		}
	}
	if handler != "vide" && handler != "soun" {
		w.drop = append(w.drop, trak)
		return nil
	}
	if len(minf) != 1 || len(mdhd) != 1 || len(tkhd) != 1 || len(edts) > 1 {
		return ErrContainer
	}
	w.drop = append(w.drop, extra...)
	// Only the handler type is read; the name is free text.
	w.zero(hdlr[0].body+1, hdlr[0].body+8)
	w.zero(hdlr[0].body+12, hdlr[0].end)
	if err := w.trackHeader(tkhd[0]); err != nil {
		return err
	}
	for _, b := range edts {
		if err := w.edits(b); err != nil {
			return err
		}
	}
	t := &tables{}
	w.tracks = append(w.tracks, t)
	if err := w.mediaHeader(mdhd[0], t); err != nil {
		return err
	}
	return w.information(minf[0], handler, t)
}

func (w *walker) information(minf node, handler string, t *tables) error {
	inner, err := w.children(minf.body, minf.end)
	if err != nil {
		return err
	}
	stbls, references := 0, 0
	for _, b := range inner {
		switch b.kind {
		case "vmhd":
			if err := w.fixed(b, 12); err != nil {
				return err
			}
		case "smhd":
			if err := w.fixed(b, 8); err != nil {
				return err
			}
			w.zero(b.body+6, b.body+8)
		case "dinf":
			references++
			if err := w.selfContained(b); err != nil {
				return err
			}
		case "stbl":
			stbls++
			if err := w.samples(b, handler, t); err != nil {
				return err
			}
		default:
			w.drop = append(w.drop, b)
		}
	}
	if stbls != 1 || references != 1 {
		return ErrContainer
	}
	return nil
}

// selfContained refuses media kept outside the file, which a player would fetch.
func (w *walker) selfContained(dinf node) error {
	inner, err := w.children(dinf.body, dinf.end)
	if err != nil || len(inner) != 1 || inner[0].kind != "dref" {
		return ErrContainer
	}
	dref := inner[0]
	if dref.end-dref.body < 8 || binary.BigEndian.Uint32(w.raw[dref.body+4:]) != 1 {
		return ErrContainer
	}
	entries, err := w.children(dref.body+8, dref.end)
	if err != nil || len(entries) != 1 {
		return ErrContainer
	}
	e := entries[0]
	if e.kind != "url " || e.end-e.body != 4 || binary.BigEndian.Uint32(w.raw[e.body:]) != 1 {
		return ErrContainer
	}
	w.zero(dref.body, dref.body+4)
	return nil
}

// samples reads the tables that say where and when each sample plays. Tables
// that playing does not need are dropped.
func (w *walker) samples(stbl node, handler string, t *tables) error {
	inner, err := w.children(stbl.body, stbl.end)
	if err != nil {
		return err
	}
	seen := map[string]int{}
	for _, b := range inner {
		kind := b.kind
		switch kind {
		case "stsd":
			err = w.description(b, handler)
		case "stco":
			err = w.chunkOffsets(b, t, 4)
		case "co64":
			kind, err = "stco", w.chunkOffsets(b, t, 8)
		case "stsc":
			t.runs, _, err = w.table(b, 8, 12)
		case "stsz":
			err = w.sampleSizes(b, t)
		case "stts":
			err = w.decodeTimes(b, t)
		case "ctts":
			err = w.composition(b, t)
		case "stss":
			_, _, err = w.table(b, 8, 4)
		default:
			w.drop = append(w.drop, b)
			continue
		}
		if err != nil {
			return err
		}
		if seen[kind]++; seen[kind] > 1 {
			return ErrContainer
		}
	}
	for _, kind := range []string{"stsd", "stts", "stsc", "stsz", "stco"} {
		if seen[kind] != 1 {
			return ErrContainer
		}
	}
	return nil
}

func (w *walker) chunkOffsets(b node, t *tables, width int) error {
	rows, count, err := w.table(b, 8, width)
	if err != nil {
		return err
	}
	if count > maxSamples {
		return ErrContainer
	}
	for at := 0; at < len(rows); at += width {
		t.chunks = append(t.chunks, number(rows[at:], width))
	}
	return nil
}

func (w *walker) sampleSizes(b node, t *tables) error {
	p := w.raw[b.body:b.end]
	if len(p) < 12 {
		return ErrContainer
	}
	t.size = uint64(binary.BigEndian.Uint32(p[4:]))
	count := binary.BigEndian.Uint32(p[8:])
	if count > maxSamples {
		return ErrContainer
	}
	t.count = int(count)
	if t.size != 0 {
		return w.fixed(b, 12)
	}
	rows, _, err := w.table(b, 12, 4)
	t.sizes = rows
	return err
}

func (w *walker) decodeTimes(b node, t *tables) error {
	rows, _, err := w.table(b, 8, 8)
	for at := 0; at < len(rows); at += 8 {
		// Both are 32 bits wide, so the product fits.
		units := uint64(binary.BigEndian.Uint32(rows[at:])) * uint64(binary.BigEndian.Uint32(rows[at+4:]))
		if units > maxUnits || t.decode > maxUnits {
			return ErrDuration
		}
		t.decode += units
	}
	return err
}

// composition finds how far a frame may play after its decoding instant.
// Version 1 also writes negative offsets.
func (w *walker) composition(b node, t *tables) error {
	if _, _, err := w.times(b); err != nil {
		return err
	}
	rows, _, err := w.table(b, 8, 8)
	for at := 0; at < len(rows); at += 8 {
		offset := binary.BigEndian.Uint32(rows[at+4:])
		if w.raw[b.body] == 0 || offset < 1<<31 {
			t.shift = max(t.shift, uint64(offset))
		}
	}
	return err
}

func (w *walker) description(stsd node, handler string) error {
	if stsd.end-stsd.body < 8 || binary.BigEndian.Uint32(w.raw[stsd.body+4:]) != 1 {
		return ErrContainer
	}
	entries, err := w.children(stsd.body+8, stsd.end)
	if err != nil || len(entries) != 1 {
		return ErrContainer
	}
	w.zero(stsd.body, stsd.body+4)
	e := entries[0]
	if handler == "soun" {
		return w.sound(e)
	}
	switch e.kind {
	case "avc1", "avc3", "hvc1", "hev1":
	default:
		return ErrCodec
	}
	if e.end-e.body < 78 {
		return ErrContainer
	}
	w.info.Width = int(binary.BigEndian.Uint16(w.raw[e.body+24:]))
	w.info.Height = int(binary.BigEndian.Uint16(w.raw[e.body+26:]))
	if w.info.Width < 1 || w.info.Height < 1 || w.info.Width > maxDimension || w.info.Height > maxDimension {
		return ErrContainer
	}
	w.videos++
	// Reserved fields and the free-text name of the encoder.
	w.zero(e.body, e.body+6)
	w.zero(e.body+8, e.body+24)
	w.zero(e.body+36, e.body+40)
	w.zero(e.body+42, e.body+74)
	_, err = w.extensions(e.body+78, e.end, videoExtensions)
	return err
}

func (w *walker) sound(e node) error {
	if e.kind != "mp4a" {
		return ErrCodec
	}
	if e.end-e.body < 28 {
		return ErrContainer
	}
	// QuickTime writes a longer entry in version 1. Players of other files
	// would look for the description inside the added fields.
	fixed := 28
	switch version := binary.BigEndian.Uint16(w.raw[e.body+8:]); {
	case version == 0:
	case version == 1 && w.quickTime:
		fixed = 44
	default:
		return ErrCodec
	}
	if e.end-e.body < fixed {
		return ErrContainer
	}
	w.sounds++
	// Reserved fields, revision and vendor.
	w.zero(e.body, e.body+6)
	w.zero(e.body+10, e.body+16)
	kept, err := w.extensions(e.body+fixed, e.end, audioExtensions)
	if err != nil {
		return err
	}
	described, err := w.described(kept)
	if err == nil && described == 0 {
		return ErrCodec
	}
	return err
}

// described counts the descriptions among the boxes of a sound entry, also
// inside a wave, and refuses the file if any of them is not AAC: players do
// not agree on which one to believe.
func (w *walker) described(kept []node) (int, error) {
	total := 0
	for _, b := range kept {
		switch b.kind {
		case "esds":
			if !describesAAC(w.raw[b.body:b.end]) {
				return 0, ErrCodec
			}
			total++
		case "wave":
			inner, err := w.extensions(b.body, b.end, waveExtensions)
			if err != nil {
				return 0, err
			}
			count, err := w.described(inner)
			if err != nil {
				return 0, err
			}
			total += count
		}
	}
	return total, nil
}

// extensions keeps one box of each allowed kind after the fixed fields of a
// sample entry and returns those kept. Fewer than eight bytes at the end are
// padding.
func (w *walker) extensions(from, to int, allowed map[string]int) ([]node, error) {
	var kept []node
	seen := map[string]bool{}
	for to-from >= 8 {
		b, err := w.header(from, to)
		if err != nil {
			return nil, err
		}
		switch limit, listed := allowed[b.kind]; {
		case !listed || seen[b.kind]:
			w.drop = append(w.drop, b)
		case b.end-b.body > limit:
			if codecConfiguration[b.kind] {
				return nil, ErrContainer
			}
			w.drop = append(w.drop, b)
		default:
			kept = append(kept, b)
		}
		seen[b.kind] = true
		from = b.end
	}
	w.zero(from, to)
	return kept, nil
}
