package server

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/base64"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"strings"
	"sync"
	"time"
)

const (
	DesktopSessionPath       = "/g0litellama/v1/desktop/session"
	desktopSessionCookieName = "g0litellama_session"
	desktopBootstrapMaxBytes = 4 << 10
	desktopTokenBytes        = 32
	desktopCapabilityTTL     = time.Minute
)

var errInvalidDesktopCapabilityRequest = errors.New("invalid desktop capability request")

type desktopAuthenticatedKey struct{}

// DesktopSession owns one process-local bootstrap capability and session.
// It stores only token hashes; the caller receives the one plaintext capability.
type DesktopSession struct {
	mu              sync.RWMutex
	random          io.Reader
	now             func() time.Time
	capabilityHash  [sha256.Size]byte
	capabilityUntil time.Time
	capabilityValid bool
	sessionHash     [sha256.Size]byte
	sessionValid    bool
	closed          bool
}

func NewDesktopSession() (*DesktopSession, string, error) {
	return newDesktopSession(rand.Reader, time.Now, desktopCapabilityTTL)
}

func newDesktopSession(random io.Reader, now func() time.Time, ttl time.Duration) (*DesktopSession, string, error) {
	capability, err := randomDesktopToken(random)
	if err != nil {
		return nil, "", err
	}
	if ttl <= 0 {
		ttl = desktopCapabilityTTL
	}
	session := &DesktopSession{
		random:          random,
		now:             now,
		capabilityHash:  sha256.Sum256([]byte(capability)),
		capabilityUntil: now().Add(ttl),
		capabilityValid: true,
	}
	return session, capability, nil
}

func randomDesktopToken(random io.Reader) (string, error) {
	value := make([]byte, desktopTokenBytes)
	if _, err := io.ReadFull(random, value); err != nil {
		return "", err
	}
	return base64.RawURLEncoding.EncodeToString(value), nil
}

func (s *DesktopSession) handleExchange(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		w.Header().Set("Allow", http.MethodPost)
		WriteActionAPIError(w, ErrActionMethodNotAllowed)
		return
	}
	capability, err := desktopCapabilityFromRequest(w, r)
	if err != nil {
		WriteActionAPIError(w, actionAPIError(http.StatusBadRequest, "invalid desktop session request"))
		return
	}

	s.mu.Lock()
	capabilityHash := sha256Token(capability)
	valid := !s.closed && s.capabilityValid && s.now().Before(s.capabilityUntil) &&
		subtle.ConstantTimeCompare(s.capabilityHash[:], capabilityHash[:]) == 1
	if !valid {
		s.mu.Unlock()
		writeDesktopUnauthorized(w)
		return
	}
	token, err := randomDesktopToken(s.random)
	if err != nil {
		s.mu.Unlock()
		WriteActionAPIError(w, actionAPIError(http.StatusInternalServerError, "create desktop session"))
		return
	}
	s.capabilityValid = false
	s.capabilityHash = [sha256.Size]byte{}
	s.sessionHash = sha256.Sum256([]byte(token))
	s.sessionValid = true
	s.mu.Unlock()

	http.SetCookie(w, &http.Cookie{
		Name:     desktopSessionCookieName,
		Value:    token,
		Path:     "/",
		HttpOnly: true,
		SameSite: http.SameSiteStrictMode,
	})
	w.WriteHeader(http.StatusNoContent)
}

func desktopCapabilityFromRequest(w http.ResponseWriter, r *http.Request) (string, error) {
	if authorization := strings.TrimSpace(r.Header.Get("Authorization")); authorization != "" {
		if len(authorization) > desktopBootstrapMaxBytes {
			return "", errInvalidDesktopCapabilityRequest
		}
		parts := strings.Fields(authorization)
		if len(parts) != 2 || !strings.EqualFold(parts[0], "Bearer") || parts[1] == "" {
			return "", errInvalidDesktopCapabilityRequest
		}
		return parts[1], nil
	}

	r.Body = http.MaxBytesReader(w, r.Body, desktopBootstrapMaxBytes)
	decoder := json.NewDecoder(r.Body)
	decoder.DisallowUnknownFields()
	var request struct {
		Capability string `json:"capability"`
	}
	if err := decoder.Decode(&request); err != nil {
		if errors.Is(err, io.EOF) {
			return "", nil
		}
		return "", errInvalidDesktopCapabilityRequest
	}
	if err := decoder.Decode(&struct{}{}); !errors.Is(err, io.EOF) {
		return "", errInvalidDesktopCapabilityRequest
	}
	return request.Capability, nil
}

func sha256Token(value string) [sha256.Size]byte {
	return sha256.Sum256([]byte(value))
}

func (s *DesktopSession) middleware(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == DesktopSessionPath || !isAPIPath(r.URL.Path) || desktopAuthenticated(r.Context()) {
			next.ServeHTTP(w, r)
			return
		}
		cookie, err := r.Cookie(desktopSessionCookieName)
		if err != nil || !s.authorized(cookie.Value) {
			writeDesktopUnauthorized(w)
			return
		}
		next.ServeHTTP(w, r.WithContext(context.WithValue(r.Context(), desktopAuthenticatedKey{}, true)))
	})
}

func desktopAuthenticated(ctx context.Context) bool {
	authenticated, _ := ctx.Value(desktopAuthenticatedKey{}).(bool)
	return authenticated
}

func (s *DesktopSession) authorized(token string) bool {
	hash := sha256Token(token)
	s.mu.RLock()
	defer s.mu.RUnlock()
	return !s.closed && s.sessionValid && subtle.ConstantTimeCompare(s.sessionHash[:], hash[:]) == 1
}

func (s *DesktopSession) Close() {
	s.mu.Lock()
	s.closed = true
	s.capabilityValid = false
	s.sessionValid = false
	s.capabilityHash = [sha256.Size]byte{}
	s.sessionHash = [sha256.Size]byte{}
	s.mu.Unlock()
}

func writeDesktopUnauthorized(w http.ResponseWriter) {
	WriteActionAPIError(w, &ActionAPIError{
		Status:  http.StatusUnauthorized,
		Message: "unauthorized",
		Code:    ErrCodeUnauthorized,
	})
}
