package domain

import (
	"encoding/base64"
	"errors"
	"maps"
	"slices"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"
)

// Permission is one reviewed power of the backoffice (B-BR-BO-01). The
// catalog is code: a role stored in the database only names entries of it.
type Permission string

const (
	AccountsRead       Permission = "accounts.read"
	AccountsBenefits   Permission = "accounts.benefits"
	AccountsBadges     Permission = "accounts.badges"
	AccountsNames      Permission = "accounts.names"
	ContributorsRead   Permission = "contributors.read"
	ContributorsManage Permission = "contributors.manage"
	ForumRead          Permission = "forum.read"
	ForumPublish       Permission = "forum.publish"
	ForumComments      Permission = "forum.comments"
	ModerationRead     Permission = "moderation.read"
	ModerationDecide   Permission = "moderation.decide"
	ModerationBlock    Permission = "moderation.block"
	HelpdeskRead       Permission = "helpdesk.read"
	HelpdeskReply      Permission = "helpdesk.reply"
	ClaimsRead         Permission = "claims.read"
	ClaimsDocuments    Permission = "claims.documents"
	ClaimsDecide       Permission = "claims.decide"
	ClaimsAuthority    Permission = "claims.authority"
	CompaniesRead      Permission = "companies.read"
	CompaniesManage    Permission = "companies.manage"
	CompaniesSupport   Permission = "companies.support"
	CoinsReview        Permission = "coins.review"
	CoinsManage        Permission = "coins.manage"
	UsageRead          Permission = "usage.read"
	SourcesRead        Permission = "sources.read"
	CrashesRead        Permission = "crashes.read"
	AuditRead          Permission = "audit.read"

	// OwnSession marks a route that any authenticated person may use.
	OwnSession Permission = "any"
	// OwnerOnly marks a route that no role can open.
	OwnerOnly Permission = "owner"
)

// Permissions is the grantable catalog in display order.
var Permissions = []Permission{
	AccountsRead, AccountsBenefits, AccountsBadges, AccountsNames, ContributorsRead, ContributorsManage,
	ForumRead, ForumPublish, ForumComments, ModerationRead, ModerationDecide, ModerationBlock,
	HelpdeskRead, HelpdeskReply, ClaimsRead, ClaimsDocuments, ClaimsDecide, ClaimsAuthority,
	CompaniesRead, CompaniesManage, CompaniesSupport, CoinsReview, CoinsManage, UsageRead, SourcesRead, CrashesRead, AuditRead,
}

