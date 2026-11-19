package catalog

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

func TestDefaultCatalogContainsRequiredArtifacts(t *testing.T) {
	t.Parallel()

	root := t.TempDir()
	catalog := NewDefault(root)
	entries := catalog.Entries()

	assertEntry(t, entries, "gemma4-gguf", filepath.Join(root, "llamacpp", "main", "gemma-4-E2B-it-qat-UD-Q4_K_XL.gguf"))
	assertEntry(t, entries, "qwen35-2b-gguf", filepath.Join(root, "llamacpp", "main", "Qwen3.5-2B-IQ4_NL.gguf"))
	assertEntry(t, entries, "qwen35-08b-gguf", filepath.Join(root, "llamacpp", "main", "Qwen3.5-0.8B-UD-Q8_K_XL.gguf"))
	assertEntry(t, entries, "qwen3-embedding-q8-mungert", filepath.Join(root, "llamacpp", "embedding", "Qwen3-Embedding-0.6B-q8_0.gguf"))
	assertEntry(t, entries, "qwen3-embedding-iq4-mungert", filepath.Join(root, "llamacpp", "embedding", "Qwen3-Embedding-0.6B-iq4_nl.gguf"))
	assertEntry(t, entries, "qwen3-reranker-q4km", filepath.Join(root, "llamacpp", "reranking", "Qwen3-Reranker-0.6B-Q4_K_M.gguf"))
	assertEntry(t, entries, "gemma4-litert", filepath.Join(root, "litert", "main", "gemma-4-E2B-it.litertlm"))
	assertEntry(t, entries, "embeddinggemma2-270m-litert", filepath.Join(root, "litert", "embedding", "embeddinggemma-2-text-270m.litertlm"))
	assertEntry(t, entries, "embeddinggemma2-440m-litert", filepath.Join(root, "litert", "embedding", "embeddinggemma-2-text-vision-440m.litertlm"))
	assertEntry(t, entries, "embeddinggemma2-litert", filepath.Join(root, "litert", "embedding", "embeddinggemma-2-740m.litertlm"))
	native := findEntry(t, entries, "embeddinggemma2-litert")
	if native.SHA256 != "e7a8a2204b91e0f96e92960e84a09a89212e1633dcb7575a9bf3378b4df77f4c" || len(native.Companions) != 0 {
		t.Fatalf("native embedding model = %#v", native)
	}
	if len(entries) != 11 {
		t.Fatalf("entry count = %d, want 11", len(entries))
	}

	for _, entry := range entries {
		if entry.Required != !strings.HasPrefix(entry.ID, "embeddinggemma2-") {
			t.Fatalf("entry %q required = %v", entry.ID, entry.Required)
		}
		if entry.State != StateMissing {
			t.Fatalf("entry %q state = %q, want missing", entry.ID, entry.State)
		}
		if entry.SHA256 == "" {
			t.Fatalf("entry %q SHA-256 is empty", entry.ID)
		}
	}
}

func findEntry(t *testing.T, entries []Entry, id string) Entry {
	t.Helper()
	for _, entry := range entries {
		if entry.ID == id {
			return entry
		}
	}
	t.Fatalf("entry %q not found", id)
	return Entry{}
}

func TestDefaultCatalogUsesRequestedHuggingFaceRepositories(t *testing.T) {
	t.Parallel()

	entries := NewDefault(t.TempDir()).Entries()

	assertRepoFilenameRole(
		t,
		entries,
		"qwen3-reranker-q4km",
		"Voodisss/Qwen3-Reranker-0.6B-GGUF-llama_cpp",
		"Qwen3-Reranker-0.6B-Q4_K_M.gguf",
		"llamacpp",
		"reranking",
	)
	assertRepoFilenameRole(
		t,
		entries,
		"qwen3-embedding-q8-mungert",
		"Mungert/Qwen3-Embedding-0.6B-GGUF",
		"Qwen3-Embedding-0.6B-q8_0.gguf",
		"llamacpp",
		"embedding",
	)
	assertRepoFilenameRole(
		t,
		entries,
		"qwen3-embedding-iq4-mungert",
		"Mungert/Qwen3-Embedding-0.6B-GGUF",
		"Qwen3-Embedding-0.6B-iq4_nl.gguf",
		"llamacpp",
		"embedding",
	)
	assertRepoFilenameRole(
		t,
		entries,
		"qwen35-2b-gguf",
		"unsloth/Qwen3.5-2B-GGUF",
		"Qwen3.5-2B-IQ4_NL.gguf",
		"llamacpp",
		"main",
	)
	assertRepoFilenameRole(
		t,
		entries,
		"qwen35-08b-gguf",
		"unsloth/Qwen3.5-0.8B-GGUF",
		"Qwen3.5-0.8B-UD-Q8_K_XL.gguf",
		"llamacpp",
		"main",
	)

	for _, entry := range entries {
		if entry.ID == "qwen3-embedding-gguf" {
			t.Fatalf("removed legacy catalog entry qwen3-embedding-gguf is still present")
		}
	}
}

