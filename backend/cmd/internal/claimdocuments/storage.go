// Package claimdocuments connects the API and the purge worker to the private
// documents of station representation requests. They have their own prefix and
// retention and never share keys with photos or price evidence.
package claimdocuments

import (
	"context"
	"time"

	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/evidence/adapters/storage"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/stationprofile/domain"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/platform/config"
)

// Storage reads and writes one document by its server-generated key.
type Storage struct{ Config *config.R2Config }

func (s Storage) input(key string) (storage.PresignInput, storage.Credentials) {
	if s.Config == nil {
		return storage.PresignInput{}, storage.Credentials{}
	}
	cfg := s.Config
	return storage.PresignInput{
		Endpoint: cfg.Endpoint, Bucket: cfg.Bucket, Region: cfg.Region, Namespace: storage.ClaimPrefix, Key: key,
		ContentType: "application/pdf", MaxBytes: domain.MaxProofBytes, TTL: time.Minute, Now: time.Now(),
	}, storage.Credentials{AccessKeyID: cfg.AccessKeyID, SecretAccessKey: cfg.SecretAccessKey}
}

// Put stores the document. An existing object is the same document, because
// the key is made from the request and the content.
func (s Storage) Put(ctx context.Context, key string, data []byte) error {
	if len(data) == 0 || len(data) > domain.MaxProofBytes {
		return storage.ErrBadSize
	}
	in, cred := s.input(key)
	pre, err := storage.PresignServerPUT(in, cred)
	if err != nil {
		return err
	}
	_, err = storage.PutIfAbsent(ctx, nil, pre.URL, in.ContentType, data)
	return err
}

// Get reads the document for the audited opening in the backoffice.
func (s Storage) Get(ctx context.Context, key string) ([]byte, error) {
	in, cred := s.input(key)
	pre, err := storage.PresignGET(in, cred)
	if err != nil {
		return nil, err
	}
	return storage.Get(ctx, nil, pre.URL, domain.MaxProofBytes)
}

// Delete removes the document and confirms that it is gone.
func (s Storage) Delete(ctx context.Context, key string) error {
	in, cred := s.input(key)
	return storage.DeleteConfirmed(ctx, nil, in, cred)
}
