package storage

import (
	"context"
	"net/http"
	"slices"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/evidence/adapters/storage/storagetest"
)

var checkSteps = []string{StepWrite, StepRead, StepRange, StepCondition, StepStrangers, StepList, StepRule, StepEncryption, StepLasting, StepDelete}

// Written out, as the rules of the bucket are (infra/object-storage/lifecycle.json).
var oneDay = []string{"q/", "f/", "org/", "claims/", "training/", "helpdesk-q/"}

// checked runs the check and returns what it said, by step.
func checked(t *testing.T, ctx context.Context, service Service) (bool, map[string]Finding) {
	t.Helper()
	said := map[string]Finding{}
	ready := Check(ctx, service, func(f Finding) {
		if _, twice := said[f.Step]; twice {
			t.Errorf("%q was said twice", f.Step)
		}
		said[f.Step] = f
		for _, private := range []string{storagetest.AccessKey, storagetest.SecretKey, "X-Amz-", "http://"} {
			if strings.Contains(f.Text, private) {
				t.Errorf("%s: the text has %q", f.Step, private)
			}
		}
	})
	return ready, said
}

func TestCheckAcceptsAWellConfiguredBucket(t *testing.T) {
	bucket := (&storagetest.Bucket{Expires: oneDay, Encryption: "AES256"}).Start(t)
	bucket.Store("driver-photos/someone.jpg", "stays")
	ready, said := checked(t, context.Background(), serviceOf(bucket))
	if !ready || len(said) != len(checkSteps) {
		t.Fatalf("ready %v: %+v", ready, said)
	}
	for step, finding := range said {
		if finding.Level != Passed {
			t.Errorf("%s: %+v", step, finding)
		}
	}
	if !strings.Contains(said[StepEncryption].Text, "AES256") || !strings.Contains(said[StepRule].Text, "2026") {
		t.Errorf("what the service reports is not shown: %+v", said)
	}
	if files := bucket.Files(); len(files) != 1 || files["driver-photos/someone.jpg"].Body != "stays" {
		t.Errorf("the check left or removed files: %v", files)
	}

	// Some services do not show their rules or their encryption. Then nothing
	// proves that the driver photos stay either, and a person has to look.
	bucket = (&storagetest.Bucket{}).Start(t)
	ready, said = checked(t, context.Background(), serviceOf(bucket))
	if !ready || said[StepRule].Level != Noted || said[StepEncryption].Level != Noted || said[StepLasting].Level != Noted || len(bucket.Files()) != 0 {
		t.Errorf("ready %v: %+v", ready, said)
	}
}

func TestCheckNamesEachProblem(t *testing.T) {
	quickRetries(t)
	answer := func(status int, when func(*http.Request) bool) func(*storagetest.Bucket) {
		return func(b *storagetest.Bucket) {
			b.Before(func(r *http.Request) int {
				if when(r) {
					return status
				}
				return 0
			})
		}
	}
	unsigned := func(r *http.Request) bool { return !r.URL.Query().Has("X-Amz-Signature") }
	for name, tc := range map[string]struct {
		bucket  *storagetest.Bucket
		prepare func(*storagetest.Bucket)
		service func(*Service)
		failed  []string
		text    string
		left    int
	}{
		"another region":         {service: func(s *Service) { s.Region = "example-region-9" }, failed: []string{StepWrite}, text: "region"},
		"a redirect to a region": {prepare: answer(301, func(*http.Request) bool { return true }), failed: []string{StepWrite}, text: "region"},
		"another secret":         {service: func(s *Service) { s.Credentials.SecretAccessKey = "other" }, failed: []string{StepWrite}, text: "s3:PutObject"},
		"another bucket":         {service: func(s *Service) { s.Bucket = "somebody-else" }, failed: []string{StepWrite}, text: "does not exist"},
		// https://BUCKET.s3.REGION… stores and reads files, one level too deep.
		"the bucket in the endpoint": {prepare: answer(404, func(r *http.Request) bool {
			return r.URL.Query().Has("list-type") && !unsigned(r)
		}), failed: []string{StepList}, text: "must not have the name of the bucket"},
		"nobody answers":         {prepare: answer(-1, func(*http.Request) bool { return true }), failed: []string{StepWrite}, text: "cannot be reached"},
		"a service out of order": {prepare: answer(503, func(*http.Request) bool { return true }), failed: []string{StepWrite}, text: "503"},
		"changed bytes":          {bucket: &storagetest.Bucket{Alters: true}, failed: []string{StepRead}, text: "changes the bytes"},
		"a key that may not read": {prepare: answer(403, func(r *http.Request) bool {
			return r.Method == http.MethodGet && !unsigned(r) && !r.URL.Query().Has("list-type")
		}), failed: []string{StepRead, StepRange, StepCondition}, text: "s3:GetObject"},
		"no ranges":                {bucket: &storagetest.Bucket{NoRanges: true}, failed: []string{StepRange}, text: "help report"},
		"it overwrites":            {bucket: &storagetest.Bucket{Condition: 200}, failed: []string{StepCondition}, text: "Do not use this service"},
		"no conditional writes":    {bucket: &storagetest.Bucket{Condition: 501}, failed: []string{StepCondition, StepLasting}, text: "Do not use this service"},
		"files open to anybody":    {bucket: &storagetest.Bucket{PublicFiles: true}, failed: []string{StepStrangers}, text: "THE BUCKET IS PUBLIC"},
		"a list open to anybody":   {bucket: &storagetest.Bucket{PublicList: true}, failed: []string{StepStrangers}, text: "THE BUCKET IS PUBLIC"},
		"strangers sent elsewhere": {prepare: answer(302, unsigned), failed: []string{StepStrangers}, text: "THE BUCKET IS PUBLIC"},
		"no answer to strangers":   {prepare: answer(503, unsigned), failed: []string{StepStrangers}, text: "not proven"},
		"a key that may not list":  {bucket: &storagetest.Bucket{HidesAbsence: true}, failed: []string{StepList, StepDelete}, text: "s3:ListBucket"},
		"versioning":               {bucket: &storagetest.Bucket{Versioned: true}, failed: []string{StepDelete}, text: "ersioning"},
		"a prefix without its rule": {bucket: &storagetest.Bucket{Expires: slices.DeleteFunc(slices.Clone(oneDay), func(p string) bool { return p == HelpdeskPartPrefix })},
			failed: []string{StepRule}, text: "helpdesk-q/"},
		"a rule of a month": {bucket: &storagetest.Bucket{ExpiresAt: time.Now().Add(30 * 24 * time.Hour)}, failed: []string{StepRule}, text: "one day"},
		// Written by hand without its last characters, it takes helpdesk/ too.
		"a rule that is too wide":     {bucket: &storagetest.Bucket{Expires: append(slices.Clone(oneDay), "helpdesk")}, failed: []string{StepLasting}, text: "under helpdesk/"},
		"a rule for the whole bucket": {bucket: &storagetest.Bucket{Expires: []string{""}}, failed: []string{StepLasting}, text: "under driver-photos/"},
		"a key that may not delete":   {prepare: answer(403, func(r *http.Request) bool { return r.Method == http.MethodDelete }), failed: []string{StepDelete}, text: "s3:DeleteObject", left: 8},
	} {
		t.Run(name, func(t *testing.T) {
			bucket := tc.bucket
			if bucket == nil {
				bucket = &storagetest.Bucket{}
			}
			if bucket.Expires == nil {
				bucket.Expires = oneDay
			}
			bucket.Start(t)
			if tc.prepare != nil {
				tc.prepare(bucket)
			}
			service := serviceOf(bucket)
			if tc.service != nil {
				tc.service(&service)
			}
			ready, said := checked(t, context.Background(), service)
			var failed, texts []string
			for _, step := range checkSteps {
				if said[step].Level == Failed {
					failed, texts = append(failed, step), append(texts, said[step].Text)
				}
			}
			if ready || !slices.Equal(failed, tc.failed) || !strings.Contains(strings.Join(texts, "\n"), tc.text) {
				t.Errorf("ready %v, failed %q: %q", ready, failed, texts)
			}
			files := bucket.Files()
			if len(files) != tc.left {
				t.Errorf("%d files are left: %v", len(files), files)
			}
			// Nothing expires a file under driver-photos/, so its name is said.
			for key := range files {
				if !strings.Contains(said[StepDelete].Text, key) {
					t.Errorf("the text does not name %s, which stays: %q", key, said[StepDelete].Text)
				}
			}
		})
	}
}

