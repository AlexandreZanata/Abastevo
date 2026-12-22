// Package playreport reads a single official Google Play installs overview.
// The caller owns decoding the CSV and validating the imported rows.
package playreport

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"regexp"
	"time"

	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/platform/googleauth"
)

const (
	readScope          = "https://www.googleapis.com/auth/devstorage.read_only"
	maxCredentialBytes = 64 << 10
	maxReportBytes     = 2 << 20
	requestTimeout     = 20 * time.Second
)

var (
	bucketPattern = regexp.MustCompile(`^pubsite_prod_(rev_)?[0-9]{10,22}$`)
	errCredential = errors.New("playreport: service account unavailable")
	errDownload   = errors.New("playreport: download failed")
)

// Fetch returns the original bytes, including any UTF-16 BOM. Month is YYYYMM.
// The bucket name is the only configurable component of the storage location.
func Fetch(ctx context.Context, credentialPath, bucket, month string) ([]byte, error) {
	transport := &http.Transport{MaxResponseHeaderBytes: 32 << 10}
	defer transport.CloseIdleConnections()
	return fetch(ctx, credentialPath, bucket, month, transport)
}

func fetch(ctx context.Context, path, bucket, month string, transport http.RoundTripper) ([]byte, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if _, err := time.Parse("200601", month); err != nil || !bucketPattern.MatchString(bucket) {
		return nil, errors.New("playreport: invalid bucket or month")
	}
	client, err := serviceAccount(path, transport)
	if err != nil {
		return nil, err
	}
	token, err := client.AccessToken(ctx)
	if err != nil {
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}
		return nil, errors.New("playreport: authorization failed")
	}
	endpoint := "https://storage.googleapis.com/" + bucket + "/stats/installs/installs_com.abastevo_" + month + "_overview.csv"
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, endpoint, nil)
	if err != nil {
		return nil, errDownload
	}
	req.Header.Set("Authorization", "Bearer "+token)
	// googleauth supplies the same bounded, non-redirecting client for both
	// exchanges. Never forward provider error bodies or transport URLs.
	res, err := client.HTTPClient().Do(req)
	if err != nil {
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}
		return nil, errDownload
	}
	defer res.Body.Close()
	if res.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("playreport: storage request failed (HTTP %d)", res.StatusCode)
	}
	if res.ContentLength > maxReportBytes {
		return nil, errDownload
	}
	raw, err := io.ReadAll(io.LimitReader(res.Body, maxReportBytes+1))
	if err != nil || len(raw) == 0 || len(raw) > maxReportBytes || (res.ContentLength >= 0 && res.ContentLength != int64(len(raw))) {
		return nil, errDownload
	}
	return raw, nil
}

func serviceAccount(path string, transport http.RoundTripper) (*googleauth.ServiceAccount, error) {
	info, err := os.Stat(path)
	if err != nil || !info.Mode().IsRegular() || info.Size() > maxCredentialBytes {
		return nil, errCredential
	}
	file, err := os.Open(path)
	if err != nil {
		return nil, errCredential
	}
	defer file.Close()
	raw, err := io.ReadAll(io.LimitReader(file, maxCredentialBytes+1))
	if err != nil || len(raw) > maxCredentialBytes {
		return nil, errCredential
	}
	defer clear(raw)
	client, err := googleauth.New(raw, readScope, &http.Client{Transport: transport}, requestTimeout)
	if err != nil {
		return nil, errCredential
	}
	return client, nil
}
