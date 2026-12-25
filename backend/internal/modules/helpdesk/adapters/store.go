package adapters

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/jackc/pgx/v5/pgxpool"

	helpdesk "github.com/AlexandreZanata/brazil-fuel-prices/backend/db/queries/helpdesk"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/helpdesk/application"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/helpdesk/domain"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/platform/jobs"
)

// processAttempts and the waits of the processing job cover about an hour of a
// storage that does not answer.
const processAttempts = 5

// Store keeps the helpdesk in PostgreSQL.
type Store struct{ Pool *pgxpool.Pool }

var (
	_ application.Store        = Store{}
	_ application.ProcessStore = Store{}
	_ application.SweepStore   = Store{}
)

func uid(text string) pgtype.UUID {
	var id pgtype.UUID
	// An unreadable identifier stays invalid and matches no row.
	_ = id.Scan(text)
	return id
}

func uids(texts []string) []pgtype.UUID {
	out := make([]pgtype.UUID, len(texts))
	for i, text := range texts {
		out[i] = uid(text)
	}
	return out
}

func idText(id pgtype.UUID) string {
	if !id.Valid {
		return ""
	}
	return id.String()
}

func stamp(t time.Time) pgtype.Timestamptz { return pgtype.Timestamptz{Time: t, Valid: true} }

// failure keeps the refusals of the module and marks everything else as an
// outage.
func failure(err error) error {
	if err == nil {
		return nil
	}
	for _, refusal := range []error{
		application.ErrAuth, application.ErrNotFound, application.ErrConflict, application.ErrOpenLimit,
		application.ErrRateLimited, application.ErrStorageFull, application.ErrCollision,
	} {
		if errors.Is(err, refusal) {
			return err
		}
	}
	return fmt.Errorf("%w: %w", application.ErrUnavailable, err)
}

// missing turns an absent row into the given refusal.
func missing(err, refusal error) error {
	if errors.Is(err, pgx.ErrNoRows) {
		return refusal
	}
	return err
}

func (s Store) tx(ctx context.Context, fn func(pgx.Tx, *helpdesk.Queries) error) error {
	return failure(pgx.BeginFunc(ctx, s.Pool, func(tx pgx.Tx) error { return fn(tx, helpdesk.New(tx)) }))
}

// lockOwner serialises the limits of one account and holds it active, so that
// no row can be added beside a suspension or deletion.
func lockOwner(ctx context.Context, q *helpdesk.Queries, accountID string) error {
	if err := q.LockQuota(ctx, "helpdesk:account:"+accountID); err != nil {
		return err
	}
	_, err := q.LockActiveAccount(ctx, uid(accountID))
	return missing(err, application.ErrAuth)
}

func toReport(row helpdesk.HelpdeskReport) application.Report {
	out := application.Report{
		ID: idText(row.ID), Number: row.Number, Category: domain.Category(row.Category), Subject: row.Subject,
		Status: domain.Status(row.Status), Unread: row.OwnerUnread, AppVersion: row.AppVersion,
		OSVersion: row.OsVersion, DeviceModel: row.DeviceModel, MessageCount: int(row.MessageCount),
		CreatedAt: row.CreatedAt.Time, LastMessageAt: row.LastMessageAt.Time, WaitingSince: row.StatusChangedAt.Time,
		LastAuthor: row.LastMessageAuthor, LastPreview: row.LastMessagePreview,
	}
	if row.ClosedAt.Valid {
		out.ClosedAt = &row.ClosedAt.Time
	}
	return out
}