// The Job is stopped, or the terminal is closed, in the middle of the check.
func TestCheckRemovesItsFilesWhenItIsInterrupted(t *testing.T) {
	bucket := (&storagetest.Bucket{Expires: oneDay}).Start(t)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	var wrote atomic.Bool
	bucket.Before(func(r *http.Request) int {
		if photo := strings.Contains(r.URL.Path, "/driver-photos/"); photo && r.Method == http.MethodPut {
			wrote.Store(true)
		} else if photo && r.Method == http.MethodHead {
			cancel()
		}
		return 0
	})
	ready, said := checked(t, ctx, serviceOf(bucket))
	if ready || !wrote.Load() || ctx.Err() == nil {
		t.Fatalf("ready %v: %+v", ready, said)
	}
	if files := bucket.Files(); len(files) != 0 {
		t.Errorf("left behind: %v", files)
	}
}

// A write can be stored although its answer never arrives.
func TestCheckRemovesAFileWhoseAnswerWasLost(t *testing.T) {
	quickRetries(t)
	bucket := (&storagetest.Bucket{Expires: oneDay}).Start(t)
	bucket.Before(func(r *http.Request) int {
		if r.Method != http.MethodPut {
			return 0
		}
		bucket.Store(strings.TrimPrefix(r.URL.Path, "/"+storagetest.Name+"/"), "synthetic")
		return -1
	})
	ready, said := checked(t, context.Background(), serviceOf(bucket))
	if ready || len(said) != 1 || said[StepWrite].Level != Failed || bucket.Requests(http.MethodPut) == 0 {
		t.Fatalf("ready %v: %+v", ready, said)
	}
	if files := bucket.Files(); len(files) != 0 {
		t.Errorf("left behind: %v", files)
	}
}

// The time to remove the files begins with their removal: a slow service must
// not use it up before.
func TestCheckRemovesItsFilesAfterSlowSteps(t *testing.T) {
	before := removalTime
	removalTime = time.Second
	t.Cleanup(func() { removalTime = before })
	bucket := (&storagetest.Bucket{Expires: oneDay}).Start(t)
	bucket.Before(func(r *http.Request) int {
		if r.URL.Query().Has("list-type") && r.URL.Query().Has("X-Amz-Signature") {
			time.Sleep(removalTime + 200*time.Millisecond)
		}
		return 0
	})
	if ready, said := checked(t, context.Background(), serviceOf(bucket)); !ready || len(bucket.Files()) != 0 {
		t.Errorf("ready %v, %d files are left: %+v", ready, len(bucket.Files()), said[StepDelete])
	}
}
