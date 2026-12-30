// Package exports adds the Fiscal files to the company export job. The job
// owns request, queue, storage, expiry and audited delivery.
package exports

import (
	"archive/zip"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"reflect"
	"time"

	db "github.com/AlexandreZanata/brazil-fuel-prices/backend/db/queries/fiscal"
	fiscal "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/fiscalissuance/application"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/kernel"
	permissions "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/orgaccess/domain"
	app "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/orgexport/application"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/orgexport/domain"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/platform/database"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/jackc/pgx/v5/pgxpool"
)

const (
	ArchiveMonthKind = "fiscal.archive_month.zip"
	// ArchiveSchema versions the manifest that scripts/fiscal_archive/verify.py
	// reads.
	ArchiveSchema = "abastevo.fiscal_archive.v1"

	readDocument   = permissions.Permission("fiscal.document.read")
	exportDocument = permissions.Permission("fiscal.document.export")
	maxDocuments   = 5000
)

// Requesters re-evaluates the recorded requester inside the reading
// transaction, without a session.
type Requesters interface {
	CheckRequesterTx(context.Context, pgx.Tx, kernel.OrgScope, app.Requester, string, permissions.Permission) error
}

// ArchiveMonth packs the stored documents of one month, or of one of its days,
// with a manifest of digests (B-BR-FIS-254).
type ArchiveMonth struct {
	Pool       *pgxpool.Pool
	Requesters Requesters
	Files      fiscal.ArchiveFiles
}

var (
	_ app.Format                 = ArchiveMonth{}
	_ app.FormatSecondPermission = ArchiveMonth{}
)

func (ArchiveMonth) Kind() string                             { return ArchiveMonthKind }
func (ArchiveMonth) ReadPermission() permissions.Permission   { return readDocument }
func (ArchiveMonth) SecondPermission() permissions.Permission { return exportDocument }
func (ArchiveMonth) MediaType() string                        { return domain.ListMediaType }
func (ArchiveMonth) Limits() domain.Limits {
	return domain.Limits{Rows: maxDocuments, Bytes: domain.MaxBytes, Duration: domain.MaxDuration}
}

type archiveWindow struct {
	Month string `json:"month"`
	Day   string `json:"day,omitempty"`
	since time.Time
	until time.Time
}

// parseWindow accepts a month and optionally one of its days. A month over the
// ceiling of the job can then still leave in parts.
func parseWindow(raw []byte) (archiveWindow, error) {
	var w archiveWindow
	d := json.NewDecoder(bytes.NewReader(raw))
	d.DisallowUnknownFields()
	if d.Decode(&w) != nil {
		return archiveWindow{}, domain.ErrInvalid
	}
	month, ok := fiscal.ArchiveMonth(w.Month)
	if !ok {
		return archiveWindow{}, domain.ErrInvalid
	}
	w.since, w.until = month, month.AddDate(0, 1, 0)
	if w.Day != "" {
		day, err := time.Parse(time.DateOnly, w.Day)
		if err != nil || day.Format("2006-01") != w.Month {
			return archiveWindow{}, domain.ErrInvalid
		}
		w.since, w.until = day, day.AddDate(0, 0, 1)
	}
	again, err := json.Marshal(w)
	if err != nil {
		return archiveWindow{}, domain.ErrInvalid
	}
	// An empty day or another spelling of a key is not the same request.
	if canonical, err := domain.CanonicalParameters(again); err != nil || !bytes.Equal(canonical, raw) {
		return archiveWindow{}, domain.ErrInvalid
	}
	return w, nil
}

func (ArchiveMonth) Canonical(raw []byte) ([]byte, error) {
	if _, err := parseWindow(raw); err != nil {
		return nil, err
	}
	return bytes.Clone(raw), nil
}

type archiveFile struct {
	Name       string `json:"name"`
	DocumentID string `json:"document_id"`
	Model      string `json:"model"`
	Series     int    `json:"series"`
	Number     int64  `json:"number"`
	StartsOn   string `json:"starts_on"`
	Bytes      int64  `json:"bytes"`
	SHA256     string `json:"sha256"`
}

type archiveManifest struct {
	Schema         string `json:"schema"`
	ExportID       string `json:"export_id"`
	OrganizationID string `json:"organization_id"`
	Month          string `json:"month"`
	Day            string `json:"day,omitempty"`
	AsOf           string `json:"as_of"`
	// Environment and Notice travel with the files, outside of the product.
	Environment string        `json:"environment"`
	Notice      string        `json:"notice"`
	Documents   int           `json:"document_count"`
	Files       []archiveFile `json:"files"`
}

