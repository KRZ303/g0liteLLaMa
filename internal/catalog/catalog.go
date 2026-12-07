package catalog

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"log"
	"net"
	"net/http"
	"net/url"
	"os"
	"path"
	"path/filepath"
	"strconv"
	"strings"
	"sync"

	"g0litellama/internal/redact"
)

const defaultBaseURL = "https://huggingface.co"

const (
	embeddingGemma2Projector = "mmproj-embeddinggemma-2-Q8_0.gguf"
	qwenVLEmbeddingProjector = "mmproj-Qwen3-VL-Embedding-2B-F16.gguf"
	qwenVLRerankerProjector  = "mmproj-Qwen3-VL-Reranker-2B-F16.gguf"
)

const (
	DownloadSourceHuggingFace = "huggingface"
	DownloadSourceNextcloud   = "nextcloud"
)

var ErrInvalidDownloadSource = errors.New("invalid model download source")

var ErrMissingSHA256 = errors.New("catalog entry missing SHA-256")

type State string

const (
	StateMissing     State = "missing"
	StatePresent     State = "present"
	StateDownloading State = "downloading"
	StateError       State = "error"
)

const (
	VerificationVerified = "verified"
	VerificationMismatch = "mismatch"
)

type Entry struct {
	ID              string `json:"id"`
	Repo            string `json:"repo"`
	Revision        string `json:"revision,omitempty"`
	Filename        string `json:"filename"`
	TargetPath      string `json:"targetPath"`
	Runtime         string `json:"runtime"`
	Role            string `json:"role"`
	Variant         string `json:"variant"`
	Required        bool   `json:"required"`
	Source          string `json:"source"`
	State           State  `json:"state"`
	BytesDownloaded int64  `json:"bytesDownloaded,omitempty"`
	SizeBytes       int64  `json:"sizeBytes,omitempty"`
	SHA256          string `json:"sha256"`
	Verification    string `json:"verification,omitempty"`
	ActualSHA256    string `json:"actualSha256,omitempty"`
	LastError       string `json:"lastError,omitempty"`
	Managed         bool   `json:"managed"`

	RelativePath            string          `json:"relativePath,omitempty"`
	Files                   []InventoryFile `json:"files,omitempty"`
	LaunchUnavailableReason string          `json:"launchUnavailableReason,omitempty"`

	InputModalities []string `json:"inputModalities,omitempty"`
	// Companions are extra files, such as a tokenizer, that the model needs.
	// They share the entry's repository, download, verification, and deletion.
	Companions []Companion `json:"companions,omitempty"`
}

type Companion struct {
	Filename   string `json:"filename"`
	TargetPath string `json:"targetPath"`
	SHA256     string `json:"sha256"`
}

// companionEntries returns each companion as a single-file entry with the
// parent's ID and repository, so the single-file paths handle it unchanged.
func companionEntries(entry Entry) []Entry {
	files := make([]Entry, 0, len(entry.Companions))
	for _, companion := range entry.Companions {
		file := entry
		file.Filename, file.TargetPath, file.SHA256, file.Companions = companion.Filename, companion.TargetPath, companion.SHA256, nil
		files = append(files, file)
	}
	return files
}

type DownloadSource struct {
	Type           string `json:"type,omitempty"`
	PublicShareURL string `json:"publicShareUrl,omitempty"`
}

type DownloadRequest struct {
	ID     string         `json:"id"`
	Source DownloadSource `json:"source,omitempty"`
}

type DownloadOptions struct {
	Source   DownloadSource
	Progress func(completed, total int64)
}

type DownloadOption func(*DownloadOptions)

func WithDownloadSource(source DownloadSource) DownloadOption {
	return func(options *DownloadOptions) {
		options.Source = source
	}
}

func WithDownloadProgress(progress func(completed, total int64)) DownloadOption {
	return func(options *DownloadOptions) { options.Progress = progress }
}

func ValidateDownloadSource(source DownloadSource) error {
	switch downloadSourceType(source) {
	case DownloadSourceHuggingFace:
		return nil
	case DownloadSourceNextcloud:
		_, _, err := parseNextcloudShare(source.PublicShareURL)
		return err
	default:
		return fmt.Errorf("%w: unsupported source type", ErrInvalidDownloadSource)
	}
}

type Catalog struct {
	mu sync.Mutex
	// refreshMu serializes refresh passes so concurrent Entries calls cannot
	// hash the same large model files in parallel.
	refreshMu   sync.Mutex
	entries     map[string]Entry
	downloading map[string]bool
	order       []string
	baseURL     string
	modelRoot   string
	client      *http.Client
	checksums   map[string]string
	digests     map[string]fileDigest
	// versions invalidates refresh results computed outside the lock for an
	// entry that changed while its files were being hashed.
	versions map[string]uint64
}

type fileDigest struct {
	sum  string
	info os.FileInfo
}

type Option func(*Catalog)

func WithBaseURL(baseURL string) Option {
	return func(c *Catalog) {
		c.baseURL = strings.TrimRight(baseURL, "/")
	}
}

// WithEntrySHA256 overrides one pinned digest. It is for isolated download
// fixtures whose bytes intentionally differ from the production source.
func WithEntrySHA256(id string, checksum string) Option {
	return func(c *Catalog) {
		c.checksums[id] = checksum
	}
}

