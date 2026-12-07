package catalog

import (
	"context"
	"crypto/sha1"
	"crypto/sha256"
	"errors"
	"fmt"
	"io/fs"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
)

const hubTestCommit = "607a30d783dfa663caf39e06633721c8d4cfcd7e"

func TestResolveHuggingFacePinsRepositoryAndFileLinks(t *testing.T) {
	t.Setenv("HF_TOKEN", "hf_fixture")
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if got := r.Header.Get("Authorization"); got != "Bearer hf_fixture" {
			t.Errorf("authorization header = %q", got)
		}
		switch r.URL.EscapedPath() {
		case "/api/models/model", "/api/models/owner/model/revision/feature%2Frelease":
			fmt.Fprintf(w, `{"id":"owner/model","sha":%q}`, hubTestCommit)
		case "/api/models/owner/model/tree/" + hubTestCommit:
			if r.URL.Query().Get("cursor") == "page-2" {
				fmt.Fprint(w, `[{"type":"file","path":"nested/model.litertlm","size":12}]`)
				return
			}
			w.Header().Set("Link", fmt.Sprintf("<http://%s%s?cursor=page-2>; rel=\"next\"", r.Host, r.URL.Path))
			fmt.Fprint(w, `[{"type":"file","path":"README.md","size":7},{"type":"directory","path":"nested"}]`)
		default:
			http.NotFound(w, r)
		}
	}))
	defer server.Close()
	catalog := NewDefault(t.TempDir(), WithBaseURL(server.URL))

	for _, trial := range []struct {
		url      string
		selected string
	}{
		{"https://huggingface.co/model", ""},
		{"https://huggingface.co/owner/model/blob/feature%2Frelease/nested/model.litertlm?download=true", "nested/model.litertlm"},
		{"https://huggingface.co/owner/model/resolve/feature%2Frelease/nested/model.litertlm", "nested/model.litertlm"},
	} {
		resolved, err := catalog.ResolveHuggingFace(context.Background(), trial.url)
		if err != nil {
			t.Fatal(err)
		}
		if resolved.Repo != "owner/model" || resolved.Revision != hubTestCommit || resolved.SelectedPath != trial.selected ||
			len(resolved.Files) != 2 || resolved.Files[0].Path != "README.md" || resolved.Files[1].SizeBytes != 12 {
			t.Fatalf("unexpected resolution %+v", resolved)
		}
	}
	for _, link := range []string{
		"https://huggingface.co.invalid/owner/model",
		"https://my-token@huggingface.co/owner/model",
		"https://huggingface.co:80/owner/model",
		"http://huggingface.co/owner/model",
		"https://huggingface.co/owner/model/blob/main/%2e%2e/model.bin",
		"https://huggingface.co/owner/model/resolve/main/C:%5Cmodel.gguf",
	} {
		if _, err := catalog.ResolveHuggingFace(context.Background(), link); !errors.Is(err, ErrHuggingFaceInput) {
			t.Fatalf("ResolveHuggingFace(%q) = %v, want invalid input", link, err)
		}
	}
}

func TestDownloadHuggingFacePublishesSelectionWithoutOverwrite(t *testing.T) {
	catalog, root := newHubDownloadFixture(t, nil)
	request := HuggingFaceDownloadRequest{
		Repo: "owner/model", Revision: hubTestCommit, Role: "embedding",
		Paths: []string{"nested/model.litertlm", "config.json"},
	}
	var last int64
	err := catalog.DownloadHuggingFace(t.Context(), request, func(name string, completed, total int64) {
		if completed < last || completed > total || total != 7 {
			t.Errorf("invalid progress for %q: %d / %d after %d", name, completed, total, last)
		}
		last = completed
	})
	if err != nil {
		t.Fatal(err)
	}
	checkHubFixtureFile(t, root, "nested/model.litertlm", "model")
	checkHubFixtureFile(t, root, "config.json", "{}")
	if last != 7 {
		t.Fatalf("downloaded %d bytes, want 7", last)
	}
	if err := catalog.DownloadHuggingFace(t.Context(), request, nil); err == nil || !strings.Contains(err.Error(), "already exists") {
		t.Fatalf("retry error = %v, want file conflict", err)
	}
	checkHubFixtureFile(t, root, "nested/model.litertlm", "model")
	assertNoHubTemporaryFiles(t, root)
}

