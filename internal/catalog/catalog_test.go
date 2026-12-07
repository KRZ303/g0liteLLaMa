package catalog

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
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

func TestDefaultCatalogContainsOptionalArtifacts(t *testing.T) {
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
	assertEntry(t, entries, "julia-1-gguf", filepath.Join(root, "llamacpp", "decision", "Julia-1-Q8_0.gguf"))
	assertEntry(t, entries, "gemma4-litert", filepath.Join(root, "litert", "main", "gemma-4-E2B-it.litertlm"))
	assertEntry(t, entries, "embeddinggemma2-270m-litert", filepath.Join(root, "litert", "embedding", "embeddinggemma-2-text-270m.litertlm"))
	assertEntry(t, entries, "embeddinggemma2-440m-litert", filepath.Join(root, "litert", "embedding", "embeddinggemma-2-text-vision-440m.litertlm"))
	assertEntry(t, entries, "embeddinggemma2-litert", filepath.Join(root, "litert", "embedding", "embeddinggemma-2-740m.litertlm"))
	native := findEntry(t, entries, "embeddinggemma2-litert")
	if native.SHA256 != "e7a8a2204b91e0f96e92960e84a09a89212e1633dcb7575a9bf3378b4df77f4c" || len(native.Companions) != 0 {
		t.Fatalf("native embedding model = %#v", native)
	}
	if len(entries) != 14 {
		t.Fatalf("entry count = %d, want 14", len(entries))
	}

	for _, entry := range entries {
		if entry.Required {
			t.Fatalf("suggestion %q is marked required", entry.ID)
		}
		if entry.State != StateMissing {
			t.Fatalf("entry %q state = %q, want missing", entry.ID, entry.State)
		}
		if entry.SHA256 == "" {
			t.Fatalf("entry %q SHA-256 is empty", entry.ID)
		}
		if revision, err := hex.DecodeString(entry.Revision); err != nil || len(revision) != 20 {
			t.Fatalf("entry %q revision = %q, want a 40-character hexadecimal commit", entry.ID, entry.Revision)
		}
	}
}

