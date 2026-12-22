package adapters

import (
	"crypto/hmac"
	"crypto/sha256"
	"encoding/base64"
	"strconv"
	"strings"
	"time"

	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/pautaaffiliate/domain"
)

const CookieTTL = 30 * 24 * time.Hour

func (s Store) signature(body string) string {
	mac := hmac.New(sha256.New, s.CookieKey)
	mac.Write([]byte("pauta-referral-v1\x00" + body))
	return base64.RawURLEncoding.EncodeToString(mac.Sum(nil))
}

// IssueCookie requires explicit same-origin consent at the HTTP boundary.
// Do not reveal enrollment via this anonymous, non-persistent operation.
func (s Store) IssueCookie(raw string, now time.Time) (string, error) {
	code, err := domain.Code(raw)
	if err != nil || !s.Enabled || len(s.CookieKey) < 32 {
		return "", domain.ErrInvalid
	}
	body := code + "." + strconv.FormatInt(now.Unix(), 10)
	return body + "." + s.signature(body), nil
}

func (s Store) referral(explicit, cookie string, now time.Time) (code, source string, err error) {
	if explicit != "" {
		if !s.Enabled {
			return "", "", domain.ErrInvalid
		}
		value, err := domain.Code(explicit)
		return value, "code", err
	}
	if !s.Enabled || len(s.CookieKey) < 32 || cookie == "" || len(cookie) > 96 {
		return "", "", nil
	}
	fields := strings.Split(cookie, ".")
	if len(fields) != 3 || !hmac.Equal([]byte(fields[2]), []byte(s.signature(fields[0]+"."+fields[1]))) {
		return "", "", nil
	}
	issued, err := strconv.ParseInt(fields[1], 10, 64)
	if err != nil || issued > now.Unix() || issued <= now.Add(-CookieTTL).Unix() {
		return "", "", nil
	}
	value, err := domain.Code(fields[0])
	if err != nil {
		return "", "", nil
	}
	return value, "cookie", nil
}