func TestDownloadUsesHuggingFaceTokenAndAtomicRename(t *testing.T) {
	t.Setenv("HF_TOKEN", "hf_secret")

	root := t.TempDir()
	var sawAuth string
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		sawAuth = r.Header.Get("Authorization")
		if r.URL.Path != "/unsloth/gemma-4-E2B-it-qat-GGUF/resolve/main/gemma-4-E2B-it-qat-UD-Q4_K_XL.gguf" {
			t.Fatalf("path = %q", r.URL.Path)
		}
		w.Header().Set("content-length", "10")
		_, _ = w.Write([]byte("model-data"))
	}))
	defer server.Close()

	catalog := NewDefault(root, WithBaseURL(server.URL), WithEntrySHA256("gemma4-gguf", testSHA256("model-data")))
	var progressBytes, progressTotal int64
	entry, err := catalog.Download(context.Background(), "gemma4-gguf", WithDownloadProgress(func(completed, total int64) {
		progressBytes, progressTotal = completed, total
	}))
	if err != nil {
		t.Fatalf("download: %v", err)
	}

	if sawAuth != "Bearer hf_secret" {
		t.Fatalf("authorization = %q, want bearer token", sawAuth)
	}
	content, err := os.ReadFile(entry.TargetPath)
	if err != nil {
		t.Fatalf("read downloaded model: %v", err)
	}
	if string(content) != "model-data" {
		t.Fatalf("content = %q", string(content))
	}
	if _, err := os.Stat(entry.TargetPath + ".part"); !os.IsNotExist(err) {
		t.Fatalf("partial file still exists: %v", err)
	}
	if entry.State != StatePresent {
		t.Fatalf("state = %q, want present", entry.State)
	}
	if entry.BytesDownloaded != 10 || entry.SizeBytes != 10 {
		t.Fatalf("bytes = %d/%d, want 10/10", entry.BytesDownloaded, entry.SizeBytes)
	}
	if progressBytes != 10 || progressTotal != 10 || entry.Source != DownloadSourceHuggingFace {
		t.Fatalf("progress/source = %d/%d %q", progressBytes, progressTotal, entry.Source)
	}
}

func TestDeleteRemovesCatalogTargetAndPreservesReadme(t *testing.T) {
	root := t.TempDir()
	catalog := NewDefault(root)
	entry := catalogEntry(t, catalog, "gemma4-litert")
	if err := os.MkdirAll(filepath.Dir(entry.TargetPath), 0o755); err != nil {
		t.Fatalf("create model dir: %v", err)
	}
	if err := os.WriteFile(entry.TargetPath, []byte("model"), 0o644); err != nil {
		t.Fatalf("write model: %v", err)
	}
	readme := filepath.Join(root, "README.md")
	if err := os.WriteFile(readme, []byte("placeholder"), 0o644); err != nil {
		t.Fatalf("write readme: %v", err)
	}

	updated, err := catalog.Delete(context.Background(), "gemma4-litert")
	if err != nil {
		t.Fatalf("Delete: %v", err)
	}
	if updated.State != StateMissing {
		t.Fatalf("state after delete = %q, want missing", updated.State)
	}
	if _, err := os.Stat(entry.TargetPath); !os.IsNotExist(err) {
		t.Fatalf("target still exists or stat error: %v", err)
	}
	if _, err := os.Stat(readme); err != nil {
		t.Fatalf("readme was not preserved: %v", err)
	}
}

func TestDeleteRejectsCatalogTargetOutsideModelRoot(t *testing.T) {
	root := t.TempDir()
	outside := filepath.Join(t.TempDir(), "escape.gguf")
	if err := os.WriteFile(outside, []byte("model"), 0o644); err != nil {
		t.Fatalf("write outside file: %v", err)
	}
	catalog := NewDefault(root)
	catalog.entries["escape"] = Entry{ID: "escape", TargetPath: outside}
	catalog.order = append(catalog.order, "escape")

	if _, err := catalog.Delete(context.Background(), "escape"); err == nil {
		t.Fatal("Delete outside model root succeeded")
	}
	if _, err := os.Stat(outside); err != nil {
		t.Fatalf("outside file should remain: %v", err)
	}
}

