package portalgen

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/binary"
	"encoding/json"
	"io"
	"os"
	"strings"
	"time"
)

// PageReuse is private to a refresh. Each record binds a model and its
// complete rendering context to the digest of the emitted file. The cache is
// optional. It never changes the artifact format or replaces verification.
type PageReuse struct {
	Root, Content string
	Previous      []byte

	Index  []byte
	Reused int

	generation string
	source     *os.Root
	entries    map[[32]byte]int
}

// A SHA-256 key, a SHA-256 output digest and two publication offsets.
const pageRecord = 72
const MaxPageIndex = pageRecord * defaultMaxPages

func (r *PageReuse) open(opts Options) func() {
	r.Index, r.Reused = nil, 0
	key, err := GenerationKey(opts)
	if err != nil {
		return func() {}
	}
	r.generation = key
	if len(r.Previous) == 0 || len(r.Previous) > MaxPageIndex || len(r.Previous)%pageRecord != 0 ||
		!validReleaseName(releaseName(r.Content)) {
		return func() {}
	}
	root, err := os.OpenRoot(releasePath(r.Root, r.Content))
	if err != nil {
		return func() {}
	}
	r.source = root
	r.entries = make(map[[32]byte]int, len(r.Previous)/pageRecord)
	for i := 0; i < len(r.Previous); i += pageRecord {
		r.entries[[32]byte(r.Previous[i:])] = i + 32
	}
	return func() { _ = root.Close(); r.source = nil; r.entries = nil }
}

func (r *PageReuse) previous(buf *bytes.Buffer, rel string, key [32]byte, stamp string) bool {
	off, ok := r.entries[key]
	if !ok || r.source == nil {
		return false
	}
	meta := r.Previous[off : off+40]
	info, err := r.source.Lstat(rel)
	const maxPageBytes = 2 << 20
	if err != nil || !info.Mode().IsRegular() || info.Size() > maxPageBytes {
		return false
	}
	f, err := r.source.Open(rel)
	if err != nil {
		return false
	}
	n, err := buf.ReadFrom(io.LimitReader(f, maxPageBytes+1))
	_ = f.Close()
	if err != nil || n != info.Size() || sha256.Sum256(buf.Bytes()) != [32]byte(meta) {
		return false
	}
	for _, i := range []int{32, 36} {
		at := int(binary.BigEndian.Uint32(meta[i:]))
		if at == 0 {
			continue
		}
		if at < 0 || at > buf.Len()-len(stamp) {
			return false
		}
		copy(buf.Bytes()[at:], stamp)
	}
	r.record(key, buf.Bytes(), meta[32:])
	r.Reused++
	return true
}

func (r *PageReuse) record(key [32]byte, body, offsets []byte) {
	if len(r.Index) >= MaxPageIndex {
		return
	}
	digest := sha256.Sum256(body)
	r.Index = append(r.Index, key[:]...)
	r.Index = append(r.Index, digest[:]...)
	r.Index = append(r.Index, offsets...)
}

// The regional templates use the export timestamp as text and never display
// its global hash. Other templates, including downloads and the hubs, render
// normally. Offsets come from rendering the model with a unique marker. Never
// replace a date found in station input or survey provenance.
// It is as long as a date of publicationLayout.
const publicationMarker = "__ABV_DATE_KEY_UTC__"

func regionalModel(data any) (routedPage, int) {
	switch v := data.(type) {
	case stationPage:
		v.InputHash, v.PublishedAt = "", publicationMarker
		return v, 2
	case statePage:
		v.InputHash, v.PublishedAt = "", publicationMarker
		return v, 1
	case municipalityPage:
		v.InputHash, v.PublishedAt = "", publicationMarker
		return v, 1
	case localizedPage:
		if v.Station != nil {
			v.InputHash, v.PublishedAt = "", publicationMarker
			return v, 2
		}
	}
	return nil, 0
}

func (g *generator) renderPage(rel, name string, data any) error {
	buf := &g.page
	buf.Reset()
	r := g.opts.Reuse
	normal := func() error { buf.Reset(); return g.tmpl.ExecuteTemplate(buf, name, data) }
	if r == nil || r.generation == "" {
		return normal()
	}
	model, expected := regionalModel(data)
	if model == nil {
		return normal()
	}
	base := data.(routedPage).page()
	stamp := base.PublishedAt
	at, utc := strings.CutSuffix(stamp, " UTC")
	if len(stamp) != len(publicationMarker) || !utc || strings.Trim(at, "0123456789/-. :") != "" {
		return normal()
	}
	survey := ""
	if g.latest != nil {
		survey = compactPeriod(g.latest.SurveyStart, g.latest.SurveyEnd)
	}
	// GenerationKey covers every template and catalog. Navigation, links,
	// survey label and the store invitation are generator-bound functions.
	raw, err := json.Marshal([]any{r.generation, rel, name, model, g.languageGroups[base.Route], g.languagePicker(base.Route), survey, g.playInvite(model)})
	if err != nil || bytes.Count(raw, []byte(publicationMarker)) != 1 {
		return normal()
	}
	key := sha256.Sum256(raw)
	if r.previous(buf, rel, key, stamp) {
		return nil
	}
	buf.Reset()
	if err := g.tmpl.ExecuteTemplate(buf, name, model); err != nil {
		return err
	}
	if bytes.Count(buf.Bytes(), []byte(publicationMarker)) != expected {
		return normal()
	}
	var offsets [8]byte
	for i := range expected {
		at := bytes.Index(buf.Bytes(), []byte(publicationMarker))
		if at <= 0 || at > 2<<20 {
			return normal()
		}
		binary.BigEndian.PutUint32(offsets[i*4:], uint32(at))
		copy(buf.Bytes()[at:], stamp)
	}
	r.record(key, buf.Bytes(), offsets[:])
	return nil
}

// Generation is already serial. Briefly yield between small groups of pages
// while the API is shedding load, without pausing lease renewals.
func (o Options) yieldPage(count int) error {
	if count%32 != 0 || o.Pressure == nil || !o.Pressure() {
		return nil
	}
	ctx := o.Context
	if ctx == nil {
		ctx = context.Background()
	}
	timer := time.NewTimer(50 * time.Millisecond)
	defer timer.Stop()
	select {
	case <-timer.C:
		return nil
	case <-ctx.Done():
		return ctx.Err()
	}
}
