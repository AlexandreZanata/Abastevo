package storage

import (
	"errors"
	"net/http"
	"slices"
	"strings"
	"time"
)

// Every prefix under which the product keeps files.
const (
	FinalPrefix       = "f/"
	DriverPhotoPrefix = "driver-photos/"
	TrainingPrefix    = "training/"
)

// The rules of the bucket erase the files of oneDayPrefixes after a day and
// never those of lastingPrefixes, which only the product deletes.
var (
	oneDayPrefixes  = [...]string{QuarantinePrefix, FinalPrefix, ServerPrefix, ClaimPrefix, TrainingPrefix, HelpdeskPartPrefix}
	lastingPrefixes = [...]string{DriverPhotoPrefix, HelpdeskPrefix, FiscalPrefix}
	productPrefixes = slices.Concat(oneDayPrefixes[:], lastingPrefixes[:])
)

// ErrUnknownPrefix marks a file that no part of the product stores.
var ErrUnknownPrefix = errors.New("storage: a file is outside of the prefixes of the product")

// Service is one whole storage for the operator commands that check and copy
// it: they reach every prefix of the product, which no presign function for
// uploads, reads or deletions does.
type Service struct {
	Endpoint, Bucket, Region string
	Credentials              Credentials
	Client                   *http.Client
}

func productPrefix(key string) (string, bool) {
	for _, prefix := range productPrefixes {
		if strings.HasPrefix(key, prefix) {
			return prefix, true
		}
	}
	return "", false
}

// sign returns the address of one file or, with an empty key, of the bucket
// itself. Only this package sends it.
func (s Service) sign(method, key, contentType string, parameters map[string]string) (string, error) {
	if strings.TrimSpace(s.Credentials.AccessKeyID) == "" || s.Credentials.SecretAccessKey == "" {
		return "", ErrBadCredentials
	}
	endpoint, err := parseEndpoint(s.Endpoint)
	if err != nil {
		return "", err
	}
	if !validBucket(s.Bucket) {
		return "", ErrBadBucket
	}
	path := "/" + s.Bucket
	if key != "" {
		prefix, known := productPrefix(key)
		if !known {
			return "", ErrUnknownPrefix
		}
		if !validObjectKey(key, prefix) {
			return "", ErrBadKey
		}
		path += "/" + encodeKey(key)
	}
	return signURL(method, endpoint, path, contentType, parameters, s.Region, time.Now().UTC(), MaxURLTTL, s.Credentials), nil
}
