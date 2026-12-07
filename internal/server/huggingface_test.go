package server

import (
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"g0litellama/internal/catalog"
	"g0litellama/internal/store"
)

func TestHuggingFaceRoutesStartAndCancelModelDownload(t *testing.T) {
	const commit = "607a30d783dfa663caf39e06633721c8d4cfcd7e"
	const base = "/g0litellama/v1/models/huggingface"
	upstreamStarted := make(chan struct{})
	upstreamCancelled := make(chan struct{})
	hub := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/api/models/owner/model":
			fmt.Fprintf(w, `{"id":"owner/model","sha":%q}`, commit)
		case "/api/models/owner/model/tree/" + commit:
			fmt.Fprint(w, `[{"type":"file","path":"model.litertlm","size":5}]`)
		case "/owner/model/resolve/" + commit + "/model.litertlm":
			fmt.Fprint(w, "mo")
			w.(http.Flusher).Flush()
			close(upstreamStarted)
			<-r.Context().Done()
			close(upstreamCancelled)
		default:
			http.NotFound(w, r)
		}
	}))
	defer hub.Close()
	dir := t.TempDir()
	s := New(Options{
		ModelCatalog: catalog.NewDefault(dir, catalog.WithBaseURL(hub.URL)),
		CommandBus:   store.NewCommandBus(store.AppState{}),
	})
	defer s.operations.Close()
	handler := s.Handler()
	request := func(path, body string) *httptest.ResponseRecorder {
		t.Helper()
		rec := httptest.NewRecorder()
		req := httptest.NewRequest(http.MethodPost, path, strings.NewReader(body))
		req.Header.Set("Content-Type", "application/json")
		handler.ServeHTTP(rec, req)
		return rec
	}

	resolved := request(base+"/resolve", `{"url":"https://huggingface.co/owner/model"}`)
	if resolved.Code != http.StatusOK || !strings.Contains(resolved.Body.String(), commit) || resolved.Header().Get("Cache-Control") != "no-store" {
		t.Fatalf("resolve response = %d, %s", resolved.Code, resolved.Body.String())
	}
	rejected := request(base+"/download", `{"repo":"owner/model","revision":"main","paths":["model.litertlm"]}`)
	if rejected.Code != http.StatusBadRequest {
		t.Fatalf("unresolved request = %d, %s", rejected.Code, rejected.Body.String())
	}
	body := fmt.Sprintf(`{"repo":"owner/model","revision":%q,"paths":["model.litertlm"]}`, commit)
	accepted := request(base+"/download", body)
	var task struct {
		ID store.TaskID `json:"taskId"`
	}
	if err := json.Unmarshal(accepted.Body.Bytes(), &task); accepted.Code != http.StatusAccepted || err != nil || task.ID == "" {
		t.Fatalf("download response = %d, %s", accepted.Code, accepted.Body.String())
	}
	select {
	case <-upstreamStarted:
	case <-time.After(3 * time.Second):
		t.Fatal("download did not reach upstream")
	}
	duplicate := request(base+"/download", body)
	if duplicate.Code != http.StatusConflict {
		t.Fatalf("duplicate download = %d, %s", duplicate.Code, duplicate.Body.String())
	}
	cancelled := request("/g0litellama/v1/tasks/"+string(task.ID)+"/cancel", "")
	if cancelled.Code != http.StatusOK {
		t.Fatalf("cancel response = %d, %s", cancelled.Code, cancelled.Body.String())
	}
	select {
	case <-upstreamCancelled:
	case <-time.After(3 * time.Second):
		t.Fatal("cancel did not reach upstream")
	}
	s.operations.Close()
	target := filepath.Join(dir, "huggingface", "owner", "model", "main", commit, "model.litertlm")
	if _, err := os.Stat(target); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("cancelled download published a model file: %v", err)
	}
}
