// Package media checks helpdesk recordings (ADR-035). It reads the MP4 box
// structure and never decodes audio or video.
package media

import (
	"encoding/binary"
	"errors"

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
)

// Recording describes an accepted file.
type Recording struct {
	Width, Height  int
	DurationMillis int64
}

type span struct{ start, end int }

type walker struct {
	raw     []byte
	boxes   int
	media   []span // mdat payloads
	offsets []uint64
	info    Recording
	videos  int
	sounds  int
	headers int
}

type node struct {
	kind  string
	start int
	body  int
	end   int
}

// children splits raw[from:to] into boxes that cover it exactly.
func (w *walker) children(from, to int) ([]node, error) {
	var out []node
	for from < to {
		if w.boxes++; w.boxes > maxBoxes || to-from < 8 {
			return nil, ErrContainer
		}
		size := uint64(binary.BigEndian.Uint32(w.raw[from:]))
		header := 8
		if size == 1 {
			if to-from < 16 {
				return nil, ErrContainer
			}
			size, header = binary.BigEndian.Uint64(w.raw[from+8:]), 16
		}
		if size < uint64(header) || size > uint64(to-from) {
			return nil, ErrContainer
		}
		out = append(out, node{kind: string(w.raw[from+4 : from+8]), start: from, body: from + header, end: from + int(size)})
		from += int(size)
	}
	return out, nil
}

// blank turns a box into free space of the same length, so no offset moves.
func (w *walker) blank(b node) {
	copy(w.raw[b.start+4:b.start+8], "free")
	clear(w.raw[b.body:b.end])
}

// SanitizeRecording validates one MP4 and blanks, in place, every box that is
// not needed to play it: location, device and track metadata.
func SanitizeRecording(raw []byte) (Recording, error) {
	w := &walker{raw: raw}
	top, err := w.children(0, len(raw))
	if err != nil {
		return Recording{}, err
	}
	if len(top) == 0 || top[0].kind != "ftyp" {
		return Recording{}, ErrContainer
	}
	var moov []node
	var drop []node
	for i, b := range top {
		switch b.kind {
		case "ftyp":
			if i != 0 {
				return Recording{}, ErrContainer
			}
		case "moov":
			moov = append(moov, b)
		case "mdat":
			w.media = append(w.media, span{b.body, b.end})
		case "free", "skip", "wide", "uuid", "meta", "udta":
			drop = append(drop, b)
		default:
			return Recording{}, ErrContainer
		}
	}
	if len(moov) != 1 || len(w.media) == 0 {
		return Recording{}, ErrContainer
	}
	if err := w.movie(moov[0], &drop); err != nil {
		return Recording{}, err
	}
	if w.headers != 1 {
		return Recording{}, ErrContainer
	}
	if w.videos != 1 || w.sounds > 1 {
		return Recording{}, ErrCodec
	}
	for _, offset := range w.offsets {
		if !w.insideMedia(offset) {
			return Recording{}, ErrContainer
		}
	}
	// Nothing changes until the whole file passed.
	for _, b := range drop {
		w.blank(b)
	}
	return w.info, nil
}

func (w *walker) insideMedia(offset uint64) bool {
	for _, m := range w.media {
		if offset >= uint64(m.start) && offset < uint64(m.end) {
			return true
		}
	}
	return false
}

func (w *walker) movie(moov node, drop *[]node) error {
	inner, err := w.children(moov.body, moov.end)
	if err != nil {
		return err
	}
	for _, b := range inner {
		switch b.kind {
		case "mvhd":
			w.headers++
			if err := w.duration(b); err != nil {
				return err
			}
		case "trak":
			if err := w.track(b, drop); err != nil {
				return err
			}
		case "mvex", "cmov":
			return ErrContainer
		default:
			*drop = append(*drop, b)
		}
	}
	return nil
}

