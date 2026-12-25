package application

import (
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"net/url"
	"strconv"
	"strings"
	"time"
)

// A capability is a signature over exactly what one address may do and until
// when. Each kind has its own domain, so none stands in for another.
const (
	partCapability         = "helpdesk-part-v1"
	contentCapability      = "helpdesk-content-v1"
	adminContentCapability = "helpdesk-admin-content-v1"
	thumbnailCapability    = "helpdesk-thumbnail-v1"
)

func (s *Service) mac(parts ...string) []byte {
	mac := hmac.New(sha256.New, s.Secret)
	mac.Write([]byte(strings.Join(parts, "\n")))
	return mac.Sum(nil)
}

// address appends the expiry and the signature of the signed fields to path.
func (s *Service) address(path string, expires time.Time, parts ...string) string {
	unix := strconv.FormatInt(expires.Unix(), 10)
	query := url.Values{"expires": {unix}, "token": {hex.EncodeToString(s.mac(append(parts, unix)...))}}
	return path + "?" + query.Encode()
}

// check verifies a signature and its expiry.
func (s *Service) check(expires, token string, parts ...string) error {
	unix, err := strconv.ParseInt(expires, 10, 64)
	if err != nil || len(s.Secret) == 0 {
		return ErrForbidden
	}
	sum, err := hex.DecodeString(token)
	if err != nil || !hmac.Equal(sum, s.mac(append(parts, expires)...)) || !s.now().Before(time.Unix(unix, 0)) {
		return ErrForbidden
	}
	return nil
}