func NewDefault(modelRoot string, options ...Option) *Catalog {
	if modelRoot == "" {
		modelRoot = FindModelRoot()
	}

	catalog := &Catalog{
		entries:     map[string]Entry{},
		downloading: map[string]bool{},
		order:       []string{},
		baseURL:     defaultBaseURL,
		modelRoot:   filepath.Clean(modelRoot),
		client:      http.DefaultClient,
		checksums:   map[string]string{},
		digests:     map[string]fileDigest{},
		versions:    map[string]uint64{},
	}
	for _, option := range options {
		option(catalog)
	}

	catalog.add(Entry{
		ID:         "gemma4-gguf",
		Repo:       "unsloth/gemma-4-E2B-it-qat-GGUF",
		Revision:   "2ea637031baa8dc847d64b5dbb7011fd6a445849",
		Filename:   "gemma-4-E2B-it-qat-UD-Q4_K_XL.gguf",
		TargetPath: filepath.Join(modelRoot, "llamacpp", "main", "gemma-4-E2B-it-qat-UD-Q4_K_XL.gguf"),
		Runtime:    "llamacpp",
		Role:       "main",
		Variant:    "UD-Q4_K_XL",
		SHA256:     "cd4526493dccbfd6791bee8822e37e30340074d1d4d9aada52ce09afefd6a33a",
	})
	catalog.add(Entry{
		ID:         "qwen35-2b-gguf",
		Repo:       "unsloth/Qwen3.5-2B-GGUF",
		Revision:   "f6d5376be1edb4d416d56da11e5397a961aca8ae",
		Filename:   "Qwen3.5-2B-IQ4_NL.gguf",
		TargetPath: filepath.Join(modelRoot, "llamacpp", "main", "Qwen3.5-2B-IQ4_NL.gguf"),
		Runtime:    "llamacpp",
		Role:       "main",
		Variant:    "IQ4_NL",
		SHA256:     "e430d87ebc5abbb269c2e2461f1a49b9c5dc79847c13c786dc3615d0b116c4ba",
	})
	catalog.add(Entry{
		ID:         "qwen35-08b-gguf",
		Repo:       "unsloth/Qwen3.5-0.8B-GGUF",
		Revision:   "6ab461498e2023f6e3c1baea90a8f0fe38ab64d0",
		Filename:   "Qwen3.5-0.8B-UD-Q8_K_XL.gguf",
		TargetPath: filepath.Join(modelRoot, "llamacpp", "main", "Qwen3.5-0.8B-UD-Q8_K_XL.gguf"),
		Runtime:    "llamacpp",
		Role:       "main",
		Variant:    "UD-Q8_K_XL",
		SHA256:     "167183aecc0735359970e977c21a88c7d69112be06aa5d2df27c0d2a23662805",
	})
	catalog.add(Entry{
		ID:         "qwen3-embedding-q8-mungert",
		Repo:       "Mungert/Qwen3-Embedding-0.6B-GGUF",
		Revision:   "48ccc6bc9fd9edd966b973ea8b588f59c1f1904a",
		Filename:   "Qwen3-Embedding-0.6B-q8_0.gguf",
		TargetPath: filepath.Join(modelRoot, "llamacpp", "embedding", "Qwen3-Embedding-0.6B-q8_0.gguf"),
		Runtime:    "llamacpp",
		Role:       "embedding",
		Variant:    "Q8_0",
		SHA256:     "a0e820fb3f8f448d3582862f9161bfaf58a63f89b46353f061e017597655821c",
	})
	catalog.add(Entry{
		ID:         "qwen3-embedding-iq4-mungert",
		Repo:       "Mungert/Qwen3-Embedding-0.6B-GGUF",
		Revision:   "48ccc6bc9fd9edd966b973ea8b588f59c1f1904a",
		Filename:   "Qwen3-Embedding-0.6B-iq4_nl.gguf",
		TargetPath: filepath.Join(modelRoot, "llamacpp", "embedding", "Qwen3-Embedding-0.6B-iq4_nl.gguf"),
		Runtime:    "llamacpp",
		Role:       "embedding",
		Variant:    "IQ4_NL",
		SHA256:     "2cb2b1feb724fa6feb997133a5577fe9bdc9f1fbaad38f0bd8ac77652507cd7e",
	})
	catalog.add(Entry{
		ID:         "qwen3-reranker-q4km",
		Repo:       "Voodisss/Qwen3-Reranker-0.6B-GGUF-llama_cpp",
		Revision:   "eb9ad47d4e53c2a6abd6158b505f1539d1c5650c",
		Filename:   "Qwen3-Reranker-0.6B-Q4_K_M.gguf",
		TargetPath: filepath.Join(modelRoot, "llamacpp", "reranking", "Qwen3-Reranker-0.6B-Q4_K_M.gguf"),
		Runtime:    "llamacpp",
		Role:       "reranking",
		Variant:    "Q4_K_M",
		SHA256:     "c04f5f5657c52e04538c455e8c62817db3d3b795b39e9f547f8581510445f075",
	})
	catalog.add(Entry{
		ID:              Qwen3VLEmbeddingID,
		Repo:            "gorse-io/Qwen3-VL-Embedding-2B-GGUF",
		Revision:        "608fc16365b286124e1f908e2603a981a3759994",
		Filename:        "Qwen3-VL-Embedding-2B-Q4_K_M.gguf",
		TargetPath:      filepath.Join(modelRoot, "llamacpp", "embedding", "Qwen3-VL-Embedding-2B-Q4_K_M.gguf"),
		Runtime:         "llamacpp",
		Role:            "embedding",
		Variant:         "Q4_K_M",
		InputModalities: []string{"text", "image", "video"},
		SHA256:          "feec6d40b22cacd3860863fb2e2fa2c3d20e4842dd6a65f290a3d501ab44ed1e",
		Companions: []Companion{{
			Filename:   qwenVLEmbeddingProjector,
			TargetPath: filepath.Join(modelRoot, "llamacpp", "embedding", qwenVLEmbeddingProjector),
			SHA256:     "d35b24beca8f743ed2ebd56fb357881b90457d2509fea5521cd71a28378f790a",
		}},
	})
	catalog.add(Entry{
		ID:              Qwen3VLRerankerID,
		Repo:            "gorse-io/Qwen3-VL-Reranker-2B-GGUF",
		Revision:        "b42939538f4bb30f1529b43261f96dc7aa1303e9",
		Filename:        "Qwen3-VL-Reranker-2B-Q4_K_M.gguf",
		TargetPath:      filepath.Join(modelRoot, "llamacpp", "reranking", "Qwen3-VL-Reranker-2B-Q4_K_M.gguf"),
		Runtime:         "llamacpp",
		Role:            "reranking",
		Variant:         "Q4_K_M",
		InputModalities: []string{"text", "image"},
		SHA256:          "85c048fb57f2880049630fc056503f7171f9c286467e8c4f3b2246b2730a2234",
		Companions: []Companion{{
			Filename:   qwenVLRerankerProjector,
			TargetPath: filepath.Join(modelRoot, "llamacpp", "reranking", qwenVLRerankerProjector),
			SHA256:     "c3a81543f73f754bdad60f5d777dbe6bbcfa54009d1517825ed6acf03f4d5e58",
		}},
	})
	catalog.add(Entry{
		ID:              "julia-1-gguf",
		Repo:            "ggml-org/Julia-1-GGUF",
		Revision:        "28ada03933a77bd332c197dc86fc2cb24e43b8f9",
		Filename:        "Julia-1-Q8_0.gguf",
		TargetPath:      filepath.Join(modelRoot, "llamacpp", "decision", "Julia-1-Q8_0.gguf"),
		Runtime:         "llamacpp",
		Role:            "decision",
		Variant:         "Q8_0",
		InputModalities: []string{"text"},
		SHA256:          "ff6cbbe856f1810a8b171528ea908d3b43b5742e73f0698689467559078f347d",
	})
	catalog.add(Entry{
		ID:         "gemma4-litert",
		Repo:       "litert-community/gemma-4-E2B-it-litert-lm",
		Revision:   "2e12bfd869b2962984f97a1f2a26807316d534cc",
		Filename:   "gemma-4-E2B-it.litertlm",
		TargetPath: filepath.Join(modelRoot, "litert", "main", "gemma-4-E2B-it.litertlm"),
		Runtime:    "litert",
		Role:       "main",
		Variant:    "E2B",
		SHA256:     "181938105e0eefd105961417e8da75903eacda102c4fce9ce90f50b97139a63c",
	})
	catalog.add(Entry{
		ID:              "embeddinggemma2-270m-litert",
		Repo:            "litert-community/embeddinggemma-2-text-270m-litert-lm",
		Revision:        "9be6e8b90982095dc05c2bd162e4b954ee4dbac7",
		Filename:        "embeddinggemma-2-text-270m.litertlm",
		TargetPath:      filepath.Join(modelRoot, "litert", "embedding", "embeddinggemma-2-text-270m.litertlm"),
		Runtime:         "litert",
		Role:            "embedding",
		Variant:         "270M-text",
		InputModalities: []string{"text"},
		SHA256:          "2d079ee2f6f066b1f368e8d7c819f55214eaef1d0513b312321901f30ab286fb",
	})
	catalog.add(Entry{
		ID:              "embeddinggemma2-440m-litert",
		Repo:            "litert-community/embeddinggemma-2-text-vision-440m-litert-lm",
		Revision:        "538e6574db281b4fe17993a3212f10c73bd678c6",
		Filename:        "embeddinggemma-2-text-vision-440m.litertlm",
		TargetPath:      filepath.Join(modelRoot, "litert", "embedding", "embeddinggemma-2-text-vision-440m.litertlm"),
		Runtime:         "litert",
		Role:            "embedding",
		Variant:         "440M-text-image",
		InputModalities: []string{"text", "image"},
		SHA256:          "92dcbea108899e5d6e30d919b0744f90d9967e80c67a4ab5503ac16d54f62eb0",
	})

	catalog.add(Entry{
		ID:              "embeddinggemma2-gguf",
		Repo:            "ggml-org/embeddinggemma-2-GGUF",
		Revision:        "6ea3e3a309d12a4779cfda98b8c19800d2d5da71",
		Filename:        "embeddinggemma-2-Q8_0.gguf",
		TargetPath:      filepath.Join(modelRoot, "llamacpp", "embedding", "embeddinggemma-2-Q8_0.gguf"),
		Runtime:         "llamacpp",
		Role:            "embedding",
		Variant:         "Q8_0",
		InputModalities: []string{"text", "image", "audio", "video"},
		SHA256:          "2188ac1deca4b77dffefd603c2776a9d76d9d74ec01841392982ebb840b09135",
		Companions: []Companion{{
			Filename:   embeddingGemma2Projector,
			TargetPath: filepath.Join(modelRoot, "llamacpp", "embedding", embeddingGemma2Projector),
			SHA256:     "0531309472a6bc6f4b146c3736eee7795ec9db1903c25490d3c937490cef6dd8",
		}},
	})

	catalog.add(Entry{
		ID:              "embeddinggemma2-litert",
		InputModalities: []string{"text", "image", "audio"},
		Repo:            "litert-community/embeddinggemma-2-740m-litert-lm",
		Revision:        "24d962e906c7d332c6428e71c9676855024569e2",
		Filename:        "embeddinggemma-2-740m.litertlm",
		TargetPath:      filepath.Join(modelRoot, "litert", "embedding", "embeddinggemma-2-740m.litertlm"),
		Runtime:         "litert",
		Role:            "embedding",
		Variant:         "740M-native",
		SHA256:          "e7a8a2204b91e0f96e92960e84a09a89212e1633dcb7575a9bf3378b4df77f4c",
	})
	catalog.refresh()
	return catalog
}

