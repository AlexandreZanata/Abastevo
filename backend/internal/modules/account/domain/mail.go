package domain

import (
	"context"
	"errors"
	"strings"
	"unicode"
	"unicode/utf8"
)

var ErrMailDelivery = errors.New("account: code delivery unavailable")

// An empty name keeps the bare sender address. Reject unsafe controls before
// trimming so an invalid header cannot silently turn into a valid one.
func ValidSenderName(name string) bool {
	return utf8.ValidString(name) && utf8.RuneCountInString(name) <= 80 &&
		(name == "" || strings.TrimSpace(name) != "") &&
		!strings.ContainsFunc(name, func(r rune) bool {
			return unicode.IsControl(r) || unicode.Is(unicode.Cf, r) || r == '\u2028' || r == '\u2029'
		})
}

// CodePurpose selects only the delivery copy. The verifier is purpose-neutral.
type CodePurpose string

const (
	CodePurposeSignup   CodePurpose = "signup"
	CodePurposeRecovery CodePurpose = "recovery"
	CodePurposeAttach   CodePurpose = "attach"
)

func (p CodePurpose) Valid() bool {
	return p == "" || p == CodePurposeSignup || p == CodePurposeRecovery || p == CodePurposeAttach
}

// LocalizedMailSender can choose purpose- and locale-specific delivery copy.
type LocalizedMailSender interface {
	MailSender
	SendCodeWithPurpose(ctx context.Context, address, code string, purpose CodePurpose, locale string) error
}
