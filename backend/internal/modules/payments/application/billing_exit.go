package application

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/payments/domain"
)

const (
	billingExitLeaseTTL = 30 * time.Second
	// billingExitAttempts is the limit of payment_billing_exit_sources.attempts.
	billingExitAttempts = 20
	// One pass of the worker shares its slot with other jobs.
	billingExitPass       = 20
	billingExitPassBudget = 2 * time.Minute
)

type BillingExitService struct {
	Store    BillingExitStore
	Stripe   StripeRenewalFencer
	PixAuto  *PixAutoService
	Proof    OwnerProof
	Clock    func() time.Time
	WorkerID string
	LeaseTTL time.Duration
}

func (s *BillingExitService) Cancel(ctx context.Context, principal Principal, operationID, proof string) (BillingExit, error) {
	if s == nil || s.Store == nil || !domain.ValidID(principal.AccountID) ||
		!domain.ValidID(operationID) || proof == "" {
		return BillingExit{}, domain.ErrInvalid
	}
	if s.Proof == nil {
		return BillingExit{}, domain.ErrUnavailable
	}
	if err := s.Proof.VerifyFreshOwner(ctx, principal.AccountID, proof, billingCancelAction); err != nil {
		return BillingExit{}, domain.ErrUnauthorized
	}
	exit, _, _, err := s.Store.CreateBillingExit(ctx, principal.AccountID, operationID, BillingExitOwnerRequest, s.now())
	if err != nil {
		return BillingExit{}, err
	}
	exit, err = s.process(ctx, exit)
	if err != nil {
		return exit, err
	}
	if exit.State != "DONE" {
		return exit, ErrAmbiguous
	}
	return exit, nil
}

// RequestAccountExit records the durable intent used by account deletion. It
// never refunds and returns nil once the intent is stored: the deletion does not
// wait for a provider, and Drain tries again what failed here.
func (s *BillingExitService) RequestAccountExit(ctx context.Context, accountID string) error {
	if s == nil || s.Store == nil || !domain.ValidID(accountID) {
		return domain.ErrInvalid
	}
	exit, _, _, err := s.Store.CreateBillingExit(ctx, accountID, "account-deletion", BillingExitAccountDeletion, s.now())
	if err != nil {
		return err
	}
	_, _ = s.process(ctx, exit)
	return nil
}

func (s *BillingExitService) Reconcile(ctx context.Context, exitID string) (BillingExit, error) {
	if s == nil || s.Store == nil || !domain.ValidID(exitID) {
		return BillingExit{}, domain.ErrInvalid
	}
	exit, err := s.Store.BillingExit(ctx, exitID)
	if err != nil {
		return BillingExit{}, err
	}
	return s.process(ctx, exit)
}

func (s *BillingExitService) Status(ctx context.Context, principal Principal) (BillingExitStatus, error) {
	if s == nil || s.Store == nil || !domain.ValidID(principal.AccountID) {
		return BillingExitStatus{}, domain.ErrInvalid
	}
	active, err := s.Store.BillingSources(ctx, principal.AccountID)
	if err != nil {
		return BillingExitStatus{}, err
	}
	status := BillingExitStatus{Active: active}
	exit, found, err := s.Store.LatestBillingExit(ctx, principal.AccountID)
	if err != nil {
		return BillingExitStatus{}, err
	}
	if !found {
		return status, nil
	}
	status.Exit = &exit
	sources, err := s.Store.BillingExitSources(ctx, exit.ID)
	if err != nil {
		return BillingExitStatus{}, err
	}
	status.Sources = sources
	return status, nil
}

func (s *BillingExitService) History(ctx context.Context, principal Principal, limit int) ([]BillingHistoryRow, error) {
	if s == nil || s.Store == nil || !domain.ValidID(principal.AccountID) {
		return nil, domain.ErrInvalid
	}
	return s.Store.BillingHistory(ctx, principal.AccountID, limit)
}