// GGUFProjectorFilename identifies catalog GGUF models that require a companion projector.
func GGUFProjectorFilename(modelID string) string {
	switch modelID {
	case "embeddinggemma2-gguf":
		return embeddingGemma2Projector
	case Qwen3VLEmbeddingID:
		return qwenVLEmbeddingProjector
	case Qwen3VLRerankerID:
		return qwenVLRerankerProjector
	default:
		return ""
	}
}

func DefaultSetupModelIDs() []string {
	return []string{"gemma4-litert", "qwen3-embedding-iq4-mungert", "qwen3-reranker-q4km"}
}

func FindModelRoot() string {
	for _, candidate := range modelRootCandidates() {
		if stat, err := os.Stat(candidate); err == nil && stat.IsDir() {
			return candidate
		}
	}
	return "models"
}

func (c *Catalog) Entries() []Entry {
	return c.Inventory().Models
}

func (c *Catalog) Download(ctx context.Context, id string, options ...DownloadOption) (Entry, error) {
	downloadOptions := DownloadOptions{}
	for _, option := range options {
		option(&downloadOptions)
	}

	c.mu.Lock()
	entry, err := c.preflightDownloadLocked(id)
	if err != nil {
		c.mu.Unlock()
		return entry, err
	}
	c.downloading[id] = true
	c.versions[id]++
	entry.State = StateDownloading
	entry.LastError = ""
	entry.Verification = ""
	entry.ActualSHA256 = ""
	c.entries[id] = entry
	c.mu.Unlock()

	updated, err := c.download(ctx, entry, downloadOptions)
	if err != nil {
		safeErr := redactedDownloadError(err, downloadOptions.Source)
		c.mu.Lock()
		delete(c.downloading, id)
		c.versions[id]++
		entry = c.entries[id]
		entry.State = StateError
		entry.LastError = safeErr.Error()
		c.entries[id] = entry
		c.mu.Unlock()
		return entry, safeErr
	}

	c.mu.Lock()
	delete(c.downloading, id)
	c.versions[id]++
	c.entries[id] = updated
	c.mu.Unlock()
	return updated, nil
}

