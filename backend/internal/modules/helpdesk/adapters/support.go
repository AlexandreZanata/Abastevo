package adapters

import (
	"context"
	"crypto/sha256"
	"time"

	"github.com/jackc/pgx/v5"

	helpdesk "github.com/AlexandreZanata/brazil-fuel-prices/backend/db/queries/helpdesk"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/helpdesk/application"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/helpdesk/domain"
)

// ReplyNotice is what the owner is told about a support answer.
type ReplyNotice struct {
	AccountID string
	ReportID  string
	MessageID string
	Number    int64
	Subject   string
}

// SupportAnswer is an audited reply of one administrator.
type SupportAnswer struct {
	ReportID  string
	MessageID string
	Token     string
	Actor     string
	Body      string
	Resolve   bool
	Now       time.Time
}

// Queue returns reports of one state, the longest waiting first. It joins the
// account for its public name only (B-BR-HELP-07).
func (s Store) Queue(ctx context.Context, status domain.Status, after *application.Position, limit int) ([]application.Report, error) {
	at, id := time.Date(1, 1, 1, 0, 0, 0, 0, time.UTC), "00000000-0000-0000-0000-000000000000"
	if after != nil {
		at, id = after.At, after.ID
	}
	rows, err := helpdesk.New(s.Pool).SupportQueue(ctx, helpdesk.SupportQueueParams{
		Status: string(status), AfterAt: stamp(at), AfterID: uid(id), Batch: int32(limit),
	})
	if err != nil {
		return nil, failure(err)
	}
	out := make([]application.Report, len(rows))
	for i, row := range rows {
		out[i] = application.Report{
			ID: idText(row.ID), Number: row.Number, Category: domain.Category(row.Category), Subject: row.Subject,
			Status: domain.Status(row.Status), PublicName: row.PublicName, MessageCount: int(row.MessageCount),
			CreatedAt: row.CreatedAt.Time, LastMessageAt: row.LastMessageAt.Time, WaitingSince: row.StatusChangedAt.Time,
			LastAuthor: row.LastMessageAuthor, LastPreview: row.LastMessagePreview,
		}
	}
	return out, nil
}

// SupportReport reads a report with its authors. It leaves the owner's unread
// mark alone.
func (s Store) SupportReport(ctx context.Context, reportID string) (application.Report, error) {
	var out application.Report
	err := s.tx(ctx, func(_ pgx.Tx, q *helpdesk.Queries) error {
		row, err := q.SupportReport(ctx, uid(reportID))
		if err != nil {
			return missing(err, application.ErrNotFound)
		}
		out = application.Report{
			ID: idText(row.ID), Number: row.Number, Category: domain.Category(row.Category), Subject: row.Subject,
			Status: domain.Status(row.Status), PublicName: row.PublicName, MessageCount: int(row.MessageCount),
			CreatedAt: row.CreatedAt.Time, LastMessageAt: row.LastMessageAt.Time, AppVersion: row.AppVersion,
			OSVersion: row.OsVersion, DeviceModel: row.DeviceModel,
		}
		if row.ClosedAt.Valid {
			out.ClosedAt = &row.ClosedAt.Time
		}
		out.Messages, err = messages(ctx, q, row.ID)
		return err
	})
	return out, err
}

// Answer adds a support message inside the audited transaction and hands the
// notice to notify, which commits or rolls back with it.
func (s Store) Answer(ctx context.Context, tx pgx.Tx, a SupportAnswer, notify func(context.Context, pgx.Tx, ReplyNotice) error) (domain.Status, error) {
	q := helpdesk.New(tx)
	report, err := q.LockReport(ctx, uid(a.ReportID))
	if err != nil {
		return "", failure(missing(err, application.ErrNotFound))
	}
	status, err := domain.Next(domain.Status(report.Status), domain.SupportReplied)
	if err == nil && a.Resolve {
		status, err = domain.Next(status, domain.SupportResolved)
	}
	if err != nil || report.MessageCount >= domain.MaxMessagesPerReport {
		return "", application.ErrConflict
	}
	hash := sha256.Sum256([]byte(a.Body))
	if err := q.InsertMessage(ctx, helpdesk.InsertMessageParams{
		ID: uid(a.MessageID), ReportID: report.ID, AccountID: report.AccountID, Author: "SUPPORT",
		SupportSubject: a.Actor, ClientToken: uid(a.Token), RequestSha256: hash[:], Body: a.Body, Now: stamp(a.Now),
	}); err != nil {
		return "", failure(err)
	}
	if err := q.RecordMessage(ctx, helpdesk.RecordMessageParams{
		ID: report.ID, Status: string(status), StatusChangedAt: stamp(a.Now), LastMessageAt: stamp(a.Now), OwnerUnread: true,
		LastMessageAuthor: "SUPPORT", LastMessagePreview: domain.Preview(a.Body),
	}); err != nil {
		return "", failure(err)
	}
	if err := notify(ctx, tx, ReplyNotice{
		AccountID: idText(report.AccountID), ReportID: idText(report.ID), MessageID: a.MessageID,
		Number: report.Number, Subject: report.Subject,
	}); err != nil {
		return "", failure(err)
	}
	return status, nil
}

// Decide resolves or closes a report inside the audited transaction.
func (s Store) Decide(ctx context.Context, tx pgx.Tx, reportID string, event domain.Event, now time.Time) (domain.Status, error) {
	q := helpdesk.New(tx)
	report, err := q.LockReport(ctx, uid(reportID))
	if err != nil {
		return "", failure(missing(err, application.ErrNotFound))
	}
	status, err := domain.Next(domain.Status(report.Status), event)
	if err != nil {
		return "", application.ErrConflict
	}
	if err := q.SetReportStatus(ctx, helpdesk.SetReportStatusParams{ID: report.ID, Status: string(status), Now: stamp(now)}); err != nil {
		return "", failure(err)
	}
	return status, nil
}

// AttachedFile reads a processed file that a message carries, inside the
// transaction that audits its opening. Unsent files stay private.
func (s Store) AttachedFile(ctx context.Context, tx pgx.Tx, fileID string) (application.StoredFile, error) {
	row, err := helpdesk.New(tx).SupportFile(ctx, uid(fileID))
	if err != nil {
		return application.StoredFile{}, failure(missing(err, application.ErrNotFound))
	}
	file := toFile(row)
	if file.State != domain.Ready {
		return application.StoredFile{}, application.ErrNotFound
	}
	return file, nil
}

// WaitingCount counts the reports that wait for support.
func (s Store) WaitingCount(ctx context.Context) (int64, error) {
	count, err := helpdesk.New(s.Pool).CountWaitingSupport(ctx)
	return count, failure(err)
}
