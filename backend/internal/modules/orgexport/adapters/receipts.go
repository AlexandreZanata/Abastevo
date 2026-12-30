package adapters

import (
	"context"

	q "github.com/AlexandreZanata/brazil-fuel-prices/backend/db/queries/orgexport"
	app "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/orgexport/application"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/orgexport/domain"
	"github.com/jackc/pgx/v5"
)

// One lookup per list, only for published PDFs. Even a READY PDF from before
// the issuance ledger has no serial unless registered at publication.
func attachSerials(ctx context.Context, tx pgx.Tx, views []*app.View) error {
	var files []string
	for _, v := range views {
		if v.MediaType == "application/pdf" && (v.State == domain.Ready || v.State == domain.Expired) {
			files = append(files, v.SHA256)
		}
	}
	if len(files) == 0 {
		return nil
	}
	found, err := q.New(tx).RegisteredFiles(ctx, files)
	if err != nil {
		return err
	}
	registered := make(map[string]bool, len(found))
	for _, hash := range found {
		registered[hash] = true
	}
	for _, v := range views {
		if registered[v.SHA256] {
			v.ReportSerial = domain.ReportSerial(v.ExportID)
			if err := v.Validate(); err != nil {
				return err
			}
		}
	}
	return nil
}

func issueReport(ctx context.Context, tx pgx.Tx, o domain.Object, p *domain.ReportProof) error {
	if o.MediaType != "application/pdf" {
		if p != nil {
			return domain.ErrIntegrity
		}
		return nil
	}
	if p == nil || p.File != o.SHA256 || !p.ValidFor(o.ExportID) {
		return domain.ErrIntegrity
	}
	in := q.IssueReportParams{OrgID: o.OrgID, ID: o.ExportID, SerialHash: domain.SerialHash(p.Serial), FileSha256: p.File}
	for _, page := range p.Pages {
		in.TextSha256 = append(in.TextSha256, page.Text)
		in.ImageSha256 = append(in.ImageSha256, page.Image)
	}
	n, err := q.New(tx).IssueReport(ctx, in)
	if err != nil {
		return err
	}
	if n != 1 {
		return domain.ErrIntegrity
	}
	return nil
}

// PublishedReport never enters an organization scope or reads a job row.
func (s *Store) PublishedReport(ctx context.Context, hash string) (app.Publication, error) {
	if s == nil || s.Pool == nil || !domain.ValidSHA256(hash) {
		return app.Publication{}, app.ErrUnavailable
	}
	row, err := q.New(s.Pool).ReportProof(ctx, hash)
	if err != nil {
		return app.Publication{}, storeError(ctx, err)
	}
	if len(row.TextSha256) != len(row.ImageSha256) || len(row.TextSha256) > domain.MaxReportPages {
		return app.Publication{}, app.ErrUnavailable
	}
	p := app.Publication{IssuedAt: instant(row.IssuedAt), File: row.FileSha256}
	for i, text := range row.TextSha256 {
		p.Pages = append(p.Pages, domain.PageProof{Text: text, Image: row.ImageSha256[i]})
	}
	return p, nil
}
