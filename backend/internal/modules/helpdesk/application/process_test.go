package application_test

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"image"
	"image/color"
	"image/jpeg"
	"io"
	"maps"
	"math/rand/v2"
	"net/url"
	"os"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	evidencemedia "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/evidence/adapters/media"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/helpdesk/application"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/helpdesk/domain"
)

var errOutage = errors.New("storage outage")

// bucket keeps the objects in memory; down fails every read.
type bucket struct {
	parts, stored map[string][]byte
	down          bool
	// refuses names what its keys hold when the storage does not take them.
	refuses string
}

func (b *bucket) PutPart(_ context.Context, fileID string, index int, data []byte) error {
	b.parts[fileID+"/"+strconv.Itoa(index)] = data
	return nil
}

func (b *bucket) Part(_ context.Context, fileID string, index int, _ int64) ([]byte, error) {
	if b.down {
		return nil, errOutage
	}
	data, ok := b.parts[fileID+"/"+strconv.Itoa(index)]
	if !ok {
		return nil, application.ErrNotFound
	}
	return data, nil
}

func (b *bucket) DeletePart(_ context.Context, fileID string, index int) error {
	delete(b.parts, fileID+"/"+strconv.Itoa(index))
	return nil
}

func (b *bucket) Put(_ context.Context, key, _ string, data []byte) error {
	if b.refuses != "" && strings.Contains(key, b.refuses) {
		return errOutage
	}
	b.stored[key] = data
	return nil
}

func (b *bucket) Open(_ context.Context, key string, start, length, _ int64) (io.ReadCloser, error) {
	if b.down {
		return nil, errOutage
	}
	data, ok := b.stored[key]
	if !ok {
		return nil, application.ErrNotFound
	}
	return io.NopCloser(bytes.NewReader(data[start : start+length])), nil
}

func (b *bucket) Delete(_ context.Context, key string) error {
	delete(b.stored, key)
	return nil
}

// ledger holds one file and what processing decided about it.
type ledger struct {
	file    application.StoredFile
	queued  []string
	ready   *application.Processed
	refused bool
	gone    bool // the file was deleted while it was processed
}

func (l *ledger) FileByID(context.Context, string) (application.StoredFile, error) {
	return l.file, nil
}

func (l *ledger) QueuePurge(_ context.Context, key string, _ time.Time) error {
	l.queued = append(l.queued, key)
	return nil
}

func (l *ledger) FinishReady(_ context.Context, _ string, done application.Processed) (bool, error) {
	if l.gone {
		return false, nil
	}
	l.ready = &done
	return true, nil
}

func (l *ledger) Refuse(context.Context, string) error {
	l.refused = true
	return nil
}

const fileID = "5b0f4c1e-6a0c-4f0e-9a3e-1f2d3c4b5a60"

func uploaded(kind domain.Kind, data []byte) (*ledger, *bucket) {
	sum := sha256.Sum256(data)
	store := &ledger{}
	store.file.ID, store.file.Kind, store.file.State = fileID, kind, domain.Uploaded
	store.file.Declared, store.file.SHA256 = int64(len(data)), hex.EncodeToString(sum[:])
	objects := &bucket{parts: map[string][]byte{}, stored: map[string][]byte{}}
	for index := range domain.PartCount(int64(len(data))) {
		from := index * int(domain.PartBytes)
		_ = objects.PutPart(context.Background(), fileID, index, data[from:min(from+int(domain.PartBytes), len(data))])
	}
	return store, objects
}

func picture(t *testing.T) []byte {
	t.Helper()
	var out bytes.Buffer
	if err := jpeg.Encode(&out, image.NewRGBA(image.Rect(0, 0, 40, 30)), nil); err != nil {
		t.Fatal(err)
	}
	return out.Bytes()
}

func TestProcessingKeepsOnlyARewrittenFile(t *testing.T) {
	store, objects := uploaded(domain.Picture, picture(t))
	if err := (application.Processor{Store: store, Objects: objects}).Process(t.Context(), fileID); err != nil {
		t.Fatal(err)
	}
	if store.refused || store.ready == nil || store.ready.Width != 40 || store.ready.Height != 30 {
		t.Fatalf("decision: %+v", store)
	}
	key := store.ready.Key
	if !strings.HasPrefix(key, "helpdesk/") || !strings.HasSuffix(key, ".jpg") || strings.Contains(key, fileID) {
		t.Errorf("key %q", key)
	}
	// The key was queued for removal before the object existed, so a job that
	// dies leaves nothing behind.
	copyKey := store.ready.ThumbnailKey
	if !slices.Equal(store.queued, []string{key, copyKey}) || objects.stored[key] == nil || len(objects.parts) != 0 {
		t.Errorf("queued %v, stored %v, parts %d", store.queued, slices.Collect(maps.Keys(objects.stored)), len(objects.parts))
	}
	// The small copy lies beside it, under the prefix that no backup takes.
	if copyKey != strings.TrimSuffix(key, ".jpg")+".thumb.jpg" || int64(len(objects.stored[copyKey])) != store.ready.ThumbnailBytes ||
		store.ready.ThumbnailBytes < 1 || store.ready.ThumbnailBytes > domain.MaxThumbnailBytes {
		t.Errorf("small copy %q, %d bytes", copyKey, store.ready.ThumbnailBytes)
	}
}

