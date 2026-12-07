package server

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"net/http"
	"net/netip"
	"path"
	"sync"
	"time"
)

type loginSessionKey struct{}

type loginSession struct {
	ctx         context.Context
	cancel      context.CancelFunc
	tokenHash   [sha256.Size]byte
	version     string
	trustedPeer netip.Addr
	fileEditMu  sync.Mutex
	fileEdits   map[string]fileRunnerEdit
}

func (s *Server) authenticate(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		route := path.Clean(r.URL.Path)
		if isAccountPath(route) {
			w.Header().Set("Cache-Control", "no-store")
		}
		if (!isAPIPath(route) && !isAPIPath(r.URL.Path)) || r.URL.Path == healthPath || r.URL.Path == DesktopSessionPath {
			next.ServeHTTP(w, r)
			return
		}
		if s.firstRunSetup == nil && (r.URL.Path == accountLoginPath || r.URL.Path == accountTrustedLoginPath ||
			(s.account == nil && s.desktopSession == nil)) {
			next.ServeHTTP(w, r)
			return
		}

		cookieValue := ""
		if cookie, err := r.Cookie(sessionCookieName); err == nil {
			cookieValue = cookie.Value
		}
		bearer := bearerToken(r)
		desktop := s.desktopSession.authenticates(r, cookieValue, bearer)
		if s.firstRunSetup != nil {
			switch {
			case desktop:
				serveDesktopRequest(next, w, r)
			case isOpenAIPath(r.URL.Path):
				writeRawAPIResponse(w, openAIErrorAPIResponse(http.StatusUnauthorized, "unauthorized"))
			default:
				writeUnauthorized(w)
			}
			return
		}
		if desktop && (s.account == nil || r.URL.Path == accountPath) {
			serveDesktopRequest(next, w, r)
			return
		}
		if s.account == nil {
			writeUnauthorized(w)
			return
		}

		isOpenAI := isOpenAIPath(r.URL.Path)
		record, err := s.account.Load()
		if err == nil && r.Context().Err() == nil {
			if desktop {
				serveDesktopRequest(next, w, r)
				return
			}
			if route != nativeSelectDirectoryPath && route != nativeQuitPath {
				if session := s.activeLogin(r.Context(), cookieValue, record.SessionVersion()); session != nil {
					session.serve(next, w, r)
					return
				}
			}
			if isOpenAI && bearer != "" {
				presented, expected := sha256Token(bearer), sha256Token(record.APIKey)
				if subtle.ConstantTimeCompare(presented[:], expected[:]) == 1 {
					next.ServeHTTP(w, r)
					return
				}
			}
			if r.Method == http.MethodGet && r.URL.Path == accountPath && s.canUseTrustedLogin(r) {
				WriteActionAPIError(w, &ActionAPIError{
					Status: http.StatusUnauthorized, Code: "trusted_login_required", Message: "trusted sign-in required",
				})
				return
			}
		}
		if isOpenAI {
			writeRawAPIResponse(w, openAIErrorAPIResponse(http.StatusUnauthorized, "unauthorized"))
			return
		}
		writeUnauthorized(w)
	})
}

func desktopAuthenticated(ctx context.Context) bool {
	authenticated, _ := ctx.Value(desktopAuthenticatedKey{}).(bool)
	return authenticated
}

func serveDesktopRequest(next http.Handler, w http.ResponseWriter, r *http.Request) {
	next.ServeHTTP(w, r.WithContext(context.WithValue(r.Context(), desktopAuthenticatedKey{}, true)))
}

func requestLogin(ctx context.Context) *loginSession {
	session, _ := ctx.Value(loginSessionKey{}).(*loginSession)
	return session
}

func (s *Server) activeLogin(ctx context.Context, cookieValue, version string) *loginSession {
	session := requestLogin(ctx)
	if session == nil && cookieValue != "" {
		hash := sha256Token(cookieValue)
		s.loginMu.Lock()
		session = s.logins[hash]
		s.loginMu.Unlock()
	}
	if session != nil && session.ctx.Err() == nil && session.version == version &&
		(!session.trustedPeer.IsValid() || session.trustedPeer == networkPeer(ctx)) {
		return session
	}
	return nil
}

func (session *loginSession) serve(next http.Handler, w http.ResponseWriter, r *http.Request) {
	ctx, cancel := context.WithCancel(r.Context())
	defer cancel()
	stop := context.AfterFunc(session.ctx, cancel)
	defer stop()
	next.ServeHTTP(w, r.WithContext(context.WithValue(ctx, loginSessionKey{}, session)))
}

func (s *Server) startLogin(version string, trustedPeer netip.Addr) (string, error) {
	token, err := randomDesktopToken(rand.Reader)
	if err != nil {
		return "", err
	}
	ctx, cancel := context.WithCancel(s.lifecycleCtx)
	session := &loginSession{ctx: ctx, cancel: cancel, tokenHash: sha256Token(token), version: version, trustedPeer: trustedPeer}
	s.loginMu.Lock()
	s.logins[session.tokenHash] = session
	s.loginMu.Unlock()
	return token, nil
}

func (s *Server) watchLoginSessions() {
	// Terminal commands replace the account file in another process.
	ticker := time.NewTicker(time.Second)
	defer ticker.Stop()
	for {
		select {
		case <-s.lifecycleCtx.Done():
			return
		case <-ticker.C:
			s.revokeOutdatedLogins()
		}
	}
}

func (s *Server) revokeOutdatedLogins() {
	s.loginMu.Lock()
	defer s.loginMu.Unlock()
	if len(s.logins) == 0 {
		return
	}
	record, err := s.account.Load()
	for hash, session := range s.logins {
		if err != nil || record.SessionVersion() != session.version {
			delete(s.logins, hash)
			session.cancel()
		}
	}
}
