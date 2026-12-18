//go:build integration

package main

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/base64"
	"encoding/json"
	"image"
	"image/jpeg"
	"io"
	"net/http"
	"os/exec"
	"strings"
	"testing"
	"time"

	"github.com/AlexandreZanata/brazil-fuel-prices/backend/cmd/internal/driverphotos"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/driverprofile/application"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/platform/config"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/platform/orgtest"
)

func profileBucket(t *testing.T) *config.R2Config {
	t.Helper()
	// Same pinned MinIO image as the evidence SigV4 tests, with an isolated
	// loopback port, an ephemeral bucket and disposable credentials.
	const minio = "bitnamilegacy/minio@sha256:451fe6858cb770cc9d0e77ba811ce287420f781c7c1b806a386f6896471a349c"
	const bucket = "driver-photos-test"
	ctx, cancel := context.WithTimeout(t.Context(), 60*time.Second)
	defer cancel()
	user, secret := rand.Text(), rand.Text()
	out, err := exec.CommandContext(ctx, "docker", "run", "-d", "--rm", "-p", "127.0.0.1::9000", "--memory", "512m", "--cpus", "2",
		"--tmpfs", "/data:rw,size=64m,mode=1777", "--entrypoint", "/opt/bitnami/minio/bin/minio",
		"-e", "MINIO_ROOT_USER="+user, "-e", "MINIO_ROOT_PASSWORD="+secret, minio, "server", "/data").Output()
	if err != nil {
		t.Fatal("start disposable MinIO", err)
	}
	id := strings.TrimSpace(string(out))
	t.Cleanup(func() {
		stop, release := context.WithTimeout(context.Background(), 30*time.Second)
		defer release()
		if err := exec.CommandContext(stop, "docker", "stop", id).Run(); err != nil {
			t.Error("stop disposable MinIO", err)
		}
	})
	port, err := exec.CommandContext(ctx, "docker", "port", id, "9000").Output()
	if err != nil {
		t.Fatal(err)
	}
	endpoint := "http://" + strings.TrimSpace(string(port))
	client := &http.Client{Timeout: 2 * time.Second}
	for {
		response, err := client.Get(endpoint + "/minio/health/ready")
		if err == nil {
			response.Body.Close()
			if response.StatusCode == http.StatusOK {
				break
			}
		}
		select {
		case <-ctx.Done():
			t.Fatal("MinIO did not start")
		case <-time.After(200 * time.Millisecond):
		}
	}
	const mc = "bitnamilegacy/minio-client@sha256:00dcc4e58ada0df45bb7d9ee435af98295f96c27c3c68292ce78ec700a87b511"
	if err := exec.CommandContext(ctx, "docker", "run", "--rm", "--network", "container:"+id, "--entrypoint", "sh", mc,
		"-c", `mc alias set local http://127.0.0.1:9000 "$1" "$2" && mc mb "local/$3"`, "sh", user, secret, bucket).Run(); err != nil {
		t.Fatal("create test bucket", err)
	}
	return &config.R2Config{Endpoint: endpoint, Bucket: bucket, Region: "us-east-1", AccessKeyID: user, SecretAccessKey: secret}
}

func TestPrivateProfileObjectLifecycle(t *testing.T) {
	ctx := t.Context()
	cfg := profileBucket(t)
	storage := driverphotos.Storage{Config: cfg}
	var b bytes.Buffer
	if err := jpeg.Encode(&b, image.NewGray(image.Rect(0, 0, 128, 128)), nil); err != nil {
		t.Fatal(err)
	}
	body, err := application.SanitizeJPEG(b.Bytes())
	if err != nil {
		t.Fatal(err)
	}
	key := "aaaaaaaa-0000-4000-8000-000000000001"
	if err := storage.Put(ctx, key, body); err != nil {
		t.Fatal(err)
	}
	if err := storage.Put(ctx, key, body); err == nil {
		t.Fatal("immutable object replaced")
	}
	if err := storage.Put(ctx, "../other", body); err == nil {
		t.Fatal("traversal accepted")
	}
	if err := storage.Put(ctx, "large", make([]byte, application.MaxPhotoBytes+1)); err == nil {
		t.Fatal("oversized PUT accepted")
	}
	anonymous, err := http.Get(cfg.Endpoint + "/" + cfg.Bucket + "/driver-photos/" + key + ".jpg")
	if err != nil {
		t.Fatal(err)
	}
	anonymous.Body.Close()
	if anonymous.StatusCode != http.StatusForbidden {
		t.Fatalf("anonymous read: %d", anonymous.StatusCode)
	}
	if got, err := storage.Get(ctx, key); err != nil || !bytes.Equal(body, got) {
		t.Fatalf("read: %v", err)
	}
	if err := storage.Delete(ctx, key); err != nil {
		t.Fatal(err)
	}
	if _, err := storage.Get(ctx, key); err == nil {
		t.Fatal("retired object readable")
	}
}

