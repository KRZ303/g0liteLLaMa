package server

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"net/http"
)

// FileRunnerSource connects authenticated runner editing to the service file.
type FileRunnerSource struct {
	Read func(id string) (FileRunnerDefinition, error)
	Save func(ctx context.Context, id, revision string, definition json.RawMessage) error
}

type FileRunnerDefinition struct {
	Path       string          `json:"path"`
	Revision   string          `json:"revision,omitempty"`
	Definition json.RawMessage `json:"definition"`
}

type fileRunnerEdit struct {
	token        string
	fileRevision string
}

func (s *Server) handleFileRunner(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	if s.fileRunners == nil {
		WriteActionAPIError(w, &ActionAPIError{Status: http.StatusNotFound, Code: ErrCodeNotFound, Message: "no service file is loaded"})
		return
	}
	session := requestLogin(r.Context())
	if session == nil {
		writeUnauthorized(w)
		return
	}
	id := r.PathValue("id")
	switch r.Method {
	case http.MethodGet:
		definition, err := s.fileRunners.Read(id)
		if err != nil {
			WriteActionAPIError(w, err)
			return
		}
		definition.Revision = ""
		WriteActionJSON(w, definition)
	case http.MethodPost:
		session.fileEditMu.Lock()
		defer session.fileEditMu.Unlock()
		definition, err := s.fileRunners.Read(id)
		if err != nil {
			WriteActionAPIError(w, err)
			return
		}
		var secret [32]byte
		rand.Read(secret[:])
		token := hex.EncodeToString(secret[:])
		if session.fileEdits == nil {
			session.fileEdits = make(map[string]fileRunnerEdit)
		}
		session.fileEdits[id] = fileRunnerEdit{token: token, fileRevision: definition.Revision}
		definition.Revision = token
		WriteActionJSON(w, definition)
	case http.MethodDelete:
		session.fileEditMu.Lock()
		delete(session.fileEdits, id)
		session.fileEditMu.Unlock()
		w.WriteHeader(http.StatusNoContent)
	case http.MethodPut:
		var input struct {
			Revision   string          `json:"revision"`
			Definition json.RawMessage `json:"definition"`
		}
		if err := decodeNativeRequestJSON(w, r, &input); err != nil {
			status := http.StatusBadRequest
			if errors.Is(err, errNativeRequestTooLarge) {
				status = http.StatusRequestEntityTooLarge
			}
			WriteActionAPIError(w, &ActionAPIError{Status: status, Code: ErrCodeBadRequest, Message: "supply a revision and runner definition in one JSON object"})
			return
		}
		if len(input.Revision) != 64 || len(input.Definition) == 0 {
			WriteActionAPIError(w, &ActionAPIError{Status: http.StatusBadRequest, Code: ErrCodeBadRequest, Message: "unlock the runner to obtain its revision before saving"})
			return
		}
		session.fileEditMu.Lock()
		defer session.fileEditMu.Unlock()
		edit, ok := session.fileEdits[id]
		if !ok || input.Revision != edit.token {
			WriteActionAPIError(w, &ActionAPIError{Status: http.StatusConflict, Code: "service_file_locked", Message: "The edit is locked. Unlock the runner again before saving."})
			return
		}
		if session.ctx.Err() != nil {
			writeUnauthorized(w)
			return
		}
		if err := s.fileRunners.Save(r.Context(), id, edit.fileRevision, input.Definition); err != nil {
			WriteActionAPIError(w, err)
			return
		}
		delete(session.fileEdits, id)
		WriteActionJSON(w, struct{}{})
	default:
		w.Header().Set("Allow", "GET, POST, PUT, DELETE")
		WriteActionAPIError(w, &ActionAPIError{Status: http.StatusMethodNotAllowed, Code: ErrCodeBadRequest, Message: "method not allowed"})
	}
}