// routePermissions names the power of every administrative route. A route that
// is not here is closed to every employee (B-BR-BO-01).
var routePermissions = map[string]Permission{
	"GET /v1/admin/session":                                   OwnSession,
	"DELETE /v1/admin/session":                                OwnSession,
	"GET /v1/admin/overview":                                  OwnSession,
	"GET /v1/admin/second-factor":                             OwnSession,
	"POST /v1/admin/second-factor":                            OwnSession,
	"POST /v1/admin/second-factor/confirm":                    OwnSession,
	"POST /v1/admin/second-factor/disable":                    OwnSession,
	"POST /v1/admin/sessions/revoke-all":                      OwnerOnly,
	"GET /v1/admin/module-health":                             OwnerOnly,
	"GET /v1/admin/team":                                      OwnerOnly,
	"POST /v1/admin/team/roles":                               OwnerOnly,
	"POST /v1/admin/team/roles/{id}/edit":                     OwnerOnly,
	"POST /v1/admin/team/roles/{id}/archive":                  OwnerOnly,
	"POST /v1/admin/team/members":                             OwnerOnly,
	"POST /v1/admin/team/members/{id}/edit":                   OwnerOnly,
	"POST /v1/admin/team/members/{id}/invite":                 OwnerOnly,
	"POST /v1/admin/team/members/{id}/suspend":                OwnerOnly,
	"POST /v1/admin/team/members/{id}/reactivate":             OwnerOnly,
	"POST /v1/admin/team/members/{id}/remove":                 OwnerOnly,
	"GET /v1/admin/accounts":                                  AccountsRead,
	"GET /v1/admin/accounts/{id}":                             AccountsRead,
	"GET /v1/admin/grants":                                    AccountsRead,
	"POST /v1/admin/accounts/{id}/grants":                     AccountsBenefits,
	"POST /v1/admin/grants/{id}/revoke":                       AccountsBenefits,
	"GET /v1/admin/roles":                                     AccountsRead,
	"GET /v1/admin/accounts/{id}/roles":                       AccountsRead,
	"POST /v1/admin/accounts/{id}/roles":                      AccountsBadges,
	"POST /v1/admin/role-assignments/{id}/revoke":             AccountsBadges,
	"POST /v1/admin/accounts/{id}/public-name/reset":          AccountsNames,
	"GET /v1/admin/audit":                                     AuditRead,
	"GET /v1/admin/usage":                                     UsageRead,
	"GET /v1/admin/sources":                                   SourcesRead,
	"GET /v1/admin/crashes":                                   CrashesRead,
	"GET /v1/admin/owner-overview":                            OwnerOnly,
	"GET /v1/admin/pauta/affiliates":                          OwnerOnly,
	"POST /v1/admin/pauta/affiliates":                         OwnerOnly,
	"GET /v1/admin/github/contributors":                       ContributorsRead,
	"GET /v1/admin/contributor-claims":                        ContributorsRead,
	"POST /v1/admin/contributor-claims/{id}/approve":          ContributorsManage,
	"POST /v1/admin/contributor-claims/{id}/reject":           ContributorsManage,
	"POST /v1/admin/accounts/{id}/github-link":                ContributorsManage,
	"POST /v1/admin/contributor-profiles/{account_id}/hide":   ContributorsManage,
	"POST /v1/admin/contributor-profiles/{account_id}/unhide": ContributorsManage,
	"GET /v1/admin/forum/sources":                             ForumRead,
	"GET /v1/admin/forum/posts":                               ForumRead,
	"GET /v1/admin/forum/posts/{id}":                          ForumRead,
	"POST /v1/admin/forum/posts":                              ForumPublish,
	"POST /v1/admin/forum/posts/{id}/edit":                    ForumPublish,
	"POST /v1/admin/forum/posts/{id}/publish":                 ForumPublish,
	"POST /v1/admin/forum/posts/{id}/reject":                  ForumPublish,
	"POST /v1/admin/forum/posts/{id}/hide":                    ForumPublish,
	"POST /v1/admin/forum/posts/{id}/unhide":                  ForumPublish,
	"GET /v1/admin/forum/schedules":                           ForumRead,
	"POST /v1/admin/forum/posts/{id}/schedule":                ForumPublish,
	"POST /v1/admin/forum/posts/{id}/unschedule":              ForumPublish,
	"GET /v1/admin/forum/comments":                            ForumComments,
	"POST /v1/admin/forum/comments/{id}/publish":              ForumComments,
	"POST /v1/admin/forum/comments/{id}/reject":               ForumComments,
	"GET /v1/admin/moderation/cases":                          ModerationRead,
	"GET /v1/admin/moderation/cases/{id}":                     ModerationRead,
	"POST /v1/admin/moderation/cases/{id}/decide":             ModerationDecide,
	"POST /v1/admin/moderation/cases/{id}/block":              ModerationBlock,
	"GET /v1/admin/station-claims":                            ClaimsRead,
	"GET /v1/admin/station-claims/{id}":                       ClaimsRead,
	"POST /v1/admin/station-claims/{id}/documents/{proof_id}": ClaimsDocuments,
	"POST /v1/admin/station-claims/{id}/decide":               ClaimsDecide,
	"GET /v1/admin/station-representations":                   ClaimsRead,
	"POST /v1/admin/station-representations/{id}/state":       ClaimsAuthority,
	"GET /v1/admin/pilots":                                    CompaniesRead,
	"GET /v1/admin/organizations":                             CompaniesRead,
	"POST /v1/admin/organizations/{org_id}/approve":           CompaniesManage,
	"POST /v1/admin/organizations/{org_id}/suspend":           CompaniesManage,
	"POST /v1/admin/organizations/{org_id}/reactivate":        CompaniesManage,
	"POST /v1/admin/organizations/{org_id}/support/request":   CompaniesSupport,
	"POST /v1/admin/organizations/{org_id}/support/read":      CompaniesSupport,
	"GET /v1/admin/coins/overview":                            CoinsReview,
	"GET /v1/admin/coins/reviews":                             CoinsReview,
	"GET /v1/admin/coins/reviews/{id}":                        CoinsReview,
	"POST /v1/admin/coins/reviews/{id}/photo":                 CoinsReview,
	"POST /v1/admin/coins/reviews/{id}/decide":                CoinsReview,
	"GET /v1/admin/coins/accounts/{id}":                       CoinsManage,
	"POST /v1/admin/coins/accounts/{id}/suspension":           CoinsManage,
	"GET /v1/admin/helpdesk/reports":                          HelpdeskRead,
	"GET /v1/admin/helpdesk/reports/{id}":                     HelpdeskRead,
	"POST /v1/admin/helpdesk/reports/{id}/reply":              HelpdeskReply,
	"POST /v1/admin/helpdesk/reports/{id}/resolve":            HelpdeskReply,
	"POST /v1/admin/helpdesk/reports/{id}/close":              HelpdeskReply,
	"POST /v1/admin/helpdesk/files/{id}/open":                 HelpdeskRead,
	"GET /v1/admin/helpdesk/files/{id}/content":               HelpdeskRead,
	"GET /v1/admin/defense":                                   OwnerOnly,
	"GET /v1/admin/defense/incidents":                         OwnerOnly,
	"GET /v1/admin/defense/incidents/{id}":                    OwnerOnly,
	"POST /v1/admin/defense/settings":                         OwnerOnly,
	"POST /v1/admin/defense/incidents/{id}/approve":           OwnerOnly,
	"POST /v1/admin/defense/incidents/{id}/diagnose":          OwnerOnly,
	"POST /v1/admin/defense/incidents/{id}/verdict":           OwnerOnly,
	"POST /v1/admin/defense/clients/{id}/release":             OwnerOnly,
	"POST /v1/admin/defense/release-all":                      OwnerOnly,
	"POST /v1/admin/defense/tests":                            OwnerOnly,
}