func TestQwen3VLRetrievalArtifacts(t *testing.T) {
	root := t.TempDir()
	entries := NewDefault(root).Entries()
	for _, tt := range []struct {
		id, role, stem, revision, modelHash, projectorHash string
		modalities                                         []string
	}{
		{
			id: "qwen3-vl-embedding-2b-gguf", role: "embedding", stem: "Qwen3-VL-Embedding-2B",
			revision:      "608fc16365b286124e1f908e2603a981a3759994",
			modelHash:     "feec6d40b22cacd3860863fb2e2fa2c3d20e4842dd6a65f290a3d501ab44ed1e",
			projectorHash: "d35b24beca8f743ed2ebd56fb357881b90457d2509fea5521cd71a28378f790a",
			modalities:    []string{"text", "image", "video"},
		},
		{
			id: "qwen3-vl-reranker-2b-gguf", role: "reranking", stem: "Qwen3-VL-Reranker-2B",
			revision:      "b42939538f4bb30f1529b43261f96dc7aa1303e9",
			modelHash:     "85c048fb57f2880049630fc056503f7171f9c286467e8c4f3b2246b2730a2234",
			projectorHash: "c3a81543f73f754bdad60f5d777dbe6bbcfa54009d1517825ed6acf03f4d5e58",
			modalities:    []string{"text", "image"},
		},
	} {
		t.Run(tt.id, func(t *testing.T) {
			model := findEntry(t, entries, tt.id)
			filename := tt.stem + "-Q4_K_M.gguf"
			assertRepoFilenameRole(t, entries, tt.id, "gorse-io/"+tt.stem+"-GGUF", filename, "llamacpp", tt.role)
			assertEntry(t, entries, tt.id, filepath.Join(root, "llamacpp", tt.role, filename))
			if model.Revision != tt.revision || model.SHA256 != tt.modelHash || model.Required ||
				model.Variant != "Q4_K_M" || !reflect.DeepEqual(model.InputModalities, tt.modalities) {
				t.Fatalf("unexpected model metadata: %#v", model)
			}
			projector := "mmproj-" + tt.stem + "-F16.gguf"
			want := []Companion{{Filename: projector, TargetPath: filepath.Join(filepath.Dir(model.TargetPath), projector), SHA256: tt.projectorHash}}
			if !reflect.DeepEqual(model.Companions, want) || GGUFProjectorFilename(model.ID) != projector {
				t.Fatalf("unexpected projector: %#v", model.Companions)
			}
		})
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
	assertRepoFilenameRole(t, entries, "julia-1-gguf", "ggml-org/Julia-1-GGUF", "Julia-1-Q8_0.gguf", "llamacpp", "decision")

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

func TestCatalogFindsVerifiedJuliaFile(t *testing.T) {
	t.Parallel()

	root := t.TempDir()
	path := filepath.Join(root, "llamacpp", "decision", "Julia-1-Q8_0.gguf")
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte("local decision model"), 0o600); err != nil {
		t.Fatal(err)
	}
	checksum := testSHA256("local decision model")
	entry := findEntry(t, NewDefault(root, WithEntrySHA256("julia-1-gguf", checksum)).Entries(), "julia-1-gguf")
	if entry.State != StatePresent || entry.Verification != "verified" || entry.Required {
		t.Fatalf("local Julia entry = %#v", entry)
	}
}

func TestDownloadUsesHuggingFaceTokenAndAtomicRename(t *testing.T) {
	t.Setenv("HF_TOKEN", "hf_secret")

	root := t.TempDir()
	var sawAuth string
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		sawAuth = r.Header.Get("Authorization")
		if r.URL.Path != "/unsloth/gemma-4-E2B-it-qat-GGUF/resolve/2ea637031baa8dc847d64b5dbb7011fd6a445849/gemma-4-E2B-it-qat-UD-Q4_K_XL.gguf" {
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
	if entry.State != StatePresent || entry.Verification != VerificationVerified || entry.ActualSHA256 != "" {
		t.Fatalf("download = %#v, want a verified present model", entry)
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
	source := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write([]byte("model"))
	}))
	defer source.Close()
	models := NewDefault(root, WithBaseURL(source.URL), WithEntrySHA256("gemma4-litert", testSHA256("model")))
	entry, err := models.Download(t.Context(), "gemma4-litert")
	if err != nil {
		t.Fatal(err)
	}
	catalog := NewDefault(root, WithEntrySHA256("gemma4-litert", testSHA256("model")))
	if found := findEntry(t, catalog.Entries(), entry.ID); !found.Managed {
		t.Fatalf("download was not managed after restart: %+v", found)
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

func TestDownloadRejectsIncompleteResponse(t *testing.T) {
	for _, tt := range []struct {
		name          string
		status        int
		contentLength string
		body          string
	}{
		{name: "short body", status: http.StatusOK, contentLength: "10", body: "short"},
		{name: "partial response", status: http.StatusPartialContent, contentLength: "5", body: "short"},
		{name: "empty body", status: http.StatusOK, contentLength: "0"},
	} {
		t.Run(tt.name, func(t *testing.T) {
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				w.Header().Set("Content-Length", tt.contentLength)
				w.WriteHeader(tt.status)
				_, _ = w.Write([]byte(tt.body))
			}))
			defer server.Close()

			catalog := NewDefault(t.TempDir(), WithBaseURL(server.URL), WithEntrySHA256("gemma4-gguf", testSHA256("model-data")))
			entry, err := catalog.Download(context.Background(), "gemma4-gguf")
			if err == nil || entry.State != StateError || entry.Verification != "" || entry.ActualSHA256 != "" {
				t.Fatalf("download = %#v, %v, want an error without verification", entry, err)
			}
			for _, path := range []string{entry.TargetPath, entry.TargetPath + ".part"} {
				if _, err := os.Stat(path); !os.IsNotExist(err) {
					t.Fatalf("file survived failure: %s: %v", path, err)
				}
			}
			if got := catalogEntry(t, catalog, entry.ID); got.State != StateError {
				t.Fatalf("download state after refresh = %q, want error", got.State)
			}
		})
	}
}