// B-BR-HELP-03: the small copy is a convenience; the picture does not wait for it.
func TestAPictureIsReadyWithoutASmallCopyThatCannotBeStored(t *testing.T) {
	store, objects := uploaded(domain.Picture, picture(t))
	objects.refuses = ".thumb."
	if err := (application.Processor{Store: store, Objects: objects}).Process(t.Context(), fileID); err != nil {
		t.Fatal(err)
	}
	if store.refused || store.ready == nil || store.ready.ThumbnailKey != "" || store.ready.ThumbnailBytes != 0 {
		t.Fatalf("decision: %+v", store.ready)
	}
	// What may have reached the storage is still queued for removal.
	if len(objects.stored) != 1 || len(store.queued) != 2 {
		t.Errorf("stored %v, queued %v", slices.Collect(maps.Keys(objects.stored)), store.queued)
	}
}

func TestARecordingHasNoSmallCopy(t *testing.T) {
	raw, err := os.ReadFile("../adapters/media/testdata/screen.mp4")
	if err != nil {
		t.Fatal(err)
	}
	store, objects := uploaded(domain.Recording, raw)
	if err := (application.Processor{Store: store, Objects: objects}).Process(t.Context(), fileID); err != nil {
		t.Fatal(err)
	}
	if store.refused || store.ready == nil || store.ready.ThumbnailKey != "" || len(objects.stored) != 1 {
		t.Errorf("decision: %+v, %d stored", store.ready, len(objects.stored))
	}
}

func TestProcessingRefusesWhatNoRetryCanFix(t *testing.T) {
	for name, spoil := range map[string]func(*ledger, *bucket){
		"a part is missing":     func(_ *ledger, o *bucket) { clear(o.parts) },
		"a part is short":       func(_ *ledger, o *bucket) { o.parts[fileID+"/0"] = o.parts[fileID+"/0"][1:] },
		"other bytes":           func(l *ledger, _ *bucket) { l.file.SHA256 = strings.Repeat("0", 64) },
		"a picture as a film":   func(l *ledger, _ *bucket) { l.file.Kind = domain.Recording },
		"a kind nobody defines": func(l *ledger, _ *bucket) { l.file.Kind = "DOCUMENT" },
	} {
		store, objects := uploaded(domain.Picture, picture(t))
		spoil(store, objects)
		if err := (application.Processor{Store: store, Objects: objects}).Process(t.Context(), fileID); err != nil {
			t.Fatal(name, err)
		}
		if !store.refused || store.ready != nil || len(objects.stored) != 0 || len(objects.parts) != 0 {
			t.Errorf("%s: %+v, %d stored", name, store, len(objects.stored))
		}
	}
}

func TestProcessingDecidesNothingDuringAnOutage(t *testing.T) {
	store, objects := uploaded(domain.Picture, picture(t))
	objects.down = true
	if err := (application.Processor{Store: store, Objects: objects}).Process(t.Context(), fileID); !errors.Is(err, errOutage) {
		t.Fatal(err)
	}
	if store.refused || store.ready != nil || len(objects.parts) != 1 {
		t.Errorf("decision during an outage: %+v", store)
	}
}

func TestProcessingOfAFileDeletedMeanwhileStoresNothing(t *testing.T) {
	store, objects := uploaded(domain.Picture, picture(t))
	store.gone = true
	if err := (application.Processor{Store: store, Objects: objects}).Process(t.Context(), fileID); err != nil {
		t.Fatal(err)
	}
	if len(objects.stored) != 0 || len(objects.parts) != 0 {
		t.Errorf("%d objects and %d parts left", len(objects.stored), len(objects.parts))
	}
}

// administered answers the one read the administrative capability leads to.
type administered struct {
	application.Store
	file application.StoredFile
}

func (a administered) FileByID(context.Context, string) (application.StoredFile, error) {
	return a.file, nil
}

func (a administered) OwnerFile(context.Context, string, string) (application.StoredFile, error) {
	return a.file, nil
}

