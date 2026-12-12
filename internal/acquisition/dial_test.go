package acquisition

import (
	"net/netip"
	"testing"
)

func TestUnsafeAddressRejectsSpecialPurposeRanges(t *testing.T) {
	for _, raw := range []string{"127.0.0.1", "10.0.0.1", "100.64.0.1", "169.254.169.254", "192.0.2.1", "198.18.0.1", "203.0.113.1", "::1", "fc00::1", "2001:db8::1", "::ffff:127.0.0.1"} {
		if !unsafeAddress(netip.MustParseAddr(raw)) {
			t.Fatalf("special-purpose address was accepted: %s", raw)
		}
	}
	for _, raw := range []string{"1.1.1.1", "8.8.8.8", "2606:4700:4700::1111"} {
		if unsafeAddress(netip.MustParseAddr(raw)) {
			t.Fatalf("public address was rejected: %s", raw)
		}
	}
}