// PreflightDownload rejects a model before an operation creates its task.
func (c *Catalog) PreflightDownload(id string) (Entry, error) {
	c.mu.Lock()
	entry, err := c.preflightDownloadLocked(id)
	c.mu.Unlock()
	if err != nil {
		return entry, err
	}
	root, err := os.OpenRoot(c.modelRoot)
	if errors.Is(err, os.ErrNotExist) {
		return entry, nil
	}
	if err != nil {
		return entry, err
	}
	defer root.Close()
	return entry, c.checkDownloadTargets(root, entry)
}

func (c *Catalog) preflightDownloadLocked(id string) (Entry, error) {
	entry, ok := c.entries[id]
	if !ok {
		return Entry{}, fmt.Errorf("model catalog entry %q not found", id)
	}
	if c.downloading[id] {
		return entry, fmt.Errorf("model catalog entry %q is already downloading", id)
	}
	return entry, nil
}

func (c *Catalog) Delete(ctx context.Context, id string) (Entry, error) {
	if err := ctx.Err(); err != nil {
		return Entry{}, err
	}
	c.mu.Lock()
	entry, err := c.preflightDownloadLocked(id)
	if err != nil {
		c.mu.Unlock()
		return entry, err
	}
	c.downloading[id] = true
	c.versions[id]++
	c.mu.Unlock()

	err = c.deleteManagedModel(ctx, entry)
	c.mu.Lock()
	delete(c.downloading, id)
	c.versions[id]++
	c.mu.Unlock()
	if err != nil {
		return entry, err
	}
	c.refresh()
	c.mu.Lock()
	defer c.mu.Unlock()
	entry = c.entries[id]
	entry.Managed = false
	return entry, nil
}

