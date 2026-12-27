package storage

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
)

var (
	// ErrTooLarge marks bodies beyond the caller bound: the transport
	// refuses instead of buffering unbounded memory.
	ErrTooLarge = errors.New("storage: body exceeds bound")
	// ErrVersioned marks a bucket that keeps the bytes of a deleted object as
	// an older version: nothing there is ever erased.
	ErrVersioned = errors.New("storage: the bucket keeps older versions of deleted objects")
	// ErrNoBucket marks a 404 for the whole bucket, which says nothing about a
	// file: the settings are wrong, or the bucket is gone.
	ErrNoBucket = errors.New("storage: the bucket does not exist")
	// errTransport hides the cause, which would repeat the signed URL.
	errTransport = errors.New("storage: transport unavailable")
)

// StatusError reports a non-2xx object response with a truncated body
// hint field retained for compatibility. Remote error bodies are not retained.
type StatusError struct {
	Status int
	Hint   string
}

func (e *StatusError) Error() string {
	return fmt.Sprintf("storage: unexpected status %d", e.Status)
}

// Get downloads one object with a hard byte bound: at most limit bytes
// are buffered, and anything beyond fails instead of truncating
// silently, so oversize objects can never shrink into verified bytes.
func Get(ctx context.Context, client *http.Client, rawURL string, limit int64) ([]byte, error) {
	raw, _, err := fetch(ctx, client, rawURL, limit)
	return raw, err
}

func fetch(ctx context.Context, client *http.Client, rawURL string, limit int64) ([]byte, http.Header, error) {
	if limit < 1 {
		return nil, nil, ErrTooLarge
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, rawURL, nil)
	if err != nil {
		return nil, nil, err
	}
	resp, err := privateClient(client).Do(req)
	if err != nil {
		return nil, nil, errTransport
	}
	defer resp.Body.Close()
	if resp.StatusCode/100 != 2 {
		return nil, nil, statusError(resp)
	}
	raw, err := io.ReadAll(io.LimitReader(resp.Body, limit+1))
	if err != nil {
		return nil, nil, fmt.Errorf("%w: %w", errTransport, err)
	}
	if int64(len(raw)) > limit {
		return nil, nil, ErrTooLarge
	}
	return raw, resp.Header, nil
}

// Open streams length bytes from start of an object of size bytes, without
// holding them in memory. An answer of any other length is refused, so that a
// caller can announce it before the first byte arrives.
func Open(ctx context.Context, client *http.Client, rawURL string, start, length, size int64) (io.ReadCloser, error) {
	if start < 0 || length < 1 || length > size-start {
		return nil, ErrTooLarge
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, rawURL, nil)
	if err != nil {
		return nil, err
	}
	// A compressed answer would not say its length.
	req.Header.Set("Accept-Encoding", "identity")
	want := http.StatusOK
	if length != size {
		req.Header.Set("Range", fmt.Sprintf("bytes=%d-%d", start, start+length-1))
		want = http.StatusPartialContent
	}
	resp, err := privateClient(client).Do(req)
	if err != nil {
		return nil, errTransport
	}
	if resp.StatusCode == want && resp.ContentLength == length {
		return resp.Body, nil
	}
	defer resp.Body.Close()
	if resp.StatusCode/100 != 2 {
		return nil, statusError(resp)
	}
	return nil, errors.New("storage: unexpected object length")
}

// Put uploads one object with the exact content type the presigned URL
// covers. A signature mismatch fails server-side; anything else surfaces
// as a status error for retry decisions upstream.
func Put(ctx context.Context, client *http.Client, rawURL, contentType string, body []byte) error {
	resp, err := sendRepeatable(ctx, client, http.MethodPut, rawURL, http.Header{"Content-Type": {contentType}}, body)
	if err != nil {
		return err
	}
	if resp.StatusCode/100 != 2 {
		return statusError(resp)
	}
	return nil
}

// Delete removes one object by presigned URL. A missing key succeeds:
// idempotent deletion converges repeated sweeps, and the store marker is
// the source of truth, not the transport response. A missing bucket fails.
func Delete(ctx context.Context, client *http.Client, rawURL string) error {
	resp, err := sendRepeatable(ctx, client, http.MethodDelete, rawURL, http.Header{}, nil)
	if err != nil {
		return err
	}
	if resp.StatusCode/100 != 2 {
		if err := statusError(resp); !absent(err) {
			return err
		}
	}
	return versionKept(resp)
}

