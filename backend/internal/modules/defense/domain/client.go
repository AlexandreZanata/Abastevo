package domain

import (
	"net/netip"
	"slices"
)

// cloudflare lists the published proxies of the edge (cloudflare.com/ips). When
// the real address of a visitor is lost, every visitor has one of these.
// infra/caddy/host/cloudflare-ranges.caddy holds the same list; a test compares.
var cloudflare = prefixes(
	"173.245.48.0/20", "103.21.244.0/22", "103.22.200.0/22", "103.31.4.0/22", "141.101.64.0/18", "108.162.192.0/18", "190.93.240.0/20",
	"188.114.96.0/20", "197.234.240.0/22", "198.41.128.0/17", "162.158.0.0/15", "104.16.0.0/13", "104.24.0.0/14", "172.64.0.0/13", "131.0.72.0/22",
	"2400:cb00::/32", "2606:4700::/32", "2803:f800::/32", "2405:b500::/32", "2405:8100::/32", "2a06:98c0::/29", "2c0f:f248::/32",
)

// workers is the address that programs of other people, running at the edge,
// have when they call this site. It is no proxy and gets no exemption.
var workers = netip.MustParsePrefix("2a06:98c0:3600::/48")

// inside covers the addresses that belong to this installation, the shared
// range of carriers (never a public client) included.
var inside = prefixes("0.0.0.0/8", "10.0.0.0/8", "100.64.0.0/10", "127.0.0.0/8", "169.254.0.0/16", "172.16.0.0/12", "192.168.0.0/16",
	"::/127", "fc00::/7", "fe80::/10")

func prefixes(list ...string) []netip.Prefix {
	out := make([]netip.Prefix, 0, len(list))
	for _, p := range list {
		out = append(out, netip.MustParsePrefix(p))
	}
	return out
}

// Exemptions are the networks that are never contained (B-BR-DEF-06).
type Exemptions struct{ listed []netip.Prefix }

// ParseExemptions reads the networks that the owner adds.
func ParseExemptions(list []string) (Exemptions, error) {
	var e Exemptions
	for _, item := range list {
		p, err := netip.ParsePrefix(item)
		if err != nil {
			addr, addrErr := netip.ParseAddr(item)
			if addrErr != nil {
				return Exemptions{}, errExemption
			}
			p = netip.PrefixFrom(addr.Unmap(), addr.Unmap().BitLen())
		}
		// A wider one would switch the defence off for a whole country.
		if least := 16; p.Bits() < least || p.Addr().Is6() && p.Bits() < 2*least {
			return Exemptions{}, errExemption
		}
		e.listed = append(e.listed, p.Masked())
	}
	return e, nil
}

// Client groups an address the way the other limits do: one IPv4 address or
// one IPv6 /64. It returns the zero value for an address that has no rule of
// its own: ours, the edge, a listed network, or text that is no address.
func (e Exemptions) Client(address string) netip.Prefix {
	addr, err := netip.ParseAddr(address)
	if err != nil {
		return netip.Prefix{}
	}
	addr = addr.Unmap().WithZone("")
	covers := func(p netip.Prefix) bool { return p.Contains(addr) }
	if slices.ContainsFunc(inside, covers) || slices.ContainsFunc(e.listed, covers) ||
		slices.ContainsFunc(cloudflare, covers) && !workers.Contains(addr) {
		return netip.Prefix{}
	}
	bits := 32
	if addr.Is6() {
		bits = 64
	}
	p, _ := addr.Prefix(bits)
	return p
}