func (c *Catalog) deleteManagedModel(ctx context.Context, entry Entry) error {
	root, err := os.OpenRoot(c.modelRoot)
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	defer root.Close()
	files, err := c.managedFiles(root, entry, true)
	if err != nil {
		return err
	}
	for _, file := range files {
		if err := ctx.Err(); err != nil {
			return err
		}
		current, err := root.Lstat(file.relative)
		if err != nil || !sameModelFile(file.info, current) {
			return fmt.Errorf("%q changed during deletion", file.relative)
		}
		if err := root.Remove(file.relative); err != nil {
			return err
		}
		_ = root.Remove(modelReceiptPath(file.relative))
		c.mu.Lock()
		delete(c.digests, filepath.Join(c.modelRoot, file.relative))
		c.mu.Unlock()
	}
	return nil
}

func (c *Catalog) ValidateDeletes(ctx context.Context, ids []string) ([]Entry, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	root, err := os.OpenRoot(c.modelRoot)
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		return nil, err
	}
	if root != nil {
		defer root.Close()
	}
	entries := make([]Entry, 0, len(ids))
	for _, id := range ids {
		c.mu.Lock()
		entry, err := c.preflightDownloadLocked(id)
		c.mu.Unlock()
		if err != nil {
			return nil, err
		}
		if root != nil {
			if _, err := c.managedFiles(root, entry, false); err != nil {
				return nil, err
			}
		}
		entries = append(entries, entry)
	}
	return entries, nil
}

func (c *Catalog) add(entry Entry) {
	if checksum, ok := c.checksums[entry.ID]; ok {
		entry.SHA256 = checksum
	}
	entry.State = StateMissing
	entry.Source = DownloadSourceHuggingFace
	c.entries[entry.ID] = entry
	c.order = append(c.order, entry.ID)
}

// refresh reconciles on-disk state without holding the catalog lock while
// large model files are hashed. Entries that change during hashing are skipped.
func (c *Catalog) refresh() {
	c.refreshMu.Lock()
	defer c.refreshMu.Unlock()

	c.mu.Lock()
	entries := make([]Entry, 0, len(c.order))
	versions := make(map[string]uint64, len(c.order))
	cached := make(map[string]fileDigest, len(c.digests))
	for _, id := range c.order {
		entries = append(entries, c.entries[id])
		versions[id] = c.versions[id]
	}
	for path, file := range c.digests {
		cached[path] = file
	}
	c.mu.Unlock()

	results := make([]refreshResult, 0, len(entries))
	for _, entry := range entries {
		results = append(results, resolveEntry(entry, cached))
	}

	c.mu.Lock()
	defer c.mu.Unlock()
	for _, result := range results {
		if c.versions[result.entry.ID] != versions[result.entry.ID] {
			continue
		}
		c.entries[result.entry.ID] = result.entry
		for path, digest := range result.digests {
			if digest.sum == "" {
				delete(c.digests, path)
			} else {
				c.digests[path] = digest
			}
		}
	}
}

type refreshResult struct {
	entry   Entry
	digests map[string]fileDigest
}

func resolveEntry(entry Entry, cached map[string]fileDigest) refreshResult {
	if entry.State == StateDownloading {
		return refreshResult{entry: entry}
	}
	digests := make(map[string]fileDigest, 1+len(entry.Companions))
	entry.Verification = ""
	entry.ActualSHA256 = ""
	for i, file := range append([]Entry{entry}, companionEntries(entry)...) {
		digest, err := existingModelDigest(file, cached[file.TargetPath])
		digests[file.TargetPath] = digest
		if err != nil {
			entry.State = StateError
			entry.LastError = err.Error()
			break
		}
		if digest.sum == "" {
			if i == 0 && entry.State == StateError {
				break
			}
			entry.State = StateMissing
			entry.LastError = ""
			if i == 0 {
				entry.SizeBytes = 0
				entry.BytesDownloaded = 0
			}
			break
		}
		if i == 0 {
			entry.State = StatePresent
			entry.LastError = ""
			entry.SizeBytes = digest.info.Size()
			entry.BytesDownloaded = entry.SizeBytes
		}
		if digest.sum != pinnedDigest(file) && entry.ActualSHA256 == "" {
			entry.ActualSHA256 = digest.sum
		}
	}
	entry.setVerification()
	return refreshResult{entry: entry, digests: digests}
}

func (c *Catalog) entriesLocked() []Entry {
	entries := make([]Entry, 0, len(c.order))
	for _, id := range c.order {
		entry := c.entries[id]
		entry.Managed = false
		entry.InputModalities = append([]string(nil), entry.InputModalities...)
		entry.Companions = append([]Companion(nil), entry.Companions...)
		entries = append(entries, entry)
	}
	return entries
}

