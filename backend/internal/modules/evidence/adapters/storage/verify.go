package storage

import (
	"crypto/hmac"
	"errors"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"
)

// ErrBadSignature carries no detail: the caller answers a stranger.
var ErrBadSignature = errors.New("storage: request signature refused")

const (
	// Bounds of the S3 protocol, not of this package's own URLs.
	maxPresignExpiry = 7 * 24 * time.Hour
	maxClockSkew     = 15 * time.Minute
)

// presignedParameters are the only query names of a presigned request.
var presignedParameters = [...]string{
	"X-Amz-Algorithm", "X-Amz-Credential", "X-Amz-Date",
	"X-Amz-Expires", "X-Amz-SignedHeaders", "X-Amz-Signature",
}

// VerifyPresigned accepts only a request for one object of the bucket that is
// signed in its query with cred, unchanged and unexpired. It recomputes the
// signature with the presign core, so the storage server never has to be the
// first to judge a stranger's request. Header signatures and every X-Amz-*
// header are refused: no caller of this package sends them, and they select
// other payload and authentication modes in the storage server.
func VerifyPresigned(r *http.Request, bucket string, cred Credentials, now time.Time) error {
	if strings.TrimSpace(cred.AccessKeyID) == "" || cred.SecretAccessKey == "" {
		return ErrBadCredentials
	}
	key, ok := strings.CutPrefix(r.URL.Path, "/"+bucket+"/")
	if !ok || key == "" {
		return ErrBadSignature
	}
	for name := range r.Header {
		if name = strings.ToLower(name); name == "authorization" || strings.HasPrefix(name, "x-amz-") {
			return ErrBadSignature
		}
	}
	query, err := url.ParseQuery(r.URL.RawQuery)
	if err != nil || len(query) != len(presignedParameters) {
		return ErrBadSignature
	}
	signed := make(map[string]string, len(presignedParameters))
	for _, name := range presignedParameters {
		if len(query[name]) != 1 {
			return ErrBadSignature
		}
		signed[name] = query[name][0]
	}
	signature := signed["X-Amz-Signature"]
	delete(signed, "X-Amz-Signature")

	amzDate := signed["X-Amz-Date"]
	signedAt, err := time.Parse(amzDateLayout, amzDate)
	if err != nil || signed["X-Amz-Algorithm"] != signingAlgorithm {
		return ErrBadSignature
	}
	seconds, err := strconv.ParseUint(signed["X-Amz-Expires"], 10, 32)
	lifetime := time.Duration(seconds) * time.Second
	if err != nil || lifetime == 0 || lifetime > maxPresignExpiry ||
		now.Before(signedAt.Add(-maxClockSkew)) || now.After(signedAt.Add(lifetime)) {
		return ErrBadSignature
	}
	scope, ok := strings.CutPrefix(signed["X-Amz-Credential"], cred.AccessKeyID+"/")
	parts := strings.Split(scope, "/")
	if !ok || len(parts) != 4 || scope != credentialScope(amzDate, parts[1]) {
		return ErrBadSignature
	}

	contentType := ""
	switch signed["X-Amz-SignedHeaders"] {
	case signedHost:
	case signedContentTypeHost:
		if len(r.Header["Content-Type"]) != 1 {
			return ErrBadSignature
		}
		contentType = r.Header.Get("Content-Type")
	default:
		return ErrBadSignature
	}
	want := querySignature(r.Method, r.Host, "/"+bucket+"/"+encodeKey(key), contentType, signed, parts[1], cred)
	if !hmac.Equal([]byte(want), []byte(signature)) {
		return ErrBadSignature
	}
	return nil
}
