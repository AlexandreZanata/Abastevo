// Package adapters keeps the helpdesk in PostgreSQL and in private object
// storage.
package adapters

import (
	"context"
	"errors"
	"io"
	"net/http"
	"strconv"
	"time"

	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/evidence/adapters/storage"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/helpdesk/application"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/platform/config"
)

// Objects keeps parts and processed files under their own prefixes. Every
// transfer is made by the server; no address leaves it.
type Objects struct{ Config *config.R2Config }

var _ application.Objects = Objects{}

func (o Objects) input(namespace, key, contentType string, size int64) (storage.PresignInput, storage.Credentials) {
	if o.Config == nil {
		return storage.PresignInput{}, storage.Credentials{}
	}
	cfg := o.Config
	return storage.PresignInput{
		Endpoint: cfg.Endpoint, Bucket: cfg.Bucket, Region: cfg.Region, Namespace: namespace, Key: key,
		ContentType: contentType, MaxBytes: size, TTL: 2 * time.Minute, Now: time.Now(),
	}, storage.Credentials{AccessKeyID: cfg.AccessKeyID, SecretAccessKey: cfg.SecretAccessKey}
}

func partKey(fileID string, index int) string {
	return storage.HelpdeskPartPrefix + fileID + "/" + strconv.Itoa(index)
}

func (o Objects) put(ctx context.Context, namespace, key, contentType string, data []byte) error {
	in, cred := o.input(namespace, key, contentType, int64(len(data)))
	signed, err := storage.PresignServerPUT(in, cred)
	if err != nil {
		return err
	}
	return storage.Put(ctx, nil, signed.URL, contentType, data)
}

func (o Objects) get(ctx context.Context, namespace, key string, limit int64) ([]byte, error) {
	in, cred := o.input(namespace, key, "", limit)
	signed, err := storage.PresignGET(in, cred)
	if err != nil {
		return nil, err
	}
	data, err := storage.Get(ctx, nil, signed.URL, limit)
	var status *storage.StatusError
	if errors.As(err, &status) && status.Status == http.StatusNotFound {
		return nil, application.ErrNotFound
	}
	return data, err
}

// PutPart replaces the part, so a resent one is harmless.
func (o Objects) PutPart(ctx context.Context, fileID string, index int, data []byte) error {
	return o.put(ctx, storage.HelpdeskPartPrefix, partKey(fileID, index), "application/octet-stream", data)
}

func (o Objects) Part(ctx context.Context, fileID string, index int, size int64) ([]byte, error) {
	return o.get(ctx, storage.HelpdeskPartPrefix, partKey(fileID, index), size)
}

func (o Objects) DeletePart(ctx context.Context, fileID string, index int) error {
	in, cred := o.input(storage.HelpdeskPartPrefix, partKey(fileID, index), "", 0)
	signed, err := storage.PresignDELETE(in, cred)
	if err != nil {
		return err
	}
	return storage.Delete(ctx, nil, signed.URL)
}

func (o Objects) Put(ctx context.Context, key, contentType string, data []byte) error {
	return o.put(ctx, storage.HelpdeskPrefix, key, contentType, data)
}

func (o Objects) Open(ctx context.Context, key string, start, length, size int64) (io.ReadCloser, error) {
	in, cred := o.input(storage.HelpdeskPrefix, key, "", size)
	signed, err := storage.PresignGET(in, cred)
	if err != nil {
		return nil, err
	}
	body, err := storage.Open(ctx, nil, signed.URL, start, length, size)
	var status *storage.StatusError
	if errors.As(err, &status) && status.Status == http.StatusNotFound {
		return nil, application.ErrNotFound
	}
	return body, err
}

func (o Objects) Delete(ctx context.Context, key string) error {
	in, cred := o.input(storage.HelpdeskPrefix, key, "", 0)
	return storage.DeleteConfirmed(ctx, nil, in, cred)
}
