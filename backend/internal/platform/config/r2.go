package config

import (
	"fmt"
	"log/slog"
	"net/url"
	"regexp"
	"strings"
)

// R2 environment variable names. Endpoint, bucket and both key parts are
// all-or-nothing: any one set requires the rest, so a half-configured
// process fails at startup instead of minting broken authorizations.
const (
	keyR2Endpoint = "ANPFUEL_R2_ENDPOINT"
	keyR2Bucket   = "ANPFUEL_R2_BUCKET"
	keyR2Region   = "ANPFUEL_R2_REGION"
	keyR2Access   = "ANPFUEL_R2_ACCESS_KEY_ID"
	keyR2Secret   = "ANPFUEL_R2_SECRET_ACCESS_KEY"
	keyR2Internal = "ANPFUEL_R2_INTERNAL_ENDPOINT"
)

// internalServiceName is one DNS label, as a Service in the same namespace is
// addressed. A dotted name or an address could be any host.
var internalServiceName = regexp.MustCompile(`^[a-z]([a-z0-9-]{0,61}[a-z0-9])?$`)

// R2Config is the validated private-storage identity: endpoint, bucket
// and least-privilege key pair. Nil means storage is unconfigured and
// upload issuance refuses with 503 instead of misbehaving.
type R2Config struct {
	Endpoint string
	// InternalEndpoint is where API and worker connect for the storage that
	// Endpoint names; URLs stay signed for Endpoint. Empty uses Endpoint.
	InternalEndpoint string
	Bucket           string
	Region           string
	AccessKeyID      string
	SecretAccessKey  string
}

// r2LogValue renders endpoint and bucket for operations. Key material
// never appears here, in errors or anywhere else in logs.
func (r *R2Config) r2LogValue() slog.Value {
	if r == nil {
		return slog.GroupValue(slog.Bool("configured", false))
	}
	return slog.GroupValue(
		slog.Bool("configured", true),
		slog.String("endpoint", r.Endpoint),
		slog.String("internal_endpoint", r.InternalEndpoint),
		slog.String("bucket", r.Bucket),
		slog.String("region", r.Region),
	)
}

// loadR2 validates the storage section. Absent means disabled; present
// means complete, with TLS except loopback emulators and no credentials
// in endpoint URLs. Errors name variables, never values.
func loadR2(getenv func(string) (string, bool)) (*R2Config, error) {
	endpoint, endpointSet := getenv(keyR2Endpoint)
	bucket, bucketSet := getenv(keyR2Bucket)
	access, accessSet := getenv(keyR2Access)
	secret, _ := getenv(keyR2Secret)
	internal, _ := getenv(keyR2Internal)
	present := endpointSet && endpoint != "" || bucketSet && bucket != "" ||
		accessSet && access != "" || secret != "" || internal != ""
	if !present {
		return nil, nil
	}
	if endpoint == "" {
		return nil, fmt.Errorf("%s is required with any R2 setting", keyR2Endpoint)
	}
	if bucket == "" {
		return nil, fmt.Errorf("%s is required with any R2 setting", keyR2Bucket)
	}
	if access == "" {
		return nil, fmt.Errorf("%s is required with any R2 setting", keyR2Access)
	}
	if secret == "" {
		return nil, fmt.Errorf("%s is required with any R2 setting", keyR2Secret)
	}
	u, err := url.Parse(strings.TrimSpace(endpoint))
	if err != nil || u.Host == "" || u.User != nil {
		return nil, fmt.Errorf("%s must be an https URL without credentials", keyR2Endpoint)
	}
	switch u.Scheme {
	case "https":
	case "http":
		host := u.Hostname()
		if host != "127.0.0.1" && host != "localhost" && host != "::1" {
			return nil, fmt.Errorf("%s must be https outside loopback emulators", keyR2Endpoint)
		}
	default:
		return nil, fmt.Errorf("%s must be an https URL without credentials", keyR2Endpoint)
	}
	internal = strings.TrimRight(strings.TrimSpace(internal), "/")
	if internal != "" && !validInternalEndpoint(internal) {
		return nil, fmt.Errorf("%s must be http://<service>[:port] with a one-label service name, or https, without path or credentials", keyR2Internal)
	}
	region, _ := getenv(keyR2Region)
	if strings.TrimSpace(region) == "" {
		region = "auto"
	}
	return &R2Config{
		Endpoint:         strings.TrimRight(strings.TrimSpace(endpoint), "/"),
		InternalEndpoint: internal,
		Bucket:           bucket, Region: region,
		AccessKeyID: access, SecretAccessKey: secret,
	}, nil
}

// validInternalEndpoint allows plain http only to a Service of the same
// namespace, so private photos never cross a network in clear text.
func validInternalEndpoint(raw string) bool {
	u, err := url.Parse(raw)
	if err != nil || u.Hostname() == "" || u.User != nil || u.Path != "" || u.RawQuery != "" || u.ForceQuery || u.Fragment != "" {
		return false
	}
	return u.Scheme == "https" || u.Scheme == "http" && internalServiceName.MatchString(u.Hostname())
}
