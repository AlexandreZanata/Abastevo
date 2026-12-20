// Package adapters joins Pauta billing transactions. No affiliate action
// independently authorizes a payment, refund, account or plan.
package adapters

import (
	"context"
	"crypto/sha256"
	"errors"
	"time"

	q "github.com/AlexandreZanata/brazil-fuel-prices/backend/db/queries/pautaaffiliate"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/pautaaffiliate/domain"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
)

type Store struct {
	Enabled   bool
	CookieKey []byte
}

func uid(text string) (pgtype.UUID, error) {
	var id pgtype.UUID
	if id.Scan(text) != nil || id.String() != text || id.Bytes == [16]byte{} {
		return pgtype.UUID{}, domain.ErrInvalid
	}
	return id, nil
}

func invoiceDigest(invoice string) []byte {
	sum := sha256.Sum256([]byte("pauta-invoice-v1\x00" + invoice))
	return sum[:]
}

// Capture is called only at reservation, after billing has locked the
// authenticated buyer. A new referral cannot rewrite a checkout in progress.
func (s Store) Capture(ctx context.Context, tx pgx.Tx, accountID, checkoutID, raw, cookie string) error {
	code, source, err := s.referral(raw, cookie, time.Now())
	if err != nil || code == "" {
		return err
	}
	buyer, err := uid(accountID)
	if err != nil {
		return err
	}
	checkout, err := uid(checkoutID)
	if err != nil || tx == nil {
		return domain.ErrInvalid
	}
	db := q.New(tx)
	partner, err := db.LockPartner(ctx, code)
	if err != nil && !errors.Is(err, pgx.ErrNoRows) {
		return err
	}
	if err != nil || !partner.Active || partner.OwnerStatus != "active" || partner.PartnerID == buyer {
		if source == "cookie" {
			return nil
		}
		return domain.ErrInvalid
	}
	n, err := db.BindCheckout(ctx, q.BindCheckoutParams{
		Code: code, PartnerID: partner.PartnerID, ReferralSource: source, Rate: partner.Bps, CheckoutID: checkout, BuyerID: buyer,
	})
	if err != nil || n == 1 {
		return err
	}
	existing, err := db.CaptureByCheckout(ctx, checkout)
	if err != nil && !errors.Is(err, pgx.ErrNoRows) {
		return err
	}
	if err != nil || existing.BuyerID != buyer || existing.Code != code || existing.Source != source {
		return domain.ErrInvalid
	}
	return nil
}

// Settle runs in the canonical paid-invoice transaction, never on redirect.
func (s Store) Settle(ctx context.Context, tx pgx.Tx, accountID, checkoutID, invoiceID string, gross int64) error {
	if !s.Enabled {
		return nil
	}
	buyer, err := uid(accountID)
	if err != nil {
		return err
	}
	checkout, err := uid(checkoutID)
	if err != nil || tx == nil || invoiceID == "" {
		return domain.ErrInvalid
	}
	db := q.New(tx)
	capture, err := db.CaptureByCheckout(ctx, checkout)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil
	}
	if err != nil {
		return err
	}
	if capture.BuyerID != buyer {
		return domain.ErrInvalid
	}
	partner, err := db.LockPartner(ctx, capture.Code)
	if err != nil {
		return err
	}
	if !partner.Active || partner.OwnerStatus != "active" {
		return nil
	}
	amount, err := domain.Commission(gross, 0, capture.Bps)
	if err != nil {
		return err
	}
	digest := invoiceDigest(invoiceID)
	n, err := db.CreditInvoice(ctx, q.CreditInvoiceParams{
		InvoiceDigest: digest, CheckoutID: checkout, Bps: capture.Bps, Gross: gross, Commission: amount,
	})
	if err != nil || n == 1 {
		return err
	}
	existing, err := db.GetCredit(ctx, digest)
	if err != nil {
		return err
	}
	if existing.CheckoutID != checkout || existing.Gross != gross || existing.Bps != capture.Bps {
		return domain.ErrInvalid
	}
	return nil
}

// Reverse remains available even with new referrals disabled. Billing holds
// the canonical invoice lock, so the cumulative refund is authoritative.
func (s Store) Reverse(ctx context.Context, tx pgx.Tx, invoiceID string, refundedTotal int64) error {
	if tx == nil || invoiceID == "" || refundedTotal <= 0 {
		return domain.ErrInvalid
	}
	db := q.New(tx)
	digest := invoiceDigest(invoiceID)
	credit, err := db.GetCredit(ctx, digest)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil
	}
	if err != nil {
		return err
	}
	remaining, err := domain.Commission(credit.Gross, refundedTotal, credit.Bps)
	if err != nil {
		return err
	}
	return db.ReverseInvoice(ctx, q.ReverseInvoiceParams{
		Digest: digest, Gross: credit.Gross, Bps: credit.Bps, Refunded: refundedTotal, Remaining: remaining,
	})
}

// VerifyPending permits a retry with the captured code but never lets a
// later explicit entry replace or retroactively add a checkout attribution.
func (s Store) VerifyPending(ctx context.Context, tx pgx.Tx, accountID, checkoutID, raw string) error {
	if raw == "" {
		return nil
	}
	code, err := domain.Code(raw)
	if err != nil || !s.Enabled || tx == nil {
		return domain.ErrInvalid
	}
	buyer, err := uid(accountID)
	if err != nil {
		return err
	}
	checkout, err := uid(checkoutID)
	if err != nil {
		return err
	}
	db := q.New(tx)
	capture, err := db.CaptureByCheckout(ctx, checkout)
	if err != nil && !errors.Is(err, pgx.ErrNoRows) {
		return err
	}
	if err != nil || capture.BuyerID != buyer || capture.Code != code {
		return domain.ErrInvalid
	}
	partner, err := db.LockPartner(ctx, code)
	if err != nil {
		return err
	}
	if !partner.Active || partner.OwnerStatus != "active" || partner.PartnerID == buyer {
		return domain.ErrInvalid
	}
	return nil
}
