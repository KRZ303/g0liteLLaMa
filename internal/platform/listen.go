package platform

import (
	"net/netip"
	"strings"
)

// TCPHostsOverlap reports whether these bind hosts may claim the same TCP port.
func TCPHostsOverlap(left, right string) bool {
	if left == "" || right == "" || strings.EqualFold(left, right) {
		return true
	}
	a, _ := netip.ParseAddr(left)
	b, _ := netip.ParseAddr(right)
	return a.Unmap().IsUnspecified() || b.Unmap().IsUnspecified() ||
		(a.IsValid() && b.IsValid() && a.Unmap() == b.Unmap()) ||
		(strings.EqualFold(left, "localhost") && b.Unmap().IsLoopback()) ||
		(strings.EqualFold(right, "localhost") && a.Unmap().IsLoopback())
}