func toFile(row helpdesk.HelpdeskFile) application.StoredFile {
	out := application.StoredFile{
		File: application.File{
			ID: idText(row.ID), Kind: domain.Kind(row.Kind), State: domain.FileState(row.State),
			Width: int(row.Width), Height: int(row.Height), DurationMillis: row.DurationMs,
			HasThumbnail: row.ThumbnailKey.Valid,
		},
		AccountID: idText(row.AccountID), ReportID: idText(row.ReportID), Declared: row.DeclaredBytes,
		SHA256: row.DeclaredSha256, ReceivedMask: uint64(row.ReceivedMask), FinalKey: row.FinalKey.String,
		CreatedAt: row.CreatedAt.Time, HeldUntil: row.HeldUntil.Time,
		ThumbnailKey: row.ThumbnailKey.String, ThumbnailBytes: row.ThumbnailBytes,
	}
	switch out.State {
	case domain.Ready:
		out.Bytes = row.FinalBytes
	case domain.Reserved, domain.Uploaded:
		out.Bytes = row.DeclaredBytes
	}
	return out
}

// messages reads the messages of a report with their files, oldest first.
func messages(ctx context.Context, q *helpdesk.Queries, report pgtype.UUID) ([]application.Message, error) {
	rows, err := q.ReportMessages(ctx, report)
	if err != nil {
		return nil, err
	}
	files, err := q.ReportFiles(ctx, report)
	if err != nil {
		return nil, err
	}
	attached := map[string][]application.File{}
	for _, file := range files {
		message := idText(file.MessageID)
		attached[message] = append(attached[message], toFile(file).File)
	}
	out := make([]application.Message, len(rows))
	for i, row := range rows {
		id := idText(row.ID)
		out[i] = application.Message{
			ID: id, Author: row.Author, Actor: row.SupportSubject, Body: row.Body,
			CreatedAt: row.CreatedAt.Time, Files: attached[id],
		}
	}
	return out, nil
}

// owned reads a report as its owner sees it.
func owned(ctx context.Context, q *helpdesk.Queries, accountID string, reportID pgtype.UUID) (application.Report, error) {
	row, err := q.OwnerReport(ctx, helpdesk.OwnerReportParams{ID: reportID, AccountID: uid(accountID)})
	if err != nil {
		return application.Report{}, missing(err, application.ErrNotFound)
	}
	report := toReport(row)
	if report.Messages, err = messages(ctx, q, row.ID); err != nil {
		return application.Report{}, err
	}
	for i := range report.Messages {
		report.Messages[i].Actor = ""
	}
	return report, nil
}

func (s Store) ListReports(ctx context.Context, accountID string, after *application.Position, limit int) ([]application.Report, int, error) {
	at, id := time.Date(9999, 1, 1, 0, 0, 0, 0, time.UTC), "ffffffff-ffff-ffff-ffff-ffffffffffff"
	if after != nil {
		at, id = after.At, after.ID
	}
	var out []application.Report
	var open int64
	err := s.tx(ctx, func(_ pgx.Tx, q *helpdesk.Queries) error {
		rows, err := q.ListReports(ctx, helpdesk.ListReportsParams{
			AccountID: uid(accountID), AfterAt: stamp(at), AfterID: uid(id), Batch: int32(limit),
		})
		if err != nil {
			return err
		}
		out = make([]application.Report, len(rows))
		for i, row := range rows {
			out[i] = toReport(row)
		}
		open, err = q.CountOpenReports(ctx, uid(accountID))
		return err
	})
	return out, int(open), err
}

// messageRate refuses an account that already sent its messages of the hour.
func messageRate(ctx context.Context, q *helpdesk.Queries, accountID string, now time.Time) error {
	recent, err := q.RecentOwnerMessages(ctx, helpdesk.RecentOwnerMessagesParams{
		AccountID: uid(accountID), Since: stamp(now.Add(-domain.MessagesWindow)),
	})
	if err != nil {
		return err
	}
	if recent.Total >= domain.MaxMessagesPerWindow {
		return application.Wait{Err: application.ErrRateLimited, After: recent.Oldest.Time.Add(domain.MessagesWindow).Sub(now)}
	}
	return nil
}