func (s *BillingExitService) Export(ctx context.Context, principal Principal, proof string, limit int) ([]BillingHistoryRow, error) {
	if s == nil || s.Store == nil || s.Proof == nil || !domain.ValidID(principal.AccountID) || proof == "" {
		return nil, domain.ErrInvalid
	}
	if err := s.Proof.VerifyFreshOwner(ctx, principal.AccountID, proof, billingExportAction); err != nil {
		return nil, domain.ErrUnauthorized
	}
	return s.Store.BillingHistory(ctx, principal.AccountID, limit)
}

// process tries every open source of one request now, whoever asked.
func (s *BillingExitService) process(ctx context.Context, exit BillingExit) (BillingExit, error) {
	if exit.State == "DONE" {
		return exit, nil
	}
	sources, err := s.Store.BillingExitSources(ctx, exit.ID)
	if err != nil {
		return exit, err
	}
	for _, source := range sources {
		if source.State == "DONE" || source.State == "REVIEW" {
			continue
		}
		if _, _, err := s.attempt(ctx, source); err != nil {
			return exit, err
		}
	}
	return s.Store.BillingExit(ctx, exit.ID)
}

// Drain tries again what one account of a provider did not confirm (B-BR-PAY-19).
// A provider that does not answer ends the pass: the others would only spend
// their attempts. What failed waits longer, so it never holds the rest.
func (s *BillingExitService) Drain(ctx context.Context, channel BillingExitChannel) (int, error) {
	if s == nil || s.Store == nil {
		return 0, domain.ErrUnavailable
	}
	if err := s.Store.GiveUpBillingExitSources(ctx, channel, s.now(), billingExitPass); err != nil {
		return 0, err
	}
	due, err := s.Store.DueBillingExitSources(ctx, channel, billingExitPass)
	if err != nil {
		return 0, err
	}
	ended, started := 0, time.Now()
	for _, source := range due {
		if time.Since(started) > billingExitPassBudget {
			break
		}
		state, tried, err := s.attempt(ctx, source)
		if err != nil {
			return ended, err
		}
		if state == "PENDING" && tried {
			break
		}
		if state == "DONE" {
			ended++
		}
	}
	return ended, nil
}

// attempt asks the provider once. The claim is a lease: a process that stops in
// the middle leaves the source to the next one when it runs out, and an answer
// that comes after that is not written.
func (s *BillingExitService) attempt(ctx context.Context, source BillingExitSource) (state string, tried bool, err error) {
	claimed, err := s.Store.ClaimBillingExitSource(ctx, source, s.now().Add(s.leaseTTL()))
	if err != nil || !claimed {
		return source.State, false, err
	}
	source.Attempts++
	call, cancel := context.WithTimeout(ctx, s.leaseTTL())
	done, failure := s.cancelSource(call, source)
	cancel()
	source.State, source.LastEventAt = "PENDING", s.now()
	source.LastError = boundedError(failure)
	switch {
	case done:
		source.State, source.LastError = "DONE", ""
	case source.Attempts >= billingExitAttempts || !billingExitPasses(failure):
		source.State = "REVIEW"
	}
	err = s.Store.ResolveBillingExitSource(ctx, source)
	if errors.Is(err, domain.ErrStale) {
		return "PENDING", true, nil
	}
	return source.State, true, err
}

// billingExitPasses tells a failure that ends by itself, or by a new key of ours,
// from one that needs a person.
func billingExitPasses(failure error) bool {
	return errors.Is(failure, domain.ErrUnavailable) || errors.Is(failure, ErrAmbiguous) || errors.Is(failure, ErrProviderUnauthorized) ||
		errors.Is(failure, context.DeadlineExceeded) || errors.Is(failure, context.Canceled)
}

// busyProvider lets a conflict pass that a provider answers to the call that ends a
// renewal: another call about the same subscription was in its way. A conflict in
// what is stored here still needs a person.
func busyProvider(err error) error {
	if errors.Is(err, domain.ErrConflict) {
		return errors.Join(ErrAmbiguous, err)
	}
	return err
}