func TestDownloadUsesNextcloudPublicShareSource(t *testing.T) {
	root := t.TempDir()
	var sawAuth string
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		sawAuth = r.Header.Get("Authorization")
		if r.URL.Path != "/public.php/webdav/litert/main/gemma-4-E2B-it.litertlm" {
			t.Fatalf("path = %q", r.URL.Path)
		}
		_, _ = w.Write([]byte("model-data"))
	}))
	defer server.Close()

	catalog := NewDefault(root, WithEntrySHA256("gemma4-litert", testSHA256("model-data")))
	entry, err := catalog.Download(context.Background(), "gemma4-litert", WithDownloadSource(DownloadSource{
		Type:           DownloadSourceNextcloud,
		PublicShareURL: server.URL + "/s/share-secret",
	}))
	if err != nil {
		t.Fatalf("download: %v", err)
	}

	if sawAuth != "Basic c2hhcmUtc2VjcmV0Og==" {
		t.Fatalf("authorization = %q, want Nextcloud public share basic auth", sawAuth)
	}
	if content, err := os.ReadFile(entry.TargetPath); err != nil || string(content) != "model-data" {
		t.Fatalf("downloaded content = %q, err=%v", content, err)
	}
}

func catalogEntry(t *testing.T, catalog *Catalog, id string) Entry {
	t.Helper()
	for _, entry := range catalog.Entries() {
		if entry.ID == id {
			return entry
		}
	}
	t.Fatalf("catalog entry %q missing", id)
	return Entry{}
}

func TestDownloadRejectsMalformedNextcloudSourceWithoutLeakingToken(t *testing.T) {
	root := t.TempDir()
	catalog := NewDefault(root)

	entry, err := catalog.Download(context.Background(), "gemma4-litert", WithDownloadSource(DownloadSource{
		Type:           DownloadSourceNextcloud,
		PublicShareURL: "https://nextcloud.example/s/share-secret/%zz",
	}))
	if err == nil {
		t.Fatal("expected malformed source error")
	}
	if !errors.Is(err, ErrInvalidDownloadSource) {
		t.Fatalf("error = %v, want ErrInvalidDownloadSource", err)
	}
	if strings.Contains(err.Error(), "share-secret") || strings.Contains(entry.LastError, "share-secret") {
		t.Fatalf("source leaked: err=%q lastError=%q", err.Error(), entry.LastError)
	}
}

func TestDownloadRejectsNextcloudShareURLWithTrailingPath(t *testing.T) {
	root := t.TempDir()
	catalog := NewDefault(root)

	_, err := catalog.Download(context.Background(), "gemma4-litert", WithDownloadSource(DownloadSource{
		Type:           DownloadSourceNextcloud,
		PublicShareURL: "https://nextcloud.example/s/share-secret/extra",
	}))
	if err == nil {
		t.Fatal("expected malformed source error")
	}
	if !errors.Is(err, ErrInvalidDownloadSource) || strings.Contains(err.Error(), "share-secret") {
		t.Fatalf("error = %v, want redacted invalid source", err)
	}
}

func TestDownloadErrorsRedactNextcloudSource(t *testing.T) {
	root := t.TempDir()
	shareURL := ""
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Error(w, "bad share-secret Basic c2hhcmUtc2VjcmV0Og== "+shareURL, http.StatusUnauthorized)
	}))
	defer server.Close()
	shareURL = server.URL + "/s/share-secret"

	catalog := NewDefault(root)
	entry, err := catalog.Download(context.Background(), "gemma4-litert", WithDownloadSource(DownloadSource{
		Type:           DownloadSourceNextcloud,
		PublicShareURL: shareURL,
	}))
	if err == nil {
		t.Fatal("expected download error")
	}
	for _, text := range []string{err.Error(), entry.LastError} {
		if strings.Contains(text, "share-secret") || strings.Contains(text, shareURL) || strings.Contains(text, "c2hhcmUtc2VjcmV0Og==") {
			t.Fatalf("source leaked: %q", text)
		}
	}
}

