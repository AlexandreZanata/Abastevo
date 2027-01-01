package nfse

import (
	"bytes"
	"compress/gzip"
	"context"
	"encoding/base64"
	"encoding/json/v2"
	"io"
	"mime"
	"net/http"
	"regexp"
	"strings"
	"time"
)

// Local resource budgets. Exceeding one requires operator review.
const (
	maxXML      = 1 << 20
	maxEnvelope = 2 << 20
)

var alertCode = regexp.MustCompile(`^[A-Z]{1,3}[0-9]{3,6}$`)

type message struct {
	Code        string   `json:"codigo,case:ignore"`
	Description string   `json:"descricao,case:ignore"`
	Detail      string   `json:"complemento,case:ignore"`
	Parameters  []string `json:"parametros,case:ignore"`
}

type reply struct {
	Environment int       `json:"tipoAmbiente"`
	Version     string    `json:"versaoAplicativo"`
	Processed   time.Time `json:"dataHoraProcessamento"`
	ID          string    `json:"idDps,case:ignore"`
	Key         string    `json:"chaveAcesso"`
	XML         string    `json:"nfseXmlGZipB64"`
	Errors      []message `json:"erros"`
	Alerts      []message `json:"alertas"`
}

func encodeDPS(data []byte) ([]byte, error) {
	var buf bytes.Buffer
	z := gzip.NewWriter(&buf)
	if _, err := z.Write(data); err != nil {
		return nil, err
	}
	if err := z.Close(); err != nil {
		return nil, err
	}
	return json.Marshal(struct {
		XML []byte `json:"dpsXmlGZipB64"`
	}{buf.Bytes()})
}

func decodeNFSe(encoded string) ([]byte, bool) {
	if strings.ContainsAny(encoded, "\r\n") {
		return nil, false
	}
	raw, err := base64.StdEncoding.Strict().DecodeString(encoded)
	if err != nil {
		return nil, false
	}
	buf := bytes.NewReader(raw)
	z, err := gzip.NewReader(buf)
	if err != nil {
		return nil, false
	}
	z.Multistream(false)
	data, err := io.ReadAll(io.LimitReader(z, maxXML+1))
	return data, z.Close() == nil && err == nil && buf.Len() == 0 && len(data) > 0 && len(data) <= maxXML
}

// exchange notes each correlated reply in seen, whatever the outcome.
func (c *Client) exchange(ctx context.Context, path string, body []byte, id string, seen *header) (reply, error) {
	if !current(c.leaf) {
		return reply{}, ErrInvalid
	}
	method := http.MethodGet
	if body != nil {
		method = http.MethodPost
	}
	req, err := http.NewRequestWithContext(ctx, method, restrictedURL+path, bytes.NewReader(body))
	if err != nil {
		return reply{}, ErrInvalid
	}
	req.Header.Set("Accept", "application/json")
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
		req.GetBody = nil
	}
	res, err := c.http.Do(req)
	if err != nil {
		// net/url.Error includes the access key or taxpayer ID.
		return reply{}, ErrUncertain
	}
	defer res.Body.Close()
	if method == http.MethodGet && res.StatusCode == http.StatusNotFound {
		seen.missing(path)
		return reply{}, ErrNotFound
	}
	media, params, err := mime.ParseMediaType(res.Header.Get("Content-Type"))
	if err != nil || media != "application/json" || params["charset"] != "" && !strings.EqualFold(params["charset"], "utf-8") ||
		res.Header.Get("Content-Encoding") != "" || res.ContentLength > maxEnvelope {
		return reply{}, ErrUncertain
	}
	data, err := io.ReadAll(io.LimitReader(res.Body, maxEnvelope+1))
	if err != nil || len(data) > maxEnvelope {
		return reply{}, ErrUncertain
	}
	var r reply
	if json.Unmarshal(data, &r, json.RejectUnknownMembers(true)) != nil || r.Environment != 2 || r.Processed.IsZero() || strings.TrimSpace(r.Version) == "" {
		return reply{}, ErrUncertain
	}
	if len(r.ID) == 42 {
		r.ID = "DPS" + r.ID
	}
	if id != "" && r.ID != id {
		return reply{}, ErrUncertain
	}
	if id != "" || r.Key != "" && path == "/nfse/"+r.Key {
		seen.note(path, res.StatusCode, r)
	}
	if method == http.MethodPost && res.StatusCode == http.StatusBadRequest && r.definitive() {
		denied := &Rejection{ProcessedAt: r.Processed}
		for _, item := range r.Errors {
			denied.Codes = append(denied.Codes, item.Code)
		}
		return reply{}, denied
	}
	expected := http.StatusOK
	if method == http.MethodPost {
		expected = http.StatusCreated
	}
	if res.StatusCode != expected || len(r.Errors) > 0 || !keyPattern.MatchString(r.Key) {
		return reply{}, ErrUncertain
	}
	return r, nil
}

// Explicitly reviewed Annex I validation errors only. In particular E0014
// requires reconciliation with the earlier operation that consumed the ID.
func (r reply) definitive() bool {
	if r.Key != "" || r.XML != "" || len(r.Errors) == 0 || len(r.Alerts) > 0 {
		return false
	}
	for _, item := range r.Errors {
		switch item.Code {
		case "E0010", "E0015", "E0714", "E0715", "E0717", "E1228", "E1229", "E1235":
		default:
			return false
		}
	}
	return true
}