func TestDownloadKeepsModelWithChecksumMismatch(t *testing.T) {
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
	entry, err := catalog.Download(context.Background(), "gemma4-gguf")
	if err != nil {
		t.Fatalf("download: %v", err)
	}
	if entry.State != StatePresent || entry.Verification != VerificationMismatch ||
		entry.SHA256 != testSHA256(valid) || entry.ActualSHA256 != testSHA256(invalid) || entry.LastError != "" {
		t.Fatalf("download = %#v, want a present model with both digests", entry)
	}
	if content, readErr := os.ReadFile(entry.TargetPath); readErr != nil || string(content) != invalid {
		t.Fatalf("downloaded model = %q, read error = %v", content, readErr)
	}
	if _, statErr := os.Stat(entry.TargetPath + ".part"); !os.IsNotExist(statErr) {
		t.Fatalf("partial file exists after mismatch: %v", statErr)
	}
}

func TestEntriesKeepExistingModelWithChecksumMismatch(t *testing.T) {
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
	if refreshed.State != StatePresent || refreshed.Verification != VerificationMismatch ||
		refreshed.ActualSHA256 != testSHA256("corrupt-model") || refreshed.LastError != "" {
		t.Fatalf("existing model = %#v, want a checksum warning", refreshed)
	}

	if err := os.WriteFile(entry.TargetPath, []byte(valid), 0o600); err != nil {
		t.Fatalf("replace model with valid bytes: %v", err)
	}
	if err := os.Chtimes(entry.TargetPath, time.Now(), time.Now().Add(time.Second)); err != nil {
		t.Fatal(err)
	}
	if refreshed = catalogEntry(t, catalog, entry.ID); refreshed.State != StatePresent ||
		refreshed.Verification != VerificationVerified || refreshed.ActualSHA256 != "" {
		t.Fatalf("replaced model = %#v, want verified with no actual digest", refreshed)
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
	const good = "verified-model"
	const bad = "altered-model!"
	catalog := NewDefault(root, WithEntrySHA256("gemma4-gguf", testSHA256(good)))
	entry := catalogEntry(t, catalog, "gemma4-gguf")
	if err := os.MkdirAll(filepath.Dir(entry.TargetPath), 0o755); err != nil {
		t.Fatalf("create model directory: %v", err)
	}
	if err := os.WriteFile(entry.TargetPath, []byte(bad), 0o600); err != nil {
		t.Fatalf("write model: %v", err)
	}
	stat, err := os.Stat(entry.TargetPath)
	if err != nil {
		t.Fatal(err)
	}
	first := catalogEntry(t, catalog, entry.ID)
	if first.Verification != VerificationMismatch || first.ActualSHA256 != testSHA256(bad) {
		t.Fatalf("first refresh = %#v, want mismatch", first)
	}
	if err := os.WriteFile(entry.TargetPath, []byte(good), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.Chtimes(entry.TargetPath, stat.ModTime(), stat.ModTime()); err != nil {
		t.Fatal(err)
	}
	second := catalogEntry(t, catalog, entry.ID)
	if second.ActualSHA256 != first.ActualSHA256 {
		t.Fatalf("second refresh read unchanged fingerprint: %#v", second)
	}
	if err := os.Chtimes(entry.TargetPath, stat.ModTime(), stat.ModTime().Add(time.Second)); err != nil {
		t.Fatal(err)
	}
	if refreshed := catalogEntry(t, catalog, entry.ID); refreshed.Verification != VerificationVerified || refreshed.ActualSHA256 != "" {
		t.Fatalf("refresh after timestamp change = %#v, want verified", refreshed)
	}
}

func TestCachedMismatchRequiresReadableFile(t *testing.T) {
	catalog := NewDefault(t.TempDir())
	entry := catalogEntry(t, catalog, "gemma4-gguf")
	if err := os.MkdirAll(filepath.Dir(entry.TargetPath), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(entry.TargetPath, []byte("alternate model"), 0o600); err != nil {
		t.Fatal(err)
	}
	if got := catalogEntry(t, catalog, entry.ID); got.State != StatePresent || got.Verification != VerificationMismatch {
		t.Fatalf("before permission change = %#v, want a present mismatch", got)
	}
	if err := os.Chmod(entry.TargetPath, 0); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Chmod(entry.TargetPath, 0o600) })
	if file, err := os.Open(entry.TargetPath); err == nil {
		_ = file.Close()
		t.Skip("filesystem and user allow reading the file without read permissions")
	} else if !errors.Is(err, os.ErrPermission) {
		t.Fatal(err)
	}
	if got := catalogEntry(t, catalog, entry.ID); got.State != StateError || got.Verification != "" || got.ActualSHA256 != "" {
		t.Fatalf("after permission change = %#v, want an error without verification", got)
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

func TestDownloadSameIDAlreadyDownloadingReturnsErrorAfterRefresh(t *testing.T) {
	root := t.TempDir()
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
			if len(paths) == 1 {
				_, _ = w.Write([]byte("new-tokenizer"))
			} else {
				_, _ = w.Write([]byte("tokenizer"))
			}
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
	if err != nil || downloaded.State != StatePresent || downloaded.Verification != VerificationMismatch ||
		downloaded.ActualSHA256 != testSHA256("new-tokenizer") {
		t.Fatalf("download = %#v, %v", downloaded, err)
	}
	if content, err := os.ReadFile(tokenizer); err != nil || string(content) != "new-tokenizer" {
		t.Fatalf("tokenizer = %q, %v", content, err)
	}
	if err := os.Remove(tokenizer); err != nil {
		t.Fatal(err)
	}
	if got := findEntry(t, catalog.Entries(), "companion-model"); got.State != StateMissing || got.Verification != "" || got.ActualSHA256 != "" {
		t.Fatalf("entry without tokenizer = %#v, want missing without verification", got)
	}
	if redownloaded, err := catalog.Download(context.Background(), "companion-model"); err != nil ||
		redownloaded.Verification != VerificationVerified || redownloaded.ActualSHA256 != "" {
		t.Fatalf("redownload = %#v, %v", redownloaded, err)
	}
	if err := os.WriteFile(tokenizer, []byte("tampered"), 0o600); err != nil {
		t.Fatal(err)
	}
	if got := findEntry(t, catalog.Entries(), "companion-model"); got.State != StatePresent ||
		got.Verification != VerificationMismatch || got.ActualSHA256 != testSHA256("tampered") {
		t.Fatalf("entry with tampered tokenizer = %#v, want a companion mismatch", got)
	}
	if _, err := catalog.Delete(context.Background(), "companion-model"); err == nil {
		t.Fatal("delete accepted a user-modified companion")
	}
	for _, path := range []string{entry.TargetPath, tokenizer} {
		if _, err := os.Stat(path); err != nil {
			t.Fatalf("%s was not preserved: %v", path, err)
		}
	}
	if len(paths) != 3 {
		t.Fatalf("requests = %v, want tokenizer+model followed by tokenizer only", paths)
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
	if got := findEntry(t, c.Entries(), entry.ID); got.State != StatePresent ||
		got.Verification != VerificationMismatch || got.ActualSHA256 != testSHA256("tampered") {
		t.Fatalf("entry with tampered projector = %#v, want a companion mismatch", got)
	}
	if _, err := c.Delete(context.Background(), entry.ID); err == nil {
		t.Fatal("delete accepted a user-modified projector")
	}
	for _, path := range []string{entry.TargetPath, projector} {
		if _, err := os.Stat(path); err != nil {
			t.Fatalf("file was not preserved: %s: %v", path, err)
		}
	}
}