func TestDownloadHuggingFaceCleansUpAfterCancellation(t *testing.T) {
	started := make(chan struct{})
	catalog, root := newHubDownloadFixture(t, func(w http.ResponseWriter, r *http.Request) {
		fmt.Fprint(w, "{")
		w.(http.Flusher).Flush()
		close(started)
		<-r.Context().Done()
	})
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	request := HuggingFaceDownloadRequest{
		Repo: "owner/model", Revision: hubTestCommit, Role: "embedding",
		Paths: []string{"nested/model.litertlm", "config.json"},
	}
	result := make(chan error, 1)
	go func() { result <- catalog.DownloadHuggingFace(ctx, request, nil) }()
	select {
	case <-started:
	case err := <-result:
		t.Fatalf("download exited before the second file: %v", err)
	}
	cancel()
	if err := <-result; !errors.Is(err, context.Canceled) {
		t.Fatalf("download error = %v, want cancellation", err)
	}
	if _, err := os.Stat(filepath.Join(root, "huggingface")); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("download made incomplete files visible: %v", err)
	}
	assertNoHubTemporaryFiles(t, root)
}

func TestDownloadHuggingFaceRollsBackOnLateCollision(t *testing.T) {
	var root string
	catalog, fixtureRoot := newHubDownloadFixture(t, func(w http.ResponseWriter, r *http.Request) {
		target := filepath.Join(root, "huggingface", "owner", "model", "embedding", hubTestCommit)
		if err := os.MkdirAll(target, 0o700); err != nil {
			t.Error(err)
		}
		if err := os.WriteFile(filepath.Join(target, "config.json"), []byte("keep me"), 0o600); err != nil {
			t.Error(err)
		}
		fmt.Fprint(w, "{}")
	})
	root = fixtureRoot
	request := HuggingFaceDownloadRequest{
		Repo: "owner/model", Revision: hubTestCommit, Role: "embedding",
		Paths: []string{"nested/model.litertlm", "config.json"},
	}
	if err := catalog.DownloadHuggingFace(t.Context(), request, nil); err == nil || !strings.Contains(err.Error(), "already exists") {
		t.Fatalf("download error = %v, want conflict", err)
	}
	checkHubFixtureFile(t, root, "config.json", "keep me")
	if _, err := os.Stat(filepath.Join(root, "huggingface", "owner", "model", "embedding", hubTestCommit, "nested", "model.litertlm")); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("download left a file after failure: %v", err)
	}
	assertNoHubTemporaryFiles(t, root)
}