func TestAnAddressAllowsOnlyWhatItSigned(t *testing.T) {
	at := time.Date(2030, 1, 1, 12, 0, 0, 0, time.UTC)
	file := application.StoredFile{FinalKey: "helpdesk/x.jpg", ThumbnailKey: "helpdesk/x.thumb.jpg", ThumbnailBytes: 3}
	file.ID, file.Kind, file.State, file.Bytes = fileID, domain.Picture, domain.Ready, 5
	service := &application.Service{Store: administered{file: file}, Objects: &bucket{stored: map[string][]byte{"helpdesk/x.jpg": []byte("bytes")}},
		Secret: []byte(strings.Repeat("synthetic", 4)), Clock: func() time.Time { return at }}
	link := service.AdminLink(fileID, "member:one")
	if !link.ExpiresAt.Equal(at.Add(5 * time.Minute)) {
		t.Errorf("expires %v", link.ExpiresAt)
	}
	address, err := url.Parse(link.URL)
	if err != nil {
		t.Fatal(err)
	}
	expires, token := address.Query().Get("expires"), address.Query().Get("token")
	got, err := service.AdminContent(t.Context(), fileID, "member:one", expires, token)
	if err != nil || got.Key != file.FinalKey || got.Size != 5 {
		t.Fatal(got, err)
	}
	body, err := service.Open(t.Context(), got, 1, 3)
	if err != nil {
		t.Fatal(err)
	}
	if piece, err := io.ReadAll(body); err != nil || string(piece) != "yte" {
		t.Errorf("read %q, %v", piece, err)
	}
	later, _ := strconv.ParseInt(expires, 10, 64)
	refused := func(name string, err error) {
		t.Helper()
		if !errors.Is(err, application.ErrForbidden) {
			t.Errorf("%s: %v", name, err)
		}
	}
	_, err = service.AdminContent(t.Context(), fileID, "member:two", expires, token)
	refused("another person", err)
	_, err = service.AdminContent(t.Context(), "another-file", "member:one", expires, token)
	refused("another file", err)
	_, err = service.AdminContent(t.Context(), fileID, "member:one", strconv.FormatInt(later+600, 10), token)
	refused("a later expiry", err)
	_, err = service.AdminContent(t.Context(), fileID, "member:one", expires, "00"+token[2:])
	refused("another signature", err)
	_, err = service.Content(t.Context(), fileID, expires, token)
	refused("as the owner's address", err)
	_, err = service.Part(t.Context(), fileID, "0", expires, token)
	refused("as a part address", err)
	copyAddress, err := url.Parse(service.ThumbnailAddress(fileID))
	if err != nil {
		t.Fatal(err)
	}
	query := copyAddress.Query()
	if copyAddress.Host != "" || copyAddress.Path != "/v1/helpdesk/content/"+fileID || query.Get("variant") != "thumbnail" {
		t.Errorf("address of the small copy %s", copyAddress)
	}
	smallCopy, err := service.ThumbnailContent(t.Context(), fileID, query.Get("expires"), query.Get("token"))
	if err != nil || smallCopy.Key != file.ThumbnailKey || smallCopy.Size != 3 || smallCopy.Kind != domain.Picture {
		t.Fatal(smallCopy, err)
	}
	_, err = service.Content(t.Context(), fileID, query.Get("expires"), query.Get("token"))
	refused("the small copy as the file", err)
	_, err = service.ThumbnailContent(t.Context(), "another-file", query.Get("expires"), query.Get("token"))
	refused("the small copy of another file", err)
	whole, err := service.Link(t.Context(), "account", fileID)
	if err != nil {
		t.Fatal(err)
	}
	wholeAddress, err := url.Parse(whole.URL)
	if err != nil {
		t.Fatal(err)
	}
	_, err = service.ThumbnailContent(t.Context(), fileID, wholeAddress.Query().Get("expires"), wholeAddress.Query().Get("token"))
	refused("the file as the small copy", err)

	at = at.Add(5 * time.Minute)
	_, err = service.AdminContent(t.Context(), fileID, "member:one", expires, token)
	refused("after it expired", err)
	_, err = service.ThumbnailContent(t.Context(), fileID, query.Get("expires"), query.Get("token"))
	refused("the small copy after it expired", err)
}

// noise is a picture that no encoder shrinks, saved at the given quality.
func noise(t *testing.T, side, quality int) []byte {
	t.Helper()
	random := rand.New(rand.NewPCG(1, 2))
	img := image.NewRGBA(image.Rect(0, 0, side, side))
	for i := range img.Pix {
		img.Pix[i] = byte(random.Uint32())
	}
	var out bytes.Buffer
	if err := jpeg.Encode(&out, img, &jpeg.Options{Quality: quality}); err != nil {
		t.Fatal(err)
	}
	return out.Bytes()
}

