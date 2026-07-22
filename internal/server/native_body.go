package server

import (
	"encoding/json"
	"errors"
	"io"
	"net/http"
)

var errNativeRequestTooLarge = errors.New("request body too large")

func decodeNativeRequestJSON(w http.ResponseWriter, r *http.Request, out any) error {
	decoder := json.NewDecoder(http.MaxBytesReader(w, r.Body, maxNativeRequestBytes))
	decoder.DisallowUnknownFields()
	err := decoder.Decode(out)
	var maxErr *http.MaxBytesError
	if errors.As(err, &maxErr) {
		return errNativeRequestTooLarge
	}
	if err != nil {
		return err
	}
	if err := decoder.Decode(&struct{}{}); !errors.Is(err, io.EOF) {
		return errors.New("request body must contain one JSON object")
	}
	return nil
}

func readNativeRequestBody(w http.ResponseWriter, r *http.Request) ([]byte, error) {
	body, err := io.ReadAll(http.MaxBytesReader(w, r.Body, maxNativeRequestBytes))
	if err == nil {
		return body, nil
	}
	var maxErr *http.MaxBytesError
	if errors.As(err, &maxErr) {
		return nil, errNativeRequestTooLarge
	}
	return nil, err
}