// attach binds processed, unused files of the account to one message.
func attach(ctx context.Context, q *helpdesk.Queries, accountID string, report, message pgtype.UUID, ids []string) error {
	if len(ids) == 0 {
		return nil
	}
	files, err := q.LockOwnerFiles(ctx, helpdesk.LockOwnerFilesParams{AccountID: uid(accountID), Ids: uids(ids)})
	if err != nil {
		return err
	}
	if len(files) != len(ids) {
		return application.ErrNotFound
	}
	for _, file := range files {
		if domain.FileState(file.State) != domain.Ready || file.MessageID.Valid {
			return application.ErrConflict
		}
	}
	changed, err := q.AttachFiles(ctx, helpdesk.AttachFilesParams{
		ReportID: report, MessageID: message, AccountID: uid(accountID), Ids: uids(ids),
	})
	if err != nil {
		return err
	}
	if changed != int64(len(ids)) {
		return application.ErrConflict
	}
	return nil
}

func (s Store) CreateReport(ctx context.Context, n application.NewReport) (application.Report, error) {
	var out application.Report
	err := s.tx(ctx, func(_ pgx.Tx, q *helpdesk.Queries) error {
		if err := lockOwner(ctx, q, n.AccountID); err != nil {
			return err
		}
		prior, err := q.ReportByToken(ctx, helpdesk.ReportByTokenParams{AccountID: uid(n.AccountID), ClientToken: uid(n.ClientToken)})
		if err == nil {
			if !bytes.Equal(prior.RequestSha256, n.RequestHash) {
				return application.ErrConflict
			}
			out, err = owned(ctx, q, n.AccountID, prior.ID)
			return err
		}
		if !errors.Is(err, pgx.ErrNoRows) {
			return err
		}
		open, err := q.CountOpenReports(ctx, uid(n.AccountID))
		if err != nil {
			return err
		}
		if open >= domain.MaxOpenReports {
			return application.ErrOpenLimit
		}
		recent, err := q.RecentReports(ctx, helpdesk.RecentReportsParams{
			AccountID: uid(n.AccountID), Since: stamp(n.Now.Add(-domain.NewReportsWindow)),
		})
		if err != nil {
			return err
		}
		if recent.Total >= domain.MaxNewReports {
			return application.Wait{Err: application.ErrRateLimited, After: recent.Oldest.Time.Add(domain.NewReportsWindow).Sub(n.Now)}
		}
		if err := messageRate(ctx, q, n.AccountID, n.Now); err != nil {
			return err
		}
		report, message := uid(n.ID), uid(n.MessageID)
		if err := q.InsertReport(ctx, helpdesk.InsertReportParams{
			ID: report, AccountID: uid(n.AccountID), ClientToken: uid(n.ClientToken), RequestSha256: n.RequestHash,
			Category: string(n.Category), Subject: n.Subject, AppVersion: n.AppVersion, OsVersion: n.OSVersion,
			DeviceModel: n.DeviceModel, Now: stamp(n.Now),
		}); err != nil {
			return err
		}
		if err := q.InsertMessage(ctx, helpdesk.InsertMessageParams{
			ID: message, ReportID: report, AccountID: uid(n.AccountID), Author: "OWNER",
			ClientToken: uid(n.MessageToken), RequestSha256: n.RequestHash, Body: n.Body, Now: stamp(n.Now),
		}); err != nil {
			return err
		}
		if err := attach(ctx, q, n.AccountID, report, message, n.FileIDs); err != nil {
			return err
		}
		if err := q.RecordMessage(ctx, helpdesk.RecordMessageParams{
			ID: report, Status: string(domain.WaitingSupport), StatusChangedAt: stamp(n.Now), LastMessageAt: stamp(n.Now),
			LastMessageAuthor: "OWNER", LastMessagePreview: domain.Preview(n.Body),
		}); err != nil {
			return err
		}
		out, err = owned(ctx, q, n.AccountID, report)
		return err
	})
	return out, err
}