func TestDownloadCleansPartialFileOnWriteFailure(t *testing.T) {
	root := t.TempDir()
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("content-length", "10")
		_, _ = w.Write([]byte("short"))
	}))
	defer server.Close()

	catalog := NewDefault(root, WithBaseURL(server.URL), WithEntrySHA256("gemma4-gguf", testSHA256("model-data")))
	entry, err := catalog.Download(context.Background(), "gemma4-gguf")
	if err == nil {
		t.Fatal("expected download error")
	}
	if _, statErr := os.Stat(entry.TargetPath + ".part"); !os.IsNotExist(statErr) {
		t.Fatalf("partial file exists after failure: %v", statErr)
	}
	if _, statErr := os.Stat(entry.TargetPath); !os.IsNotExist(statErr) {
		t.Fatalf("final file exists after failure: %v", statErr)
	}
}

func TestDownloadRejectsChecksumMismatchAndPreservesExistingModel(t *testing.T) {
	root := t.TempDir()
	const valid = "expected-model"
	const invalid = "unexpected-model"
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(invalid))
	}))
	t.Cleanup(server.Close)

	catalog := NewDefault(root,
		WithBaseURL(server.URL),
		WithEntrySHA256("gemma4-gguf", testSHA256(valid)),
	)
	entry := catalogEntry(t, catalog, "gemma4-gguf")
	if err := os.MkdirAll(filepath.Dir(entry.TargetPath), 0o755); err != nil {
		t.Fatalf("create model directory: %v", err)
	}
	if err := os.WriteFile(entry.TargetPath, []byte(valid), 0o600); err != nil {
		t.Fatalf("write existing model: %v", err)
	}

	updated, err := catalog.Download(context.Background(), entry.ID)
	if !errors.Is(err, ErrSHA256Mismatch) {
		t.Fatalf("download error = %v, want checksum mismatch", err)
	}
	if !strings.Contains(err.Error(), testSHA256(valid)) || !strings.Contains(err.Error(), testSHA256(invalid)) {
		t.Fatalf("checksum error = %q, want expected and actual digest", err)
	}
	if content, readErr := os.ReadFile(entry.TargetPath); readErr != nil || string(content) != valid {
		t.Fatalf("existing model = %q, read error = %v", content, readErr)
	}
	if _, statErr := os.Stat(entry.TargetPath + ".part"); !os.IsNotExist(statErr) {
		t.Fatalf("partial file exists after mismatch: %v", statErr)
	}
	if updated.State != StateError {
		t.Fatalf("state = %q, want error", updated.State)
	}
}

func TestEntriesDoNotAdvertiseCorruptExistingModel(t *testing.T) {
	root := t.TempDir()
	const valid = "verified-model"
	catalog := NewDefault(root, WithEntrySHA256("gemma4-gguf", testSHA256(valid)))
	entry := catalogEntry(t, catalog, "gemma4-gguf")
	if err := os.MkdirAll(filepath.Dir(entry.TargetPath), 0o755); err != nil {
		t.Fatalf("create model directory: %v", err)
	}
	if err := os.WriteFile(entry.TargetPath, []byte("corrupt-model"), 0o600); err != nil {
		t.Fatalf("write corrupt model: %v", err)
	}

	refreshed := catalogEntry(t, catalog, entry.ID)
	if refreshed.State != StateError {
		t.Fatalf("corrupt model state = %q, want error", refreshed.State)
	}
	if !strings.Contains(refreshed.LastError, ErrSHA256Mismatch.Error()) {
		t.Fatalf("corrupt model error = %q", refreshed.LastError)
	}

	if err := os.WriteFile(entry.TargetPath, []byte(valid), 0o600); err != nil {
		t.Fatalf("replace model with valid bytes: %v", err)
	}
	if refreshed = catalogEntry(t, catalog, entry.ID); refreshed.State != StatePresent {
		t.Fatalf("verified model state = %q, want present", refreshed.State)
	}
}

func TestDownloadRejectsMissingChecksumBeforeRequest(t *testing.T) {
	root := t.TempDir()
	requests := 0
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		requests++
		t.Fatal("download request made without a pinned checksum")
	}))
	t.Cleanup(server.Close)

	catalog := NewDefault(root,
		WithBaseURL(server.URL),
		WithEntrySHA256("gemma4-gguf", ""),
	)
	entry, err := catalog.Download(context.Background(), "gemma4-gguf")
	if !errors.Is(err, ErrMissingSHA256) {
		t.Fatalf("download error = %v, want missing checksum", err)
	}
	if requests != 0 {
		t.Fatalf("requests = %d, want 0", requests)
	}
	if _, statErr := os.Stat(entry.TargetPath + ".part"); !os.IsNotExist(statErr) {
		t.Fatalf("partial file exists without checksum: %v", statErr)
	}
}

