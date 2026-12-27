//go:build integration

package adapters

import (
	"bytes"
	"context"
	"errors"
	"image"
	"image/color"
	"image/jpeg"
	"math/rand/v2"
	"testing"
	"time"

	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/evidence/adapters/media"
	app "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/evidence/application"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/evidence/domain"
)

// B-BR-M08: the switch may turn while a photo waits for another attempt, in
// both directions. The digest that the review checks is always the one of the
// bytes in the storage.
func TestAPhotoIsVerifiedAcrossAChangeOfTheCompressionSwitch(t *testing.T) {
	s, pool := freshStore(t)
	ctx := t.Context()
	objects := finalObjectsFixture(t)
	for name, turn := range map[string]struct{ before, after func([]byte) []byte }{
		"turned on":  {nil, media.CompactPricePhoto},
		"turned off": {media.CompactPricePhoto, nil},
	} {
		t.Run(name, func(t *testing.T) {
			// Noise makes the photo, and so its key in the shared storage, unique.
			img := image.NewRGBA(image.Rect(0, 0, 320, 240))
			for y := range 240 {
				for x := range 320 {
					img.SetRGBA(x, y, color.RGBA{R: uint8(x), G: uint8(y), B: uint8(rand.IntN(64)), A: 255})
				}
			}
			var raw bytes.Buffer
			if err := jpeg.Encode(&raw, img, nil); err != nil {
				t.Fatal(err)
			}
			sess := testSession(newUUIDv4must(t), newUUIDv4must(t))
			sess.ClaimedSHA256 = sha256hex(raw.Bytes())
			if _, _, err := s.ReserveSession(ctx, sess, openBudget()); err != nil {
				t.Fatal(err)
			}
			key := "f/" + sess.ClaimedSHA256
			t.Cleanup(func() {
				for _, left := range []string{key, sess.QuarantineKey} {
					if err := objects.delete(context.WithoutCancel(ctx), left); err != nil {
						t.Error(err)
					}
				}
			})
			if err := objects.put(ctx, sess.QuarantineKey, raw.Bytes()); err != nil {
				t.Fatal(err)
			}
			var queued [][]byte
			if err := s.CompleteSession(ctx, sess.ID, enqueueStub(&queued)); err != nil {
				t.Fatal(err)
			}
			sess, err := s.Session(ctx, sess.ID)
			if err != nil {
				t.Fatal(err)
			}

			first := finalPorts(t, s, sess, objects)
			first.Compact = turn.before
			first.Upload = func(ctx context.Context, key, _ string, body []byte) error {
				return errors.Join(objects.put(ctx, key, body), errors.New("synthetic lost PUT reply"))
			}
			if _, err := app.Verify(ctx, first, sess); err == nil {
				t.Fatal("a lost reply was accepted")
			}
			if _, err := pool.Exec(ctx, "UPDATE evidence_final_outputs SET lease_until = now() - interval '1 second' WHERE final_key = $1", key); err != nil {
				t.Fatal(err)
			}
			if _, err := s.ReconcileFinalOutputs(ctx, time.Now(), 32, objects.delete); err != nil {
				t.Fatal(err)
			}

			second := finalPorts(t, s, sess, objects)
			second.Compact = turn.after
			out, err := app.Verify(ctx, second, sess)
			if err != nil {
				t.Fatal(err)
			}
			if _, err := s.RecordVerifiedGuarded(ctx, sess.ID, finalObject(t, out), out.Write); err != nil {
				t.Fatal(err)
			}
			stored, err := objects.download(ctx, key, domain.MaxUploadBytes)
			if err != nil {
				t.Fatal(err)
			}
			want, err := media.Sanitize(raw.Bytes())
			if err != nil {
				t.Fatal(err)
			}
			if turn.after != nil {
				want = turn.after(want)
			}
			var digest string
			if err := pool.QueryRow(ctx, "SELECT sanitized_sha256 FROM evidence_objects WHERE final_key = $1", key).Scan(&digest); err != nil {
				t.Fatal(err)
			}
			if !bytes.Equal(stored, want) || digest != sha256hex(stored) {
				t.Errorf("%d bytes stored, want %d; recorded digest %s", len(stored), len(want), digest)
			}
		})
	}
}