func (s Store) ReadReport(ctx context.Context, accountID, reportID string) (application.Report, error) {
	var out application.Report
	err := s.tx(ctx, func(_ pgx.Tx, q *helpdesk.Queries) error {
		if err := q.MarkReportRead(ctx, helpdesk.MarkReportReadParams{ID: uid(reportID), AccountID: uid(accountID)}); err != nil {
			return err
		}
		var err error
		out, err = owned(ctx, q, accountID, uid(reportID))
		return err
	})
	return out, err
}

func (s Store) Reply(ctx context.Context, n application.NewMessage) (application.Report, error) {
	var out application.Report
	err := s.tx(ctx, func(_ pgx.Tx, q *helpdesk.Queries) error {
		if err := lockOwner(ctx, q, n.AccountID); err != nil {
			return err
		}
		prior, err := q.MessageByToken(ctx, helpdesk.MessageByTokenParams{AccountID: uid(n.AccountID), ClientToken: uid(n.ClientToken)})
		if err == nil {
			// The hash names the report, so a token cannot move between reports.
			if !bytes.Equal(prior.RequestSha256, n.RequestHash) {
				return application.ErrConflict
			}
			out, err = owned(ctx, q, n.AccountID, prior.ReportID)
			return err
		}
		if !errors.Is(err, pgx.ErrNoRows) {
			return err
		}
		report, err := q.LockOwnerReport(ctx, helpdesk.LockOwnerReportParams{ID: uid(n.ReportID), AccountID: uid(n.AccountID)})
		if err != nil {
			return missing(err, application.ErrNotFound)
		}
		status, err := domain.Next(domain.Status(report.Status), domain.UserReplied)
		if err != nil || report.MessageCount >= domain.MaxMessagesPerReport {
			return application.ErrConflict
		}
		if err := messageRate(ctx, q, n.AccountID, n.Now); err != nil {
			return err
		}
		if len(n.FileIDs) > 0 {
			used, err := q.CountReportFiles(ctx, report.ID)
			if err != nil {
				return err
			}
			if used+int64(len(n.FileIDs)) > domain.MaxFilesPerReport {
				return application.ErrConflict
			}
		}
		message := uid(n.ID)
		if err := q.InsertMessage(ctx, helpdesk.InsertMessageParams{
			ID: message, ReportID: report.ID, AccountID: uid(n.AccountID), Author: "OWNER",
			ClientToken: uid(n.ClientToken), RequestSha256: n.RequestHash, Body: n.Body, Now: stamp(n.Now),
		}); err != nil {
			return err
		}
		if err := attach(ctx, q, n.AccountID, report.ID, message, n.FileIDs); err != nil {
			return err
		}
		// A second message does not move the report back in the queue.
		since := stamp(n.Now)
		if domain.Status(report.Status) == status {
			since = report.StatusChangedAt
		}
		if err := q.RecordMessage(ctx, helpdesk.RecordMessageParams{
			ID: report.ID, Status: string(status), StatusChangedAt: since, LastMessageAt: stamp(n.Now),
			LastMessageAuthor: "OWNER", LastMessagePreview: domain.Preview(n.Body),
		}); err != nil {
			return err
		}
		out, err = owned(ctx, q, n.AccountID, report.ID)
		return err
	})
	return out, err
}

func (s Store) CloseReport(ctx context.Context, accountID, reportID string, now time.Time) (application.Report, error) {
	var out application.Report
	err := s.tx(ctx, func(_ pgx.Tx, q *helpdesk.Queries) error {
		report, err := q.LockOwnerReport(ctx, helpdesk.LockOwnerReportParams{ID: uid(reportID), AccountID: uid(accountID)})
		if err != nil {
			return missing(err, application.ErrNotFound)
		}
		if status, err := domain.Next(domain.Status(report.Status), domain.UserClosed); err == nil {
			if err := q.SetReportStatus(ctx, helpdesk.SetReportStatusParams{ID: report.ID, Status: string(status), Now: stamp(now)}); err != nil {
				return err
			}
		}
		if err := q.MarkReportRead(ctx, helpdesk.MarkReportReadParams{ID: report.ID, AccountID: uid(accountID)}); err != nil {
			return err
		}
		out, err = owned(ctx, q, accountID, report.ID)
		return err
	})
	return out, err
}