func TestDownloadCancellationCleansPartialFile(t *testing.T) {
	root := t.TempDir()
	started := make(chan struct{})
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("content-length", "1024")
		w.WriteHeader(http.StatusOK)
		w.(http.Flusher).Flush()
		close(started)
		<-r.Context().Done()
	}))
	t.Cleanup(server.Close)

	catalog := NewDefault(root, WithBaseURL(server.URL))
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan error, 1)
	go func() {
		_, err := catalog.Download(ctx, "gemma4-gguf")
		done <- err
	}()
	select {
	case <-started:
	case <-time.After(time.Second):
		t.Fatal("download did not begin")
	}
	cancel()
	if err := <-done; !errors.Is(err, context.Canceled) {
		t.Fatalf("download error = %v, want context canceled", err)
	}
	entry := catalogEntry(t, catalog, "gemma4-gguf")
	if _, err := os.Stat(entry.TargetPath + ".part"); !os.IsNotExist(err) {
		t.Fatalf("partial file exists after cancellation: %v", err)
	}
	if _, err := os.Stat(entry.TargetPath); !os.IsNotExist(err) {
		t.Fatalf("final file exists after cancellation: %v", err)
	}
}

func TestExistingVerificationUsesMetadataCacheAndInvalidatesChangedFile(t *testing.T) {
	root := t.TempDir()
	const content = "verified-model"
	catalog := NewDefault(root, WithEntrySHA256("gemma4-gguf", testSHA256(content)))
	entry := catalogEntry(t, catalog, "gemma4-gguf")
	if err := os.MkdirAll(filepath.Dir(entry.TargetPath), 0o755); err != nil {
		t.Fatalf("create model directory: %v", err)
	}
	if err := os.WriteFile(entry.TargetPath, []byte(content), 0o600); err != nil {
		t.Fatalf("write model: %v", err)
	}
	if err := catalog.verifyExisting(entry); err != nil {
		t.Fatalf("first verification: %v", err)
	}
	catalog.mu.Lock()
	first, ok := catalog.verified[entry.TargetPath]
	catalog.mu.Unlock()
	if !ok || first.sum != testSHA256(content) {
		t.Fatalf("verification cache = %#v, found = %v", first, ok)
	}
	if err := catalog.verifyExisting(entry); err != nil {
		t.Fatalf("cached verification: %v", err)
	}

	if err := os.WriteFile(entry.TargetPath, []byte("corrupt-model!"), 0o600); err != nil {
		t.Fatalf("corrupt model: %v", err)
	}
	if err := os.Chtimes(entry.TargetPath, time.Now(), time.Now().Add(time.Second)); err != nil {
		t.Fatalf("update model timestamp: %v", err)
	}
	if err := catalog.verifyExisting(entry); !errors.Is(err, ErrSHA256Mismatch) {
		t.Fatalf("changed model verification = %v, want checksum mismatch", err)
	}
}

func TestDefaultSetupModelIDs(t *testing.T) {
	want := []string{"gemma4-litert", "qwen3-embedding-iq4-mungert", "qwen3-reranker-q4km"}
	got := DefaultSetupModelIDs()
	if strings.Join(got, ",") != strings.Join(want, ",") {
		t.Fatalf("default setup model ids = %#v, want %#v", got, want)
	}
}

func TestDownloadErrorsRedactTokens(t *testing.T) {
	t.Setenv("HUGGING_FACE_HUB_TOKEN", "hf_secret")

	root := t.TempDir()
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Error(w, "bad token hf_secret", http.StatusUnauthorized)
	}))
	defer server.Close()

	catalog := NewDefault(root, WithBaseURL(server.URL))
	_, err := catalog.Download(context.Background(), "gemma4-gguf")
	if err == nil {
		t.Fatal("expected download error")
	}
	if strings.Contains(err.Error(), "hf_secret") {
		t.Fatalf("error leaked token: %s", err)
	}
	if !strings.Contains(err.Error(), "[redacted]") {
		t.Fatalf("error = %q, want redaction marker", err.Error())
	}
}

