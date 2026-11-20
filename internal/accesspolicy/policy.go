package accesspolicy

import (
	"errors"
	"fmt"
	"net/netip"
)

var ipv6LinkLocal = netip.MustParsePrefix("fe80::/10")

// Policy controls which direct network peers can reach the service and sign in
// without a password. A nil policy preserves the default listener behavior.
type Policy struct {
	allowed []netip.Prefix
	trusted map[netip.Addr]struct{}
}

// Parse accepts IP addresses or CIDR prefixes for admission and individual IP
// addresses for passwordless sign-in. IPv6 link-local peers are unsupported.
func Parse(allowedClients, trustedOperators []string) (*Policy, error) {
	if allowedClients == nil {
		return nil, errors.New("allowedClients is required")
	}
	p := &Policy{trusted: make(map[netip.Addr]struct{}, len(trustedOperators))}
	for i, input := range allowedClients {
		var prefix netip.Prefix
		if ip, ok := parseIP(input); ok {
			prefix = netip.PrefixFrom(ip, ip.BitLen())
		} else {
			var err error
			prefix, err = netip.ParsePrefix(input)
			if err != nil || prefix != prefix.Masked() || prefix.Addr().Is4In6() {
				return nil, fmt.Errorf("allowedClients[%d] must be an IP address or a canonical CIDR prefix", i)
			}
		}
		if prefix.Bits() >= ipv6LinkLocal.Bits() && ipv6LinkLocal.Contains(prefix.Addr()) {
			return nil, fmt.Errorf("allowedClients[%d]: IPv6 link-local addresses are unsupported", i)
		}
		p.allowed = append(p.allowed, prefix)
	}
	for i, input := range trustedOperators {
		ip, ok := parseIP(input)
		if !ok {
			return nil, fmt.Errorf("trustedOperators[%d] must be a single IP address", i)
		}
		if ipv6LinkLocal.Contains(ip) {
			return nil, fmt.Errorf("trustedOperators[%d]: IPv6 link-local addresses are unsupported", i)
		}
		if !p.Allows(ip) {
			return nil, fmt.Errorf("trustedOperators[%d] must also be covered by allowedClients", i)
		}
		p.trusted[ip] = struct{}{}
	}
	return p, nil
}

func parseIP(input string) (netip.Addr, bool) {
	ip, err := netip.ParseAddr(input)
	return ip.Unmap(), err == nil && ip.Zone() == ""
}

// Peer extracts the IP from an HTTP server's RemoteAddr.
func Peer(remoteAddr string) netip.Addr {
	peer, err := netip.ParseAddrPort(remoteAddr)
	if err != nil {
		return netip.Addr{}
	}
	return peer.Addr().Unmap()
}

func (p *Policy) Allows(peer netip.Addr) bool {
	if p == nil {
		return true
	}
	if ipv6LinkLocal.Contains(peer.WithZone("")) {
		return false
	}
	for _, prefix := range p.allowed {
		if prefix.Contains(peer) {
			return true
		}
	}
	return false
}

func (p *Policy) Trusts(peer netip.Addr) bool {
	if p == nil {
		return false
	}
	_, ok := p.trusted[peer]
	return ok
}