func (s Store) ReserveFile(ctx context.Context, n application.NewFile) (application.StoredFile, error) {
	var out application.StoredFile
	err := s.tx(ctx, func(tx pgx.Tx, q *helpdesk.Queries) error {
		if err := lockOwner(ctx, q, n.AccountID); err != nil {
			return err
		}
		prior, err := q.FileByToken(ctx, helpdesk.FileByTokenParams{AccountID: uid(n.AccountID), ClientToken: uid(n.ClientToken)})
		switch {
		case err == nil:
			if domain.Kind(prior.Kind) != n.Kind || prior.DeclaredBytes != n.Bytes || prior.DeclaredSha256 != n.SHA256 {
				return application.ErrConflict
			}
			// A lapsed reservation is replaced by a new one, under the same
			// limits as any other.
			retired, err := q.RetireFile(ctx, helpdesk.RetireFileParams{ID: prior.ID, AccountID: prior.AccountID, Now: stamp(n.Now)})
			if err != nil {
				return err
			}
			if retired == 0 {
				out = toFile(prior)
				if out.State == domain.Uploaded {
					return processing(ctx, tx, out.ID, n.Now)
				}
				return nil
			}
		case !errors.Is(err, pgx.ErrNoRows):
			return err
		}
		if err := uploadQuota(ctx, q, n); err != nil {
			return err
		}
		held := n.Now.Add(domain.ReservationHold)
		if err := q.InsertFile(ctx, helpdesk.InsertFileParams{
			ID: uid(n.ID), AccountID: uid(n.AccountID), ClientToken: uid(n.ClientToken), Kind: string(n.Kind),
			DeclaredBytes: n.Bytes, DeclaredSha256: n.SHA256, Now: stamp(n.Now), HeldUntil: stamp(held),
		}); err != nil {
			return err
		}
		out = application.StoredFile{
			File:      application.File{ID: n.ID, Kind: n.Kind, State: domain.Reserved, Bytes: n.Bytes},
			AccountID: n.AccountID, Declared: n.Bytes, SHA256: n.SHA256, CreatedAt: n.Now, HeldUntil: held,
		}
		return nil
	})
	return out, err
}

// uploadQuota applies the limits of B-BR-HELP-05 before a byte is accepted.
func uploadQuota(ctx context.Context, q *helpdesk.Queries, n application.NewFile) error {
	used, err := q.AccountUploads(ctx, helpdesk.AccountUploadsParams{
		AccountID: uid(n.AccountID), HourAgo: stamp(n.Now.Add(-domain.ReservationsWindow)),
		DayAgo: stamp(n.Now.Add(-domain.BytesWindow)), PictureBytes: domain.MaxPictureBytes, Now: stamp(n.Now),
	})
	if err != nil {
		return err
	}
	need := domain.HeldSize(n.Kind, n.Bytes)
	switch {
	case used.Recent >= domain.MaxReservations:
		return application.Wait{Err: application.ErrRateLimited, After: used.RecentOldest.Time.Add(domain.ReservationsWindow).Sub(n.Now)}
	case used.DayBytes+n.Bytes > domain.MaxBytesPerWindow:
		return application.Wait{Err: application.ErrStorageFull, After: used.DayOldest.Time.Add(domain.BytesWindow).Sub(n.Now)}
	case used.WaitingBytes+need > domain.MaxWaitingBytes:
		return application.Wait{Err: application.ErrStorageFull, After: used.WaitingUntil.Time.Sub(n.Now)}
	case used.StoredBytes+need > domain.MaxStoredBytes:
		return application.Wait{Err: application.ErrStorageFull, After: time.Hour}
	}
	// One lock for every account: the budget is shared.
	if err := q.LockQuota(ctx, "helpdesk:budget"); err != nil {
		return err
	}
	held, err := q.HeldBytes(ctx, helpdesk.HeldBytesParams{PictureBytes: domain.MaxPictureBytes, Now: stamp(n.Now)})
	if err != nil {
		return err
	}
	if held+need > n.Budget {
		return application.Wait{Err: application.ErrStorageFull, After: time.Hour}
	}
	return nil
}

