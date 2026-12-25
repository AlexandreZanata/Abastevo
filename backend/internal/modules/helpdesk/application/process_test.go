package application_test

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"image"
	"image/jpeg"
	"maps"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/helpdesk/application"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/helpdesk/domain"
)

var errOutage = errors.New("storage outage")

// bucket keeps the objects in memory; down fails every read.
type bucket struct {
	parts, stored map[string][]byte
	down          bool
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
	b.stored[key] = data
	return nil
}

func (b *bucket) Get(_ context.Context, key string, _ int64) ([]byte, error) {
	data, ok := b.stored[key]
	if !ok {
		return nil, application.ErrNotFound
	}
	return data, nil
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
	_ = objects.PutPart(context.Background(), fileID, 0, data)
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
	if !slices.Equal(store.queued, []string{key}) || objects.stored[key] == nil || len(objects.parts) != 0 {
		t.Errorf("queued %v, stored %v, parts %d", store.queued, slices.Collect(maps.Keys(objects.stored)), len(objects.parts))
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

func TestAnAddressAllowsOnlyWhatItSigned(t *testing.T) {
	at := time.Date(2030, 1, 1, 12, 0, 0, 0, time.UTC)
	file := application.StoredFile{FinalKey: "helpdesk/x.jpg"}
	file.ID, file.Kind, file.State = fileID, domain.Picture, domain.Ready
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
	if got, err := service.AdminContent(t.Context(), fileID, "member:one", expires, token); err != nil || string(got.Data) != "bytes" {
		t.Fatal(got, err)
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
	at = at.Add(5 * time.Minute)
	_, err = service.AdminContent(t.Context(), fileID, "member:one", expires, token)
	refused("after it expired", err)
}
