package netpolicy

import (
	"net/netip"
	"testing"
)

// Transition addresses carry an IPv4 address inside: they are refused whatever
// that address is.
func TestTransitionAddressesAreNotPublic(t *testing.T) {
	for _, text := range []string{"2002:7f00:1::1", "2002:a9fe:a9fe::1", "2002:808:808::1", "64:ff9b::a9fe:a9fe", "2001:0:1::1", "::ffff:8.8.8.8"} {
		if PublicUnicastOnly(netip.MustParseAddr(text)) {
			t.Errorf("%s was accepted", text)
		}
	}
	for _, text := range []string{"200.160.2.3", "2001:4860:4860::8888", "2003::1", "2804::1"} {
		if !PublicUnicastOnly(netip.MustParseAddr(text)) {
			t.Errorf("%s was refused", text)
		}
	}
}