func (s Store) OwnerFile(ctx context.Context, accountID, fileID string) (application.StoredFile, error) {
	row, err := helpdesk.New(s.Pool).OwnerFile(ctx, helpdesk.OwnerFileParams{ID: uid(fileID), AccountID: uid(accountID)})
	if err != nil {
		return application.StoredFile{}, failure(missing(err, application.ErrNotFound))
	}
	return toFile(row), nil
}

func (s Store) FileByID(ctx context.Context, fileID string) (application.StoredFile, error) {
	row, err := helpdesk.New(s.Pool).FileByID(ctx, uid(fileID))
	if err != nil {
		return application.StoredFile{}, failure(missing(err, application.ErrNotFound))
	}
	return toFile(row), nil
}

func (s Store) MarkPart(ctx context.Context, fileID string, index int, now time.Time) error {
	q := helpdesk.New(s.Pool)
	changed, err := q.MarkPart(ctx, helpdesk.MarkPartParams{
		ID: uid(fileID), Bit: 1 << uint(index), Now: stamp(now), HeldUntil: stamp(now.Add(domain.PartialUploadHold)),
	})
	if err != nil {
		return failure(err)
	}
	if changed == 1 {
		return nil
	}
	file, err := s.FileByID(ctx, fileID)
	if err != nil {
		return err
	}
	if file.Received(index) {
		return nil
	}
	return application.ErrConflict
}

func (s Store) CompleteFile(ctx context.Context, accountID, fileID string, now time.Time) (application.StoredFile, error) {
	var out application.StoredFile
	err := s.tx(ctx, func(tx pgx.Tx, q *helpdesk.Queries) error {
		row, err := q.LockOwnerFile(ctx, helpdesk.LockOwnerFileParams{ID: uid(fileID), AccountID: uid(accountID)})
		if err != nil {
			return missing(err, application.ErrNotFound)
		}
		out = toFile(row)
		switch {
		case out.State == domain.Uploaded:
			return processing(ctx, tx, out.ID, now)
		case out.State != domain.Reserved:
			return nil
		}
		every := uint64(1)<<uint(domain.PartCount(row.DeclaredBytes)) - 1
		if out.ReceivedMask&every != every || !out.HeldUntil.After(now) {
			return application.ErrConflict
		}
		if err := q.MarkUploaded(ctx, row.ID); err != nil {
			return err
		}
		out.State = domain.Uploaded
		return processing(ctx, tx, out.ID, now)
	})
	return out, err
}

// processing queues the job that turns an uploaded file into a served one. A
// file has one job, so one that used every attempt is put back.
func processing(ctx context.Context, tx pgx.Tx, fileID string, now time.Time) error {
	payload, err := json.Marshal(map[string]any{"version": 1, "file_id": fileID})
	if err != nil {
		return err
	}
	job, err := jobs.Enqueue(ctx, tx, application.ProcessKind, payload, application.ProcessKind+":"+fileID, processAttempts, now)
	if err != nil || job.Status != "dead" {
		return err
	}
	if err := jobs.ReplayDeadTx(ctx, tx, job.ID, "helpdesk: the owner sent the file again"); !errors.Is(err, jobs.ErrNotDead) {
		return err
	}
	return nil
}

