package client

// Activity covers only outcomes recorded since observation began.
// The paid allowance is independent and can predate these counters.
type Activity struct {
	Since         int64 `json:"since"`
	Replays       int64 `json:"replays"`
	Refusals      int64 `json:"refusals"`
	QuotaExceeded int64 `json:"quota_exceeded"`
	RateLimited   int64 `json:"rate_limited"`
}

func (a Activity) Valid(start, end int64) bool {
	const maxSafe = 1<<53 - 1
	if a.Since == 0 {
		return a == (Activity{})
	}
	return start > 0 && a.Since >= start && a.Since < end &&
		a.Replays >= 0 && a.Replays <= maxSafe && a.Refusals >= 0 && a.Refusals <= maxSafe &&
		a.QuotaExceeded >= 0 && a.QuotaExceeded <= a.Refusals &&
		a.RateLimited >= 0 && a.RateLimited <= a.Refusals-a.QuotaExceeded
}
