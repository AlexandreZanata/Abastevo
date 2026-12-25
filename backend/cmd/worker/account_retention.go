package main

import (
	"context"
	"time"

	accountadapters "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/account/adapters"
	accountdomain "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/account/domain"
	privacyadapters "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/privacy/adapters"
	privacyapp "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/privacy/application"
)

// accountRetentionSince is when sessions and the history of erased identities
// started to end. It must be later than the release of these rules, because:
//   - an erasure that an earlier release completed may have left content that
//     only this history still leads to. Cleaning it cannot be undone and is the
//     owner's decision, so the purge leaves such an erasure as it is;
//   - an API of an earlier release answers a removed session in a way that makes
//     an app discard the account key it saved, so none is removed while a
//     failed release could still bring that API back.
var accountRetentionSince = time.Date(2027, time.January, 1, 0, 0, 0, 0, time.UTC)

// accountPurges is the daily retention of sessions, sign-in nonces and the
// history of erased identities.
func accountPurges(accounts *accountadapters.PGStore, nonces *accountadapters.PGNonces, requests *privacyadapters.Store) []privacyapp.NamedPurge {
	return []privacyapp.NamedPurge{
		batchedPurge("account-sessions", func(ctx context.Context, now time.Time, _ int) (int64, time.Time, error) {
			if now.Before(accountRetentionSince) {
				return 0, time.Time{}, nil
			}
			before := now.Unix() - accountdomain.RefreshAbsoluteLifetimeDays*24*3600 - accountdomain.SessionPurgeGraceSeconds
			oldest, err := accounts.OldestExpiredFamily(ctx, before)
			if err != nil {
				return 0, time.Time{}, err
			}
			count, err := accounts.PurgeExpiredFamilies(ctx, before)
			return int64(count), oldest, err
		}),
		batchedPurge("account-oidc-nonces", func(ctx context.Context, now time.Time, limit int) (int64, time.Time, error) {
			return nonces.Purge(ctx, now.Add(-accountdomain.NoncePurgeGraceSeconds*time.Second), limit)
		}),
		{Name: "erased-identities", Purge: func(ctx context.Context) (privacyapp.CategoryReport, error) {
			return privacyapp.ForgetErasedIdentities(ctx, privacyapp.ErasedIdentityPorts{
				RuleSince: accountRetentionSince,
				List:      requests.ErasedIdentities,
				Forget: func(ctx context.Context, ids []string, before time.Time) ([]string, int64, error) {
					return accounts.ForgetErasedIdentities(ctx, ids, before, privacyapp.RetentionBatch)
				},
				Unlink: requests.UnlinkDeletionRequests,
			}, time.Now())
		}},
		// After the identities: a deletion waits for those it erased.
		batchedPurge("account-erasure-requests", func(ctx context.Context, now time.Time, limit int) (int64, time.Time, error) {
			return accounts.PurgeErasureRequests(ctx, accountRetentionSince, now.Add(-privacyapp.LedgerHorizon), limit)
		}),
	}
}