func (s Store) QueuePurge(ctx context.Context, key string, due time.Time) error {
	return failure(helpdesk.New(s.Pool).QueuePurge(ctx, helpdesk.QueuePurgeParams{ObjectKey: key, DueAt: stamp(due)}))
}

func (s Store) FinishReady(ctx context.Context, fileID string, done application.Processed) (bool, error) {
	var kept bool
	err := s.tx(ctx, func(_ pgx.Tx, q *helpdesk.Queries) error {
		// The row may be gone with its account; the key then stays queued.
		if _, err := q.LockFile(ctx, uid(fileID)); err != nil {
			return missing(err, nil)
		}
		changed, err := q.MarkReady(ctx, helpdesk.MarkReadyParams{
			ID: uid(fileID), FinalKey: done.Key, FinalBytes: done.Bytes, Width: int32(done.Width),
			Height: int32(done.Height), DurationMs: done.DurationMillis,
			ThumbnailKey: pgtype.Text{String: done.ThumbnailKey, Valid: done.ThumbnailKey != ""}, ThumbnailBytes: done.ThumbnailBytes,
		})
		if err != nil || changed == 0 {
			return err
		}
		kept = true
		// A copy that was not stored keeps its key queued.
		if done.ThumbnailKey != "" {
			if err := q.ForgetPurge(ctx, done.ThumbnailKey); err != nil {
				return err
			}
		}
		return q.ForgetPurge(ctx, done.Key)
	})
	return kept && err == nil, err
}

func (s Store) Refuse(ctx context.Context, fileID string) error {
	_, err := helpdesk.New(s.Pool).MarkRefused(ctx, uid(fileID))
	return failure(err)
}

func (s Store) CloseQuiet(ctx context.Context, now time.Time, batch int) (int64, error) {
	closed, err := helpdesk.New(s.Pool).CloseQuietReports(ctx, helpdesk.CloseQuietReportsParams{
		Now: stamp(now), ResolvedBefore: stamp(now.Add(-domain.ResolvedCloses)),
		WaitingBefore: stamp(now.Add(-domain.UnansweredCloses)), Batch: int32(batch),
	})
	return closed, failure(err)
}

func (s Store) RemoveFiles(ctx context.Context, uploadedBefore, closedBefore time.Time, batch int) (int64, error) {
	q := helpdesk.New(s.Pool)
	aged, err := q.RemoveAgedFiles(ctx, helpdesk.RemoveAgedFilesParams{Before: stamp(uploadedBefore), Batch: int32(batch)})
	if err != nil {
		return 0, failure(err)
	}
	closed, err := q.RemoveClosedFiles(ctx, helpdesk.RemoveClosedFilesParams{Before: stamp(closedBefore), Batch: int32(batch)})
	return aged + closed, failure(err)
}

func (s Store) DeleteReports(ctx context.Context, closedBefore time.Time, batch int) (int64, error) {
	deleted, err := helpdesk.New(s.Pool).DeleteOldReports(ctx, helpdesk.DeleteOldReportsParams{Before: stamp(closedBefore), Batch: int32(batch)})
	return deleted, failure(err)
}

func (s Store) ReleaseLapsedUploads(ctx context.Context, now time.Time, batch int) ([]application.ExpiredUpload, error) {
	rows, err := helpdesk.New(s.Pool).ReleaseLapsedUploads(ctx, helpdesk.ReleaseLapsedUploadsParams{Now: stamp(now), Batch: int32(batch)})
	if err != nil {
		return nil, failure(err)
	}
	out := make([]application.ExpiredUpload, len(rows))
	for i, row := range rows {
		out[i] = application.ExpiredUpload{ID: idText(row.ID), Bytes: row.DeclaredBytes}
	}
	return out, nil
}