func (f ArchiveMonth) Produce(ctx context.Context, in app.ProduceInput, sink *domain.Sink) error {
	if f.Pool == nil || missing(f.Requesters) || missing(f.Files) || sink == nil {
		return app.ErrUnavailable
	}
	if in.Scope.Validate() != nil || in.Requester.Validate() != nil || !domain.ValidID(in.ExportID) || in.AsOf.IsZero() {
		return domain.ErrInvalid
	}
	window, err := parseWindow(in.Parameters)
	if err != nil {
		return err
	}
	org := in.Scope.OrgID().String()
	var rows []db.FiscalArchiveMonthRow
	// The files come from storage after this transaction, so that no lock on
	// the company waits for it. The rows are immutable.
	if err := scoped(ctx, f.Pool, f.Requesters, in, f, func(tx pgx.Tx) error {
		rows, err = db.New(tx).FiscalArchiveMonth(ctx, db.FiscalArchiveMonthParams{OrgID: org, Since: pgtype.Date{Time: window.since, Valid: true},
			UntilAt: pgtype.Date{Time: window.until, Valid: true}, AsOf: pgtype.Timestamptz{Time: in.AsOf.UTC(), Valid: true}, RowLimit: maxDocuments + 1})
		return err
	}); err != nil {
		return err
	}
	pack := zip.NewWriter(sinkWriter{sink})
	files := make([]archiveFile, 0, len(rows))
	for _, row := range rows {
		if err := sink.CountRow(); err != nil {
			return err
		}
		item := fiscal.ArchivedDocument{ID: row.DocumentID, Model: row.Model, Series: int(row.Series), Number: row.DocumentNo}
		object := fiscal.ArchiveObject{DocumentID: row.DocumentID, SHA256: row.ContentSha256, Bytes: int64(row.ContentBytes)}
		raw, err := f.Files.Get(ctx, in.Scope, object)
		// The package is whole or does not exist. A lost file stops it here.
		if err != nil || object.Check(raw) != nil {
			return app.ErrUnavailable
		}
		if err := entry(pack, item.FileName(), in.AsOf, raw); err != nil {
			return err
		}
		files = append(files, archiveFile{Name: item.FileName(), DocumentID: row.DocumentID, Model: row.Model, Series: int(row.Series), Number: row.DocumentNo,
			StartsOn: row.StartsOn, Bytes: object.Bytes, SHA256: object.SHA256})
	}
	manifest, err := json.MarshalIndent(archiveManifest{Schema: ArchiveSchema, ExportID: in.ExportID, OrganizationID: org, Month: window.Month, Day: window.Day,
		AsOf: in.AsOf.UTC().Format(time.RFC3339Nano), Environment: "RESTRICTED_TEST", Notice: "Documentos de teste, sem valor fiscal.", Documents: len(files), Files: files}, "", "  ")
	if err != nil {
		return err
	}
	if err := entry(pack, domain.ListManifestName, in.AsOf, append(manifest, '\n')); err != nil {
		return err
	}
	return pack.Close()
}

// scoped rechecks every declared right of the recorded requester and then
// reads in the same transaction, which cannot write.
func scoped(ctx context.Context, pool *pgxpool.Pool, requesters Requesters, in app.ProduceInput, format app.Format, read func(pgx.Tx) error) error {
	return database.WithOrgTx(ctx, pool, in.Scope, func(tx pgx.Tx) error {
		for _, permission := range app.DataPermissions(format) {
			if err := requesters.CheckRequesterTx(ctx, tx, in.Scope, in.Requester, format.Kind(), permission); err != nil {
				if errors.Is(err, app.ErrRightsLost) {
					return app.ErrRightsLost
				}
				return err
			}
		}
		if _, err := tx.Exec(ctx, `SET TRANSACTION READ ONLY`); err != nil {
			return err
		}
		return read(tx)
	})
}

func entry(pack *zip.Writer, name string, at time.Time, raw []byte) error {
	w, err := pack.CreateHeader(&zip.FileHeader{Name: name, Method: zip.Deflate, Modified: at.UTC()})
	if err != nil {
		return err
	}
	_, err = w.Write(raw)
	return err
}

type sinkWriter struct{ sink *domain.Sink }

var _ io.Writer = sinkWriter{}

func (w sinkWriter) Write(p []byte) (int, error) { return w.sink.Write(p) }

func missing(port any) bool {
	if port == nil {
		return true
	}
	v := reflect.ValueOf(port)
	return v.Kind() == reflect.Pointer && v.IsNil()
}