func (w *walker) duration(b node) error {
	p := w.raw[b.body:b.end]
	var scale, length uint64
	switch {
	case len(p) >= 20 && p[0] == 0:
		scale, length = uint64(binary.BigEndian.Uint32(p[12:])), uint64(binary.BigEndian.Uint32(p[16:]))
	case len(p) >= 32 && p[0] == 1:
		scale, length = uint64(binary.BigEndian.Uint32(p[20:])), binary.BigEndian.Uint64(p[24:])
	default:
		return ErrContainer
	}
	if scale == 0 || length > 1<<40 {
		return ErrContainer
	}
	millis := int64(length * 1000 / scale)
	if millis > maxMillis {
		return ErrDuration
	}
	w.info.DurationMillis = millis
	return nil
}

// track keeps video and sound tracks and drops every other kind whole.
func (w *walker) track(trak node, drop *[]node) error {
	inner, err := w.children(trak.body, trak.end)
	if err != nil {
		return err
	}
	var mdia []node
	var extra []node
	for _, b := range inner {
		switch b.kind {
		case "mdia":
			mdia = append(mdia, b)
		case "tkhd", "edts":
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
	handler, minf := "", []node(nil)
	for _, b := range parts {
		switch b.kind {
		case "hdlr":
			if handler != "" || b.end-b.body < 12 {
				return ErrContainer
			}
			handler = string(w.raw[b.body+8 : b.body+12])
		case "minf":
			minf = append(minf, b)
		case "mdhd":
		default:
			extra = append(extra, b)
		}
	}
	if handler != "vide" && handler != "soun" {
		*drop = append(*drop, trak)
		return nil
	}
	if len(minf) != 1 {
		return ErrContainer
	}
	*drop = append(*drop, extra...)
	return w.information(minf[0], handler, drop)
}

func (w *walker) information(minf node, handler string, drop *[]node) error {
	inner, err := w.children(minf.body, minf.end)
	if err != nil {
		return err
	}
	tables, references := 0, 0
	for _, b := range inner {
		switch b.kind {
		case "vmhd", "smhd":
		case "dinf":
			references++
			if err := w.selfContained(b); err != nil {
				return err
			}
		case "stbl":
			tables++
			if err := w.samples(b, handler, drop); err != nil {
				return err
			}
		default:
			*drop = append(*drop, b)
		}
	}
	if tables != 1 || references != 1 {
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
	return nil
}

func (w *walker) samples(stbl node, handler string, drop *[]node) error {
	inner, err := w.children(stbl.body, stbl.end)
	if err != nil {
		return err
	}
	descriptions := 0
	for _, b := range inner {
		switch b.kind {
		case "stsd":
			descriptions++
			if err := w.description(b, handler); err != nil {
				return err
			}
		case "stco":
			if err := w.chunkOffsets(b, 4); err != nil {
				return err
			}
		case "co64":
			if err := w.chunkOffsets(b, 8); err != nil {
				return err
			}
		case "stts", "stss", "stsc", "stsz", "stz2", "ctts", "cslg", "sdtp", "sgpd", "sbgp":
		default:
			*drop = append(*drop, b)
		}
	}
	if descriptions != 1 {
		return ErrContainer
	}
	return nil
}

func (w *walker) description(stsd node, handler string) error {
	if stsd.end-stsd.body < 8 || binary.BigEndian.Uint32(w.raw[stsd.body+4:]) != 1 {
		return ErrContainer
	}
	entries, err := w.children(stsd.body+8, stsd.end)
	if err != nil || len(entries) != 1 {
		return ErrContainer
	}
	e := entries[0]
	if handler == "soun" {
		if e.kind != "mp4a" {
			return ErrCodec
		}
		w.sounds++
		return nil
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
	return nil
}

func (w *walker) chunkOffsets(b node, width int) error {
	p := w.raw[b.body:b.end]
	if len(p) < 8 {
		return ErrContainer
	}
	count := uint64(binary.BigEndian.Uint32(p[4:]))
	if count > uint64(len(p)-8)/uint64(width) {
		return ErrContainer
	}
	for i := 0; i < int(count); i++ {
		at := 8 + i*width
		if width == 4 {
			w.offsets = append(w.offsets, uint64(binary.BigEndian.Uint32(p[at:])))
		} else {
			w.offsets = append(w.offsets, binary.BigEndian.Uint64(p[at:]))
		}
	}
	return nil
}
