package registrysync

import (
	"compress/gzip"
	"context"
	"fmt"
	"io"
	"net/http"
	"os"
)

const ANPURL = "https://www.gov.br/anp/pt-br/centrais-de-conteudo/dados-abertos/arquivos/arquivos-dados-cadastrais-dos-revendedores-varejistas-de-combustiveis-automotivos/dados-cadastrais-revendedores-varejistas-combustiveis-automoveis.csv"
const IBGEURL = "https://servicodados.ibge.gov.br/api/v1/localidades/municipios?orderBy=id"
const SourceCap = 12 << 20
const ReferenceCap = 8 << 20
const AliasCap = 4 << 20

func (r *Runner) download(ctx context.Context, url, path string, cap int64) error {
	req, e := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if e != nil {
		return fmt.Errorf("source request failed")
	}
	req.Header.Set("User-Agent", "Abastevo-registry-sync/1")
	req.Header.Set("Accept-Encoding", "gzip")
	// Copy the injected transport/timeout, but never permit a foreign redirect.
	client := *r.Client
	client.CheckRedirect = func(next *http.Request, via []*http.Request) error {
		if len(via) >= 3 || next.URL.Host != req.URL.Host || next.URL.Scheme != "https" {
			return fmt.Errorf("source redirect refused")
		}
		return nil
	}
	response, e := client.Do(req)
	if e != nil {
		return fmt.Errorf("official source unavailable")
	}
	defer response.Body.Close()
	if response.StatusCode != 200 || response.ContentLength > cap {
		return fmt.Errorf("official source status/length refused")
	}
	f, e := os.OpenFile(path, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0600)
	if e != nil {
		return e
	}
	defer f.Close()
	wire := &io.LimitedReader{R: response.Body, N: cap + 1}
	var decoded io.Reader = wire
	switch response.Header.Get("Content-Encoding") {
	case "", "identity":
	case "gzip":
		zip, err := gzip.NewReader(wire)
		if err != nil {
			return fmt.Errorf("invalid source compression")
		}
		defer zip.Close()
		decoded = zip
	default:
		return fmt.Errorf("unsupported source compression")
	}
	n, e := io.Copy(f, io.LimitReader(decoded, cap+1))
	if e != nil || n == 0 || n > cap || wire.N <= 0 {
		return fmt.Errorf("official source incomplete or oversized")
	}
	return f.Sync()
}
