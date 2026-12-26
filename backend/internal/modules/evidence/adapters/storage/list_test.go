package storage

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/xml"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

func fakeService(endpoint string) Service {
	return Service{Endpoint: endpoint, Bucket: "private-photos", Region: "example-region-1", Credentials: verifyCredentials}
}

// listSignature recomputes the signature of a request on the bucket straight
// from the received URL, as the service does.
func listSignature(r *http.Request, region string) string {
	date := r.URL.Query().Get("X-Amz-Date")
	canonical := r.Method + "\n" + r.URL.EscapedPath() + "\n" + canonicalQuerySpec(r.URL) + "\nhost:" + r.Host + "\n\nhost\nUNSIGNED-PAYLOAD"
	toSign := "AWS4-HMAC-SHA256\n" + date + "\n" + date[:8] + "/" + region + "/s3/aws4_request\n" + sha256Hex(canonical)
	return specKey(verifyCredentials.SecretAccessKey, date[:8], region, toSign)
}

func TestListFollowsEveryPageWithSignedRequests(t *testing.T) {
	// A continuation token has the characters that a signature gets wrong.
	pages := map[string]string{
		"":           `<IsTruncated>true</IsTruncated><NextContinuationToken>1/a+b=&amp;c d</NextContinuationToken><Contents><Key>driver-photos/one.jpg</Key><Size>10</Size><ETag>"e1"</ETag></Contents>`,
		"1/a+b=&c d": `<IsTruncated>true</IsTruncated><NextContinuationToken>2</NextContinuationToken>`,
		"2":          `<IsTruncated>false</IsTruncated><Contents><Key>driver-photos/a&amp;b.jpg</Key><Size>20</Size></Contents>`,
	}
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		q := r.URL.Query()
		if r.Method != http.MethodGet || r.URL.EscapedPath() != "/private-photos" || q.Get("list-type") != "2" || q.Get("prefix") != "driver-photos/" {
			t.Errorf("asked %s %s", r.Method, r.URL)
		}
		if q.Get("X-Amz-Signature") != listSignature(r, "example-region-1") {
			w.WriteHeader(http.StatusForbidden)
			return
		}
		page, ok := pages[q.Get("continuation-token")]
		if !ok {
			t.Errorf("unknown token %q", q.Get("continuation-token"))
		}
		_, _ = fmt.Fprint(w, xml.Header+`<ListBucketResult xmlns="http://s3.amazonaws.com/doc/2006-03-01/">`+page+`</ListBucketResult>`)
	}))
	defer server.Close()
	got, err := fakeService(server.URL).List(context.Background(), "driver-photos/")
	if err != nil {
		t.Fatal(err)
	}
	want := []Object{{Key: "driver-photos/one.jpg", Size: 10, ETag: `"e1"`}, {Key: "driver-photos/a&b.jpg", Size: 20}}
	if fmt.Sprint(got) != fmt.Sprint(want) {
		t.Errorf("list = %v", got)
	}
}

func TestListRefusesWhatItCannotTrust(t *testing.T) {
	endless := `<IsTruncated>true</IsTruncated><NextContinuationToken>same</NextContinuationToken>`
	for name, answer := range map[string]struct {
		status int
		body   string
	}{
		"the same page for ever":       {200, `<ListBucketResult>` + endless + `</ListBucketResult>`},
		"more pages without a way":     {200, `<ListBucketResult><IsTruncated>true</IsTruncated></ListBucketResult>`},
		"a page of something else":     {200, `<html><body>sign in</body></html>`},
		"half a page":                  {200, `<ListBucketResult><Contents><Key>q/a`},
		"a key outside of the prefix":  {200, `<ListBucketResult><Contents><Key>other/a</Key></Contents></ListBucketResult>`},
		"a page without an end":        {200, `<ListBucketResult>` + strings.Repeat(" ", maxListPage) + `</ListBucketResult>`},
		"an address of another region": {301, ""},
		"no permission":                {403, "<Error><Code>AccessDenied</Code></Error>"},
	} {
		t.Run(name, func(t *testing.T) {
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				w.Header().Set("Location", "/elsewhere")
				w.WriteHeader(answer.status)
				_, _ = w.Write([]byte(answer.body))
			}))
			defer server.Close()
			got, err := fakeService(server.URL).List(context.Background(), "q/")
			var status *StatusError
			if err == nil || got != nil || answer.status != 200 && (!errors.As(err, &status) || status.Status != answer.status) {
				t.Errorf("%v, %v", got, err)
			}
		})
	}
	bad := fakeService("https://service.example.invalid")
	bad.Bucket = "UPPER"
	if _, err := bad.List(context.Background(), ""); !errors.Is(err, ErrBadBucket) {
		t.Errorf("bucket: %v", err)
	}
}

// The relay of the API lets strangers send signed requests for one object. A
// listing is not one of them, whoever signed it.
func TestTheRelayNeverPassesAListing(t *testing.T) {
	raw, err := fakeService("https://photos.example.invalid").sign(http.MethodGet, "", "", map[string]string{"list-type": "2"})
	if err != nil {
		t.Fatal(err)
	}
	for _, target := range []string{raw, strings.Replace(raw, "/private-photos?", "/private-photos/?", 1)} {
		if err := VerifyPresigned(httptest.NewRequest(http.MethodGet, target, nil), "private-photos", verifyCredentials, time.Now()); err == nil {
			t.Error("the relay accepts a listing")
		}
	}
}

func sha256Hex(text string) string {
	sum := sha256.Sum256([]byte(text))
	return hex.EncodeToString(sum[:])
}
