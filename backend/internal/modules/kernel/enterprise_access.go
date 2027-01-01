package kernel

import (
	"errors"
	"log/slog"
)

// Shared refusals at personal-account/billing and private-access boundaries.
// They contain no organization IDs, names or provider/database causes.
var (
	ErrLastOrgOwner               = errors.New("enterprise: last owner protected")
	ErrOrgAccessPolicyUnavailable = errors.New("enterprise: access policy unavailable")
	ErrPendingOrgLimit            = errors.New("enterprise: pending organization limit reached")
	ErrOwnerRequiresPersonal      = errors.New("enterprise: owner requires personal account")
)

// ExitOrganization is one advisory membership notice shown before deleting a
// personal account (BR-IDN-043). It carries no employee or membership IDs.
type ExitOrganization struct {
	ID        string
	Name      string
	LastOwner bool
}

func (ExitOrganization) String() string         { return "ExitOrganization(redacted)" }
func (ExitOrganization) LogValue() slog.Value   { return slog.StringValue("ExitOrganization(redacted)") }
