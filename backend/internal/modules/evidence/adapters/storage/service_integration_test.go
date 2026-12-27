//go:build integration

package storage

import (
	"bytes"
	"context"
	"crypto/md5"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"strings"
	"sync"
	"testing"
	"time"
)

func realService(endpoint, bucket string) Service {
	return Service{Endpoint: endpoint, Bucket: bucket, Region: "us-east-1", Credentials: testCreds(),
		Client: &http.Client{Timeout: 20 * time.Second}}
}

// configure sends one administrative request on the bucket, which no program
// of the product does.
func (s Service) configure(t *testing.T, subresource, document string) {
	t.Helper()
	parameters := map[string]string{}
	if subresource != "" {
		parameters[subresource] = ""
	}
	address, err := s.sign(http.MethodPut, "", "application/xml", parameters)
	if err != nil {
		t.Fatal(err)
	}
	request, err := http.NewRequest(http.MethodPut, address, bytes.NewReader([]byte(document)))
	if err != nil {
		t.Fatal(err)
	}
	sum := md5.Sum([]byte(document))
	request.Header.Set("Content-Type", "application/xml")
	request.Header.Set("Content-MD5", base64.StdEncoding.EncodeToString(sum[:]))
	response, err := s.Client.Do(request)
	if err != nil {
		t.Fatal(err)
	}
	defer response.Body.Close()
	if answer, _ := io.ReadAll(io.LimitReader(response.Body, 4096)); response.StatusCode/100 != 2 {
		t.Fatalf("PUT ?%s: %d %s", subresource, response.StatusCode, answer)
	}
}

func (s Service) store(t *testing.T, key string, body []byte) {
	t.Helper()
	address, err := s.sign(http.MethodPut, key, "image/jpeg", nil)
	if err == nil {
		err = Put(context.Background(), s.Client, address, "image/jpeg", body)
	}
	if err != nil {
		t.Error(err)
	}
}

func TestListAndVersioningOnRealStorage(t *testing.T) {
	endpoint, ctx := startMinIO(t, "listed"), context.Background()
	service := realService(endpoint, "listed")

	// One more than a page holds.
	const files = 1001
	var group sync.WaitGroup
	turns := make(chan struct{}, 16)
	for i := range files {
		group.Add(1)
		turns <- struct{}{}
		go func() {
			defer func() { <-turns; group.Done() }()
			service.store(t, fmt.Sprintf("driver-photos/file %04d.jpg", i), []byte("synthetic"))
		}()
	}
	group.Wait()
	service.store(t, "helpdesk-q/part", []byte("other prefix"))
	listed, err := service.List(ctx, DriverPhotoPrefix)
	seen := map[string]bool{}
	for _, object := range listed {
		seen[object.Key] = object.Size == int64(len("synthetic")) && object.ETag != ""
	}
	if err != nil || len(listed) != files || len(seen) != files || !seen["driver-photos/file 1000.jpg"] {
		t.Fatalf("listed %d files, %d different: %v", len(listed), len(seen), err)
	}
	if all, err := service.List(ctx, ""); err != nil || len(all) != files+1 {
		t.Fatalf("the whole bucket has %d files: %v", len(all), err)
	}
	stranger := service
	stranger.Credentials.SecretAccessKey = "other"
	var status *StatusError
	if _, err := stranger.List(ctx, ""); !errors.As(err, &status) || status.Status != http.StatusForbidden {
		t.Fatalf("a listing with another secret: %v", err)
	}

	in := PresignInput{Endpoint: endpoint, Bucket: "listed", Key: "helpdesk-q/part", Namespace: HelpdeskPartPrefix, Region: "us-east-1"}
	if err := DeleteConfirmed(ctx, nil, in, testCreds()); err != nil {
		t.Fatalf("a bucket without versioning: %v", err)
	}
	mistyped := in
	mistyped.Bucket = "mistyped"
	if err := DeleteConfirmed(ctx, nil, mistyped, testCreds()); !errors.Is(err, ErrNoBucket) {
		t.Fatalf("a deletion in a bucket that does not exist: %v", err)
	}
	service.store(t, "helpdesk-q/part", []byte("other prefix"))
	service.configure(t, "versioning", `<VersioningConfiguration xmlns="http://s3.amazonaws.com/doc/2006-03-01/"><Status>Enabled</Status></VersioningConfiguration>`)
	if err := DeleteConfirmed(ctx, nil, in, testCreds()); !errors.Is(err, ErrVersioned) {
		t.Fatalf("a versioned bucket keeps the file and the deletion counts: %v", err)
	}
}

