package storage

import (
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

var verifyCredentials = Credentials{AccessKeyID: "synthetic-key", SecretAccessKey: "synthetic-secret"}

func signedRequest(t testing.TB, region string, now time.Time) *http.Request {
	t.Helper()
	out, err := PresignPUT(PresignInput{Endpoint: "https://photos.example.invalid", Bucket: "private-photos", Key: "q/a b+c~d", Namespace: "q/",
		ContentType: "image/jpeg", MaxBytes: 1, TTL: time.Minute, Region: region, Now: now}, verifyCredentials)
	if err != nil {
		t.Fatal(err)
	}
	r := httptest.NewRequest(http.MethodPut, out.URL, nil)
	r.Header.Set("Content-Type", "image/jpeg")
	return r
}

func TestVerifyPresignedAcceptsEveryMintedRegionUntilExpiry(t *testing.T) {
	now := time.Date(2026, 12, 31, 23, 59, 30, 0, time.UTC)
	for _, region := range []string{"", "auto", "us-east-1"} {
		r := signedRequest(t, region, now)
		for _, at := range []time.Time{now.Add(-time.Minute), now, now.Add(time.Minute)} {
			if err := VerifyPresigned(r, "private-photos", verifyCredentials, at); err != nil {
				t.Errorf("region %q at %s: %v", region, at, err)
			}
		}
		if err := VerifyPresigned(r, "private-photos", verifyCredentials, now.Add(time.Minute+time.Second)); !errors.Is(err, ErrBadSignature) {
			t.Errorf("region %q: expired request accepted", region)
		}
	}
}

func TestVerifyPresignedNeedsTheConfiguredKey(t *testing.T) {
	now := time.Now()
	for name, cred := range map[string]Credentials{
		"other secret":     {AccessKeyID: verifyCredentials.AccessKeyID, SecretAccessKey: "other"},
		"other identifier": {AccessKeyID: "other", SecretAccessKey: verifyCredentials.SecretAccessKey},
	} {
		if err := VerifyPresigned(signedRequest(t, "auto", now), "private-photos", cred, now); !errors.Is(err, ErrBadSignature) {
			t.Error(name, "accepted:", err)
		}
	}
	// A deployment without keys refuses everybody instead of comparing with
	// the signature of an empty secret.
	if err := VerifyPresigned(signedRequest(t, "auto", now), "private-photos", Credentials{}, now); !errors.Is(err, ErrBadCredentials) {
		t.Error("empty credentials accepted:", err)
	}
	if err := VerifyPresigned(signedRequest(t, "auto", now), "other-bucket", verifyCredentials, now); !errors.Is(err, ErrBadSignature) {
		t.Error("another bucket accepted:", err)
	}
}

func TestVerifyPresignedNeverExplainsARefusal(t *testing.T) {
	r := signedRequest(t, "auto", time.Now())
	r.URL.RawQuery += "x"
	err := VerifyPresigned(r, "private-photos", verifyCredentials, time.Now())
	if err == nil || strings.Contains(err.Error(), verifyCredentials.AccessKeyID) || strings.Contains(err.Error(), "q/a") {
		t.Fatal("refusal leaks the request:", err)
	}
}

func BenchmarkVerifyPresigned(b *testing.B) {
	now := time.Now()
	r := signedRequest(b, "auto", now)
	for b.Loop() {
		if err := VerifyPresigned(r, "private-photos", verifyCredentials, now); err != nil {
			b.Fatal(err)
		}
	}
}
