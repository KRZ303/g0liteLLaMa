package server

import (
	"context"
	"net/http"
)

const (
	nativeSelectDirectoryPath = "/g0litellama/v1/desktop/native/select-directory"
	nativeQuitPath            = "/g0litellama/v1/desktop/native/quit"

	nativeSelectDirectoryFailure = "select directory failed"
)

// NativeHost is implemented by the desktop shell. It is nil in every
// non-desktop mode, which is why the routes are registered conditionally.
type NativeHost interface {
	// SelectDirectory prompts for one folder. found is false when the user
	// cancels.
	SelectDirectory(ctx context.Context) (path string, found bool, err error)
	// Quit asks the shell to shut the application down.
	Quit(ctx context.Context) error
}

func (s *Server) handleNativeSelectDirectory(w http.ResponseWriter, r *http.Request) {
	if !RequireActionMethod(w, r, http.MethodPost) {
		return
	}

	path, found, err := s.nativeHost.SelectDirectory(r.Context())
	if err != nil {
		// The host error may contain a filesystem path, so keep it out of the
		// response body.
		WriteActionAPIError(w, actionAPIError(http.StatusInternalServerError, nativeSelectDirectoryFailure))
		return
	}

	var selection *string
	if found {
		selection = &path
	}
	WriteActionJSON(w, struct {
		Path *string `json:"path"`
	}{Path: selection})
}

func (s *Server) handleNativeQuit(w http.ResponseWriter, r *http.Request) {
	if !RequireActionMethod(w, r, http.MethodPost) {
		return
	}

	// Answer the request before the shell exits. The goroutine must not use the
	// request context because that is cancelled as soon as this handler returns.
	ctx := context.WithoutCancel(r.Context())
	host := s.nativeHost
	w.WriteHeader(http.StatusAccepted)
	if flusher, ok := w.(http.Flusher); ok {
		flusher.Flush()
	}
	go func() {
		defer recoverServerGoroutine("native host quit", nil)
		_ = host.Quit(ctx)
	}()
}
