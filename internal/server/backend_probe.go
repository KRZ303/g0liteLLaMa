package server

import (
	"errors"
	"io"
	"net/http"

	"g0litellama/internal/backendprobe"
	"g0litellama/internal/control"
	"g0litellama/internal/store"
)

func (s *Server) handleBackendProbe(w http.ResponseWriter, r *http.Request) {
	if !RequireActionMethod(w, r, http.MethodPost) {
		return
	}
	if s.operations == nil {
		WriteActionAPIError(w, actionAPIError(http.StatusServiceUnavailable, "operations are not configured"))
		return
	}
	var request backendprobe.Request
	if r.Body != nil {
		if err := decodeNativeRequestJSON(w, r, &request); err != nil && !errors.Is(err, io.EOF) {
			status := http.StatusBadRequest
			if errors.Is(err, errNativeRequestTooLarge) {
				status = http.StatusRequestEntityTooLarge
			}
			WriteActionAPIError(w, &ActionAPIError{Status: status, Message: "invalid backend probe request", Code: ErrCodeBadRequest})
			return
		}
	}
	id, err := generateID()
	if err != nil {
		WriteActionAPIError(w, &ActionAPIError{Status: http.StatusInternalServerError, Message: "generate action id", Code: ErrCodeInternal})
		return
	}
	op, err := s.operations.ProbeBackends(r.Context(), control.OperationRequest{ID: id, Source: store.SourceAPI}, request)
	if err != nil {
		WriteActionAPIError(w, operationActionAPIError(err))
		return
	}
	op.Start()
	go finishOperation(op)
	WriteActionJSON(w, struct {
		ActionID store.ActionID      `json:"actionId"`
		TaskID   store.TaskID        `json:"taskId"`
		Revision store.StateRevision `json:"revision"`
	}{ActionID: op.ActionID, TaskID: op.TaskID, Revision: op.Revision})
}
