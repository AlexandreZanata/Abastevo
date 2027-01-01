package storage

import (
	"context"
	"errors"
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

// FiscalPrefix holds the archived fiscal documents of companies. No rule of the
// bucket erases them and the product has no command that does (B-BR-FIS-251).
const FiscalPrefix = "fiscal/"

var ErrServerNamespace = errors.New("storage: server transfers are limited to organization originals, station documents, helpdesk files and fiscal documents")

// PresignServerPUT reuses the SigV4 core for a server-only transfer. Unlike
// community client intake, the caller owns type/size inspection inside
// ServerPrefix, FiscalPrefix, ClaimPrefix or the helpdesk prefixes.
// The URL stays internal. MaxBytes is enforced by the caller, not by presigning.
func PresignServerPUT(in PresignInput, cred Credentials) (PresignedPUT, error) {
	if in.Namespace != ClaimPrefix && in.Namespace != HelpdeskPartPrefix && in.Namespace != HelpdeskPrefix &&
		(!strings.HasPrefix(in.Namespace, ServerPrefix) || len(in.Namespace) == len(ServerPrefix)) &&
		(!strings.HasPrefix(in.Namespace, FiscalPrefix) || len(in.Namespace) == len(FiscalPrefix)) {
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
	// The conditional create is safe to repeat: if an earlier attempt was
	// stored, the repetition answers 412 and the caller's authenticated read
	// still verifies the identity.
	response, err := sendRepeatable(ctx, client, http.MethodPut, rawURL,
		http.Header{"Content-Type": {contentType}, "If-None-Match": {"*"}}, body)
	if errors.Is(err, errTransport) {
		return false, &StatusError{Status: http.StatusServiceUnavailable}
	}
	if err != nil {
		return false, err
	}
	if response.StatusCode == http.StatusPreconditionFailed {
		return false, nil
	}
	if response.StatusCode/100 != 2 {
		return false, statusError(response)
	}
	return true, nil
}