func TestDownloadSameIDAlreadyDownloadingReturnsErrorAfterRefreshWithExistingTarget(t *testing.T) {
	root := t.TempDir()
	targetPath := filepath.Join(root, "llamacpp", "main", "gemma-4-E2B-it-qat-UD-Q4_K_XL.gguf")
	if err := os.MkdirAll(filepath.Dir(targetPath), 0o755); err != nil {
		t.Fatalf("create model dir: %v", err)
	}
	if err := os.WriteFile(targetPath, []byte("old-model"), 0o600); err != nil {
		t.Fatalf("write existing model: %v", err)
	}
	firstRequest := make(chan struct{})
	releaseFirst := make(chan struct{})
	var requests int32
	var releaseOnce sync.Once

	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if atomic.AddInt32(&requests, 1) == 1 {
			close(firstRequest)
			<-releaseFirst
			w.Header().Set("content-length", "10")
			_, _ = w.Write([]byte("model-data"))
			return
		}
		http.Error(w, "duplicate request", http.StatusConflict)
	}))
	t.Cleanup(server.Close)
	t.Cleanup(func() {
		releaseOnce.Do(func() {
			close(releaseFirst)
		})
	})

	catalog := NewDefault(root, WithBaseURL(server.URL), WithEntrySHA256("gemma4-gguf", testSHA256("model-data")))
	firstDone := make(chan error, 1)
	go func() {
		_, err := catalog.Download(context.Background(), "gemma4-gguf")
		firstDone <- err
	}()

	select {
	case <-firstRequest:
	case <-time.After(time.Second):
		t.Fatal("first download did not reach server")
	}

	_ = catalog.Entries()
	secondCtx, cancel := context.WithTimeout(context.Background(), 200*time.Millisecond)
	defer cancel()
	_, err := catalog.Download(secondCtx, "gemma4-gguf")
	gotRequests := atomic.LoadInt32(&requests)

	releaseOnce.Do(func() {
		close(releaseFirst)
	})
	if err := <-firstDone; err != nil {
		t.Fatalf("first download: %v", err)
	}
	if err == nil || !strings.Contains(err.Error(), "already downloading") {
		t.Fatalf("second download error = %v, want already downloading", err)
	}
	if gotRequests != 1 {
		t.Fatalf("upstream requests = %d, want 1", gotRequests)
	}
}

func assertEntry(t *testing.T, entries []Entry, id string, targetPath string) {
	t.Helper()

	for _, entry := range entries {
		if entry.ID == id {
			if entry.TargetPath != targetPath {
				t.Fatalf("%s target = %q, want %q", id, entry.TargetPath, targetPath)
			}
			return
		}
	}
	encoded, _ := json.Marshal(entries)
	t.Fatalf("entry %q not found in %s", id, encoded)
}

func testSHA256(content string) string {
	sum := sha256.Sum256([]byte(content))
	return fmt.Sprintf("%x", sum)
}

func assertRepoFilenameRole(
	t *testing.T,
	entries []Entry,
	id string,
	repo string,
	filename string,
	runtimeName string,
	role string,
) {
	t.Helper()

	for _, entry := range entries {
		if entry.ID != id {
			continue
		}
		if entry.Repo != repo {
			t.Fatalf("%s repo = %q, want %q", id, entry.Repo, repo)
		}
		if entry.Filename != filename {
			t.Fatalf("%s filename = %q, want %q", id, entry.Filename, filename)
		}
		if entry.Runtime != runtimeName || entry.Role != role {
			t.Fatalf("%s runtime/role = %q/%q, want %q/%q", id, entry.Runtime, entry.Role, runtimeName, role)
		}
		return
	}
	encoded, _ := json.Marshal(entries)
	t.Fatalf("entry %q not found in %s", id, encoded)
}

