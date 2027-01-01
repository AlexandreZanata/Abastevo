package adapters

import (
	"context"
	"log/slog"
	"net/http"
	"time"

	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/evidence/adapters/storage"
	app "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/fiscalissuance/application"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/kernel"
)

const (
	archiveMedia    = "application/xml"
	archiveTransfer = 20 * time.Second
)

// ArchiveFiles keeps documents in the private bucket of the product, under a
// prefix that no rule of the bucket erases. There is no delete.
type ArchiveFiles struct{ service storage.Service }

var _ app.ArchiveFiles = (*ArchiveFiles)(nil)

func (ArchiveFiles) String() string       { return "[fiscal archive storage]" }
func (ArchiveFiles) GoString() string     { return "[fiscal archive storage]" }
func (ArchiveFiles) LogValue() slog.Value { return slog.StringValue("[fiscal archive storage]") }

// NewArchiveFiles checks the configuration without a request. The caller
// already requires HTTPS for this storage, as for the export files.
func NewArchiveFiles(service storage.Service) (*ArchiveFiles, error) {
	client := http.Client{}
	if service.Client != nil {
		client = *service.Client
	}
	if client.Timeout <= 0 || client.Timeout > archiveTransfer {
		client.Timeout = archiveTransfer
	}
	service.Client = &client
	f := &ArchiveFiles{service: service}
	in := f.input(storage.FiscalPrefix+"check/", "configuration", 1)
	if _, err := storage.PresignServerPUT(in, service.Credentials); err != nil {
		return nil, app.ErrInvalid
	}
	return f, nil
}

func (f *ArchiveFiles) input(prefix, name string, size int64) storage.PresignInput {
	return storage.PresignInput{Endpoint: f.service.Endpoint, Bucket: f.service.Bucket, Region: f.service.Region, Namespace: prefix, Key: prefix + name,
		ContentType: archiveMedia, MaxBytes: size, TTL: 5 * time.Minute, Now: time.Now()}
}

// Put creates the file or accepts the one already there, then reads it back.
func (f *ArchiveFiles) Put(ctx context.Context, scope kernel.OrgScope, object app.ArchiveObject, raw []byte) error {
	prefix, err := object.Prefix(storage.FiscalPrefix, scope)
	if f == nil || err != nil || object.Check(raw) != nil {
		return app.ErrInvalid
	}
	signed, err := storage.PresignServerPUT(f.input(prefix, object.SHA256, object.Bytes), f.service.Credentials)
	if err != nil {
		return app.ErrUnavailable
	}
	if _, err := storage.PutIfAbsent(ctx, f.service.Client, signed.URL, archiveMedia, raw); err != nil {
		return app.ErrUnavailable
	}
	_, err = f.Get(ctx, scope, object)
	return err
}

func (f *ArchiveFiles) Get(ctx context.Context, scope kernel.OrgScope, object app.ArchiveObject) ([]byte, error) {
	prefix, err := object.Prefix(storage.FiscalPrefix, scope)
	if f == nil || err != nil {
		return nil, app.ErrInvalid
	}
	signed, err := storage.PresignGET(f.input(prefix, object.SHA256, object.Bytes), f.service.Credentials)
	if err != nil {
		return nil, app.ErrUnavailable
	}
	raw, err := storage.Get(ctx, f.service.Client, signed.URL, object.Bytes)
	if err != nil || object.Check(raw) != nil {
		return nil, app.ErrUnavailable
	}
	return raw, nil
}
