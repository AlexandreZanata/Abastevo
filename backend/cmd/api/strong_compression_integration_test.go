//go:build integration

package main

import (
	"bytes"
	"encoding/base64"
	"encoding/json"
	"image"
	"image/color"
	"image/jpeg"
	"io"
	"net/http"
	"testing"

	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/evidence/adapters/media"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/platform/orgtest"
)

// B-BR-M08: the real API process serves the smaller copy of a driver photo when
// the switch is on. TestSignedDriverProfileProcess holds the bytes without it.
func TestAPIStoresSmallerDriverPhotosWhenAsked(t *testing.T) {
	f := orgtest.New(t)
	role, secret := f.ProvisionScriptRole(t)
	cfg := profileBucket(t)
	h, _ := startAPIProcess(t, runtimeLogin{role: role, secret: secret}.dsn(t, f.AdminDSN),
		"ANPFUEL_R2_ENDPOINT="+cfg.Endpoint, "ANPFUEL_R2_BUCKET="+cfg.Bucket, "ANPFUEL_R2_REGION="+cfg.Region,
		"ANPFUEL_R2_ACCESS_KEY_ID="+cfg.AccessKeyID, "ANPFUEL_R2_SECRET_ACCESS_KEY="+cfg.SecretAccessKey,
		"ANPFUEL_PHOTO_STRONG_COMPRESSION=true")
	key := h.enroll(newAPIKey(t))
	owner, session := h.accountLogin("strongcompression")
	if _, err := f.Admin.Exec(t.Context(), "INSERT INTO account_contributor_bindings(account_id,contributor_id,key_fingerprint) VALUES($1,$2,$3)", owner, key.contributor, key.fp); err != nil {
		t.Fatal(err)
	}
	img := image.NewRGBA(image.Rect(0, 0, 800, 800))
	for y := range 800 {
		for x := range 800 {
			img.SetRGBA(x, y, color.RGBA{R: uint8(x / 4), G: uint8(y / 4), B: uint8(x * y / 2503), A: 255})
		}
	}
	var photo bytes.Buffer
	if err := jpeg.Encode(&photo, img, &jpeg.Options{Quality: 90}); err != nil {
		t.Fatal(err)
	}
	upload, err := json.Marshal(map[string]any{"family_id": session["family_id"], "access_token": session["access_token"],
		"publish": true, "jpeg_base64": base64.StdEncoding.EncodeToString(photo.Bytes())})
	if err != nil {
		t.Fatal(err)
	}
	const drivers = "/v1/community/drivers/"
	alias := h.call(h.signed(key, "POST", drivers+"me/photo", upload), 200)["public_alias"].(string)
	response, err := h.client.Get(h.base + drivers + alias + "/photo")
	if err != nil {
		t.Fatal(err)
	}
	defer response.Body.Close()
	served, err := io.ReadAll(response.Body)
	want := media.CompactDriverPhoto(photo.Bytes())
	if err != nil || response.StatusCode != http.StatusOK || !bytes.Equal(served, want) || len(want) >= photo.Len() {
		t.Fatalf("%d: %d bytes served, want %d of the %d sent: %v", response.StatusCode, len(served), len(want), photo.Len(), err)
	}
}