// Routes lists every route of the table.
func Routes() []string { return slices.Sorted(maps.Keys(routePermissions)) }

// RoutePermission returns what one route needs. Unknown routes need the owner.
func RoutePermission(method, pattern string) (Permission, bool) {
	p, ok := routePermissions[method+" "+pattern]
	if !ok {
		return OwnerOnly, false
	}
	return p, true
}

const (
	InviteKeyPrefix = "abv_invite_"
	MemberKeyPrefix = "abv_staff_"
	InviteLifetime  = 72 * time.Hour

	MaxRolePermissions = 32
	MaxMembers         = 200
	MaxRoles           = 50
)

// Member states (B-BR-BO-08). A removed person never returns.
const (
	MemberInvited   = "INVITED"
	MemberActive    = "ACTIVE"
	MemberSuspended = "SUSPENDED"
	MemberRemoved   = "REMOVED"
)

var (
	// ErrForbidden is a permission that the person does not hold.
	ErrForbidden = errors.New("admin: permission required")
	// ErrNameTaken is another active role with this name.
	ErrNameTaken = errors.New("admin: name already used")
	// ErrStale is an edit based on a revision that is no longer current.
	ErrStale = errors.New("admin: revision changed")
	// ErrState is a change that the current state does not accept.
	ErrState = errors.New("admin: state does not accept this change")
	// ErrLimit is a team at its maximum size (B-BR-BO-11).
	ErrLimit = errors.New("admin: team limit reached")
)

// ValidSecret reports the exact shape of an invitation or a personal key.
func ValidSecret(prefix, raw string) bool {
	encoded, found := strings.CutPrefix(raw, prefix)
	if !found || len(encoded) != KeyBase64Len {
		return false
	}
	decoded, err := base64.RawURLEncoding.DecodeString(encoded)
	return err == nil && len(decoded) == KeyRandom
}

// ParsePermissions validates one role definition and returns it in catalog
// order without repetitions.
func ParsePermissions(raw []string) ([]Permission, error) {
	if len(raw) == 0 || len(raw) > MaxRolePermissions {
		return nil, ErrInvalid
	}
	for _, name := range raw {
		if !slices.Contains(Permissions, Permission(name)) {
			return nil, ErrInvalid
		}
	}
	out := make([]Permission, 0, len(raw))
	for _, p := range Permissions {
		if slices.Contains(raw, string(p)) {
			out = append(out, p)
		}
	}
	return out, nil
}

// CleanName accepts 2 to 60 letters, digits and simple punctuation.
func CleanName(raw string) (string, error) {
	name := strings.Join(strings.Fields(raw), " ")
	if n := utf8.RuneCountInString(name); !utf8.ValidString(name) || n < 2 || n > 60 {
		return "", ErrInvalid
	}
	for _, r := range name {
		if !unicode.IsLetter(r) && !unicode.IsMark(r) && !unicode.IsDigit(r) && !strings.ContainsRune(" .'-/&()", r) {
			return "", ErrInvalid
		}
	}
	return name, nil
}

// Allowed reports whether a person with these permissions may use the route.
// The owner is not a list of permissions: owner true opens everything.
func Allowed(owner bool, held []Permission, need Permission) bool {
	if owner || need == OwnSession {
		return true
	}
	return need != OwnerOnly && need != "" && slices.Contains(held, need)
}