// B-BR-HELP-05: a processed picture is never larger than the largest picture a
// person may send, which is what the limits count while it is processed.
func TestAProcessedPictureStaysWithinThePictureBound(t *testing.T) {
	// Saved with little detail, it grows past the bound at the usual quality.
	raw := noise(t, 2400, 40)
	if int64(len(raw)) > domain.MaxPictureBytes {
		t.Fatalf("the sample itself is %d bytes", len(raw))
	}
	store, objects := uploaded(domain.Picture, raw)
	if err := (application.Processor{Store: store, Objects: objects}).Process(t.Context(), fileID); err != nil {
		t.Fatal(err)
	}
	if store.refused || store.ready == nil {
		t.Fatalf("decision: %+v", store)
	}
	if stored := objects.stored[store.ready.Key]; int64(len(stored)) > domain.MaxPictureBytes || int64(len(stored)) != store.ready.Bytes {
		t.Fatalf("%d bytes stored, %d recorded", len(stored), store.ready.Bytes)
	}

	// One that no quality brings within it is refused.
	store, objects = uploaded(domain.Picture, noise(t, 3400, 20))
	if err := (application.Processor{Store: store, Objects: objects}).Process(t.Context(), fileID); err != nil {
		t.Fatal(err)
	}
	if !store.refused || len(objects.stored) != 0 {
		t.Fatalf("decision: %+v, %d stored", store.ready, len(objects.stored))
	}
}

// B-BR-M08: with strong compression the stored picture is the smaller one and
// everything said about it is true of it. The small copy still comes from the
// pixels of the person, and without the compression nothing changes.
func TestOnlyTheStoredPictureIsCompacted(t *testing.T) {
	img := image.NewRGBA(image.Rect(0, 0, 1000, 2500))
	for y := range 2500 {
		for x := range 1000 {
			img.SetRGBA(x, y, color.RGBA{R: uint8(x / 4), G: uint8(y / 10), B: uint8(x * y / 311), A: 255})
		}
	}
	var sent bytes.Buffer
	if err := jpeg.Encode(&sent, img, &jpeg.Options{Quality: 90}); err != nil {
		t.Fatal(err)
	}
	clean, err := evidencemedia.SanitizeWithin(sent.Bytes(), domain.MaxPictureBytes)
	if err != nil {
		t.Fatal(err)
	}
	run := func(kind domain.Kind, raw []byte, compact func([]byte) []byte) (picture, small []byte, done application.Processed) {
		store, objects := uploaded(kind, raw)
		if err := (application.Processor{Store: store, Objects: objects, Compact: compact}).Process(t.Context(), fileID); err != nil {
			t.Fatal(err)
		}
		if store.ready == nil {
			t.Fatal("refused")
		}
		return objects.stored[store.ready.Key], objects.stored[store.ready.ThumbnailKey], *store.ready
	}
	today, small, _ := run(domain.Picture, sent.Bytes(), nil)
	if !bytes.Equal(today, clean) {
		t.Errorf("without compression %d bytes are stored, not the %d of the rewrite", len(today), len(clean))
	}
	stored, sameSmall, done := run(domain.Picture, sent.Bytes(), evidencemedia.CompactHelpPicture)
	if 2*len(stored) > len(today) || !bytes.Equal(stored, evidencemedia.CompactHelpPicture(clean)) {
		t.Errorf("%d bytes stored, %d without compression", len(stored), len(today))
	}
	dims, err := evidencemedia.Inspect(stored)
	if err != nil || dims != (evidencemedia.Dims{Width: 819, Height: evidencemedia.HelpPictureSide}) {
		t.Errorf("stored picture: %v %v", dims, err)
	}
	if done.Bytes != int64(len(stored)) || done.Width != dims.Width || done.Height != dims.Height {
		t.Errorf("recorded %+v of %d bytes, %v", done, len(stored), dims)
	}
	if small == nil || !bytes.Equal(small, sameSmall) || done.ThumbnailBytes != int64(len(small)) {
		t.Errorf("small copy: %d bytes, %d without compression", len(sameSmall), len(small))
	}

	film, err := os.ReadFile("../adapters/media/testdata/screen.mp4")
	if err != nil {
		t.Fatal(err)
	}
	refuse := func([]byte) []byte { t.Error("a recording was compacted"); return nil }
	plain, _, _ := run(domain.Recording, bytes.Clone(film), nil)
	if stored, _, _ := run(domain.Recording, bytes.Clone(film), refuse); !bytes.Equal(stored, plain) {
		t.Error("the stored recording changed")
	}
}
