package application

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"hash"
	"time"

	"github.com/jackc/pgx/v5"

	domain "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/privacy/domain"
)

// AccountExportStore persists account exports. Every write checks, in its own
// short transaction, that the account is still active.
type AccountExportStore interface {
	// Create returns the open request of the account, or stores r with its
	// job. The bool is true when an open request was returned.
	Create(ctx context.Context, r domain.AccountExport, now time.Time, enqueue func(context.Context, pgx.Tx) error) (domain.AccountExport, bool, error)
	// Load is the worker read; Find is owner scoped, "" meaning the latest.
	Load(ctx context.Context, id string) (domain.AccountExport, error)
	Find(ctx context.Context, accountID, id string) (domain.AccountExport, error)
	Append(ctx context.Context, r domain.AccountExport, attempt string, seq int, body []byte) error
	Finish(ctx context.Context, r domain.AccountExport) error
	Discard(ctx context.Context, id, attempt string) error
	Chunk(ctx context.Context, r domain.AccountExport, seq int) ([]byte, error)
}

// AccountSection names one part of the document and its lists.
type AccountSection struct {
	Name  string
	Lists []string
}

// AccountSource reads the data of one account in keyset pages. A nil cursor
// starts a list. Every page filters by the owner.
type AccountSource interface {
	Sections() []AccountSection
	Page(ctx context.Context, accountID, section, list string, after []string, limit int) (rows []json.RawMessage, next []string, err error)
}

// AccountExportPorts wires the account export use cases.
type AccountExportPorts struct {
	Clock   func() time.Time
	NewID   func() (string, error)
	Store   AccountExportStore
	Source  AccountSource
	Enqueue func(ctx context.Context, tx pgx.Tx, exportID string) error
}

// accountDataNotIncluded names the personal data this format does not carry.
var accountDataNotIncluded = []string{
	"station_ratings_and_comments", "public_contributor_and_driver_profiles", "driver_private_records",
	"station_claims_and_representations", "charging_contributions", "quality_reports", "safety_blocks_and_reports",
	"notifications", "organization_records", "payments_and_product_billing", "evidence_photos", "training_consent",
	"station_corrections_and_suggestions", "price_report_votes", "revendas_publications", "commercial_api_workspaces",
	"trust_history", "contributor_privacy_requests", "staff_records", "help_report_attachments",
}

func (p AccountExportPorts) now() time.Time {
	if p.Clock != nil {
		return p.Clock().UTC()
	}
	return time.Now().UTC()
}

// RequestAccountExport opens one export for a session owner (EXP-02, EXP-03).
func RequestAccountExport(ctx context.Context, p AccountExportPorts, accountID string) (domain.AccountExport, bool, error) {
	if accountID == "" {
		return domain.AccountExport{}, false, ErrUnauthorized
	}
	id, err := p.NewID()
	if err != nil {
		return domain.AccountExport{}, false, err
	}
	now := p.now()
	return p.Store.Create(ctx, domain.AccountExport{ID: id, AccountID: accountID, Status: domain.StatusRequested, RequestedAt: now}, now,
		func(ctx context.Context, tx pgx.Tx) error { return p.Enqueue(ctx, tx, id) })
}

// AccountExportStatus reads one export of its owner.
func AccountExportStatus(ctx context.Context, p AccountExportPorts, accountID, id string) (domain.AccountExport, bool, error) {
	if accountID == "" {
		return domain.AccountExport{}, false, ErrUnauthorized
	}
	r, err := p.Store.Find(ctx, accountID, id)
	if err != nil {
		return domain.AccountExport{}, false, err
	}
	now := p.now()
	if r.Abandoned(now) {
		r.Status = domain.StatusFailed
	}
	return r, errors.Is(r.Downloadable(now), domain.ErrExpired), nil
}

// OpenAccountExport returns an export whose parts may be sent to its owner.
func OpenAccountExport(ctx context.Context, p AccountExportPorts, accountID, id string) (domain.AccountExport, error) {
	if accountID == "" {
		return domain.AccountExport{}, ErrUnauthorized
	}
	r, err := p.Store.Find(ctx, accountID, id)
	if err != nil {
		return domain.AccountExport{}, err
	}
	return r, r.Downloadable(p.now())
}