func (s *BillingExitService) cancelSource(ctx context.Context, source BillingExitSource) (bool, error) {
	switch source.Source {
	case domain.ChannelCard:
		if s.Stripe == nil {
			return false, domain.ErrUnavailable
		}
		fact, err := s.Stripe.RetrieveLifecycle(ctx, source.RemoteID)
		if err != nil {
			return false, err
		}
		if fact.AccountID != source.AccountID || fact.OfferID != source.OfferID ||
			fact.RemoteSubscriptionID != source.RemoteID || fact.Environment != source.Environment ||
			fact.Merchant != source.Merchant {
			return false, domain.ErrBinding
		}
		if stripeRenewalFenced(fact) {
			return true, s.persistBillingCard(ctx, source, fact)
		}
		// Stripe repeats the first answer of a key for a day, also a failure, so
		// each attempt has its own. To end a subscription twice changes nothing.
		if err := s.Stripe.CancelRenewal(ctx, source.RemoteID, fmt.Sprintf("pay:exit:%s:cancel:%d", source.ID, source.Attempts)); err != nil {
			return false, busyProvider(err)
		}
		fact, err = s.Stripe.RetrieveLifecycle(ctx, source.RemoteID)
		if err != nil {
			return false, err
		}
		if err := s.persistBillingCard(ctx, source, fact); err != nil {
			return false, err
		}
		if !stripeRenewalFenced(fact) {
			return false, ErrAmbiguous
		}
		return true, nil
	case domain.ChannelPixAutomatic:
		if s.PixAuto == nil || s.PixAuto.Provider == nil {
			return false, domain.ErrUnavailable
		}
		if s.PixAuto.Config.Environment != source.Environment || s.PixAuto.Config.MerchantID != source.Merchant {
			return false, domain.ErrBinding
		}
		authorization, err := s.PixAuto.Provider.RetrievePixAutoAuthorization(ctx, source.RemoteID)
		if err != nil {
			return false, err
		}
		if authorization.ID != source.RemoteID {
			return false, domain.ErrBinding
		}
		// The newest mandate of the account can be another one, made after this request.
		mandate, err := s.Store.MandateForAccount(ctx, source.AccountID, source.OfferID)
		if err == nil && mandate.RemoteAuthorizationID != source.RemoteID {
			mandate = MandateRecord{}
		} else if err == nil {
			if authorization.CustomerID != mandate.RemoteCustomerID ||
				authorization.ContractID != mandate.ContractID {
				return false, domain.ErrBinding
			}
		} else if !errors.Is(err, domain.ErrNotFound) {
			return false, err
		}
		if pixAutoTerminal(authorization.Status) {
			return true, nil
		}
		if err := s.PixAuto.Provider.CancelPixAutoAuthorization(ctx, source.RemoteID); err != nil {
			return false, busyProvider(err)
		}
		authorization, err = s.PixAuto.Provider.RetrievePixAutoAuthorization(ctx, source.RemoteID)
		if err != nil {
			return false, err
		}
		if !pixAutoTerminal(authorization.Status) {
			return false, ErrAmbiguous
		}
		if mandate.RemoteAuthorizationID != "" {
			mandate.Status = authorization.Status
			mandate.LastEventAt = s.now()
			_ = s.Store.UpsertMandate(ctx, mandate)
		}
		return true, nil
	default:
		return false, domain.ErrInvalid
	}
}

func (s *BillingExitService) persistBillingCard(ctx context.Context, source BillingExitSource, fact LifecycleFact) error {
	return s.Store.UpsertContract(ctx, ContractRecord{
		ID: source.LocalID, AccountID: source.AccountID, OfferID: source.OfferID,
		Source: domain.ChannelCard, Environment: source.Environment, Merchant: source.Merchant,
		Provider: domain.ProviderStripe, RemoteSubscriptionID: fact.RemoteSubscriptionID,
		RemoteCustomerID: fact.RemoteCustomerID, ProviderStatus: fact.ProviderStatus,
		CancelAtPeriodEnd: fact.CancelAtPeriodEnd, LastEventAt: fact.LastEventAt,
	})
}

func (s *BillingExitService) now() time.Time {
	if s.Clock != nil {
		return s.Clock().UTC()
	}
	return time.Now().UTC()
}

func (s *BillingExitService) leaseTTL() time.Duration {
	if s.LeaseTTL > 0 {
		return s.LeaseTTL
	}
	return billingExitLeaseTTL
}
