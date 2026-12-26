package storage

import (
	"context"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/evidence/adapters/storage/storagetest"
)

func TestGetEnforcesBound(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet {
			http.Error(w, "method", http.StatusMethodNotAllowed)
			return
		}
		_, _ = w.Write([]byte("0123456789"))
	}))
	defer srv.Close()
	got, err := Get(context.Background(), srv.Client(), srv.URL, 10)
	if err != nil || string(got) != "0123456789" {
		t.Fatalf("get = %q, %v", got, err)
	}
	// One byte past the bound fails instead of truncating silently, so an
	// oversize object can never shrink into verified bytes.
	if _, err := Get(context.Background(), srv.Client(), srv.URL, 9); !errors.Is(err, ErrTooLarge) {
		t.Errorf("overflow = %v, want too-large", err)
	}
	if _, err := Get(context.Background(), srv.Client(), srv.URL, 0); !errors.Is(err, ErrTooLarge) {
		t.Errorf("zero bound = %v, want too-large", err)
	}
}

func TestOpenStreamsExactlyWhatWasAsked(t *testing.T) {
	const content = "0123456789"
	whole := false
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if whole {
			r.Header.Del("Range")
		}
		http.ServeContent(w, r, "", time.Time{}, strings.NewReader(content))
	}))
	defer srv.Close()
	read := func(start, length, size int64) (string, error) {
		body, err := Open(context.Background(), srv.Client(), srv.URL, start, length, size)
		if err != nil {
			return "", err
		}
		defer body.Close()
		got, err := io.ReadAll(body)
		return string(got), err
	}
	for _, asked := range [][2]int64{{0, 10}, {0, 1}, {4, 3}, {9, 1}} {
		got, err := read(asked[0], asked[1], 10)
		if err != nil || got != content[asked[0]:asked[0]+asked[1]] {
			t.Errorf("%v: %q, %v", asked, got, err)
		}
	}
	for _, outside := range [][3]int64{{-1, 1, 10}, {0, 0, 10}, {10, 1, 10}, {5, 6, 10}, {1, 1<<63 - 1, 10}} {
		if _, err := read(outside[0], outside[1], outside[2]); !errors.Is(err, ErrTooLarge) {
			t.Errorf("%v: %v", outside, err)
		}
	}
	// An object of another size, or a storage that ignores the range, is
	// refused before a byte is passed on.
	for name, asked := range map[string][3]int64{"longer than recorded": {0, 8, 8}, "shorter than recorded": {0, 12, 12}} {
		if got, err := read(asked[0], asked[1], asked[2]); err == nil {
			t.Errorf("%s: %q", name, got)
		}
	}
	whole = true
	if got, err := read(4, 3, 10); err == nil {
		t.Errorf("a whole object for a range: %q", got)
	}
	missing := httptest.NewServer(http.NotFoundHandler())
	defer missing.Close()
	_, err := Open(context.Background(), missing.Client(), missing.URL, 0, 1, 1)
	var status *StatusError
	if !errors.As(err, &status) || status.Status != http.StatusNotFound {
		t.Errorf("absent object: %v", err)
	}
}

func TestTransferMapsStatusErrors(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Error(w, "AccessDenied", http.StatusForbidden)
	}))
	defer srv.Close()
	if _, err := Get(context.Background(), srv.Client(), srv.URL, 64); err == nil {
		t.Error("forbidden GET accepted")
	} else {
		var status *StatusError
		if !errors.As(err, &status) || status.Status != http.StatusForbidden {
			t.Errorf("GET error = %v", err)
		}
	}
	if err := Put(context.Background(), srv.Client(), srv.URL, "image/jpeg", []byte("x")); err == nil {
		t.Error("forbidden PUT accepted")
	} else {
		var status *StatusError
		if !errors.As(err, &status) || status.Status != http.StatusForbidden {
			t.Errorf("PUT error = %v", err)
		}
	}
}

func TestDeleteIsIdempotent(t *testing.T) {
	calls := 0
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls++
		if r.Method != http.MethodDelete {
			http.Error(w, "method", http.StatusMethodNotAllowed)
			return
		}
		if calls == 1 {
			w.WriteHeader(http.StatusOK)
			return
		}
		http.Error(w, "NoSuchKey", http.StatusNotFound)
	}))
	defer srv.Close()
	if err := Delete(context.Background(), srv.Client(), srv.URL); err != nil {
		t.Fatalf("delete = %v", err)
	}
	// Already gone converges: repeated sweeps never fail on absence.
	if err := Delete(context.Background(), srv.Client(), srv.URL); err != nil {
		t.Errorf("repeat delete = %v", err)
	}
}