func TestDownloadFetchesVerifiesAndDeletesCompanionFiles(t *testing.T) {
	root := t.TempDir()
	var paths []string
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		paths = append(paths, r.URL.Path)
		switch r.URL.Path {
		case "/test/companion-model/resolve/main/companion.bin":
			_, _ = w.Write([]byte("tokenizer"))
		case "/test/companion-model/resolve/main/model.bin":
			_, _ = w.Write([]byte("model-data"))
		default:
			t.Errorf("unexpected path %q", r.URL.Path)
		}
	}))
	defer server.Close()
	catalog := NewDefault(root, WithBaseURL(server.URL))
	entry := Entry{
		ID: "companion-model", Repo: "test/companion-model", Filename: "model.bin",
		TargetPath: filepath.Join(root, "model.bin"), SHA256: testSHA256("model-data"),
		Companions: []Companion{{Filename: "companion.bin", TargetPath: filepath.Join(root, "companion.bin"), SHA256: testSHA256("tokenizer")}},
	}
	catalog.add(entry)
	tokenizer := entry.Companions[0].TargetPath

	downloaded, err := catalog.Download(context.Background(), "companion-model")
	if err != nil || downloaded.State != StatePresent {
		t.Fatalf("download = %#v, %v", downloaded, err)
	}
	if content, err := os.ReadFile(tokenizer); err != nil || string(content) != "tokenizer" {
		t.Fatalf("tokenizer = %q, %v", content, err)
	}
	if err := os.Remove(tokenizer); err != nil {
		t.Fatal(err)
	}
	if got := findEntry(t, catalog.Entries(), "companion-model"); got.State != StateMissing {
		t.Fatalf("state without tokenizer = %q, want missing", got.State)
	}
	if _, err := catalog.Download(context.Background(), "companion-model"); err != nil {
		t.Fatalf("redownload: %v", err)
	}
	if err := os.WriteFile(tokenizer, []byte("tampered"), 0o600); err != nil {
		t.Fatal(err)
	}
	if got := findEntry(t, catalog.Entries(), "companion-model"); got.State != StateError {
		t.Fatalf("state with tampered tokenizer = %q, want error", got.State)
	}
	if _, err := catalog.Delete(context.Background(), "companion-model"); err != nil {
		t.Fatalf("delete: %v", err)
	}
	for _, path := range []string{entry.TargetPath, tokenizer} {
		if _, err := os.Stat(path); !os.IsNotExist(err) {
			t.Fatalf("%s survived delete: %v", path, err)
		}
	}
	if len(paths) != 4 {
		t.Fatalf("requests = %v, want tokenizer+model twice", paths)
	}
}

func TestEmbeddingGemma2CatalogArtifactsAndModalities(t *testing.T) {
	c := NewDefault(t.TempDir())
	entries := c.Entries()
	for _, test := range []struct {
		id, repo, revision, filename, sha256 string
		modalities                           []string
	}{
		{
			id: "embeddinggemma2-270m-litert", repo: "litert-community/embeddinggemma-2-text-270m-litert-lm",
			revision: "9be6e8b90982095dc05c2bd162e4b954ee4dbac7", filename: "embeddinggemma-2-text-270m.litertlm",
			sha256: "2d079ee2f6f066b1f368e8d7c819f55214eaef1d0513b312321901f30ab286fb", modalities: []string{"text"},
		},
		{
			id: "embeddinggemma2-440m-litert", repo: "litert-community/embeddinggemma-2-text-vision-440m-litert-lm",
			revision: "538e6574db281b4fe17993a3212f10c73bd678c6", filename: "embeddinggemma-2-text-vision-440m.litertlm",
			sha256: "92dcbea108899e5d6e30d919b0744f90d9967e80c67a4ab5503ac16d54f62eb0", modalities: []string{"text", "image"},
		},
	} {
		entry := findEntry(t, entries, test.id)
		if entry.Repo != test.repo || entry.Revision != test.revision ||
			entry.Filename != test.filename || entry.SHA256 != test.sha256 ||
			entry.Runtime != "litert" || entry.Role != "embedding" || entry.Required ||
			len(entry.Companions) != 0 || !reflect.DeepEqual(entry.InputModalities, test.modalities) {
			t.Fatalf("%s artifact = %#v", test.id, entry)
		}
		url, _, _, err := c.huggingFaceDownloadURL(entry)
		if err != nil || url != "https://huggingface.co/"+test.repo+"/resolve/"+test.revision+"/"+test.filename {
			t.Fatalf("%s pinned URL = %q, %v", test.id, url, err)
		}
	}
	for _, entry := range entries {
		if entry.ID == "embeddinggemma-litert" {
			t.Fatal("retired 300M model remains in catalog")
		}
	}
	native := findEntry(t, entries, "embeddinggemma2-litert")
	if !reflect.DeepEqual(native.InputModalities, []string{"text", "image", "audio"}) {
		t.Fatalf("native modalities = %v", native.InputModalities)
	}
	entry := findEntry(t, entries, "embeddinggemma2-gguf")
	if entry.Repo != "ggml-org/embeddinggemma-2-GGUF" || entry.Runtime != "llamacpp" || entry.Role != "embedding" || entry.Required || entry.Filename != "embeddinggemma-2-Q8_0.gguf" || entry.SHA256 != "2188ac1deca4b77dffefd603c2776a9d76d9d74ec01841392982ebb840b09135" {
		t.Fatalf("GGUF artifact = %#v", entry)
	}
	if !reflect.DeepEqual(entry.InputModalities, []string{"text", "image", "audio", "video"}) || len(entry.Companions) != 1 {
		t.Fatalf("GGUF metadata = %#v", entry)
	}

	if entry.Revision != "6ea3e3a309d12a4779cfda98b8c19800d2d5da71" {
		t.Fatalf("GGUF revision = %q", entry.Revision)
	}
	encodedEntry, err := json.Marshal(entry)
	if err != nil {
		t.Fatal(err)
	}
	var roundTrip Entry
	if err := json.Unmarshal(encodedEntry, &roundTrip); err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(entry, roundTrip) {
		t.Fatalf("JSON projection dropped catalog metadata: %#v -> %#v", entry, roundTrip)
	}

	companion := entry.Companions[0]
	if companion.Filename != "mmproj-embeddinggemma-2-Q8_0.gguf" || companion.TargetPath != filepath.Join(filepath.Dir(entry.TargetPath), companion.Filename) || companion.SHA256 != "0531309472a6bc6f4b146c3736eee7795ec9db1903c25490d3c937490cef6dd8" {
		t.Fatalf("projector = %#v", companion)
	}
	for _, file := range append([]Entry{entry}, companionEntries(entry)...) {
		url, _, _, err := c.huggingFaceDownloadURL(file)
		if err != nil || url != "https://huggingface.co/ggml-org/embeddinggemma-2-GGUF/resolve/6ea3e3a309d12a4779cfda98b8c19800d2d5da71/"+file.Filename {
			t.Fatalf("pinned URL = %q, %v", url, err)
		}
	}
	entry.InputModalities[0] = "changed"
	entry.Companions[0].TargetPath = "changed"
	original := findEntry(t, c.Entries(), "embeddinggemma2-gguf")
	if original.InputModalities[0] != "text" || original.Companions[0].TargetPath == "changed" {
		t.Fatalf("caller changed catalog metadata: %#v", original)
	}
	legacy := findEntry(t, entries, "qwen3-embedding-iq4-mungert")
	encoded, err := json.Marshal(legacy)
	if err != nil || strings.Contains(string(encoded), "inputModalities") {
		t.Fatalf("legacy modality omission = %s, %v", encoded, err)
	}
	if !reflect.DeepEqual(DefaultSetupModelIDs(), []string{"gemma4-litert", "qwen3-embedding-iq4-mungert", "qwen3-reranker-q4km"}) {
		t.Fatal("default models changed")
	}
}

