package domain

import "testing"

func TestFrozenOTPBounds(t *testing.T) {
	if CodeDigits != 6 {
		t.Errorf("CodeDigits = %d, want 6", CodeDigits)
	}
	if CodeTTLSeconds != 600 {
		t.Errorf("CodeTTLSeconds = %d, want 600", CodeTTLSeconds)
	}
	if CodeMaxAttempts != 5 {
		t.Errorf("CodeMaxAttempts = %d, want 5", CodeMaxAttempts)
	}
	if ResendCooldownSeconds != 60 {
		t.Errorf("ResendCooldownSeconds = %d, want 60", ResendCooldownSeconds)
	}
	if MaxCodesPerAddressPerHour != 5 {
		t.Errorf("MaxCodesPerAddressPerHour = %d, want 5", MaxCodesPerAddressPerHour)
	}
}

func TestCodeExpiredBoundary(t *testing.T) {
	if CodeExpired(1000, 1599) {
		t.Error("age 599 must be live")
	}
	if CodeExpired(1000, 1600) {
		t.Error("age 600 must be live (TTL is inclusive)")
	}
	if !CodeExpired(1000, 1601) {
		t.Error("age 601 must be expired")
	}
}

func TestAttemptAndResendGates(t *testing.T) {
	if !AttemptAllowed(4) {
		t.Error("4 used attempts must allow one more")
	}
	if AttemptAllowed(5) {
		t.Error("5 used attempts must lock the code")
	}
	if !ResendAllowed(0, 60) {
		t.Error("60s since issue must allow resend")
	}
	if ResendAllowed(0, 59) {
		t.Error("59s since issue must hold the cooldown")
	}
}

func TestSessionBounds(t *testing.T) {
	if SessionAccessTTLSeconds != 900 {
		t.Errorf("SessionAccessTTLSeconds = %d, want 900", SessionAccessTTLSeconds)
	}
	if RefreshAbsoluteLifetimeDays != 30 {
		t.Errorf("RefreshAbsoluteLifetimeDays = %d, want 30", RefreshAbsoluteLifetimeDays)
	}
	if RefreshExpired(0, 30*24*3600) {
		t.Error("exactly 30d must still be live")
	}
	if !RefreshExpired(0, 30*24*3600+1) {
		t.Error("30d+1s must be expired")
	}
}

func TestOIDCSkewBound(t *testing.T) {
	if OIDCClockSkewSeconds != 120 {
		t.Errorf("OIDCClockSkewSeconds = %d, want 120", OIDCClockSkewSeconds)
	}
	if JWKSCacheTTLSeconds != 3600 {
		t.Errorf("JWKSCacheTTLSeconds = %d, want 3600", JWKSCacheTTLSeconds)
	}
}

// Per-client allowances (B-BR-A01/A02 availability): one client address
// must never be able to exhaust the shared national budgets alone.
func TestClientAllowancesStayFarBelowGlobalBudgets(t *testing.T) {
	if MaxKeyAccountsPerClientPerHour != 5 {
		t.Errorf("MaxKeyAccountsPerClientPerHour = %d, want 5", MaxKeyAccountsPerClientPerHour)
	}
	if MaxCodesPerClientPerHour != 10 {
		t.Errorf("MaxCodesPerClientPerHour = %d, want 10", MaxCodesPerClientPerHour)
	}
	// Inside one clock hour at least 20 clients are needed to drain either
	// default budget. Around a full hour ten are enough, because a client
	// window is a clock hour and the shared budgets roll.
	if MaxKeyAccountsPerHour/MaxKeyAccountsPerClientPerHour < 20 {
		t.Error("one client can take more than 5% of the creation budget")
	}
	if MaxAggregateCodesPerHour/MaxCodesPerClientPerHour < 20 {
		t.Error("one client can take more than 5% of the default mail budget")
	}
	// A legitimate user can still spend the whole per-address resend budget.
	if MaxCodesPerClientPerHour < MaxCodesPerAddressPerHour {
		t.Error("per-client code allowance is below the per-address allowance")
	}
}

// The guess budget covers honest typing mistakes and ends by itself.
func TestCodeGuessBudget(t *testing.T) {
	if MaxFailedCodeChecks != 30 || CodeGuessWindowSeconds != 6*3600 {
		t.Errorf("guess budget = %d in %d s, want 30 in 6 h", MaxFailedCodeChecks, CodeGuessWindowSeconds)
	}
	if CodeGuessBudgetSpent(MaxFailedCodeChecks-1) || !CodeGuessBudgetSpent(MaxFailedCodeChecks) {
		t.Error("the budget must close at its limit and not before")
	}
	if MaxFailedCodeChecks < 2*CodeMaxAttempts {
		t.Error("one mistyped code must not end email recovery")
	}
	// Verifiers must outlive the window, or the count would forget guesses.
	if CodePurgeGraceSeconds < CodeGuessWindowSeconds {
		t.Error("codes are purged inside the guess window")
	}
}
