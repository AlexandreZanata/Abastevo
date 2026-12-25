package storage

import (
	"bytes"
	"context"
	"errors"
	"io"
	"mime"
	"net/http"
	"strings"
)

// ServerPrefix scopes server-only transfers to organization originals, so
// community quarantine and sanitized finals keep their own write paths.
const ServerPrefix = "org/"

// ClaimPrefix holds the private documents of station representation requests.
const ClaimPrefix = "claims/"

// Helpdesk attachments (ADR-035): unprocessed parts, which expire after a day,
// and processed files, which only the module removes.
const (
	HelpdeskPartPrefix = "helpdesk-q/"
	HelpdeskPrefix     = "helpdesk/"
)

var ErrServerNamespace = errors.New("storage: server transfers are limited to organization originals, station documents and helpdesk files")

// PresignServerPUT reuses the SigV4 core for a server-only transfer. Unlike
// community client intake, the caller owns type/size inspection inside
// ServerPrefix, ClaimPrefix or the helpdesk prefixes.
// The URL stays internal. MaxBytes is enforced by the caller, not by presigning.
func PresignServerPUT(in PresignInput, cred Credentials) (PresignedPUT, error) {
	if in.Namespace != ClaimPrefix && in.Namespace != HelpdeskPartPrefix && in.Namespace != HelpdeskPrefix &&
		(!strings.HasPrefix(in.Namespace, ServerPrefix) || len(in.Namespace) == len(ServerPrefix)) {
		return PresignedPUT{}, ErrServerNamespace
	}
	mediaType, params, err := mime.ParseMediaType(in.ContentType)
	if err != nil || mediaType != in.ContentType || len(params) != 0 || len(mediaType) > 128 {
		return PresignedPUT{}, ErrBadContentType
	}
	if in.MaxBytes < 1 {
		return PresignedPUT{}, ErrBadSize
	}
	raw, expires, err := presign(httpMethodPut, in, cred)
	if err != nil {
		return PresignedPUT{}, err
	}
	return PresignedPUT{URL: raw, RequiredHeaders: map[string]string{"Content-Type": in.ContentType}, ExpiresAt: expires, MaxBytes: in.MaxBytes}, nil
}

// PutIfAbsent never replaces a stored object. Existing state is not proof of
// matching content: the caller must retrieve and verify that private snapshot.
func PutIfAbsent(ctx context.Context, client *http.Client, rawURL, contentType string, body []byte) (bool, error) {
	// Go never replays a PUT on its own, so a pooled keep-alive connection the
	// provider just closed fails the request. The conditional create is safe
	// to replay: if an earlier attempt was stored, the replay answers 412 and
	// the caller's authenticated read still verifies the identity.
	//
	// Two layers use that. The empty Idempotency-Key tells net/http that this
	// request may be replayed, so the transport itself moves past every stale
	// pooled connection until it reaches a live or a fresh one; a provider
	// closes idle connections by age, so several go stale together. An empty
	// value is never written on the wire. The loop below then sends the
	// request once more after any other transport failure.
	var response *http.Response
	for attempt := 0; attempt < 2; attempt++ {
		req, err := http.NewRequestWithContext(ctx, http.MethodPut, rawURL, bytes.NewReader(body))
		if err != nil {
			return false, ErrBadEndpoint
		}
		req.Header.Set("Content-Type", contentType)
		req.Header.Set("If-None-Match", "*")
		req.Header["Idempotency-Key"] = []string{}
		req.ContentLength = int64(len(body))
		response, err = privateClient(client).Do(req)
		if err == nil {
			break
		}
		if attempt == 1 || ctx.Err() != nil {
			return false, &StatusError{Status: http.StatusServiceUnavailable}
		}
	}
	defer response.Body.Close()
	_, _ = io.Copy(io.Discard, io.LimitReader(response.Body, 32<<10))
	if response.StatusCode == http.StatusPreconditionFailed {
		return false, nil
	}
	if response.StatusCode/100 != 2 {
		return false, statusError(response)
	}
	return true, nil
}