// BuildAccountExport writes the document of one open request part by part.
// Finished, abandoned, removed and erased requests end without an error, so duplicate
// deliveries converge; a read or write failure is retried by the job.
func BuildAccountExport(ctx context.Context, p AccountExportPorts, id string) error {
	r, err := p.Store.Load(ctx, id)
	if errors.Is(err, domain.ErrNotFound) {
		return nil
	}
	if err != nil || r.Status != domain.StatusRequested || r.Abandoned(p.now()) {
		return err
	}
	attempt, err := p.NewID()
	if err != nil {
		return err
	}
	now := p.now()
	out := &partWriter{ctx: ctx, store: p.Store, request: r, attempt: attempt, sum: sha256.New()}
	err = writeAccountDocument(ctx, p, out, now)
	if err == nil {
		r.Status, r.Attempt, r.Chunks, r.SizeBytes = domain.StatusReady, attempt, out.seq, out.size
		r.SHA256 = hex.EncodeToString(out.sum.Sum(nil))
		r.ReadyAt, r.ExpiresAt = now, now.Add(domain.DownloadTTL)
		err = p.Store.Finish(ctx, r)
	}
	if err == nil {
		return nil
	}
	// A cancelled build still removes its own parts.
	cleanup, cancel := context.WithTimeout(context.WithoutCancel(ctx), accountCleanupTimeout)
	defer cancel()
	discard := p.Store.Discard(cleanup, id, attempt)
	if errors.Is(err, domain.ErrExportGone) {
		return discard
	}
	return errors.Join(err, discard)
}

const accountCleanupTimeout = 5 * time.Second

// accountTrailerBytes is kept free for the closing lists.
const accountTrailerBytes = 8 << 10

func writeAccountDocument(ctx context.Context, p AccountExportPorts, out *partWriter, now time.Time) error {
	head, err := json.Marshal(map[string]string{"format": domain.AccountExportFormat, "account_id": out.request.AccountID, "generated_at": now.Format(time.RFC3339)})
	if err != nil {
		return err
	}
	if err := out.text(string(head[:len(head)-1]) + `,"sections":{`); err != nil {
		return err
	}
	capped := []string{}
	for i, section := range p.Source.Sections() {
		if err := out.text(comma(i) + `"` + section.Name + `":{`); err != nil {
			return err
		}
		for j, list := range section.Lists {
			if err := out.text(comma(j) + `"` + list + `":[`); err != nil {
				return err
			}
			cut, err := writeAccountList(ctx, p.Source, out, section.Name, list)
			if err != nil {
				return err
			}
			if cut {
				capped = append(capped, section.Name+"."+list)
			}
			if err := out.text("]"); err != nil {
				return err
			}
		}
		if err := out.text("}"); err != nil {
			return err
		}
	}
	tail, err := json.Marshal(struct {
		Capped  []string `json:"capped"`
		Missing []string `json:"not_included"`
	}{capped, accountDataNotIncluded})
	if err != nil {
		return err
	}
	if err := out.text("}," + string(tail[1:])); err != nil {
		return err
	}
	return out.flush()
}

// writeAccountList reports whether a bound cut the list.
func writeAccountList(ctx context.Context, source AccountSource, out *partWriter, section, list string) (bool, error) {
	var after []string
	for count := 0; ; {
		limit := min(domain.AccountExportPageSize, domain.AccountExportMaxRows+1-count)
		rows, next, err := source.Page(ctx, out.request.AccountID, section, list, after, limit)
		if err != nil {
			return false, err
		}
		for _, row := range rows {
			if count == domain.AccountExportMaxRows || out.size+int64(out.buffer.Len()+len(row)) > domain.AccountExportMaxBytes-accountTrailerBytes {
				return true, nil
			}
			if err := out.text(comma(count) + string(row)); err != nil {
				return false, err
			}
			count++
		}
		if len(rows) < limit {
			return false, nil
		}
		after = next
	}
}

func comma(i int) string {
	if i == 0 {
		return ""
	}
	return ","
}

// partWriter cuts the document into stored parts and hashes it as it goes.
type partWriter struct {
	ctx     context.Context
	store   AccountExportStore
	request domain.AccountExport
	attempt string
	buffer  bytes.Buffer
	sum     hash.Hash
	size    int64
	seq     int
}

func (w *partWriter) text(s string) error {
	w.buffer.WriteString(s)
	for w.buffer.Len() >= domain.AccountExportChunkBytes {
		if err := w.emit(w.buffer.Next(domain.AccountExportChunkBytes)); err != nil {
			return err
		}
	}
	return nil
}

func (w *partWriter) flush() error {
	if w.buffer.Len() == 0 {
		return nil
	}
	return w.emit(w.buffer.Next(w.buffer.Len()))
}

func (w *partWriter) emit(part []byte) error {
	if err := w.store.Append(w.ctx, w.request, w.attempt, w.seq, part); err != nil {
		return err
	}
	w.sum.Write(part)
	w.size += int64(len(part))
	w.seq++
	return nil
}
