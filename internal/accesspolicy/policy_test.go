package accesspolicy

import (
	"strings"
	"testing"
)

func TestParseRejectsInvalidAccessPolicy(t *testing.T) {
	for _, test := range []struct {
		allowed []string
		trusted []string
		field   string
	}{
		{nil, nil, "allowedClients is required"},
		{[]string{"proxy.example"}, nil, "allowedClients[0]"},
		{[]string{"192.0.2.7/24"}, nil, "allowedClients[0]"},
		{[]string{"192.0.2.0/33"}, nil, "allowedClients[0]"},
		{[]string{"::ffff:192.0.2.0/120"}, nil, "allowedClients[0]"},
		{[]string{"fe80::1%en0"}, nil, "allowedClients[0]"},
		{[]string{"fe80::1"}, nil, "allowedClients[0]: IPv6 link-local addresses are unsupported"},
		{[]string{"fe80::/10"}, nil, "allowedClients[0]: IPv6 link-local addresses are unsupported"},
		{[]string{"febf:1::/32"}, nil, "allowedClients[0]: IPv6 link-local addresses are unsupported"},
		{[]string{"::/0"}, []string{"fe80::1"}, "trustedOperators[0]: IPv6 link-local addresses are unsupported"},
		{[]string{"::/0"}, []string{"fe80::1%en0"}, "trustedOperators[0]"},
		{[]string{"192.0.2.0/24"}, []string{"192.0.2.0/28"}, "trustedOperators[0]"},
		{[]string{"192.0.2.0/24"}, []string{"198.51.100.1"}, "trustedOperators[0]"},
		{[]string{}, []string{"192.0.2.1"}, "trustedOperators[0]"},
	} {
		if _, err := Parse(test.allowed, test.trusted); err == nil || !strings.Contains(err.Error(), test.field) {
			t.Errorf("Parse(%v, %v) error = %v, want diagnostic for %s", test.allowed, test.trusted, err, test.field)
		}
	}
}

func TestPolicyExcludesIPv6LinkLocalFromBroaderPrefixes(t *testing.T) {
	policy, err := Parse([]string{"::/0", "169.254.0.0/16"}, []string{"169.254.1.2"})
	if err != nil {
		t.Fatal(err)
	}
	for _, remote := range []string{"[fe80::1]:1234", "[fe80::1%en0]:1234", "[fe80::1%eth0]:1234"} {
		if peer := Peer(remote); policy.Allows(peer) || policy.Trusts(peer) {
			t.Errorf("peer %s should be denied", remote)
		}
	}
	if peer := Peer("[2001:db8::1]:1234"); !policy.Allows(peer) || policy.Trusts(peer) {
		t.Error("broader IPv6 prefix should admit a global address without trusting it")
	}
	if peer := Peer("169.254.1.2:1234"); !policy.Allows(peer) || !policy.Trusts(peer) {
		t.Error("IPv4 link-local address should be admitted and trusted")
	}
}

func TestPolicyUsesCanonicalDirectPeer(t *testing.T) {
	policy, err := Parse([]string{"192.0.2.0/24", "2001:db8:1::/48"}, []string{"::ffff:192.0.2.1", "2001:db8:1::2"})
	if err != nil {
		t.Fatal(err)
	}
	for _, test := range []struct {
		peer    string
		allowed bool
		trusted bool
	}{
		{"192.0.2.1:48151", true, true},
		{"[::ffff:192.0.2.1]:48152", true, true},
		{"192.0.2.2:48151", true, false},
		{"[2001:db8:1::2]:48151", true, true},
		{"[2001:db8:1::3]:48151", true, false},
		{"[2001:db8:2::2]:48151", false, false},
		{"192.0.2.1", false, false},
	} {
		peer := Peer(test.peer)
		if policy.Allows(peer) != test.allowed || policy.Trusts(peer) != test.trusted {
			t.Errorf("peer %s: allowed = %t, trusted = %t", test.peer, policy.Allows(peer), policy.Trusts(peer))
		}
	}
	denyAll, err := Parse([]string{}, nil)
	if err != nil || denyAll.Allows(Peer("192.0.2.1:48151")) {
		t.Fatalf("explicit empty policy must deny all: %v", err)
	}
}
