package main

import (
	"bytes"
	"crypto/ed25519"
	"crypto/rand"
	"crypto/tls"
	"crypto/x509"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"io"
	"mime"
	"net/http"
	"net/netip"
	"net/url"
	"regexp"
	"strconv"
	"strings"
	"time"
)

var dnsLabel = regexp.MustCompile(`^[a-z0-9]([a-z0-9-]{0,61}[a-z0-9])?$`)

// Reconstruct the origin exactly. Reject credentials, delimiters (including
// empty queries), escapes, zone IDs, ambiguous IPs and noncanonical ports.
func validOrigin(raw string) bool {
	u, err := url.Parse(raw)
	if err != nil || u.Scheme != "https" || u.User != nil {
		return false
	}
	host := u.Hostname()
	if host == "" || len(host) > 253 {
		return false
	}
	if ip, err := netip.ParseAddr(host); err == nil {
		if ip.Zone() != "" || ip.String() != host {
			return false
		}
		if ip.Is6() {
			host = "[" + host + "]"
		}
	} else {
		labels := strings.Split(host, ".")
		for _, label := range labels {
			if !dnsLabel.MatchString(label) {
				return false
			}
		}
		last := labels[len(labels)-1]
		if last[0] < 'a' || last[0] > 'z' {
			return false
		}
	}
	if p := u.Port(); p != "" {
		number, err := strconv.ParseUint(p, 10, 16)
		if err != nil || number == 0 || strconv.FormatUint(number, 10) != p {
			return false
		}
		host += ":" + p
	}
	return raw == "https://"+host
}

func authorization(key ed25519.PrivateKey, client, origin, path string, body []byte) string {
	var id [16]byte
	rand.Read(id[:])
	id[6] = id[6]&0x0f | 0x40
	id[8] = id[8]&0x3f | 0x80
	nonce := fmt.Sprintf("%x-%x-%x-%x-%x", id[:4], id[4:6], id[6:8], id[8:10], id[10:])
	at := strconv.FormatInt(time.Now().Unix(), 10)
	prefix := strings.Join([]string{"abastevo-fiscal-v1", client, at, nonce, "POST", origin, path, ""}, "\n")
	sig := ed25519.Sign(key, append([]byte(prefix), body...))
	return "Fiscal-Ed25519 " + client + "." + at + "." + nonce + "." + base64.RawURLEncoding.EncodeToString(sig)
}

func call(roots *x509.CertPool, key ed25519.PrivateKey, origin, client, path string, body []byte) ([]byte, int64, error) {
	req, err := http.NewRequest(http.MethodPost, origin+path, bytes.NewReader(body))
	if err != nil {
		return nil, 0, errUsage
	}
	req.GetBody = nil
	req.Header.Set("Authorization", authorization(key, client, origin, path, body))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Accept", "application/json")
	// No ambient proxy, cookies, redirects, compression or automatic replay.
	c := http.Client{
		Timeout: 20 * time.Second,
		Transport: &http.Transport{
			TLSClientConfig:    &tls.Config{RootCAs: roots, MinVersion: tls.VersionTLS12},
			DisableCompression: true, DisableKeepAlives: true, MaxResponseHeaderBytes: 32 << 10,
		},
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
	}
	res, err := c.Do(req)
	if err != nil {
		return nil, 0, errUnconfirmed
	}
	defer res.Body.Close()
	media, _, err := mime.ParseMediaType(res.Header.Get("Content-Type"))
	if err != nil || media != "application/json" || len(res.Header.Values("Content-Type")) != 1 || len(res.Header.Values("Content-Encoding")) != 0 {
		return nil, 0, errUnconfirmed
	}
	if res.StatusCode != http.StatusOK {
		return nil, 0, refusal(res.StatusCode, res.Body)
	}
	limit, used, end := meter(res.Header, "X-Fiscal-Limit"), meter(res.Header, "X-Fiscal-Used"), meter(res.Header, "X-Fiscal-Term-End")
	if limit <= 0 || used < 0 || used > limit || end <= 0 {
		return nil, 0, errUnconfirmed
	}
	const maxResponse = 4 << 20
	raw, err := io.ReadAll(io.LimitReader(res.Body, maxResponse+1))
	if err != nil || len(raw) > maxResponse || !object(raw) {
		return nil, 0, errUnconfirmed
	}
	// An older server sends no such header. An unreadable one is only ignored.
	return raw, meter(res.Header, "X-Fiscal-Key-End"), nil
}

func meter(h http.Header, name string) int64 {
	values := h.Values(name)
	if len(values) != 1 {
		return -1
	}
	n, err := strconv.ParseInt(values[0], 10, 64)
	if err != nil || strconv.FormatInt(n, 10) != values[0] {
		return -1
	}
	return n
}

// Never print server text, arbitrary error codes, request URLs or headers.
func refusal(status int, body io.Reader) error {
	const limit = 4096
	raw, err := io.ReadAll(io.LimitReader(body, limit+1))
	var reply struct {
		Code string `json:"code"`
	}
	if err != nil || len(raw) > limit || json.Unmarshal(raw, &reply) != nil {
		return errUnconfirmed
	}
	allowed := map[string]int{
		"MALFORMED": 400, "UNAUTHORIZED": 401, "FORBIDDEN": 403, "NOT_FOUND": 404,
		"CONFLICT": 409, "OPERATION_ID_REUSED": 409, "PERIOD_LOCKED": 409,
		"STOCK_INSUFFICIENT": 409, "STOCK_CHANGED": 409, "OPENING_UNAVAILABLE": 409, "DRAFT_RESERVED": 409, "BANK_REFERENCE_IN_USE": 409,
		"ESTABLISHMENT_REQUIRED": 409, "ESTABLISHMENT_DEFAULT_REQUIRED": 409, "ESTABLISHMENT_CLOSED": 409, "ESTABLISHMENT_PAIR_REFUSED": 409,
		"STOCK_PRODUCT_MISMATCH": 422,
		"VALIDATION_FAILED":      422, "RATE_LIMITED": 429, "QUOTA_EXCEEDED": 429, "UNAVAILABLE": 503,
	}
	if allowed[reply.Code] != status {
		return errUnconfirmed
	}
	return fmt.Errorf("HTTP %d %s", status, reply.Code)
}
