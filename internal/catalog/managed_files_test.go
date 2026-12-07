package catalog

import (
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"sync/atomic"
	"testing"
)

func TestSuggestedDownloadProtectsUserFilesAtTheCanonicalPath(t *testing.T) {
	root := t.TempDir()
	var requests atomic.Int64
	source := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		requests.Add(1)
		_, _ = w.Write([]byte("pinned"))
	}))
	t.Cleanup(source.Close)
	open := func() *Catalog {
		return NewDefault(root, WithBaseURL(source.URL), WithEntrySHA256("gemma4-litert", testSHA256("pinned")))
	}
	models := open()
	entry := catalogEntry(t, models, "gemma4-litert")
	if err := os.MkdirAll(filepath.Dir(entry.TargetPath), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(entry.TargetPath, []byte("copied"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := models.PreflightDownload(entry.ID); !errors.Is(err, ErrModelDestinationOccupied) {
		t.Fatalf("preflight error = %v", err)
	}
	if _, err := models.Download(t.Context(), entry.ID); !errors.Is(err, ErrModelDestinationOccupied) {
		t.Fatalf("download error = %v", err)
	}
	models = open()
	if got := findEntry(t, models.Inventory().Inventory, entry.ID); got.Managed || got.State != StatePresent || got.Verification != VerificationMismatch {
		t.Fatalf("copied model after restart = %+v", got)
	}
	if _, err := models.Delete(t.Context(), entry.ID); err == nil {
		t.Fatal("delete accepted a user-supplied file")
	}
	if contents, err := os.ReadFile(entry.TargetPath); err != nil || string(contents) != "copied" {
		t.Fatalf("copied file = %q, %v", contents, err)
	}
	if err := os.WriteFile(entry.TargetPath, []byte("pinned"), 0o600); err != nil {
		t.Fatal(err)
	}
	models = open()
	if got, err := models.Download(t.Context(), entry.ID); err != nil || got.Managed || got.Verification != VerificationVerified {
		t.Fatalf("existing pinned model = %+v, %v", got, err)
	}
	if got := requests.Load(); got != 0 {
		t.Fatalf("requests for an existing file = %d, want 0", got)
	}
}

func TestSuggestedDownloadPreservesAFileCopiedDuringTheRequest(t *testing.T) {
	root := t.TempDir()
	target := filepath.Join(root, "litert", "main", "gemma-4-E2B-it.litertlm")
	source := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		if err := os.WriteFile(target, []byte("copied during transfer"), 0o600); err != nil {
			t.Error(err)
		}
		_, _ = w.Write([]byte("pinned"))
	}))
	t.Cleanup(source.Close)
	models := NewDefault(root, WithBaseURL(source.URL), WithEntrySHA256("gemma4-litert", testSHA256("pinned")))
	if _, err := models.Download(t.Context(), "gemma4-litert"); err == nil {
		t.Fatal("download replaced a file copied during the request")
	}
	if contents, err := os.ReadFile(target); err != nil || string(contents) != "copied during transfer" {
		t.Fatalf("target = %q, %v", contents, err)
	}
	if got := models.Inventory().Inventory; len(got) != 1 || got[0].Managed {
		t.Fatalf("inventory after collision = %+v", got)
	}
}

func TestSuggestedDownloadRollsBackWhenItsReceiptCannotBeWritten(t *testing.T) {
	root := t.TempDir()
	writeInventoryFile(t, root, managedModelReceipts)
	source := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write([]byte("pinned"))
	}))
	t.Cleanup(source.Close)
	models := NewDefault(root, WithBaseURL(source.URL), WithEntrySHA256("gemma4-litert", testSHA256("pinned")))
	if _, err := models.Download(t.Context(), "gemma4-litert"); err == nil {
		t.Fatal("download did not report the receipt failure")
	}
	if got := models.Inventory().Inventory; len(got) != 0 {
		t.Fatalf("failed download published inventory = %+v", got)
	}
}

func TestManagedModelOwnershipDetectsAReplacementWithTheSameMetadata(t *testing.T) {
	root := t.TempDir()
	source := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write([]byte("pinned"))
	}))
	t.Cleanup(source.Close)
	models := NewDefault(root, WithBaseURL(source.URL), WithEntrySHA256("gemma4-litert", testSHA256("pinned")))
	entry, err := models.Download(t.Context(), "gemma4-litert")
	if err != nil {
		t.Fatal(err)
	}
	info, err := os.Stat(entry.TargetPath)
	if err != nil {
		t.Fatal(err)
	}
	replacement := filepath.Join(filepath.Dir(entry.TargetPath), "replacement.part")
	if err := os.WriteFile(replacement, []byte("copied"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.Chtimes(replacement, info.ModTime(), info.ModTime()); err != nil {
		t.Fatal(err)
	}
	if err := os.Remove(entry.TargetPath); err != nil {
		t.Fatal(err)
	}
	if err := os.Rename(replacement, entry.TargetPath); err != nil {
		t.Fatal(err)
	}
	if got := findEntry(t, models.Inventory().Inventory, entry.ID); got.Managed || got.Verification != VerificationMismatch {
		t.Fatalf("replacement = %+v", got)
	}
	if _, err := models.Delete(t.Context(), entry.ID); err == nil {
		t.Fatal("delete accepted a user replacement")
	}
}

func TestInventoryExposesAnOwnedCompanionAfterThePrimaryDownloadFails(t *testing.T) {
	root := t.TempDir()
	source := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if filepath.Base(r.URL.Path) == "companion.gguf" {
			_, _ = w.Write([]byte("different"))
			return
		}
		http.NotFound(w, r)
	}))
	t.Cleanup(source.Close)
	const id = "companion-test"
	models := NewDefault(root, WithBaseURL(source.URL))
	models.add(Entry{ID: id, Repo: "owner/repo", Filename: "primary.gguf", TargetPath: filepath.Join(root, "primary.gguf"), SHA256: testSHA256("primary"),
		Companions: []Companion{{Filename: "companion.gguf", TargetPath: filepath.Join(root, "companion.gguf"), SHA256: testSHA256("companion")}}})
	if _, err := models.Download(t.Context(), id); err == nil {
		t.Fatal("expected the primary download to fail")
	}
	row := findEntry(t, models.Inventory().Inventory, id)
	if !row.Managed || row.RelativePath != "companion.gguf" || row.LaunchUnavailableReason == "" {
		t.Fatalf("partially installed model = %+v", row)
	}
	if _, err := models.PreflightDownload(id); !errors.Is(err, ErrModelDestinationOccupied) {
		t.Fatalf("preflight with an existing companion = %v", err)
	}
	if _, err := models.Delete(t.Context(), id); err != nil {
		t.Fatal(err)
	}
	if len(models.Inventory().Inventory) != 0 {
		t.Fatal("owned companion survived deletion")
	}
}
