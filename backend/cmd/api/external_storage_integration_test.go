//go:build integration

package main

import (
	"bytes"
	"encoding/base64"
	"net/http"
	"os"
	"strings"
	"testing"

	"github.com/AlexandreZanata/brazil-fuel-prices/backend/cmd/internal/driverphotos"
	drivers "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/driverprofile/adapters"
	evidencestorage "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/evidence/adapters/storage"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/evidence/adapters/storage/storagetest"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/platform/config"

	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/e2e"
)

// The API and the worker keep every file in the external service while its block
// is set (B-BR-M07). The own block stays set as in the manifest, with its internal
// address: a request that still went there would lose a photo or keep a deleted one.
func TestExternalStorageHoldsEveryFile(t *testing.T) {
	own := (&storagetest.Bucket{}).Start(t)
	s := newSeam(t, func(env []string) []string {
		for i, setting := range env {
			env[i] = strings.Replace(setting, "ANPFUEL_R2_", "ANPFUEL_STORAGE_", 1)
		}
		return append(env, "ANPFUEL_R2_ENDPOINT=https://photos.example.invalid", "ANPFUEL_R2_INTERNAL_ENDPOINT="+own.URL,
			"ANPFUEL_R2_BUCKET=abastevo-dev-photos", "ANPFUEL_R2_REGION="+storagetest.Region,
			"ANPFUEL_R2_ACCESS_KEY_ID="+storagetest.AccessKey, "ANPFUEL_R2_SECRET_ACCESS_KEY="+storagetest.SecretKey)
	})
	setting := func(name string) string { return os.Getenv("ANPFUEL_TEST_STORAGE_" + name) }
	external := evidencestorage.Service{Endpoint: setting("ENDPOINT"), Bucket: setting("BUCKET"), Region: setting("REGION"),
		Credentials: evidencestorage.Credentials{AccessKeyID: setting("ACCESS_KEY_ID"), SecretAccessKey: setting("SECRET_ACCESS_KEY")}}
	// The bucket is shared with other tests, so only names of this one count.
	stored := func(key string) bool {
		t.Helper()
		files, err := external.List(t.Context(), key)
		if err != nil {
			t.Fatal(err)
		}
		return len(files) == 1
	}
	key := func(query string, args ...any) (key string) {
		t.Helper()
		if err := s.owner.QueryRow(t.Context(), query, args...).Scan(&key); err != nil {
			t.Fatalf("%v: %s", err, query)
		}
		return key
	}

	m := s.join()
	board := s.send(m, 5, seamBoard(t))
	s.price(board, "GASOLINE_REGULAR", 6190)
	if final := key("SELECT final_key FROM evidence_objects WHERE session_id=$1", board.upload); !stored(final) {
		t.Errorf("the checked photo %s is not in the external service", final)
	}
	original := key("SELECT quarantine_key FROM evidence_sessions WHERE id=$1", board.upload)
	if err := s.target.Operator.RunJob(t.Context(), "evidence-sweep"); err != nil {
		t.Fatal(err)
	}
	s.drained("evidence-sweep")
	if stored(original) {
		t.Errorf("the original %s stays after the sweep", original)
	}

	photo := seamBoard(t)
	driver := m.Signed("/v1/community/drivers/me/photo", e2e.Body{"jpeg_base64": base64.StdEncoding.EncodeToString(photo), "publish": true}).
		Want(http.StatusOK).Is("has_photo", true)
	object := key("SELECT id::text FROM community_driver_photos WHERE account_id=$1 AND state='active'", m.ID)
	if !stored(evidencestorage.DriverPhotoPrefix + object) {
		t.Errorf("the driver photo is not in the external service")
	}
	if shown := m.Get("/v1/community/drivers/" + driver.Text("public_alias") + "/photo").Want(http.StatusOK); !bytes.HasPrefix([]byte(shown.Raw), []byte{0xff, 0xd8}) {
		t.Error("the driver photo is not shown")
	}
	m.Signed("/v1/community/drivers/me/photo/remove", e2e.Body{}).Want(http.StatusOK).Is("has_photo", false)
	// The pass of the worker, which comes once a minute.
	pass := drivers.Store{Pool: s.owner, Photos: driverphotos.Storage{Config: &config.R2Config{Endpoint: external.Endpoint, Bucket: external.Bucket,
		Region: external.Region, AccessKeyID: external.Credentials.AccessKeyID, SecretAccessKey: external.Credentials.SecretAccessKey}}}
	if err := pass.Sweep(t.Context()); err != nil {
		t.Fatal(err)
	}
	s.until("the removal of the driver photo", "NOT EXISTS (SELECT 1 FROM community_driver_photos WHERE id=$1::uuid)", object)
	if stored(evidencestorage.DriverPhotoPrefix + object) {
		t.Error("the removed driver photo stays in the external service")
	}

	for _, method := range []string{http.MethodPut, http.MethodGet, http.MethodHead, http.MethodDelete} {
		if n := own.Requests(method); n != 0 {
			t.Errorf("the own storage got %d %s requests", n, method)
		}
	}
}
