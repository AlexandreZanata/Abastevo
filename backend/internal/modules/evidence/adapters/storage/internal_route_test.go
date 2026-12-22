package storage

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"testing"
	"time"
)

type recordedRequest struct{ method, host, uri, body string }

func recordingStorage(t *testing.T) (*httptest.Server, *[]recordedRequest) {
	t.Helper()
	var seen []recordedRequest
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		seen = append(seen, recordedRequest{r.Method, r.Host, r.URL.RequestURI(), string(body)})
		if r.Method == http.MethodHead {
			w.WriteHeader(http.StatusNotFound)
			return
		}
		_, _ = w.Write([]byte("stored"))
	}))
	t.Cleanup(server.Close)
	return server, &seen
}

func routeInternally(t *testing.T, public, internal string) {
	t.Helper()
	if err := UseInternalEndpoint(public, internal); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = UseInternalEndpoint("", "") })
}

// exchange runs every server-side operation as its callers do, with the shared
// default client and with a client of their own.
func exchange(t *testing.T, endpoint string) {
	t.Helper()
	ctx := context.Background()
	in := PresignInput{Endpoint: endpoint, Bucket: "private-photos", Key: "q/synthetic object", Namespace: "q/",
		ContentType: "image/jpeg", MaxBytes: 16, TTL: time.Minute, Region: "auto", Now: time.Now()}
	for _, client := range []*http.Client{nil, {Timeout: 5 * time.Second}} {
		put, err := PresignPUT(in, verifyCredentials)
		if err != nil {
			t.Fatal(err)
		}
		if err := Put(ctx, client, put.URL, "image/jpeg", []byte("photo")); err != nil {
			t.Fatal(err)
		}
		if _, err := PutIfAbsent(ctx, client, put.URL, "image/jpeg", []byte("photo")); err != nil {
			t.Fatal(err)
		}
		get, err := PresignGET(in, verifyCredentials)
		if err != nil {
			t.Fatal(err)
		}
		if body, err := Get(ctx, client, get.URL, 16); err != nil || string(body) != "stored" {
			t.Fatal(string(body), err)
		}
		if err := DeleteConfirmed(ctx, client, in, verifyCredentials); err != nil {
			t.Fatal(err)
		}
	}
}

func TestInternalEndpointCarriesEveryServerOperation(t *testing.T) {
	public, publicSeen := recordingStorage(t)
	service, serviceSeen := recordingStorage(t)
	routeInternally(t, public.URL, service.URL)
	exchange(t, public.URL)
	if len(*publicSeen) != 0 {
		t.Fatalf("%d server-side operations left through the public host", len(*publicSeen))
	}
	if len(*serviceSeen) != 10 {
		t.Fatalf("the service received %d operations, want 10", len(*serviceSeen))
	}
	host, _ := url.Parse(public.URL)
	for _, r := range *serviceSeen {
		if r.host != host.Host {
			t.Errorf("%s: host %s, but the signature covers %s", r.method, r.host, host.Host)
		}
		if r.method == http.MethodPut && r.body != "photo" {
			t.Errorf("body changed: %q", r.body)
		}
		// The storage server still judges the original signature.
		check := httptest.NewRequest(r.method, r.uri, nil)
		check.Host = r.host
		check.Header.Set("Content-Type", "image/jpeg")
		if err := VerifyPresigned(check, "private-photos", verifyCredentials, time.Now()); err != nil {
			t.Errorf("%s: signature no longer valid: %v", r.method, err)
		}
	}
}

func TestInternalEndpointIsOffByDefaultAndTouchesNoOtherHost(t *testing.T) {
	public, publicSeen := recordingStorage(t)
	service, serviceSeen := recordingStorage(t)
	exchange(t, public.URL)
	if len(*publicSeen) != 10 {
		t.Fatalf("default: %d of 10 operations used the configured endpoint", len(*publicSeen))
	}
	other, otherSeen := recordingStorage(t)
	routeInternally(t, public.URL, service.URL)
	exchange(t, other.URL)
	if len(*otherSeen) != 10 || len(*serviceSeen) != 0 {
		t.Fatalf("another endpoint was rerouted: %d and %d", len(*otherSeen), len(*serviceSeen))
	}
}

func TestInternalEndpointStillRefusesRedirects(t *testing.T) {
	public, publicSeen := recordingStorage(t)
	service := httptest.NewServer(http.RedirectHandler(public.URL, http.StatusTemporaryRedirect))
	t.Cleanup(service.Close)
	routeInternally(t, public.URL, service.URL)
	if _, err := Get(context.Background(), nil, public.URL+"/private-photos/q/x", 16); err == nil || len(*publicSeen) != 0 {
		t.Fatal("followed a redirect from the storage service", err)
	}
}
