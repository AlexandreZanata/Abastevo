//go:build integration

package adapters

import (
	"bytes"
	"context"
	"errors"
	"image"
	"image/color"
	"image/jpeg"
	"testing"

	"github.com/jackc/pgx/v5"

	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/driverprofile/application"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/evidence/adapters/media"
)

// portrait is a synthetic photo of the largest accepted side, whose compressed
// copy has other bytes and half the pixels per side.
func portrait(t *testing.T, tone uint8) []byte {
	t.Helper()
	img := image.NewRGBA(image.Rect(0, 0, 1024, 1024))
	for y := range 1024 {
		for x := range 1024 {
			img.SetRGBA(x, y, color.RGBA{R: uint8(x / 5), G: uint8(y / 6), B: uint8(x*y/4099) ^ tone, A: 255})
		}
	}
	var out bytes.Buffer
	if err := jpeg.Encode(&out, img, &jpeg.Options{Quality: 80}); err != nil {
		t.Fatal(err)
	}
	return out.Bytes()
}

// B-BR-DRIVER-PHOTO-01 and B-BR-M08: the switch changes what is stored and
// served, never a photo that was published before.
func TestStrongCompressionChangesOnlyNewDriverPhotos(t *testing.T) {
	e := newReportEnv(t)
	ctx := t.Context()
	raw := portrait(t, 0)
	clean, err := application.SanitizeJPEG(raw)
	if err != nil {
		t.Fatal(err)
	}
	small := media.CompactDriverPhoto(clean)
	if dims, err := media.Inspect(small); err != nil || dims != (media.Dims{Width: 512, Height: 512}) || 3*len(small) > len(clean) {
		t.Fatalf("sample: %v, %d bytes from %d: %v", dims, len(small), len(clean), err)
	}
	served := func(want []byte) {
		t.Helper()
		got, err := e.store.Photo(ctx, alice)
		if err != nil || !bytes.Equal(got, want) {
			t.Fatalf("%d bytes served, want %d: %v", len(got), len(want), err)
		}
	}
	if _, err := e.store.Publish(ctx, as(aliceAccount), raw); err != nil {
		t.Fatal(err)
	}
	served(clean)
	e.store.StrongCompression = true
	served(clean)
	if _, err := e.store.Publish(ctx, as(aliceAccount), raw); err != nil {
		t.Fatal(err)
	}
	served(small)
	e.store.StrongCompression = false
	served(small)
}

// B-BR-DRIVER-PHOTO-03: an image removed by moderation does not come back when
// the switch turned between its publication and the new upload, neither as the
// original nor as the copy that anybody could download.
func TestARemovedPhotoStaysRefusedWhateverTheSwitch(t *testing.T) {
	for name, was := range map[string]bool{"published compressed": true, "published as sent": false} {
		for state, is := range map[string]bool{"now compressed": true, "now as sent": false} {
			t.Run(name+", "+state, func(t *testing.T) {
				e := newReportEnv(t)
				ctx := t.Context()
				raw := portrait(t, 0)
				e.store.StrongCompression = was
				if _, err := e.store.Publish(ctx, as(aliceAccount), raw); err != nil {
					t.Fatal(err)
				}
				downloaded, err := e.store.Photo(ctx, alice)
				if err != nil {
					t.Fatal(err)
				}
				e.report(bobAccount, "SEXUAL")
				if err := e.act("INVALIDATE"); err != nil {
					t.Fatal(err)
				}
				e.store.StrongCompression = is
				for what, again := range map[string][]byte{"original": raw, "downloaded copy": downloaded} {
					if _, err := e.store.Publish(ctx, as(aliceAccount), again); !errors.Is(err, ErrRemovedByModeration) {
						t.Errorf("%s: %v", what, err)
					}
				}
				if _, err := e.store.Publish(ctx, as(aliceAccount), portrait(t, 90)); err != nil {
					t.Errorf("another photo: %v", err)
				}
			})
		}
	}
}

// The same holds when the removal ends while the new upload is on its way.
func TestARemovalInFlightRefusesTheOtherKindOfCopy(t *testing.T) {
	for name, was := range map[string]bool{"published compressed": true, "published as sent": false} {
		t.Run(name, func(t *testing.T) {
			e := newReportEnv(t)
			ctx := t.Context()
			raw := portrait(t, 0)
			e.store.StrongCompression = was
			if _, err := e.store.Publish(ctx, as(aliceAccount), raw); err != nil {
				t.Fatal(err)
			}
			photo := e.text("SELECT id FROM community_driver_photos WHERE state='active'")
			e.store.StrongCompression = !was
			e.photos.beforePut = func() error {
				return pgx.BeginFunc(ctx, e.pool, func(tx pgx.Tx) error { return e.store.RemoveReportedTx(ctx, tx, photo) })
			}
			if _, err := e.store.Publish(ctx, as(aliceAccount), raw); !errors.Is(err, ErrRemovedByModeration) {
				t.Errorf("reupload: %v", err)
			}
			if _, err := e.store.Photo(context.WithoutCancel(ctx), alice); !errors.Is(err, pgx.ErrNoRows) {
				t.Errorf("the removed image is public again: %v", err)
			}
		})
	}
}
