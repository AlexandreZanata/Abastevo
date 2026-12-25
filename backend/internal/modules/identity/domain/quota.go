package domain

import (
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"net/netip"
	"time"
)

// Quota operations. Reads stay outside transactional quotas; edge handles
// coarse read limits additively (see the edge plan in INFRASTRUCTURE_PLAN).
const (
	OperationRegister  = "register"
	OperationWrite     = "write"
	OperationChallenge = "challenge"
)

// OperationQuota is one versioned budget: at most Limit acceptances per
// sliding Window. Policy versions are recorded with the code that enforces
// them; adjustments ship as reviewed changes, never silent edits.
type OperationQuota struct {
	Limit  int32
	Window time.Duration
}

// QuotaPolicy is the audited v1 budget set. Registration stays tight
// against Sybil floods; writes allow pilot throughput; challenges sit
// below writes so nonce farming cannot amplify.
type QuotaPolicy struct {
	Version int
	Ops     map[string]OperationQuota
}

// DefaultQuotaPolicy returns the versioned v1 budgets.
func DefaultQuotaPolicy() QuotaPolicy {
	return QuotaPolicy{
		Version: 1,
		Ops: map[string]OperationQuota{
			OperationRegister:  {Limit: 10, Window: time.Hour},
			OperationWrite:     {Limit: 200, Window: time.Hour},
			OperationChallenge: {Limit: 60, Window: time.Hour},
		},
	}
}

// AddressQuotaPolicy is the budget of one client address (ClientNetwork). A
// carrier or an office puts many people behind one IPv4 address, so it is
// well above the budget of one key, which stays in DefaultQuotaPolicy.
// Registration counts new keys only. Writes have no address budget.
func AddressQuotaPolicy() QuotaPolicy {
	return QuotaPolicy{
		Version: 1,
		Ops: map[string]OperationQuota{
			OperationRegister:  {Limit: 100, Window: time.Hour},
			OperationChallenge: {Limit: 1200, Window: time.Hour},
		},
	}
}

// WideAddressQuotaPolicy is the budget of one IPv6 /48. It bounds new keys
// only: challenges are cheap, and a carrier serves many people from one /48.
func WideAddressQuotaPolicy() QuotaPolicy {
	wide := AddressQuotaPolicy().Widened()
	delete(wide.Ops, OperationChallenge)
	return wide
}

// Lookup returns the budget for an operation.
func (p QuotaPolicy) Lookup(operation string) (OperationQuota, error) {
	q, ok := p.Ops[operation]
	if !ok || q.Limit <= 0 || q.Window <= 0 {
		return OperationQuota{}, fmt.Errorf("identity: unknown quota operation %q", operation)
	}
	return q, nil
}

var (
	ErrQuotaExceeded = errors.New("identity: quota exceeded")
	ErrBadIP         = errors.New("identity: malformed IP")
)

// Networks that stand for one client. An IPv4 address is one client. An IPv6
// line owns its whole /64, so the /64 is the client, and many lines and free
// tunnels own a /48, that is 65,536 of them. A budget that protects something
// shared by everybody is therefore also spent per /48, WideClientFactor times
// larger, because a carrier can serve many people from one /48.
const (
	ClientIPv6Bits     = 64
	WideClientIPv6Bits = 48
	WideClientFactor   = 4
)

// ClientNetwork groups addr the way per-client limits do: IPv4 (also in its
// IPv6-mapped form) by address, IPv6 by its first ipv6Bits bits.
func ClientNetwork(addr netip.Addr, ipv6Bits int) netip.Prefix {
	addr = addr.Unmap().WithZone("")
	bits := ipv6Bits
	if addr.Is4() {
		bits = addr.BitLen()
	}
	prefix, _ := addr.Prefix(bits) // the zero Prefix for an invalid address
	return prefix
}

// Widened returns the policy of one IPv6 /48.
func (p QuotaPolicy) Widened() QuotaPolicy {
	wide := QuotaPolicy{Version: p.Version, Ops: make(map[string]OperationQuota, len(p.Ops))}
	for operation, q := range p.Ops {
		q.Limit *= WideClientFactor
		wide.Ops[operation] = q
	}
	return wide
}

// HashIPSubject digests the client of an IP under a rotating operator key: the
// address for IPv4 and the /64 network for IPv6 (ClientNetwork). Only the
// "ip:<keyid>:<hex>" digest ever reaches storage; raw IPs stay out of the
// database entirely, and rotation retires old digests with their windows
// (short retention by construction). The digest covers keyID, so digests of
// one client under two key identifiers cannot be matched. Forms normalize before hashing so
// IPv4-mapped IPv6 shares one budget with the same host instead of
// forking key-farm identities; scoped zone identifiers refuse because
// they smuggle interface identity into the subject.
func HashIPSubject(keyID string, key []byte, ip string) (string, error) {
	addr, err := parseClientIP(ip)
	if err != nil {
		return "", err
	}
	if addr.Is4() {
		return hashSubject(keyID, key, addr.String())
	}
	return hashSubject(keyID, key, ClientNetwork(addr, ClientIPv6Bits).String())
}

// HashWideIPSubject digests the /48 network of an IPv6 address. It returns an
// empty subject for IPv4, which has no wider budget.
func HashWideIPSubject(keyID string, key []byte, ip string) (string, error) {
	addr, err := parseClientIP(ip)
	if err != nil || addr.Is4() {
		return "", err
	}
	return hashSubject(keyID, key, ClientNetwork(addr, WideClientIPv6Bits).String())
}

func parseClientIP(ip string) (netip.Addr, error) {
	addr, err := netip.ParseAddr(ip)
	if err != nil || addr.Zone() != "" {
		return netip.Addr{}, ErrBadIP
	}
	return addr.Unmap(), nil
}

func hashSubject(keyID string, key []byte, client string) (string, error) {
	if keyID == "" || len(key) == 0 {
		return "", ErrBadIP
	}
	mac := hmac.New(sha256.New, key)
	mac.Write([]byte(keyID + "\x00" + client))
	return "ip:" + keyID + ":" + hex.EncodeToString(mac.Sum(nil)), nil
}

// ContributorSubject addresses a per-key budget by fingerprint.
func ContributorSubject(fingerprint string) (string, error) {
	if _, err := ParseFingerprint(fingerprint); err != nil {
		return "", err
	}
	return fingerprint, nil
}

// WindowStart truncates now to the current window for an operation budget.
func WindowStart(now time.Time, window time.Duration) time.Time {
	return now.Truncate(window)
}