// Exercise the composed API over loopback. Session tokens and signing keys
// come from the existing test clients. Only the contributor binding is seeded.
func TestSignedDriverProfileProcess(t *testing.T) {
	ctx := t.Context()
	f := orgtest.New(t)
	role, secret := f.ProvisionScriptRole(t)
	login := runtimeLogin{role: role, secret: secret}
	cfg := profileBucket(t)
	h, _ := startAPIProcess(t, login.dsn(t, f.AdminDSN),
		"ANPFUEL_R2_ENDPOINT="+cfg.Endpoint, "ANPFUEL_R2_BUCKET="+cfg.Bucket,
		"ANPFUEL_R2_REGION="+cfg.Region, "ANPFUEL_R2_ACCESS_KEY_ID="+cfg.AccessKeyID,
		"ANPFUEL_R2_SECRET_ACCESS_KEY="+cfg.SecretAccessKey)
	a, b := h.enroll(newAPIKey(t)), h.enroll(newAPIKey(t))
	owner, session := h.accountLogin("profilefixture")
	if _, err := f.Admin.Exec(ctx, "INSERT INTO account_contributor_bindings(account_id,contributor_id,key_fingerprint) VALUES($1,$2,$3)", owner, a.contributor, a.fp); err != nil {
		t.Fatal(err)
	}
	const drivers = "/v1/community/drivers/"
	const me = drivers + "me"
	envelope := map[string]any{"family_id": session["family_id"], "access_token": session["access_token"]}
	body, _ := json.Marshal(envelope)
	h.call(h.req("POST", me, body), 401)
	h.call(h.signed(b, "POST", me, body), 401)
	profile := h.call(h.signed(a, "POST", me, body), 200)
	alias, ok := profile["public_alias"].(string)
	name, named := profile["public_name"]
	// B-BR-DRIVER-PROFILE-01: alias, chosen public name, count and photo flag; nothing private.
	if !ok || alias == "" || alias == owner || len(profile) != 4 || !named || profile["has_photo"] != false {
		t.Fatal("public profile did not preserve privacy")
	}
	var chosen *string
	if err := f.Admin.QueryRow(ctx, "SELECT display_name FROM accounts WHERE id=$1", owner).Scan(&chosen); err != nil {
		t.Fatal(err)
	}
	if (chosen == nil && name != nil) || (chosen != nil && name != *chosen) || name == owner {
		t.Fatalf("public name %v is not the account's chosen name", name)
	}
	h.call(h.req("GET", drivers+alias, nil), 200)
	var jpegBytes bytes.Buffer
	if err := jpeg.Encode(&jpegBytes, image.NewGray(image.Rect(0, 0, 120, 120)), nil); err != nil {
		t.Fatal(err)
	}
	envelope["jpeg_base64"] = base64.StdEncoding.EncodeToString(jpegBytes.Bytes())
	envelope["publish"] = true
	upload, _ := json.Marshal(envelope)
	h.call(h.signed(b, "POST", me+"/photo", upload), 401)
	signed := h.signed(a, "POST", me+"/photo", upload)
	if h.call(signed, 200)["has_photo"] != true {
		t.Fatal("photo was not published")
	}
	replay := h.req("POST", me+"/photo", upload)
	replay.Header = signed.Header.Clone()
	h.call(replay, 401)
	h.call(h.signed(b, "POST", me+"/photo/remove", body), 401)
	resp, err := h.client.Get(h.base + drivers + alias + "/photo")
	if err != nil {
		t.Fatal(err)
	}
	result, err := io.ReadAll(resp.Body)
	resp.Body.Close()
	if err != nil || resp.StatusCode != 200 || !bytes.Equal(result, jpegBytes.Bytes()) {
		t.Fatal("published image mismatch")
	}
	// B-BR-DRIVER-PHOTO-02: only a signed account reports, and the case it
	// opens names the photo, never the alias or an account.
	reporter, other := h.accountLogin("profilereporter")
	if _, err := f.Admin.Exec(ctx, "INSERT INTO account_contributor_bindings(account_id,contributor_id,key_fingerprint) VALUES($1,$2,$3)", reporter, b.contributor, b.fp); err != nil {
		t.Fatal(err)
	}
	report, _ := json.Marshal(map[string]any{"family_id": other["family_id"], "access_token": other["access_token"], "reason": "IMPERSONATION"})
	h.call(h.req("POST", drivers+alias+"/photo/report", report), 401)
	h.call(h.signed(a, "POST", drivers+alias+"/photo/report", report), 401)
	for _, replayed := range []bool{false, true} {
		receipt, _ := h.call(h.signed(b, "POST", drivers+alias+"/photo/report", report), 200)["receipt"].(map[string]any)
		if len(receipt) != 4 || receipt["reason"] != "IMPERSONATION" || receipt["replayed"] != replayed {
			t.Fatalf("receipt %v, want replayed=%t", receipt, replayed)
		}
	}
	var opened string
	if err := f.Admin.QueryRow(ctx, `SELECT string_agg(c.target_type||' '||c.reason||' '||c.detail||' '||p.state,',')
		FROM moderation_cases c JOIN community_driver_photos p ON p.id::text=c.target_id`).Scan(&opened); err != nil || opened != "DRIVER_PHOTO IMPERSONATION public driver photo report active" {
		t.Fatalf("case %q: %v", opened, err)
	}
	h.call(h.signed(a, "POST", me+"/photo/remove", body), 200)
	h.call(h.req("GET", drivers+alias+"/photo", nil), 404)
	h.call(h.signed(b, "POST", drivers+alias+"/photo/report", report), 404)
	if _, err := f.Admin.Exec(ctx, "UPDATE account_session_families SET revoked_at=now() WHERE account_id=$1", owner); err != nil {
		t.Fatal(err)
	}
	h.call(h.signed(a, "POST", me+"/photo", upload), 401)
}