func (c *Catalog) download(ctx context.Context, entry Entry, options DownloadOptions) (Entry, error) {
	if err := os.MkdirAll(c.modelRoot, 0o755); err != nil {
		return Entry{}, err
	}
	root, err := os.OpenRoot(c.modelRoot)
	if err != nil {
		return Entry{}, err
	}
	defer root.Close()
	if err := c.checkDownloadTargets(root, entry); err != nil {
		return Entry{}, err
	}
	var companionMismatch string
	for _, file := range companionEntries(entry) {
		companion, err := c.downloadFile(ctx, root, file, options)
		if err != nil {
			return Entry{}, err
		}
		if companionMismatch == "" {
			companionMismatch = companion.ActualSHA256
		}
	}
	downloaded, err := c.downloadFile(ctx, root, entry, options)
	if err != nil {
		return Entry{}, err
	}
	if downloaded.ActualSHA256 == "" {
		downloaded.ActualSHA256 = companionMismatch
		downloaded.setVerification()
	}
	files, err := c.managedFiles(root, downloaded, false)
	downloaded.Managed = err == nil && len(files) > 0
	return downloaded, nil
}

func (c *Catalog) downloadFile(ctx context.Context, root *os.Root, entry Entry, options DownloadOptions) (Entry, error) {
	if err := ctx.Err(); err != nil {
		return Entry{}, err
	}
	if digest, err := c.reusableModel(root, entry); err != nil {
		return Entry{}, err
	} else if digest.sum != "" {
		entry.State = StatePresent
		entry.SizeBytes = digest.info.Size()
		entry.BytesDownloaded = entry.SizeBytes
		entry.setVerification()
		return entry, nil
	}
	expected, err := expectedSHA256(entry)
	if err != nil {
		return Entry{}, err
	}
	relative := c.modelRelativePath(entry)
	if err := root.MkdirAll(filepath.Dir(relative), 0o755); err != nil {
		return Entry{}, fmt.Errorf("create model directory: %w", err)
	}
	partialPath := filepath.Join(filepath.Dir(relative), ".g0litellama-"+rand.Text()+".part")

	requestURL, authUser, authPassword, err := c.downloadURL(entry, options.Source)
	if err != nil {
		return Entry{}, err
	}
	request, err := http.NewRequestWithContext(ctx, http.MethodGet, requestURL, nil)
	if err != nil {
		return Entry{}, fmt.Errorf("create model download request: %w", err)
	}
	if authUser != "" {
		request.SetBasicAuth(authUser, authPassword)
	} else if token := huggingFaceToken(); token != "" {
		request.Header.Set("Authorization", "Bearer "+token)
	}

	response, err := c.client.Do(request)
	if err != nil {
		return Entry{}, fmt.Errorf("download model %q: %w", entry.ID, err)
	}
	defer response.Body.Close()

	if response.StatusCode != http.StatusOK {
		body, _ := io.ReadAll(io.LimitReader(response.Body, 4096))
		return Entry{}, fmt.Errorf(
			"download model %q: status %d: %s",
			entry.ID,
			response.StatusCode,
			redact.FromEnv(strings.TrimSpace(string(body))),
		)
	}

	file, err := root.OpenFile(partialPath, os.O_CREATE|os.O_WRONLY|os.O_EXCL, 0o600)
	if err != nil {
		return Entry{}, fmt.Errorf("open partial model file: %w", err)
	}
	defer root.Remove(partialPath)
	total := contentLength(response, 0)
	lastPercent := int64(-1)
	report := func(completed int64) {
		percent := int64(0)
		if total > 0 {
			percent = completed * 100 / total
			if percent == lastPercent && completed != total {
				return
			}
		} else if completed > 0 && completed%(8<<20) != 0 {
			return
		}
		lastPercent = percent
		c.mu.Lock()
		// Invalidate any in-flight refresh snapshot so it cannot overwrite
		// newer progress with the state captured before hashing started.
		c.versions[entry.ID]++
		current := c.entries[entry.ID]
		current.BytesDownloaded = completed
		current.SizeBytes = total
		current.Source = downloadSourceType(options.Source)
		c.entries[entry.ID] = current
		c.mu.Unlock()
		if options.Progress != nil {
			options.Progress(completed, total)
		}
	}
	hash := sha256.New()
	written, copyErr := io.Copy(io.MultiWriter(file, hash), &downloadProgressReader{reader: response.Body, report: report})
	if copyErr == nil {
		report(written)
	}
	closeErr := file.Close()
	if copyErr != nil {
		return Entry{}, fmt.Errorf("write partial model file: %w", copyErr)
	}
	if closeErr != nil {
		return Entry{}, fmt.Errorf("close partial model file: %w", closeErr)
	}
	if written == 0 {
		return Entry{}, errors.New("model download returned an empty file")
	}
	actual := hex.EncodeToString(hash.Sum(nil))
	if err := ctx.Err(); err != nil {
		return Entry{}, err
	}
	info, err := root.Lstat(partialPath)
	if err != nil {
		return Entry{}, err
	}
	if err := moveModelFile(root, partialPath, relative); err != nil {
		return Entry{}, fmt.Errorf("publish model file: %w", err)
	}
	if err := recordManagedModel(root, relative, info, actual); err != nil {
		recordErr := fmt.Errorf("record model ownership: %w", err)
		if current, statErr := root.Lstat(relative); statErr == nil && sameModelFile(info, current) {
			return Entry{}, errors.Join(recordErr, root.Remove(relative))
		}
		return Entry{}, recordErr
	}

	entry.State = StatePresent
	entry.BytesDownloaded = written
	entry.SizeBytes = contentLength(response, written)
	entry.Source = downloadSourceType(options.Source)
	entry.LastError = ""
	if actual != expected {
		logChecksumMismatch(entry, expected, actual)
		entry.ActualSHA256 = actual
	}
	entry.setVerification()
	c.mu.Lock()
	c.digests[entry.TargetPath] = fileDigest{sum: actual, info: info}
	c.mu.Unlock()
	return entry, nil
}

