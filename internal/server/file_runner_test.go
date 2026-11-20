package server

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"g0litellama/internal/account"
)

func TestFileRunnerEditBelongsToLoginAndRunner(t *testing.T) {
	accounts := account.NewStore(t.TempDir())
	password := testPassword(t)
	if err := accounts.SetPassword(accountTestUser, password); err != nil {
		t.Fatal(err)
	}
	const prefix = "/g0litellama/v1/runners/"
	const diskRevision = "unchanged file contents"
	saves := 0
	s := New(Options{Account: accounts, FileRunners: &FileRunnerSource{
		Read: func(id string) (FileRunnerDefinition, error) {
			return FileRunnerDefinition{Revision: diskRevision, Definition: json.RawMessage(`{}`)}, nil
		},
		Save: func(_ context.Context, id, revision string, definition json.RawMessage) error {
			if id != "first" || revision != diskRevision || string(definition) != "{}" {
				t.Fatalf("unexpected save: %q %q %s", id, revision, definition)
			}
			saves++
			return nil
		},
	}})
	t.Cleanup(s.Close)
	h := s.Handler()
	firstLogin := testLogin(t, h, password)
	secondLogin := testLogin(t, h, password)
	call := func(method, id string, cookie *http.Cookie, input any, status int) *httptest.ResponseRecorder {
		t.Helper()
		rec := sendAccountTestRequest(t, h, method, prefix+id+"/file-definition", input, cookie, "")
		if rec.Code != status {
			t.Fatalf("%s %s returned %d, want %d: %s", method, id, rec.Code, status, rec.Body)
		}
		return rec
	}
	unlock := func(id string, cookie *http.Cookie) string {
		t.Helper()
		rec := call(http.MethodPost, id, cookie, nil, http.StatusOK)
		var unlocked FileRunnerDefinition
		if err := json.Unmarshal(rec.Body.Bytes(), &unlocked); err != nil || len(unlocked.Revision) != 64 {
			t.Fatalf("invalid unlock response: %v", err)
		}
		return unlocked.Revision
	}
	save := func(id string, cookie *http.Cookie, revision string, status int) {
		t.Helper()
		input := map[string]any{"revision": revision, "definition": json.RawMessage(`{}`)}
		rec := call(http.MethodPut, id, cookie, input, status)
		if status == http.StatusConflict && !strings.Contains(rec.Body.String(), "service_file_locked") {
			t.Fatalf("expected file edit lock: %s", rec.Body)
		}
	}

	call(http.MethodPost, "first", nil, nil, http.StatusUnauthorized)
	call(http.MethodGet, "first", firstLogin, nil, http.StatusOK)
	revision := unlock("first", firstLogin)
	unlock("first", secondLogin)
	otherRunner := unlock("second", firstLogin)
	save("first", secondLogin, revision, http.StatusConflict)
	save("second", firstLogin, revision, http.StatusConflict)
	save("first", firstLogin, otherRunner, http.StatusConflict)
	call(http.MethodDelete, "first", secondLogin, nil, http.StatusNoContent)
	call(http.MethodDelete, "second", firstLogin, nil, http.StatusNoContent)
	save("first", firstLogin, revision, http.StatusOK)
	save("first", firstLogin, revision, http.StatusConflict)

	cancelled := unlock("first", firstLogin)
	call(http.MethodDelete, "first", firstLogin, nil, http.StatusNoContent)
	save("first", firstLogin, cancelled, http.StatusConflict)
	superseded := unlock("first", firstLogin)
	fresh := unlock("first", firstLogin)
	save("first", firstLogin, superseded, http.StatusConflict)
	save("first", firstLogin, fresh, http.StatusOK)
	if saves != 2 {
		t.Fatalf("save source called %d times; want 2", saves)
	}
}
