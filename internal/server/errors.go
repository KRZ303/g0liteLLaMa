package server

import (
	"encoding/json"
	"errors"
	"net/http"
)

// ActionAPIError is a structured error response for the action API.
type ActionAPIError struct {
	Status  int    `json:"-"`
	Message string `json:"error"`
	Code    string `json:"code"`
}

func (e *ActionAPIError) Error() string {
	return e.Message
}

// ActionAPIErrorCode constants identify error categories.
const (
	ErrCodeBadRequest   = "bad_request"
	ErrCodeUnauthorized = "unauthorized"
	ErrCodeNotFound     = "not_found"
	ErrCodeConflict     = "conflict"
	ErrCodeInternal     = "internal_error"
	ErrCodeUnsupported  = "unsupported"
)

var (
	ErrActionMethodNotAllowed = &ActionAPIError{Status: http.StatusMethodNotAllowed, Message: "method not allowed", Code: ErrCodeUnsupported}
	ErrActionNotFound         = &ActionAPIError{Status: http.StatusNotFound, Message: "not found", Code: ErrCodeNotFound}
	ErrActionDecode           = &ActionAPIError{Status: http.StatusBadRequest, Message: "decode request body", Code: ErrCodeBadRequest}
	ErrActionUnsupportedMedia = &ActionAPIError{Status: http.StatusUnsupportedMediaType, Message: "content-type must be application/json", Code: ErrCodeBadRequest}
)

// WriteActionAPIError writes a structured error response to w.
func WriteActionAPIError(w http.ResponseWriter, err error) {
	var apiErr *ActionAPIError
	if errors.As(err, &apiErr) {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(apiErr.Status)
		json.NewEncoder(w).Encode(apiErr)
		return
	}
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(http.StatusInternalServerError)
	json.NewEncoder(w).Encode(&ActionAPIError{
		Status:  http.StatusInternalServerError,
		Message: err.Error(),
		Code:    ErrCodeInternal,
	})
}

func actionAPIError(status int, message string) *ActionAPIError {
	return &ActionAPIError{Status: status, Message: message, Code: actionAPIErrorCode(status)}
}

func actionAPIErrorResponse(status int, message string) rawAPIResponse {
	return jsonAPIResponse(status, actionAPIError(status, message))
}

func actionAPIErrorCode(status int) string {
	switch status {
	case http.StatusBadRequest, http.StatusRequestEntityTooLarge:
		return ErrCodeBadRequest
	case http.StatusUnauthorized:
		return ErrCodeUnauthorized
	case http.StatusNotFound:
		return ErrCodeNotFound
	case http.StatusConflict:
		return ErrCodeConflict
	case http.StatusMethodNotAllowed, http.StatusNotImplemented:
		return ErrCodeUnsupported
	default:
		return ErrCodeInternal
	}
}

func RequireActionMethod(w http.ResponseWriter, r *http.Request, method string) bool {
	if r.Method == method {
		return true
	}
	WriteActionAPIError(w, ErrActionMethodNotAllowed)
	return false
}

// WriteActionJSON writes a JSON 200 response, falling back to error.
func WriteActionJSON(w http.ResponseWriter, v any) {
	WriteActionJSONStatus(w, http.StatusOK, v)
}

// WriteActionJSONStatus writes JSON response with explicit status.
func WriteActionJSONStatus(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	json.NewEncoder(w).Encode(v)
}