func TestPutSendsExactContentType(t *testing.T) {
	var gotType string
	var gotLength int64
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotType = r.Header.Get("Content-Type")
		raw, _ := io.ReadAll(r.Body)
		gotLength = int64(len(raw))
		w.WriteHeader(http.StatusOK)
	}))
	defer srv.Close()
	body := []byte(strings.Repeat("j", 1024))
	if err := Put(context.Background(), srv.Client(), srv.URL, "image/jpeg", body); err != nil {
		t.Fatalf("put = %v", err)
	}
	if gotType != "image/jpeg" || gotLength != int64(len(body)) {
		t.Errorf("sent %q %d", gotType, gotLength)
	}
}

func TestDeleteConfirmedRequiresPrivateAbsence(t *testing.T) {
	for _, status := range []int{http.StatusNotFound, http.StatusOK, http.StatusForbidden, http.StatusInternalServerError, http.StatusTemporaryRedirect} {
		t.Run(http.StatusText(status), func(t *testing.T) {
			methods := []string{}
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				methods = append(methods, r.Method)
				if r.Method == http.MethodDelete {
					w.WriteHeader(http.StatusNoContent)
					return
				}
				w.WriteHeader(status)
			}))
			defer server.Close()
			in := PresignInput{Endpoint: server.URL, Bucket: "synthetic-private", Key: "f/test", Namespace: "f/", TTL: DefaultURLTTL}
			err := DeleteConfirmed(context.Background(), server.Client(), in, Credentials{AccessKeyID: "fixture", SecretAccessKey: "synthetic-only"})
			if (err == nil) != (status == http.StatusNotFound) || len(methods) != 2 || methods[0] != http.MethodDelete || methods[1] != http.MethodHead {
				t.Fatal(methods, err)
			}
		})
	}
}

func TestDeletionThatLeavesAnOlderVersionIsAFailure(t *testing.T) {
	// A bucket with versioning answers a deletion with a marker and then says
	// that the file is absent, while its bytes stay stored.
	for name, markers := range map[string][2]bool{"marker on both": {true, true}, "marker on DELETE": {true, false}, "marker on HEAD": {false, true}} {
		t.Run(name, func(t *testing.T) {
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				status, marked := http.StatusNoContent, markers[0]
				if r.Method == http.MethodHead {
					status, marked = http.StatusNotFound, markers[1]
				}
				if marked {
					w.Header().Set("x-amz-delete-marker", "true")
				}
				w.WriteHeader(status)
			}))
			defer server.Close()
			in := PresignInput{Endpoint: server.URL, Bucket: "synthetic-private", Key: "f/test", Namespace: "f/", TTL: DefaultURLTTL}
			err := DeleteConfirmed(context.Background(), server.Client(), in, Credentials{AccessKeyID: "fixture", SecretAccessKey: "synthetic-only"})
			if !errors.Is(err, ErrVersioned) {
				t.Fatalf("a file that is still stored counts as deleted: %v", err)
			}
		})
	}
}

// S3 answers 404 for a missing file and for a missing bucket. With a wrong name
// in the settings every deletion would count, while the files stay where they are.
func TestAMissingBucketIsNotAMissingFile(t *testing.T) {
	bucket, ctx := (&storagetest.Bucket{}).Start(t), context.Background()
	in := PresignInput{Endpoint: bucket.URL, Bucket: storagetest.Name, Key: "driver-photos/someone.jpg", Namespace: DriverPhotoPrefix, Region: storagetest.Region}
	cred := Credentials{AccessKeyID: storagetest.AccessKey, SecretAccessKey: storagetest.SecretKey}
	if err := DeleteConfirmed(ctx, nil, in, cred); err != nil {
		t.Fatalf("a missing file: %v", err)
	}
	in.Bucket = "mistyped-photos"
	if err := DeleteConfirmed(ctx, nil, in, cred); !errors.Is(err, ErrNoBucket) {
		t.Errorf("a deletion in a bucket that does not exist: %v", err)
	}
	address, err := PresignGET(in, cred)
	if err != nil {
		t.Fatal(err)
	}
	// Callers read a 404 as "this file is gone" and give up on it.
	if _, err = Get(ctx, nil, address.URL, 64); !errors.Is(err, ErrNoBucket) || absent(err) {
		t.Errorf("a read in a bucket that does not exist: %v", err)
	}
	if _, err = Open(ctx, nil, address.URL, 0, 1, 1); !errors.Is(err, ErrNoBucket) {
		t.Errorf("a stream from a bucket that does not exist: %v", err)
	}
}