// The own storage is reached inside, under the public name that its signatures
// carry, and the service under its own address, in the same process.
func TestCopyBetweenRealStorages(t *testing.T) {
	ownAddress, elsewhere := startMinIO(t, "own-photos"), startMinIO(t, "photos-elsewhere")
	const public = "https://photos.example.invalid"
	routeInternally(t, public, ownAddress)
	own, external, ctx := realService(public, "own-photos"), realService(elsewhere, "photos-elsewhere"), context.Background()
	for i := range 30 {
		own.store(t, fmt.Sprintf("driver-photos/%02d.jpg", i), fmt.Appendf(nil, "photo %d", i))
	}
	own.store(t, "helpdesk/recording", bytes.Repeat([]byte("r"), MaxFileBytes))

	report, err := Copy(ctx, own, external, false, nil)
	if total := report.Total(); err != nil || total.Copied != 31 || !total.Complete() || total.Bytes < MaxFileBytes {
		t.Fatalf("copy: %+v, %v", total, err)
	}
	body, contentType, err := external.read(ctx, "driver-photos/07.jpg")
	if err != nil || string(body) != "photo 7" || contentType != "image/jpeg" {
		t.Fatalf("copied %q as %q, %v", body, contentType, err)
	}
	external.store(t, "driver-photos/07.jpg", []byte("changed"))
	external.store(t, "driver-photos/new.jpg", []byte("only there"))
	if report, err = Copy(ctx, own, external, false, nil); err != nil || report.Total().Different != 1 || report.Total().Extra != 1 || report.Total().Equal != 30 {
		t.Fatalf("differences: %+v, %v", report.Total(), err)
	}
	if report, err = Copy(ctx, external, own, false, nil); err != nil || report.Total().Copied != 1 || report.Total().Different != 1 {
		t.Fatalf("way back: %+v, %v", report.Total(), err)
	}
}

func TestCheckOnRealStorage(t *testing.T) {
	endpoint, ctx := startMinIO(t, "checked"), context.Background()
	service := realService(endpoint, "checked")
	const rule = `<Rule><ID>%s</ID><Status>Enabled</Status><Filter><Prefix>%s</Prefix></Filter><Expiration><Days>%d</Days></Expiration></Rule>`
	expire := func(rules ...string) {
		t.Helper()
		service.configure(t, "lifecycle", "<LifecycleConfiguration>"+strings.Join(rules, "")+"</LifecycleConfiguration>")
	}
	// The rules that the owner gives to the bucket.
	raw, err := os.ReadFile("../../../../../../infra/object-storage/lifecycle.json")
	if err != nil {
		t.Fatal(err)
	}
	var documented struct {
		Rules []struct {
			ID         string
			Filter     struct{ Prefix string }
			Expiration struct{ Days int }
		}
	}
	if err := json.Unmarshal(raw, &documented); err != nil || len(documented.Rules) == 0 {
		t.Fatalf("%d rules, %v", len(documented.Rules), err)
	}
	var rules []string
	for _, r := range documented.Rules {
		rules = append(rules, fmt.Sprintf(rule, r.ID, r.Filter.Prefix, r.Expiration.Days))
	}
	expire(rules...)
	ready, said := checked(t, ctx, service)
	if !ready || said[StepRule].Level != Passed || said[StepLasting].Level != Passed {
		t.Fatalf("a good bucket: %+v", said)
	}
	if left, err := service.List(ctx, ""); err != nil || len(left) != 0 {
		t.Fatalf("left behind: %v, %v", left, err)
	}
	expire(rules[1:]...)
	if ready, said = checked(t, ctx, service); ready || said[StepRule].Level != Failed {
		t.Errorf("a prefix without its rule: %+v", said)
	}
	expire(fmt.Sprintf(rule, "everything", "", 1))
	if ready, said = checked(t, ctx, service); ready || said[StepLasting].Level != Failed {
		t.Errorf("a rule for the whole bucket: %+v", said)
	}
	service.configure(t, "policy", `{"Version":"2012-10-17","Statement":[{"Effect":"Allow","Principal":"*","Action":"s3:GetObject","Resource":"arn:aws:s3:::checked/*"}]}`)
	if ready, said = checked(t, ctx, service); ready || said[StepStrangers].Level != Failed {
		t.Errorf("a public bucket: %+v", said)
	}
	service.configure(t, "versioning", `<VersioningConfiguration xmlns="http://s3.amazonaws.com/doc/2006-03-01/"><Status>Enabled</Status></VersioningConfiguration>`)
	if ready, said = checked(t, ctx, service); ready || said[StepDelete].Level != Failed {
		t.Errorf("a versioned bucket: %+v", said)
	}
}