func TestEmbeddingGemma2GGUFProjectorLifecycle(t *testing.T) {
	const prefix = "/ggml-org/embeddinggemma-2-GGUF/resolve/6ea3e3a309d12a4779cfda98b8c19800d2d5da71/"
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case prefix + "embeddinggemma-2-Q8_0.gguf":
			_, _ = w.Write([]byte("model"))
		case prefix + "mmproj-embeddinggemma-2-Q8_0.gguf":
			_, _ = w.Write([]byte("projector"))
		default:
			t.Errorf("unexpected unpinned download: %s", r.URL.Path)
			http.NotFound(w, r)
		}
	}))
	defer server.Close()
	c := NewDefault(t.TempDir(), WithBaseURL(server.URL), WithEntrySHA256("embeddinggemma2-gguf", testSHA256("model")))
	entry := c.entries["embeddinggemma2-gguf"]
	entry.Companions[0].SHA256 = testSHA256("projector")
	c.entries[entry.ID] = entry
	downloaded, err := c.Download(context.Background(), entry.ID)
	if err != nil || downloaded.State != StatePresent {
		t.Fatalf("download = %#v, %v", downloaded, err)
	}
	projector := entry.Companions[0].TargetPath
	if err := os.Remove(projector); err != nil {
		t.Fatal(err)
	}
	if got := findEntry(t, c.Entries(), entry.ID); got.State != StateMissing {
		t.Fatalf("missing projector state = %s", got.State)
	}
	if _, err := c.Download(context.Background(), entry.ID); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(projector, []byte("tampered"), 0600); err != nil {
		t.Fatal(err)
	}
	if got := findEntry(t, c.Entries(), entry.ID); got.State != StateError {
		t.Fatalf("tampered projector state = %s", got.State)
	}
	if _, err := c.Delete(context.Background(), entry.ID); err != nil {
		t.Fatal(err)
	}
	for _, path := range []string{entry.TargetPath, projector} {
		if _, err := os.Stat(path); !os.IsNotExist(err) {
			t.Fatalf("file survived delete: %s: %v", path, err)
		}
	}
}