type downloadProgressReader struct {
	reader io.Reader
	read   int64
	report func(int64)
}

func (r *downloadProgressReader) Read(buffer []byte) (int, error) {
	n, err := r.reader.Read(buffer)
	if n > 0 {
		r.read += int64(n)
		r.report(r.read)
	}
	return n, err
}

func expectedSHA256(entry Entry) (string, error) {
	checksum := pinnedDigest(entry)
	if checksum == "" {
		return "", fmt.Errorf("%w for model %q", ErrMissingSHA256, entry.ID)
	}
	if len(checksum) != sha256.Size*2 {
		return "", fmt.Errorf("invalid pinned SHA-256 for model %q", entry.ID)
	}
	if _, err := hex.DecodeString(checksum); err != nil {
		return "", fmt.Errorf("invalid pinned SHA-256 for model %q", entry.ID)
	}
	return checksum, nil
}

func pinnedDigest(entry Entry) string {
	return strings.ToLower(strings.TrimSpace(entry.SHA256))
}

func (entry *Entry) setVerification() {
	switch {
	case entry.State != StatePresent:
		entry.Verification = ""
		entry.ActualSHA256 = ""
	case entry.ActualSHA256 == "":
		entry.Verification = VerificationVerified
	default:
		entry.Verification = VerificationMismatch
	}
}

func logChecksumMismatch(entry Entry, expected, actual string) {
	log.Printf("model checksum mismatch: model=%q file=%q expected=%s actual=%s", entry.ID, entry.Filename, expected, actual)
}

func existingModelDigest(entry Entry, cached fileDigest) (fileDigest, error) {
	stat, err := os.Stat(entry.TargetPath)
	if errors.Is(err, os.ErrNotExist) {
		return fileDigest{}, nil
	}
	if err != nil {
		return fileDigest{}, fmt.Errorf("stat existing model file: %w", err)
	}
	if !stat.Mode().IsRegular() {
		return fileDigest{}, fmt.Errorf("existing model target %q is not a regular file", entry.TargetPath)
	}
	file, err := os.Open(entry.TargetPath)
	if errors.Is(err, os.ErrNotExist) {
		return fileDigest{}, nil
	}
	if err != nil {
		return fileDigest{}, fmt.Errorf("open existing model file: %w", err)
	}
	return digestModelFile(file, entry, cached)
}

func digestModelFile(file *os.File, entry Entry, cached fileDigest) (fileDigest, error) {
	defer file.Close()
	stat, err := file.Stat()
	if err != nil {
		return fileDigest{}, fmt.Errorf("stat existing model file: %w", err)
	}
	if !stat.Mode().IsRegular() {
		return fileDigest{}, fmt.Errorf("existing model target %q is not a regular file", entry.TargetPath)
	}
	expected, err := expectedSHA256(entry)
	if err != nil {
		return fileDigest{}, err
	}
	digest := fileDigest{info: stat}
	if cached.matches(stat) {
		return cached, nil
	}

	hash := sha256.New()
	if _, err := io.Copy(hash, file); err != nil {
		return fileDigest{}, fmt.Errorf("hash existing model file: %w", err)
	}
	digest.sum = hex.EncodeToString(hash.Sum(nil))
	if digest.sum != expected {
		logChecksumMismatch(entry, expected, digest.sum)
	}
	return digest, nil
}

func (digest fileDigest) matches(info os.FileInfo) bool {
	return digest.sum != "" && sameModelFile(digest.info, info)
}

func (c *Catalog) downloadURL(entry Entry, source DownloadSource) (string, string, string, error) {
	switch downloadSourceType(source) {
	case DownloadSourceHuggingFace:
		return c.huggingFaceDownloadURL(entry)
	case DownloadSourceNextcloud:
		return c.nextcloudDownloadURL(entry, source)
	default:
		return "", "", "", fmt.Errorf("%w: unsupported source type", ErrInvalidDownloadSource)
	}
}

func (c *Catalog) huggingFaceDownloadURL(entry Entry) (string, string, string, error) {
	if c.baseURL == "" {
		return "", "", "", errors.New("model download base URL is not configured")
	}
	base, err := url.Parse(c.baseURL)
	if err != nil {
		return "", "", "", fmt.Errorf("parse model download base URL: %w", err)
	}
	revision := entry.Revision
	if revision == "" {
		revision = "main"
	}
	base.Path = strings.TrimRight(base.Path, "/") + "/" + entry.Repo + "/resolve/" + revision + "/" + entry.Filename
	base.RawQuery = ""
	base.Fragment = ""
	return base.String(), "", "", nil
}

