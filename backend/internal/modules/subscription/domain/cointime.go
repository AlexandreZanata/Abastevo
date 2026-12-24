package domain

import "time"

// Coin time (docs/product/community/coins.md, B-BR-COIN-16): the coins module
// exchanges coins for days of the same PRO bundle. This module owns only the
// time; the amounts and the ledger of coins belong to that module.

// SourceCoins names the coin-earned tier in the status read.
const SourceCoins = "coins"

// ExtendCoinEnd adds duration to the later of now and the current coin-earned
// end. The new end may lie at most bank ahead of now; longer is refused and
// never cut, so an exchange never pays for days it does not give.
func ExtendCoinEnd(current, now time.Time, duration, bank time.Duration) (time.Time, error) {
	if duration <= 0 || bank < duration || now.IsZero() {
		return time.Time{}, ErrInvalid
	}
	start := now
	if current.After(now) {
		start = current
	}
	end := start.Add(duration)
	if end.After(now.Add(bank)) {
		return time.Time{}, ErrCoinBank
	}
	return end.UTC(), nil
}

// mergeCoins adds the coin-earned source after ads and before admin grants.
// It does not extend, replace or end another source.
func mergeCoins(result Status, s *Snapshot, now time.Time) Status {
	return mergeEarned(result, s.CoinValidUntil, now, SourceCoins, "verified-coins")
}
