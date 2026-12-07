package server

import (
	"encoding/json"
	"errors"
	"net/http"

	"g0litellama/internal/catalog"
	"g0litellama/internal/control"
	"g0litellama/internal/store"
)

func (s *Server) handleHuggingFaceResolve(w http.ResponseWriter, r *http.Request) {
	var request struct {
		URL string `json:"url"`
	}
	if !s.readHuggingFaceRequest(w, r, &request) {
		return
	}
	repository, err := s.modelCatalog.ResolveHuggingFace(r.Context(), request.URL)
	if err != nil {
		status := http.StatusBadGateway
		if errors.Is(err, catalog.ErrHuggingFaceInput) {
			status = http.StatusBadRequest
		} else if errors.Is(err, catalog.ErrHuggingFaceNotFound) {
			status = http.StatusNotFound
		}
		WriteActionAPIError(w, actionAPIError(status, err.Error()))
		return
	}
	body, err := json.Marshal(repository)
	if err != nil || len(body) > 8<<20 {
		WriteActionAPIError(w, actionAPIError(http.StatusBadGateway, "Hugging Face repository file list exceeds the response limit"))
		return
	}
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("Content-Type", "application/json")
	_, _ = w.Write(body)
}

func (s *Server) handleHuggingFaceDownload(w http.ResponseWriter, r *http.Request) {
	var request catalog.HuggingFaceDownloadRequest
	if !s.readHuggingFaceRequest(w, r, &request) {
		return
	}
	if _, err := request.Destination(); err != nil {
		WriteActionAPIError(w, actionAPIError(http.StatusBadRequest, err.Error()))
		return
	}
	if s.operations == nil {
		WriteActionAPIError(w, actionAPIError(http.StatusServiceUnavailable, "operations are not configured"))
		return
	}
	id, err := generateID()
	if err != nil {
		WriteActionAPIError(w, actionAPIError(http.StatusInternalServerError, "generate action id"))
		return
	}
	op, err := s.operations.DownloadHuggingFace(r.Context(), control.OperationRequest{ID: id, Source: store.SourceAPI}, request)
	if err != nil {
		WriteActionAPIError(w, operationActionAPIError(err))
		return
	}
	op.Start()
	go finishOperation(op)
	WriteActionJSONStatus(w, http.StatusAccepted, struct {
		ActionID store.ActionID      `json:"actionId"`
		TaskID   store.TaskID        `json:"taskId"`
		Revision store.StateRevision `json:"revision"`
	}{ActionID: op.ActionID, TaskID: op.TaskID, Revision: op.Revision})
}

func (s *Server) readHuggingFaceRequest(w http.ResponseWriter, r *http.Request, request any) bool {
	if r.Method != http.MethodPost {
		WriteActionAPIError(w, ErrActionMethodNotAllowed)
		return false
	}
	if s.modelCatalog == nil {
		WriteActionAPIError(w, actionAPIError(http.StatusServiceUnavailable, "model catalog is not configured"))
		return false
	}
	if err := decodeNativeRequestJSON(w, r, request); err != nil {
		status := http.StatusBadRequest
		if errors.Is(err, errNativeRequestTooLarge) {
			status = http.StatusRequestEntityTooLarge
		}
		WriteActionAPIError(w, actionAPIError(status, "decode Hugging Face model request"))
		return false
	}
	return true
}