// sendRepeatable sends a PUT or a DELETE whose repetition does no harm and
// returns the answer with the start of its body already read. Go never replays one on its
// own, so a pooled keep-alive connection the provider just closed fails it.
//
// Two layers repeat it. The empty Idempotency-Key tells net/http that this
// request may be replayed, so the transport itself moves past every stale
// pooled connection until it reaches a live or a fresh one; a provider
// closes idle connections by age, so several go stale together. An empty
// value is never written on the wire. The loop below then sends the
// request once more after any other transport failure.
func sendRepeatable(ctx context.Context, client *http.Client, method, rawURL string, header http.Header, body []byte) (*http.Response, error) {
	header["Idempotency-Key"] = []string{}
	for attempt := 0; ; attempt++ {
		// A bytes.Reader fixes the length, which avoids chunked encoding: strict
		// S3 implementations do not take it with an unsigned payload.
		req, err := http.NewRequestWithContext(ctx, method, rawURL, bytes.NewReader(body))
		if err != nil {
			return nil, ErrBadEndpoint
		}
		req.Header = header
		resp, err := privateClient(client).Do(req)
		if err != nil {
			if attempt == 1 || ctx.Err() != nil {
				return nil, errTransport
			}
			continue
		}
		start, _ := io.ReadAll(io.LimitReader(resp.Body, 32<<10))
		_ = resp.Body.Close()
		resp.Body = io.NopCloser(bytes.NewReader(start))
		return resp, nil
	}
}

// versionKept reads the mark that a bucket with versioning puts on the answer
// to a deletion, and on "not found" afterwards.
func versionKept(resp *http.Response) error {
	if resp.Header.Get("X-Amz-Delete-Marker") == "true" {
		return ErrVersioned
	}
	return nil
}

// statusError keeps nothing of the body. It only looks there for what a 404 is
// about; the answer to a HEAD has no body and cannot say it.
func statusError(resp *http.Response) error {
	if resp.StatusCode == http.StatusNotFound {
		start, _ := io.ReadAll(io.LimitReader(resp.Body, 4<<10))
		if bytes.Contains(start, []byte("<Code>NoSuchBucket</Code>")) {
			return ErrNoBucket
		}
	}
	return &StatusError{Status: resp.StatusCode}
}

// Object storage is a fixed configured origin. Never follow redirects to
// another service or expose credential-bearing URL errors to job logs.
func privateClient(client *http.Client) *http.Client {
	if client == nil {
		client = http.DefaultClient
	}
	clone := *client
	clone.CheckRedirect = func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }
	if route := internalRoute.Load(); route != nil {
		clone.Transport = &internalTransport{route: route, base: clone.Transport}
	}
	return &clone
}

// Exists distinguishes confirmed absence from provider/access/transport failure.
// AWS answers 403 for an absent object when the key may not list the bucket, so
// 403 proves nothing and stays a failure.
// Redirects are refused and HEAD transfers no object body.
func Exists(ctx context.Context, client *http.Client, rawURL string) (bool, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodHead, rawURL, nil)
	if err != nil {
		return false, err
	}
	resp, err := privateClient(client).Do(req)
	if err != nil {
		return false, errTransport
	}
	defer resp.Body.Close()
	if resp.StatusCode == http.StatusNotFound {
		return false, versionKept(resp)
	}
	if resp.StatusCode == http.StatusOK {
		return true, nil
	}
	return false, statusError(resp)
}

// DeleteConfirmed requires a distinct authenticated absence observation. A
// successful DELETE alone is not a byte-erasure receipt.
func DeleteConfirmed(ctx context.Context, client *http.Client, in PresignInput, cred Credentials) error {
	del, err := PresignDELETE(in, cred)
	if err != nil {
		return err
	}
	if err := Delete(ctx, client, del.URL); err != nil {
		return err
	}
	head, err := PresignHEAD(in, cred)
	if err != nil {
		return err
	}
	present, err := Exists(ctx, client, head.URL)
	if err != nil {
		return err
	}
	if present {
		return errors.New("storage: deleted copy still present")
	}
	return nil
}