func (s Store) ExpireUploads(ctx context.Context, createdBefore time.Time, batch int) ([]application.ExpiredUpload, error) {
	rows, err := helpdesk.New(s.Pool).ExpireUploads(ctx, helpdesk.ExpireUploadsParams{Before: stamp(createdBefore), Batch: int32(batch)})
	if err != nil {
		return nil, failure(err)
	}
	out := make([]application.ExpiredUpload, len(rows))
	for i, row := range rows {
		out[i] = application.ExpiredUpload{ID: idText(row.ID), Bytes: row.DeclaredBytes}
	}
	return out, nil
}

func (s Store) DeleteExpiredAccess(ctx context.Context, now time.Time) error {
	q := helpdesk.New(s.Pool)
	if _, err := q.DeleteExpiredCodes(ctx, stamp(now)); err != nil {
		return failure(err)
	}
	_, err := q.DeleteExpiredSessions(ctx, stamp(now))
	return failure(err)
}

func (s Store) DuePurge(ctx context.Context, now time.Time, batch int) ([]string, error) {
	keys, err := helpdesk.New(s.Pool).DuePurge(ctx, helpdesk.DuePurgeParams{Now: stamp(now), Batch: int32(batch)})
	return keys, failure(err)
}

func (s Store) ForgetPurge(ctx context.Context, key string) error {
	return failure(helpdesk.New(s.Pool).ForgetPurge(ctx, key))
}

func (s Store) ReplaceCode(ctx context.Context, accountID, familyID, codeHash string, now, expires time.Time) error {
	return s.tx(ctx, func(_ pgx.Tx, q *helpdesk.Queries) error {
		if _, err := q.LockActiveAccount(ctx, uid(accountID)); err != nil {
			return missing(err, application.ErrAuth)
		}
		// Signing out everywhere waits for this lock and then removes the code.
		live, err := q.LockSessionFamily(ctx, helpdesk.LockSessionFamilyParams{ID: uid(familyID), AccountID: uid(accountID)})
		if err != nil {
			return missing(err, application.ErrAuth)
		}
		if !live {
			return application.ErrAuth
		}
		err = q.ReplaceCode(ctx, helpdesk.ReplaceCodeParams{
			CodeSha256: codeHash, AccountID: uid(accountID), Now: stamp(now), ExpiresAt: stamp(expires),
		})
		var database *pgconn.PgError
		if errors.As(err, &database) && database.Code == "23505" {
			return application.ErrCollision
		}
		return err
	})
}

func (s Store) OpenSession(ctx context.Context, codeHash, tokenHash string, now, expires time.Time) (string, error) {
	var name string
	err := s.tx(ctx, func(_ pgx.Tx, q *helpdesk.Queries) error {
		account, err := q.CodeAccount(ctx, helpdesk.CodeAccountParams{CodeSha256: codeHash, Now: stamp(now)})
		if err != nil {
			return missing(err, application.ErrAuth)
		}
		// The account first, as a deletion takes them in this order.
		if name, err = q.LockActiveAccount(ctx, account); err != nil {
			return missing(err, application.ErrAuth)
		}
		consumed, err := q.ConsumeCode(ctx, helpdesk.ConsumeCodeParams{CodeSha256: codeHash, Now: stamp(now)})
		if err != nil {
			return err
		}
		if consumed != 1 {
			return application.ErrAuth
		}
		return q.InsertSession(ctx, helpdesk.InsertSessionParams{
			TokenSha256: tokenHash, AccountID: account, Now: stamp(now), ExpiresAt: stamp(expires),
		})
	})
	if err != nil {
		return "", err
	}
	return name, nil
}

func (s Store) SessionAccount(ctx context.Context, tokenHash string, now time.Time) (string, error) {
	account, err := helpdesk.New(s.Pool).SessionAccount(ctx, helpdesk.SessionAccountParams{TokenSha256: tokenHash, Now: stamp(now)})
	if err != nil {
		return "", failure(missing(err, application.ErrAuth))
	}
	return idText(account), nil
}

func (s Store) EndSession(ctx context.Context, tokenHash string) error {
	return failure(helpdesk.New(s.Pool).EndSession(ctx, tokenHash))
}
