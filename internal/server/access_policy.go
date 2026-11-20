package server

import (
	"context"
	"net"
	"net/http"
	"net/netip"
	"strconv"
	"strings"

	"g0litellama/internal/accesspolicy"
)

type networkPeerKey struct{}

func networkPeer(ctx context.Context) netip.Addr {
	peer, _ := ctx.Value(networkPeerKey{}).(netip.Addr)
	return peer
}

func (s *Server) admitPeer(next http.Handler) http.Handler {
	if s.accessPolicy == nil {
		return next
	}
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		peer := networkPeer(r.Context())
		if !peer.IsValid() {
			// WebSocket tunnel requests inherit the authenticated upgrade peer.
			peer = accesspolicy.Peer(r.RemoteAddr)
			r = r.WithContext(context.WithValue(r.Context(), networkPeerKey{}, peer))
		}
		if !s.accessPolicy.Allows(peer) {
			http.Error(w, "client address is not allowed", http.StatusForbidden)
			return
		}
		next.ServeHTTP(w, r)
	})
}

func (s *Server) canUseTrustedLogin(r *http.Request) bool {
	if !s.accessPolicy.Trusts(networkPeer(r.Context())) {
		return false
	}
	// Origin matching alone would trust an attacker-controlled name after DNS rebinding.
	local, _ := r.Context().Value(http.LocalAddrContextKey).(*net.TCPAddr)
	if local == nil {
		return false
	}
	host, port, err := net.SplitHostPort(r.Host)
	if err != nil {
		host, port = r.Host, "80"
		if strings.HasPrefix(host, "[") && strings.HasSuffix(host, "]") {
			host = host[1 : len(host)-1]
		}
		if r.TLS != nil {
			port = "443"
		}
	}
	if port != strconv.Itoa(local.Port) {
		return false
	}
	ip, err := netip.ParseAddr(host)
	localIP := local.AddrPort().Addr().Unmap()
	return (err == nil && ip.Unmap() == localIP) || (strings.EqualFold(host, "localhost") && localIP.IsLoopback())
}
