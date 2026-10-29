package server

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"
)

type fakeNativeHost struct {
	mu        sync.Mutex
	path      string
	found     bool
	selectErr error
	quitErr   error
	quitCalls int
	quitDone  chan struct{}
}

func (h *fakeNativeHost) SelectDirectory(ctx context.Context) (string, bool, error) {
	return h.path, h.found, h.selectErr
}

func (h *fakeNativeHost) Quit(ctx context.Context) error {
	h.mu.Lock()
	h.quitCalls++
	h.mu.Unlock()
	if h.quitDone != nil {
		select {
		case h.quitDone <- struct{}{}:
		default:
		}
	}
	return h.quitErr
}

func (h *fakeNativeHost) quitCallCount() int {
	h.mu.Lock()
	defer h.mu.Unlock()
	return h.quitCalls
}

func nativeHostTestHandler(t *testing.T, host NativeHost) http.Handler {
	t.Helper()
	return New(Options{NativeHost: host}).Handler()
}

func TestNativeHostRoutesRegisteredWhenHostConfigured(t *testing.T) {
	host := &fakeNativeHost{path: "/home/user/projects", found: true, quitDone: make(chan struct{}, 1)}
	handler := nativeHostTestHandler(t, host)

	selectRec := httptest.NewRecorder()
	handler.ServeHTTP(selectRec, httptest.NewRequest(http.MethodPost, nativeSelectDirectoryPath, nil))

	if selectRec.Code != http.StatusOK {
		t.Fatalf("select-directory status = %d, want %d: %s", selectRec.Code, http.StatusOK, selectRec.Body.String())
	}
	var selection struct {
		Path *string `json:"path"`
	}
	if err := json.NewDecoder(selectRec.Body).Decode(&selection); err != nil {
		t.Fatalf("decode select-directory body: %v", err)
	}
	if selection.Path == nil || *selection.Path != "/home/user/projects" {
		t.Fatalf("select-directory path = %v, want /home/user/projects", selection.Path)
	}

	quitRec := httptest.NewRecorder()
	handler.ServeHTTP(quitRec, httptest.NewRequest(http.MethodPost, nativeQuitPath, nil))

	if quitRec.Code != http.StatusAccepted {
		t.Fatalf("quit status = %d, want %d: %s", quitRec.Code, http.StatusAccepted, quitRec.Body.String())
	}
	if body := quitRec.Body.String(); body != "" {
		t.Fatalf("quit body = %q, want empty body", body)
	}
	select {
	case <-host.quitDone:
	case <-time.After(2 * time.Second):
		t.Fatal("quit was not invoked")
	}
}

func TestNativeHostRoutesAbsentWithoutHost(t *testing.T) {
	handler := nativeHostTestHandler(t, nil)

	for _, path := range []string{nativeSelectDirectoryPath, nativeQuitPath} {
		rec := httptest.NewRecorder()
		handler.ServeHTTP(rec, httptest.NewRequest(http.MethodPost, path, nil))
		if rec.Code != http.StatusNotFound {
			t.Fatalf("POST %s status = %d, want %d", path, rec.Code, http.StatusNotFound)
		}
	}
}

func TestNativeHostSelectDirectoryCancelReturnsNullPath(t *testing.T) {
	host := &fakeNativeHost{found: false}
	handler := nativeHostTestHandler(t, host)
	rec := httptest.NewRecorder()

	handler.ServeHTTP(rec, httptest.NewRequest(http.MethodPost, nativeSelectDirectoryPath, nil))

	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want %d: %s", rec.Code, http.StatusOK, rec.Body.String())
	}
	if body := strings.TrimSpace(rec.Body.String()); body != `{"path":null}` {
		t.Fatalf("body = %q, want {\"path\":null}", body)
	}
}

func TestNativeHostRoutesRejectNonPost(t *testing.T) {
	host := &fakeNativeHost{path: "/tmp", found: true, quitDone: make(chan struct{}, 1)}
	handler := nativeHostTestHandler(t, host)

	for _, path := range []string{nativeSelectDirectoryPath, nativeQuitPath} {
		rec := httptest.NewRecorder()
		handler.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, path, nil))
		if rec.Code != http.StatusMethodNotAllowed {
			t.Fatalf("GET %s status = %d, want %d: %s", path, rec.Code, http.StatusMethodNotAllowed, rec.Body.String())
		}
		assertStructuredActionError(t, rec, "method not allowed", ErrCodeUnsupported)
	}

	if calls := host.quitCallCount(); calls != 0 {
		t.Fatalf("quit calls after rejected GET = %d, want 0", calls)
	}
}

func TestNativeHostQuitInvokedExactlyOnce(t *testing.T) {
	host := &fakeNativeHost{quitDone: make(chan struct{}, 1)}
	handler := nativeHostTestHandler(t, host)

	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, httptest.NewRequest(http.MethodPost, nativeQuitPath, nil))

	if rec.Code != http.StatusAccepted {
		t.Fatalf("status = %d, want %d: %s", rec.Code, http.StatusAccepted, rec.Body.String())
	}
	select {
	case <-host.quitDone:
	case <-time.After(2 * time.Second):
		t.Fatal("quit was not invoked")
	}
	if calls := host.quitCallCount(); calls != 1 {
		t.Fatalf("quit calls = %d, want 1", calls)
	}
}

func TestNativeHostSelectDirectoryErrorIsGeneric(t *testing.T) {
	host := &fakeNativeHost{
		selectErr: errors.New("open /home/user/secret/folder: permission denied"),
	}
	handler := nativeHostTestHandler(t, host)

	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, httptest.NewRequest(http.MethodPost, nativeSelectDirectoryPath, nil))

	if rec.Code != http.StatusInternalServerError {
		t.Fatalf("status = %d, want %d: %s", rec.Code, http.StatusInternalServerError, rec.Body.String())
	}
	assertStructuredActionError(t, rec, nativeSelectDirectoryFailure, ErrCodeInternal)
	if body := rec.Body.String(); strings.Contains(body, "/home/user/secret") {
		t.Fatalf("body = %q, want host error detail omitted", body)
	}
}

func TestNativeHostQuitErrorStillAnswersClient(t *testing.T) {
	host := &fakeNativeHost{
		quitErr:  errors.New("shutdown failed for /home/user/secret"),
		quitDone: make(chan struct{}, 1),
	}
	handler := nativeHostTestHandler(t, host)

	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, httptest.NewRequest(http.MethodPost, nativeQuitPath, nil))

	if rec.Code != http.StatusAccepted {
		t.Fatalf("status = %d, want %d: %s", rec.Code, http.StatusAccepted, rec.Body.String())
	}
	if body := rec.Body.String(); body != "" {
		t.Fatalf("quit body = %q, want empty body", body)
	}
	select {
	case <-host.quitDone:
	case <-time.After(2 * time.Second):
		t.Fatal("quit was not invoked")
	}
}
