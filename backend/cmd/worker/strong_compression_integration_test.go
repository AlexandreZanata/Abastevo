//go:build integration

package main

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"image"
	"image/color"
	"image/jpeg"
	"math/rand/v2"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"

	evidenceadapters "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/evidence/adapters"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/evidence/adapters/media"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/evidence/adapters/storage"
	evidencedomain "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/evidence/domain"
	helpdeskpg "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/helpdesk/adapters"
	helpdeskapp "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/helpdesk/application"
	helpdeskdomain "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/helpdesk/domain"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/platform/config"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/platform/jobs"
)

// B-BR-M08: the real worker process stores the smaller copies when the switch is
// on, and exactly the sanitized bytes when nobody set it.
func TestWorkerStoresSmallerPhotosOnlyWhenAsked(t *testing.T) {
	bucket := &config.R2Config{
		Endpoint: os.Getenv("ANPFUEL_TEST_STORAGE_ENDPOINT"), Bucket: os.Getenv("ANPFUEL_TEST_STORAGE_BUCKET"),
		Region: os.Getenv("ANPFUEL_TEST_STORAGE_REGION"), AccessKeyID: os.Getenv("ANPFUEL_TEST_STORAGE_ACCESS_KEY_ID"),
		SecretAccessKey: os.Getenv("ANPFUEL_TEST_STORAGE_SECRET_ACCESS_KEY"),
	}
	if bucket.Endpoint == "" {
		t.Skip("needs the private object storage of the integration job")
	}
	credentials := storage.Credentials{AccessKeyID: bucket.AccessKeyID, SecretAccessKey: bucket.SecretAccessKey}
	object := func(key string) storage.PresignInput {
		namespace, _, _ := strings.Cut(key, "/")
		return storage.PresignInput{Endpoint: bucket.Endpoint, Bucket: bucket.Bucket, Region: bucket.Region, Namespace: namespace + "/", Key: key,
			ContentType: "image/jpeg", MaxBytes: evidencedomain.MaxUploadBytes, TTL: time.Minute}
	}
	// Noise makes the photo, and so its keys in the shared storage, unique.
	img := image.NewRGBA(image.Rect(0, 0, 600, 400))
	for y := range 400 {
		for x := range 600 {
			img.SetRGBA(x, y, color.RGBA{R: uint8(x / 3), G: uint8(y / 2), B: uint8(rand.IntN(48)), A: 255})
		}
	}
	var encoded bytes.Buffer
	if err := jpeg.Encode(&encoded, img, &jpeg.Options{Quality: 90}); err != nil {
		t.Fatal(err)
	}
	photo := encoded.Bytes()
	sum := sha256.Sum256(photo)
	digest := hex.EncodeToString(sum[:])
	clean, err := media.Sanitize(photo)
	if err != nil {
		t.Fatal(err)
	}
	id := func() string {
		t.Helper()
		value, err := jobs.NewUUIDv4()
		if err != nil {
			t.Fatal(err)
		}
		return value
	}

	for name, c := range map[string]struct {
		env         []string
		price, help []byte
	}{
		"not set": {nil, clean, clean},
		"on":      {[]string{"ANPFUEL_PHOTO_STRONG_COMPRESSION=true"}, media.CompactPricePhoto(clean), media.CompactHelpPicture(clean)},
	} {
		t.Run(name, func(t *testing.T) {
			pool := freshNativeWorkerDB(t)
			ctx := t.Context()
			var made []string
			t.Cleanup(func() {
				for _, key := range made {
					if err := storage.DeleteConfirmed(context.WithoutCancel(ctx), nil, object(key), credentials); err != nil {
						t.Errorf("%s: %v", key, err)
					}
				}
			})

			// A price photo that waits for its check.
			session, _, err := evidencedomain.NewSession(evidencedomain.Params{
				ID: id(), ContributorRef: "tok-synthetic", ClientSessionID: "upl-synthetic", MIME: "image/jpeg", DeclaredBytes: int64(len(photo)),
				ClaimedSHA256: digest, QuarantineKey: "q/" + strings.ReplaceAll(id(), "-", ""), CreatedAt: time.Now(),
			})
			if err != nil {
				t.Fatal(err)
			}
			evidence := evidenceadapters.NewStore(pool)
			if _, _, err := evidence.ReserveSession(ctx, session, evidencedomain.ReserveBudget{Now: time.Now(), DayStart: time.Unix(0, 0), MaxCount: 1 << 30, MaxBytes: 1 << 62}); err != nil {
				t.Fatal(err)
			}
			made = append(made, session.QuarantineKey, "f/"+digest)
			signed, err := storage.PresignPUT(object(session.QuarantineKey), credentials)
			if err != nil {
				t.Fatal(err)
			}
			if err := storage.Put(ctx, nil, signed.URL, "image/jpeg", photo); err != nil {
				t.Fatal(err)
			}
			if err := evidence.CompleteSession(ctx, session.ID, func(ctx context.Context, tx pgx.Tx, kind string, payload []byte, dedupe string) error {
				_, err := jobs.Enqueue(ctx, tx, kind, payload, dedupe, 5, time.Time{})
				return err
			}); err != nil {
				t.Fatal(err)
			}

			// A picture of a help report that waits for its processing.
			account := id()
			if _, err := pool.Exec(ctx, "INSERT INTO accounts(id,alias,status) VALUES ($1,'synthetic-help','active')", account); err != nil {
				t.Fatal(err)
			}
			reports := helpdeskpg.Store{Pool: pool}
			file, err := reports.ReserveFile(ctx, helpdeskapp.NewFile{AccountID: account, ID: id(), ClientToken: id(), Kind: helpdeskdomain.Picture,
				Bytes: int64(len(photo)), SHA256: digest, Budget: 1 << 30, Now: time.Now()})
			if err != nil {
				t.Fatal(err)
			}
			if err := (helpdeskpg.Objects{Config: bucket}).PutPart(ctx, file.ID, 0, photo); err != nil {
				t.Fatal(err)
			}
			if err := reports.MarkPart(ctx, file.ID, 0, time.Now()); err != nil {
				t.Fatal(err)
			}
			if _, err := reports.CompleteFile(ctx, account, file.ID, time.Now()); err != nil {
				t.Fatal(err)
			}

			log := startWorker(t, workerLogin(t, pool), append([]string{
				"ANPFUEL_R2_ENDPOINT=" + bucket.Endpoint, "ANPFUEL_R2_BUCKET=" + bucket.Bucket, "ANPFUEL_R2_REGION=" + bucket.Region,
				"ANPFUEL_R2_ACCESS_KEY_ID=" + bucket.AccessKeyID, "ANPFUEL_R2_SECRET_ACCESS_KEY=" + bucket.SecretAccessKey,
				"HTTPS_PROXY=http://127.0.0.1:1",
			}, c.env...)...)
			var priceKey, priceDigest, helpKey, smallKey string
			for deadline := time.Now().Add(60 * time.Second); priceKey == "" || helpKey == ""; time.Sleep(100 * time.Millisecond) {
				if err := pool.QueryRow(ctx, `SELECT COALESCE((SELECT final_key FROM evidence_objects WHERE session_id = $1), ''),
					COALESCE((SELECT sanitized_sha256 FROM evidence_objects WHERE session_id = $1), ''),
					COALESCE((SELECT final_key FROM helpdesk_files WHERE id = $2), ''),
					COALESCE((SELECT thumbnail_key FROM helpdesk_files WHERE id = $2), '')`, session.ID, file.ID).Scan(&priceKey, &priceDigest, &helpKey, &smallKey); err != nil {
					t.Fatal(err)
				}
				if time.Now().After(deadline) {
					t.Fatalf("price photo %q, help picture %q after 60 s\n%s", priceKey, helpKey, log())
				}
			}
			made = append(made, helpKey, smallKey)
			for key, want := range map[string][]byte{priceKey: c.price, helpKey: c.help} {
				signed, err := storage.PresignGET(object(key), credentials)
				if err != nil {
					t.Fatal(err)
				}
				stored, err := storage.Get(ctx, nil, signed.URL, evidencedomain.MaxUploadBytes)
				if err != nil || !bytes.Equal(stored, want) {
					t.Errorf("%s: %d bytes stored, want %d: %v", key, len(stored), len(want), err)
				}
			}
			if stored := sha256.Sum256(c.price); priceDigest != hex.EncodeToString(stored[:]) {
				t.Errorf("recorded digest %s is not the one of the stored bytes", priceDigest)
			}
		})
	}
}
