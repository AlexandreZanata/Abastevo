// Package driverphotos connects the API and cleanup worker to existing
// private object storage. Profile photos have their own retention policy
// and never share keys or client grants with price evidence.
package driverphotos

import (
	"context"
	"errors"
	"time"

	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/driverprofile/application"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/evidence/adapters/storage"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/platform/config"
)

const prefix = "driver-photos/"

type Storage struct{ Config *config.R2Config }

func (s Storage) input(id string) (storage.PresignInput, storage.Credentials) {
	if s.Config == nil {
		return storage.PresignInput{}, storage.Credentials{}
	}
	cfg := s.Config
	return storage.PresignInput{
		Endpoint: cfg.Endpoint, Bucket: cfg.Bucket, Region: cfg.Region, Namespace: prefix, Key: prefix + id + ".jpg",
		ContentType: "image/jpeg", MaxBytes: application.MaxPhotoBytes, TTL: time.Minute, Now: time.Now(),
	}, storage.Credentials{AccessKeyID: cfg.AccessKeyID, SecretAccessKey: cfg.SecretAccessKey}
}

func (s Storage) Put(ctx context.Context, id string, data []byte) error {
	in, cred := s.input(id)
	pre, err := storage.PresignPUT(in, cred)
	if err != nil {
		return err
	}
	if len(data) == 0 || len(data) > application.MaxPhotoBytes {
		return storage.ErrBadSize
	}
	created, err := storage.PutIfAbsent(ctx, nil, pre.URL, in.ContentType, data)
	if err != nil {
		return err
	}
	if !created {
		return errors.New("driver photo already exists")
	}
	return nil
}
func (s Storage) Get(ctx context.Context, id string) ([]byte, error) {
	in, cred := s.input(id)
	pre, err := storage.PresignGET(in, cred)
	if err != nil {
		return nil, err
	}
	return storage.Get(ctx, nil, pre.URL, application.MaxPhotoBytes)
}
func (s Storage) Delete(ctx context.Context, id string) error {
	in, cred := s.input(id)
	return storage.DeleteConfirmed(ctx, nil, in, cred)
}
