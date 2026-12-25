// Package evidencephotos lets the API read a sanitized price photo from the
// private storage for the review of the team. It only reads.
package evidencephotos

import (
	"context"
	"errors"
	"time"

	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/evidence/adapters/storage"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/evidence/domain"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/platform/config"
)

// namespace holds the sanitized copies; the originals are out of reach.
const namespace = "f/"

var errNotConfigured = errors.New("evidence photos: storage not configured")

// Storage reads one sanitized photo by its server-generated key.
type Storage struct{ Config *config.R2Config }

func (s Storage) Get(ctx context.Context, key string) ([]byte, error) {
	if s.Config == nil {
		return nil, errNotConfigured
	}
	cfg := s.Config
	pre, err := storage.PresignGET(storage.PresignInput{
		Endpoint: cfg.Endpoint, Bucket: cfg.Bucket, Region: cfg.Region, Namespace: namespace, Key: key,
		ContentType: "image/jpeg", MaxBytes: domain.MaxUploadBytes, TTL: time.Minute, Now: time.Now(),
	}, storage.Credentials{AccessKeyID: cfg.AccessKeyID, SecretAccessKey: cfg.SecretAccessKey})
	if err != nil {
		return nil, err
	}
	return storage.Get(ctx, nil, pre.URL, domain.MaxUploadBytes)
}