func TestMoveModelFileDoesNotReplaceExistingDestination(t *testing.T) {
	root, err := os.OpenRoot(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer root.Close()
	if err := root.WriteFile("source.part", []byte("complete file"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := root.WriteFile("destination.gguf", []byte("keep me"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := moveModelFile(root, "source.part", "destination.gguf"); !errors.Is(err, os.ErrExist) {
		t.Fatalf("publication error = %v, want collision", err)
	}
	data, err := root.ReadFile("destination.gguf")
	if err != nil || string(data) != "keep me" {
		t.Fatalf("existing file = %q, %v", data, err)
	}
	if err := moveModelFile(root, "source.part", "available.gguf"); err != nil {
		t.Fatal(err)
	}
	data, err = root.ReadFile("available.gguf")
	if err != nil || string(data) != "complete file" {
		t.Fatalf("published file = %q, %v", data, err)
	}
}

func TestHuggingFaceInventoryKeepsShardsFromDifferentRevisionsApart(t *testing.T) {
	const secondCommit = "f7c97bac99aac663552f7233a2f45648315f39a9"
	const firstShard = "model-00001-of-00002.gguf"
	const secondShard = "model-00002-of-00002.gguf"
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/api/models/owner/model/tree/" + hubTestCommit:
			fmt.Fprint(w, `[{"type":"file","path":"`+firstShard+`","size":5}]`)
		case "/api/models/owner/model/tree/" + secondCommit:
			fmt.Fprint(w, `[{"type":"file","path":"`+secondShard+`","size":5}]`)
		case "/owner/model/resolve/" + hubTestCommit + "/" + firstShard,
			"/owner/model/resolve/" + secondCommit + "/" + secondShard:
			fmt.Fprint(w, "model")
		default:
			http.NotFound(w, r)
		}
	}))
	defer server.Close()
	catalog := NewDefault(t.TempDir(), WithBaseURL(server.URL))
	for commit, file := range map[string]string{hubTestCommit: firstShard, secondCommit: secondShard} {
		request := HuggingFaceDownloadRequest{Repo: "owner/model", Revision: commit, Paths: []string{file}}
		if err := catalog.DownloadHuggingFace(t.Context(), request, nil); err != nil {
			t.Fatal(err)
		}
	}
	inventory := catalog.Inventory().Inventory
	if len(inventory) != 2 || inventory[0].ID == inventory[1].ID || inventory[0].LaunchUnavailableReason == "" || inventory[1].LaunchUnavailableReason == "" {
		t.Fatalf("mixed revisions produced a ready model: %+v", inventory)
	}
}

func TestDownloadHuggingFaceReusesVerifiedFilesOnRetry(t *testing.T) {
	const model = "model"
	const config = "{}"
	hash := sha256.Sum256([]byte(model))
	configOID := sha1.Sum([]byte("blob 2\x00" + config))
	var modelDownloads atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/api/models/owner/model/tree/" + hubTestCommit:
			fmt.Fprintf(w, `[{"type":"file","path":"model.litertlm","size":5,"lfs":{"oid":"%x"}},{"type":"file","path":"config.json","size":2,"oid":"%x"}]`, hash, configOID)
		case "/owner/model/resolve/" + hubTestCommit + "/model.litertlm":
			modelDownloads.Add(1)
			fmt.Fprint(w, model)
		case "/owner/model/resolve/" + hubTestCommit + "/config.json":
			fmt.Fprint(w, config)
		default:
			http.NotFound(w, r)
		}
	}))
	defer server.Close()
	dir := t.TempDir()
	catalog := NewDefault(dir, WithBaseURL(server.URL))
	request := HuggingFaceDownloadRequest{Repo: "owner/model", Revision: hubTestCommit, Role: "embedding", Paths: []string{"model.litertlm"}}
	if err := catalog.DownloadHuggingFace(t.Context(), request, nil); err != nil {
		t.Fatal(err)
	}
	request.Paths = append(request.Paths, "config.json")
	if err := catalog.DownloadHuggingFace(t.Context(), request, nil); err != nil {
		t.Fatal(err)
	}
	if modelDownloads.Load() != 1 {
		t.Fatal("retry downloaded an already verified model again")
	}
	checkHubFixtureFile(t, dir, "model.litertlm", model)
	checkHubFixtureFile(t, dir, "config.json", config)
	modified := filepath.Join(dir, "huggingface", "owner", "model", "embedding", hubTestCommit, "config.json")
	if err := os.WriteFile(modified, []byte("[]"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := catalog.DownloadHuggingFace(t.Context(), request, nil); err == nil || !strings.Contains(err.Error(), "already exists") {
		t.Fatalf("retry error = %v, want a file conflict", err)
	}
	checkHubFixtureFile(t, dir, "config.json", "[]")
}

func newHubDownloadFixture(t *testing.T, configHandler http.HandlerFunc) (*Catalog, string) {
	t.Helper()
	root := t.TempDir()
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/api/models/owner/model/tree/" + hubTestCommit:
			fmt.Fprint(w, `[{"type":"file","path":"nested/model.litertlm","size":5},{"type":"file","path":"config.json","size":2}]`)
		case "/owner/model/resolve/" + hubTestCommit + "/nested/model.litertlm":
			fmt.Fprint(w, "model")
		case "/owner/model/resolve/" + hubTestCommit + "/config.json":
			if configHandler != nil {
				configHandler(w, r)
			} else {
				fmt.Fprint(w, "{}")
			}
		default:
			http.NotFound(w, r)
		}
	}))
	t.Cleanup(server.Close)
	return NewDefault(root, WithBaseURL(server.URL)), root
}

func checkHubFixtureFile(t *testing.T, root, file, want string) {
	t.Helper()
	data, err := os.ReadFile(filepath.Join(root, "huggingface", "owner", "model", "embedding", hubTestCommit, filepath.FromSlash(file)))
	if err != nil || string(data) != want {
		t.Fatalf("%s = %q, %v, want %q", file, data, err, want)
	}
}

func assertNoHubTemporaryFiles(t *testing.T, root string) {
	t.Helper()
	paths, err := fs.Glob(os.DirFS(root), ".g0litellama-hf-partial-*")
	if err != nil || len(paths) != 0 {
		t.Fatalf("temporary files = %v, %v", paths, err)
	}
}
