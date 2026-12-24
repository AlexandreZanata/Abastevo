package main

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"mime"
	"net"
	"net/http"
	"net/url"
	"os"
	"strconv"
	"strings"
	"time"

	admin "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/admin/domain"
)

const adminSessionPath = "/v1/admin/session"

type adminClient struct {
	client       *http.Client
	base, origin string
	cookie       *http.Cookie
	csrf         string
}

func newAdminClient(getenv func(string) string, viaOrigin bool) (*adminClient, error) {
	origin := getenv("ANPFUEL_ADMIN_ORIGIN")
	u, err := url.Parse(origin)
	if err != nil || u.Hostname() == "" || u.User != nil || u.Path != "" || u.RawQuery != "" || u.ForceQuery || u.Fragment != "" || strings.Contains(origin, "#") ||
		(u.Scheme != "https" && (viaOrigin || u.Scheme != "http")) {
		return nil, errors.New("admin requires a configured origin and HTTPS for --via-origin")
	}
	base := origin
	if !viaOrigin {
		addr := getenv("ANPFUEL_HTTP_ADDR")
		if addr == "" {
			addr = ":8080"
		}
		_, port, err := net.SplitHostPort(addr)
		number, e := strconv.ParseUint(port, 10, 16)
		if err != nil || e != nil || number == 0 {
			return nil, errors.New("invalid local API port")
		}
		// No remote hostname or proxy can become a cleartext credential sink.
		base = "http://127.0.0.1:" + strconv.Itoa(int(number))
	}
	return &adminClient{
		client: &http.Client{
			Transport:     &http.Transport{MaxResponseHeaderBytes: 32 << 10},
			Timeout:       20 * time.Second,
			CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
		}, base: base, origin: origin,
	}, nil
}

func (a *adminClient) request(method, path string, body []byte) ([]byte, error) {
	unconfirmed := errors.New("admin response unconfirmed, check account and audit before retrying")
	r, err := http.NewRequest(method, a.base+path, bytes.NewReader(body))
	if err != nil {
		return nil, unconfirmed
	}
	r.Header.Set("Origin", a.origin)
	r.Header.Set("Accept", "application/json")
	if body != nil {
		r.Header.Set("Content-Type", "application/json")
	}
	if a.cookie != nil {
		r.AddCookie(a.cookie)
		if method != http.MethodGet {
			key, err := newUUID()
			if err != nil {
				return nil, errors.New("failed to generate admin operation ID")
			}
			r.Header.Set("Idempotency-Key", key)
			r.Header.Set("X-Admin-CSRF", a.csrf)
		}
	}
	res, err := a.client.Do(r)
	if err != nil {
		return nil, unconfirmed
	}
	defer res.Body.Close()
	if res.StatusCode < 200 || res.StatusCode >= 300 {
		return nil, fmt.Errorf("admin request failed (HTTP %d)%s", res.StatusCode, codeHint(res.Body))
	}
	if method == http.MethodDelete {
		if res.StatusCode != http.StatusNoContent {
			return nil, unconfirmed
		}
		return nil, nil
	}
	media, _, err := mime.ParseMediaType(res.Header.Get("Content-Type"))
	if err != nil || media != "application/json" {
		return nil, unconfirmed
	}
	const maxBytes = 4 << 20
	raw, err := io.ReadAll(io.LimitReader(res.Body, maxBytes+1))
	if err != nil || len(raw) > maxBytes || !json.Valid(raw) || !bytes.HasPrefix(bytes.TrimSpace(raw), []byte("{")) {
		return nil, unconfirmed
	}
	if path == adminSessionPath {
		var dto struct {
			CSRF string `json:"csrf_token"`
		}
		if json.Unmarshal(raw, &dto) != nil || !admin.ValidToken(dto.CSRF) {
			return nil, unconfirmed
		}
		for _, cookie := range res.Cookies() {
			if cookie.Name == "__Host-abv_admin" && cookie.HttpOnly && cookie.Secure && cookie.Path == "/" && cookie.Domain == "" &&
				cookie.SameSite == http.SameSiteStrictMode && admin.ValidToken(cookie.Value) {
				a.cookie = &http.Cookie{Name: cookie.Name, Value: cookie.Value}
				a.csrf = dto.CSRF
				return nil, nil
			}
		}
		return nil, unconfirmed
	}
	return raw, nil
}

// codeHint says what to do about a refusal of the second factor. Nothing from
// the answer is repeated.
func codeHint(body io.Reader) string {
	var dto struct {
		Error struct {
			Code string `json:"code"`
		} `json:"error"`
	}
	if json.NewDecoder(io.LimitReader(body, 4<<10)).Decode(&dto) != nil {
		return ""
	}
	switch dto.Error.Code {
	case "admin.code-required":
		return ": this person has a second factor, send the code on the second line of the same pipe"
	case "admin.code-refused":
		return ": code refused, wait for the next code or use a recovery code"
	}
	return ""
}

func runAdminClient(args []string, getenv func(string) string, in io.Reader, out io.Writer) (err error) {
	cmd, err := parseAdminCommand(args)
	if err != nil {
		return err
	}
	client, err := newAdminClient(getenv, cmd.viaOrigin)
	if err != nil {
		return err
	}
	defer client.client.CloseIdleConnections()
	invalidKey := errors.New("supply one valid admin key using a private pipe on stdin")
	if file, ok := in.(*os.File); ok {
		info, err := file.Stat()
		if err != nil || info.Mode()&os.ModeCharDevice != 0 {
			return invalidKey
		}
	}
	credentials, ok := readAdminCredentials(in)
	if !ok {
		return invalidKey
	}
	key := credentials["key"]
	login, _ := json.Marshal(credentials)
	if _, err := client.request(http.MethodPost, adminSessionPath, login); err != nil {
		return fmt.Errorf("login: %w", err)
	}
	defer func() {
		_, logoutErr := client.request(http.MethodDelete, adminSessionPath, []byte(`{"reason":"Operator CLI completed"}`))
		if logoutErr != nil {
			err = errors.Join(err, errors.New("admin logout unconfirmed, verify the outcome before retrying"))
		}
	}()
	method := http.MethodGet
	if cmd.body != nil {
		method = http.MethodPost
	}
	result, err := client.request(method, cmd.path, cmd.body)
	if err != nil {
		return err
	}
	for _, secret := range []string{key, client.cookie.Value, client.csrf} {
		if bytes.Contains(result, []byte(secret)) {
			return errors.New("admin response suppressed due to sensitive data")
		}
	}
	if _, err = out.Write(append(bytes.TrimSpace(result), '\n')); err != nil {
		return errors.New("admin output failed, verify the outcome before retrying")
	}
	return nil
}

// readAdminCredentials takes the key from the first line of the pipe and, for a
// person with a second factor, the code from the second.
func readAdminCredentials(in io.Reader) (map[string]string, bool) {
	const maxCode = 64
	raw, err := io.ReadAll(io.LimitReader(in, int64(admin.KeyLength+maxCode+5)))
	if err != nil {
		return nil, false
	}
	key, rest, _ := strings.Cut(string(raw), "\n")
	out := map[string]string{"key": strings.TrimSuffix(key, "\r")}
	if rest != "" {
		code := strings.TrimSuffix(strings.TrimSuffix(rest, "\n"), "\r")
		if code == "" || len(code) > maxCode || strings.ContainsAny(code, "\r\n") {
			return nil, false
		}
		out["code"] = code
	}
	return out, admin.ValidKey(out["key"])
}