func (c *Catalog) nextcloudDownloadURL(entry Entry, source DownloadSource) (string, string, string, error) {
	share, token, err := parseNextcloudShare(source.PublicShareURL)
	if err != nil {
		return "", "", "", err
	}
	relativePath := filepath.ToSlash(c.modelRelativePath(entry))
	share.Path = "/" + strings.TrimPrefix(path.Join(strings.TrimSuffix(share.Path, "/"), "public.php", "webdav", relativePath), "/")
	share.RawQuery = ""
	share.Fragment = ""
	share.RawPath = ""
	return share.String(), token, "", nil
}

func isLoopbackHost(host string) bool {
	if strings.EqualFold(host, "localhost") {
		return true
	}
	ip := net.ParseIP(host)
	return ip != nil && ip.IsLoopback()
}

func parseNextcloudShare(rawURL string) (*url.URL, string, error) {
	shareURL, err := url.ParseRequestURI(strings.TrimSpace(rawURL))
	if err != nil {
		return nil, "", fmt.Errorf("%w: malformed nextcloud public share URL", ErrInvalidDownloadSource)
	}
	if shareURL.Scheme != "https" && !(shareURL.Scheme == "http" && isLoopbackHost(shareURL.Hostname())) || shareURL.Host == "" {
		return nil, "", fmt.Errorf("%w: nextcloud public share must use https", ErrInvalidDownloadSource)
	}
	parts := strings.Split(strings.Trim(shareURL.Path, "/"), "/")
	for index, part := range parts {
		if part != "s" || index+1 >= len(parts) || index+2 != len(parts) || strings.TrimSpace(parts[index+1]) == "" {
			continue
		}
		prefix := parts[:index]
		if len(prefix) > 0 && prefix[len(prefix)-1] == "index.php" {
			prefix = prefix[:len(prefix)-1]
		}
		shareURL.Path = "/" + strings.Join(prefix, "/")
		shareURL.User = nil
		return shareURL, parts[index+1], nil
	}
	return nil, "", fmt.Errorf("%w: malformed nextcloud public share URL", ErrInvalidDownloadSource)
}

func downloadSourceType(source DownloadSource) string {
	sourceType := strings.TrimSpace(strings.ToLower(source.Type))
	if sourceType == "" {
		return DownloadSourceHuggingFace
	}
	return sourceType
}

func (c *Catalog) modelRelativePath(entry Entry) string {
	if rel, err := filepath.Rel(c.modelRoot, filepath.Clean(entry.TargetPath)); err == nil && rel != "." && rel != ".." && !strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
		return rel
	}
	clean := strings.TrimPrefix(filepath.ToSlash(filepath.Clean(entry.TargetPath)), "/")
	return strings.TrimPrefix(clean, "models/")
}

func redactedDownloadError(err error, source DownloadSource) error {
	if err == nil {
		return nil
	}
	redacted := redactDownloadText(err.Error(), source)
	if errors.Is(err, ErrInvalidDownloadSource) {
		return fmt.Errorf("%w: %s", ErrInvalidDownloadSource, strings.TrimPrefix(redacted, ErrInvalidDownloadSource.Error()+": "))
	}
	if redacted == err.Error() {
		return err
	}
	return errors.New(redacted)
}

func redactDownloadText(text string, source DownloadSource) string {
	text = redact.FromEnv(text)
	if source.PublicShareURL != "" {
		text = redact.Secrets(text, source.PublicShareURL)
		if _, token, err := parseNextcloudShare(source.PublicShareURL); err == nil {
			text = redact.Secrets(text, token)
		}
	}
	return text
}

func huggingFaceToken() string {
	if token := strings.TrimSpace(os.Getenv("HF_TOKEN")); token != "" {
		return token
	}
	return strings.TrimSpace(os.Getenv("HUGGING_FACE_HUB_TOKEN"))
}

func contentLength(response *http.Response, fallback int64) int64 {
	value := strings.TrimSpace(response.Header.Get("content-length"))
	if value == "" {
		return fallback
	}
	parsed, err := strconv.ParseInt(value, 10, 64)
	if err != nil || parsed < 0 {
		return fallback
	}
	return parsed
}

func modelRootCandidates() []string {
	candidates := []string{"models", filepath.Join("..", "models"), filepath.Join("..", "..", "models")}
	if currentExe, err := os.Executable(); err == nil {
		dir := filepath.Dir(currentExe)
		candidates = append(candidates,
			filepath.Join(dir, "models"),
			filepath.Join(dir, "..", "models"),
			filepath.Join(dir, "..", "..", "models"),
			filepath.Join(dir, "..", "..", "..", "models"),
		)
	}
	return candidates
}

func ensureInside(root string, target string) error {
	absRoot, err := filepath.Abs(filepath.Clean(root))
	if err != nil {
		return err
	}
	absTarget, err := filepath.Abs(filepath.Clean(target))
	if err != nil {
		return err
	}
	rel, err := filepath.Rel(absRoot, absTarget)
	if err != nil {
		return err
	}
	if rel == "." || rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
		return fmt.Errorf("path %q is outside model root %q", target, root)
	}
	return nil
}
