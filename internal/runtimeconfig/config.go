package runtimeconfig

import (
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"runtime"
	"sort"
	"strings"
	"sync"
	"time"
)

const defaultConfigRelativePath = "runtime-config/backends.json"

// AuthoritativeEvidenceTTL is the maximum age of managed inference evidence.
const AuthoritativeEvidenceTTL = 24 * time.Hour

const evidenceFutureSkew = 5 * time.Minute

const maxDigestCacheEntries = 64

const requiredLiteRTVersion = "0.19.2"

var backendConfigMu sync.Mutex

type digestCacheKey struct {
	path       string
	size       int64
	modified   int64
	generation string
}

type digestCacheEntry struct {
	info   os.FileInfo
	digest string
}

type fileDigestCache struct {
	mu      sync.Mutex
	entries map[digestCacheKey]digestCacheEntry
	order   []digestCacheKey
}

var regularFileDigestCache = fileDigestCache{entries: map[digestCacheKey]digestCacheEntry{}}

type BackendResult struct {
	Working           bool                    `json:"working"`
	Command           string                  `json:"command,omitempty"`
	Model             string                  `json:"model,omitempty"`
	ModelID           string                  `json:"modelId,omitempty"`
	ModelSHA256       string                  `json:"modelSha256,omitempty"`
	RuntimeExecutable string                  `json:"runtimeExecutable,omitempty"`
	RuntimeSHA256     string                  `json:"runtimeSha256,omitempty"`
	Protocol          string                  `json:"protocol,omitempty"`
	Tested            string                  `json:"testedAt,omitempty"`
	Output            string                  `json:"output,omitempty"`
	Signature         string                  `json:"signature,omitempty"`
	ManagedRuntime    *ManagedRuntimeIdentity `json:"managedRuntime,omitempty"`
	Modalities        []string                `json:"modalities,omitempty"`
}

type FileIdentity struct {
	Path   string `json:"path"`
	SHA256 string `json:"sha256"`
}

type ManagedRuntimeIdentity struct {
	Candidate         string       `json:"candidate"`
	Generation        string       `json:"generation"`
	GenerationReceipt FileIdentity `json:"generationReceipt"`
	// PatchedEngine and CompatibilityReceipt retain legacy JSON keys for unmodified-source integrity.
	PatchedEngine        FileIdentity `json:"patchedEngine"`
	CompatibilityReceipt FileIdentity `json:"compatibilityReceipt"`
	RuntimeVersion       string       `json:"runtimeVersion"`
	APIVersion           string       `json:"apiVersion"`
	BuilderVersion       string       `json:"builderVersion"`
}

type BackendCombo struct {
	Runtime string
	Backend string
	Result  BackendResult
}

type fileConfig struct {
	Version   int                                 `json:"version"`
	Revision  uint64                              `json:"revision,omitempty"`
	Runtimes  map[string]map[string]BackendResult `json:"runtimes"`
	Evidence  map[string]map[string]BackendResult `json:"evidence,omitempty"`
	Overrides map[string]map[string]bool          `json:"overrides,omitempty"`
}

type Status struct {
	configured  bool
	revision    uint64
	runtimes    map[string]map[string]BackendResult
	evidence    map[string]map[string]BackendResult
	overrides   map[string]map[string]bool
	evidenceKey []byte
}

var ErrRevisionConflict = errors.New("backend config revision conflict")

func DefaultPath(repoRoot string) string {
	return filepath.Join(repoRoot, filepath.FromSlash(defaultConfigRelativePath))
}

func Load(path string) (Status, error) {
	return loadAt(path, time.Now())
}

func loadAt(path string, now time.Time) (Status, error) {
	if strings.TrimSpace(path) == "" {
		return Status{
			runtimes: map[string]map[string]BackendResult{},
		}, nil
	}

	data, err := os.ReadFile(path)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return Status{
				runtimes: map[string]map[string]BackendResult{},
			}, nil
		}
		return Status{}, err
	}

	var decoded fileConfig
	if err := json.Unmarshal(data, &decoded); err != nil {
		return Status{}, err
	}

	runtimes := make(map[string]map[string]BackendResult, len(decoded.Runtimes))
	for runtimeName, backendResults := range decoded.Runtimes {
		normalizedRuntime := normalize(runtimeName)
		if normalizedRuntime == "" {
			continue
		}
		runtimes[normalizedRuntime] = make(map[string]BackendResult, len(backendResults))
		for backend, result := range backendResults {
			normalizedBackend := normalize(backend)
			if normalizedBackend == "" {
				continue
			}
			runtimes[normalizedRuntime][normalizedBackend] = result
		}
	}

	status := Status{
		configured:  true,
		revision:    decoded.Revision,
		runtimes:    runtimes,
		evidence:    normalizedRuntimeResults(decoded.Evidence),
		overrides:   normalizedOverrides(decoded.Overrides),
		evidenceKey: readEvidenceKey(path),
	}
	status.evidence = validatedEvidence(status, now)
	return status, nil
}

// SetBackendOverride atomically applies one operator override. expectedRevision
// is a compare-and-swap token; clear removes only the override, never probe evidence.
func SetBackendOverride(path, runtimeName, backend string, enabled *bool, expectedRevision uint64) (uint64, error) {
	path = strings.TrimSpace(path)
	if path == "" {
		return 0, fmt.Errorf("backend config path is empty")
	}
	runtimeName, backend = normalize(runtimeName), canonicalBackend(backend)
	if !KnownBackend(runtimeName, backend) {
		return 0, fmt.Errorf("unknown runtime/backend %s/%s", runtimeName, backend)
	}
	backendConfigMu.Lock()
	defer backendConfigMu.Unlock()
	config, err := readFileConfig(path)
	if err != nil {
		return 0, err
	}
	if config.Revision != expectedRevision {
		return config.Revision, fmt.Errorf("%w: expected %d, current %d", ErrRevisionConflict, expectedRevision, config.Revision)
	}
	config.Version = 1
	config.Runtimes = normalizedRuntimeResults(config.Runtimes)
	config.Evidence = normalizedRuntimeResults(config.Evidence)
	if len(config.Evidence) > 0 {
		config.Version = 2
	}
	config.Overrides = normalizedOverrides(config.Overrides)
	if enabled == nil {
		if values := config.Overrides[runtimeName]; values != nil {
			delete(values, backend)
			if len(values) == 0 {
				delete(config.Overrides, runtimeName)
			}
		}
	} else {
		if config.Overrides == nil {
			config.Overrides = map[string]map[string]bool{}
		}
		if config.Overrides[runtimeName] == nil {
			config.Overrides[runtimeName] = map[string]bool{}
		}
		config.Overrides[runtimeName][backend] = *enabled
	}
	config.Revision++
	data, err := json.MarshalIndent(config, "", "  ")
	if err != nil {
		return config.Revision - 1, fmt.Errorf("encode backend config: %w", err)
	}
	data = append(data, '\n')
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return config.Revision - 1, fmt.Errorf("create backend config directory: %w", err)
	}
	if err := writeFileAtomic(path, data, 0o644); err != nil {
		return config.Revision - 1, fmt.Errorf("write backend config: %w", err)
	}
	return config.Revision, nil
}

// SetBackendWorking stores the enabled state for one runtime backend.
func SetBackendWorking(
	path string,
	runtimeName string,
	backend string,
	working bool,
) error {
	return UpdateBackendResult(path, runtimeName, backend, func(result BackendResult) BackendResult {
		result.Working = working
		return result
	})
}

// SetBackendResult stores the full probe result for one runtime backend.
func SetBackendResult(
	path string,
	runtimeName string,
	backend string,
	result BackendResult,
) error {
	return UpdateBackendResult(path, runtimeName, backend, func(BackendResult) BackendResult {
		return result
	})
}

// SetAuthoritativeBackendResult seals application-managed probe evidence.
// SetBackendResult remains diagnostic-only and cannot create capability proof.
func SetAuthoritativeBackendResult(path, runtimeName, backend string, result BackendResult) error {
	path = strings.TrimSpace(path)
	runtimeName, backend = normalize(runtimeName), canonicalBackend(backend)
	if path == "" {
		return fmt.Errorf("backend config path is empty")
	}
	if !KnownBackend(runtimeName, backend) {
		return fmt.Errorf("unknown runtime/backend %s/%s", runtimeName, backend)
	}
	if runtimeName != "litert" {
		return fmt.Errorf("authoritative backend evidence is supported only for LiteRT")
	}
	if !completeAuthoritativeResult(result) {
		return fmt.Errorf("authoritative backend evidence is incomplete")
	}
	if result.Working {
		if err := validateEvidenceFiles(result); err != nil {
			return fmt.Errorf("validate authoritative backend evidence: %w", err)
		}
	}

	backendConfigMu.Lock()
	defer backendConfigMu.Unlock()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return fmt.Errorf("create backend config directory: %w", err)
	}
	key, err := evidenceKey(path, true)
	if err != nil {
		return err
	}
	if result.Working {
		result.Signature = signEvidence(key, runtimeName, backend, result)
	} else {
		result.Signature = ""
	}
	config, err := readFileConfig(path)
	if err != nil {
		return err
	}
	config.Version = 2
	config.Runtimes = normalizedRuntimeResults(config.Runtimes)
	config.Evidence = normalizedRuntimeResults(config.Evidence)
	if config.Runtimes == nil {
		config.Runtimes = map[string]map[string]BackendResult{}
	}
	if config.Evidence == nil {
		config.Evidence = map[string]map[string]BackendResult{}
	}
	if config.Runtimes[runtimeName] == nil {
		config.Runtimes[runtimeName] = map[string]BackendResult{}
	}
	if config.Evidence[runtimeName] == nil {
		config.Evidence[runtimeName] = map[string]BackendResult{}
	}
	config.Runtimes[runtimeName][backend] = result
	if result.Working {
		config.Evidence[runtimeName][backend] = result
	} else {
		delete(config.Evidence[runtimeName], backend)
		if len(config.Evidence[runtimeName]) == 0 {
			delete(config.Evidence, runtimeName)
		}
	}
	data, err := json.MarshalIndent(config, "", "  ")
	if err != nil {
		return fmt.Errorf("encode backend config: %w", err)
	}
	return writeFileAtomic(path, append(data, '\n'), 0o644)
}

// ClearAuthoritativeBackendResult removes only capability evidence for one pair.
func ClearAuthoritativeBackendResult(path, runtimeName, backend string) error {
	path = strings.TrimSpace(path)
	runtimeName, backend = normalize(runtimeName), canonicalBackend(backend)
	if path == "" {
		return fmt.Errorf("backend config path is empty")
	}
	if !KnownBackend(runtimeName, backend) {
		return fmt.Errorf("unknown runtime/backend %s/%s", runtimeName, backend)
	}
	backendConfigMu.Lock()
	defer backendConfigMu.Unlock()
	config, err := readFileConfig(path)
	if err != nil {
		return err
	}
	if values := config.Evidence[runtimeName]; values != nil {
		delete(values, backend)
		if len(values) == 0 {
			delete(config.Evidence, runtimeName)
		}
	}
	data, err := json.MarshalIndent(config, "", "  ")
	if err != nil {
		return fmt.Errorf("encode backend config: %w", err)
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return fmt.Errorf("create backend config directory: %w", err)
	}
	return writeFileAtomic(path, append(data, '\n'), 0o644)
}

// UpdateBackendResult updates one runtime backend result while preserving the rest of the file.
func UpdateBackendResult(
	path string,
	runtimeName string,
	backend string,
	update func(BackendResult) BackendResult,
) error {
	path = strings.TrimSpace(path)
	if path == "" {
		return fmt.Errorf("backend config path is empty")
	}
	if update == nil {
		return fmt.Errorf("backend result update is nil")
	}

	normalizedRuntime := normalize(runtimeName)
	if normalizedRuntime == "" {
		return fmt.Errorf("runtime name is empty")
	}
	normalizedBackend := normalize(backend)
	if normalizedBackend == "" {
		return fmt.Errorf("backend name is empty")
	}

	backendConfigMu.Lock()
	defer backendConfigMu.Unlock()

	config, err := readFileConfig(path)
	if err != nil {
		return err
	}
	if config.Version == 0 {
		config.Version = 1
	}
	config.Runtimes = normalizedRuntimeResults(config.Runtimes)
	if config.Runtimes == nil {
		config.Runtimes = map[string]map[string]BackendResult{}
	}
	if config.Runtimes[normalizedRuntime] == nil {
		config.Runtimes[normalizedRuntime] = map[string]BackendResult{}
	}

	config.Runtimes[normalizedRuntime][normalizedBackend] = update(config.Runtimes[normalizedRuntime][normalizedBackend])

	data, err := json.MarshalIndent(config, "", "  ")
	if err != nil {
		return fmt.Errorf("encode backend config: %w", err)
	}
	data = append(data, '\n')

	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return fmt.Errorf("create backend config directory: %w", err)
	}
	if err := writeFileAtomic(path, data, 0o644); err != nil {
		return fmt.Errorf("write backend config: %w", err)
	}
	return nil
}

func (s Status) Configured() bool {
	return s.configured
}

func (s Status) Visible(runtimeName string, backend string) bool {
	if override, ok := s.Override(runtimeName, backend); ok {
		return override
	}
	if !s.configured {
		return true
	}
	backends := s.runtimes[normalize(runtimeName)]
	if backends == nil {
		return true
	}
	_, ok := backends[normalize(backend)]
	if !ok {
		return true
	}
	_, ok = s.AuthoritativeResult(runtimeName, backend)
	return ok
}

func (s Status) Revision() uint64 { return s.revision }

func (s Status) Override(runtimeName, backend string) (bool, bool) {
	backends := s.overrides[normalize(runtimeName)]
	if backends == nil {
		return false, false
	}
	value, ok := backends[canonicalBackend(backend)]
	return value, ok
}

func KnownBackend(runtimeName, backend string) bool {
	runtimeName, backend = normalize(runtimeName), canonicalBackend(backend)
	switch runtimeName {
	case "litert":
		return backend == "cpu" || backend == "gpu" || backend == "npu"
	case "llamacpp":
		return backend == "cpu" || backend == "gpu" || backend == "metal" || backend == "cuda" || backend == "openvino" || backend == "vulkan" || backend == "sycl"
	default:
		return false
	}
}

// CanonicalBackend returns the stable key used by overrides and readiness.
func CanonicalBackend(value string) string { return canonicalBackend(value) }

func (s Status) Result(runtimeName string, backend string) (BackendResult, bool) {
	backends := s.runtimes[normalize(runtimeName)]
	if backends == nil {
		return BackendResult{}, false
	}
	result, ok := backends[normalize(backend)]
	return result, ok
}

// AuthoritativeResult returns only sealed application-managed evidence.
func (s Status) AuthoritativeResult(runtimeName, backend string) (BackendResult, bool) {
	runtimeName, backend = normalize(runtimeName), canonicalBackend(backend)
	if runtimeName != "litert" {
		return BackendResult{}, false
	}
	backends := s.evidence[runtimeName]
	if backends == nil || len(s.evidenceKey) == 0 {
		return BackendResult{}, false
	}
	result, ok := backends[backend]
	if !ok || !result.Working || !completeAuthoritativeResult(result) ||
		!hmac.Equal([]byte(result.Signature), []byte(signEvidence(s.evidenceKey, runtimeName, backend, result))) {
		return BackendResult{}, false
	}
	return result, true
}

func validatedEvidence(status Status, now time.Time) map[string]map[string]BackendResult {
	validated := map[string]map[string]BackendResult{}
	for runtimeName, backends := range status.evidence {
		if runtimeName != "litert" {
			continue
		}
		for backend, result := range backends {
			if !validEvidence(status.evidenceKey, runtimeName, backend, result, now) {
				continue
			}
			if validated[runtimeName] == nil {
				validated[runtimeName] = map[string]BackendResult{}
			}
			validated[runtimeName][backend] = result
		}
	}
	return validated
}

func validEvidence(key []byte, runtimeName, backend string, result BackendResult, now time.Time) bool {
	if len(key) == 0 || !result.Working || !completeAuthoritativeResult(result) ||
		!hmac.Equal([]byte(result.Signature), []byte(signEvidence(key, runtimeName, backend, result))) {
		return false
	}
	tested, err := time.Parse(time.RFC3339, result.Tested)
	if err != nil || tested.After(now.Add(evidenceFutureSkew)) || now.Sub(tested) > AuthoritativeEvidenceTTL {
		return false
	}
	return validateEvidenceFiles(result) == nil
}

func validateEvidenceFiles(result BackendResult) error {
	for path, want := range map[string]string{
		result.RuntimeExecutable: result.RuntimeSHA256,
		result.Model:             result.ModelSHA256,
	} {
		got, err := digestRegularFile(path)
		if err != nil {
			return err
		}
		if !strings.EqualFold(got, strings.TrimSpace(want)) {
			return fmt.Errorf("SHA-256 changed for %s", path)
		}
	}
	return validateManagedRuntimeIdentity(result)
}

func completeAuthoritativeResult(result BackendResult) bool {
	identity := result.ManagedRuntime
	if result.Protocol != "litert-run-v1" || strings.TrimSpace(result.Model) == "" ||
		strings.TrimSpace(result.ModelID) == "" || strings.TrimSpace(result.ModelSHA256) == "" ||
		strings.TrimSpace(result.RuntimeExecutable) == "" || strings.TrimSpace(result.RuntimeSHA256) == "" ||
		strings.TrimSpace(result.Tested) == "" || strings.TrimSpace(result.Output) == "" || identity == nil ||
		strings.TrimSpace(identity.Candidate) == "" || strings.TrimSpace(identity.Generation) == "" ||
		identity.RuntimeVersion != requiredLiteRTVersion || identity.APIVersion != requiredLiteRTVersion ||
		identity.BuilderVersion != requiredLiteRTVersion || len(result.Modalities) == 0 {
		return false
	}
	for _, file := range []FileIdentity{identity.GenerationReceipt, identity.PatchedEngine, identity.CompatibilityReceipt} {
		if strings.TrimSpace(file.Path) == "" || strings.TrimSpace(file.SHA256) == "" {
			return false
		}
	}
	seen := map[string]bool{}
	for _, modality := range result.Modalities {
		if modality != "text" && modality != "image" && modality != "audio" || seen[modality] {
			return false
		}
		seen[modality] = true
	}
	return seen["text"]
}

func validateManagedRuntimeIdentity(result BackendResult) error {
	identity := result.ManagedRuntime
	if identity == nil {
		return errors.New("managed runtime identity is missing")
	}
	receiptPath, err := canonicalFilePath(identity.GenerationReceipt.Path)
	if err != nil {
		return err
	}
	generationDir := filepath.Dir(receiptPath)
	candidateDir := filepath.Dir(generationDir)
	generationsDir := filepath.Dir(candidateDir)
	runtimeRoot := filepath.Dir(generationsDir)
	if filepath.Base(receiptPath) != ".complete.json" || filepath.Base(candidateDir) != identity.Candidate ||
		filepath.Base(generationsDir) != ".generations" ||
		identity.Generation != filepath.ToSlash(filepath.Join(".generations", identity.Candidate, filepath.Base(generationDir))) {
		return errors.New("managed runtime generation identity is inconsistent")
	}
	wantCompatibility := filepath.Join(generationDir, ".g0litellama-litert-compat.json")
	compatibilityPath, err := canonicalFilePath(identity.CompatibilityReceipt.Path)
	if err != nil || compatibilityPath != wantCompatibility {
		return errors.New("managed runtime compatibility receipt path is inconsistent")
	}
	enginePath, err := canonicalFilePath(identity.PatchedEngine.Path)
	if err != nil {
		return err
	}
	engineRelative, err := filepath.Rel(generationDir, enginePath)
	if err != nil || strings.HasPrefix(engineRelative, ".."+string(filepath.Separator)) ||
		!strings.HasSuffix(filepath.ToSlash(engineRelative), "/site-packages/litert_lm/engine.py") {
		return errors.New("managed runtime upstream engine path is inconsistent")
	}
	executablePath, err := canonicalFilePath(result.RuntimeExecutable)
	if err != nil {
		return err
	}
	executableRelative, err := filepath.Rel(generationDir, executablePath)
	if err != nil || executableRelative == ".." || strings.HasPrefix(executableRelative, ".."+string(filepath.Separator)) {
		return errors.New("managed runtime executable is outside the selected generation")
	}
	executableName := "litert-lm"
	if runtime.GOOS == "windows" {
		executableName = "litert-lm.exe"
	}
	selectedExecutable, err := canonicalFilePath(filepath.Join(generationDir, "bin", executableName))
	if err != nil || selectedExecutable != executablePath {
		return errors.New("managed runtime executable does not match the selected generation executable")
	}
	selectionData, err := os.ReadFile(filepath.Join(runtimeRoot, ".selected"))
	if err != nil {
		return err
	}
	var selection struct {
		SchemaVersion int    `json:"schemaVersion"`
		Candidate     string `json:"candidate"`
		Generation    string `json:"generation"`
	}
	if json.Unmarshal(selectionData, &selection) != nil || selection.SchemaVersion != 1 ||
		selection.Candidate != identity.Candidate || selection.Generation != identity.Generation {
		return errors.New("managed runtime selection no longer matches evidence")
	}
	for _, file := range []FileIdentity{identity.GenerationReceipt, identity.PatchedEngine, identity.CompatibilityReceipt} {
		if err := validateFileIdentity(file); err != nil {
			return err
		}
	}
	return nil
}

func canonicalFilePath(path string) (string, error) {
	abs, err := filepath.Abs(strings.TrimSpace(path))
	if err != nil {
		return "", err
	}
	return filepath.EvalSymlinks(abs)
}

func validateFileIdentity(identity FileIdentity) error {
	digest, err := digestRegularFile(identity.Path)
	if err != nil {
		return err
	}
	if !strings.EqualFold(digest, strings.TrimSpace(identity.SHA256)) {
		return fmt.Errorf("SHA-256 changed for %s", identity.Path)
	}
	return nil
}

func digestRegularFile(path string) (string, error) {
	path = strings.TrimSpace(path)
	abs, err := filepath.Abs(path)
	if err != nil {
		return "", err
	}
	resolved, err := filepath.EvalSymlinks(abs)
	if err != nil {
		return "", err
	}
	file, err := os.Open(resolved)
	if err != nil {
		return "", err
	}
	defer file.Close()
	info, err := file.Stat()
	if err != nil {
		return "", err
	}
	if !info.Mode().IsRegular() {
		return "", fmt.Errorf("%s is not a regular file", path)
	}
	key := digestCacheKey{path: resolved, size: info.Size(), modified: info.ModTime().UnixNano(), generation: immutableGenerationIdentity(resolved)}
	if digest, ok := regularFileDigestCache.get(key, info); ok {
		return digest, nil
	}
	hash := sha256.New()
	if _, err := io.Copy(hash, file); err != nil {
		return "", err
	}
	digest := hex.EncodeToString(hash.Sum(nil))
	regularFileDigestCache.put(key, info, digest)
	return digest, nil
}

func immutableGenerationIdentity(path string) string {
	parts := strings.Split(filepath.Clean(path), string(filepath.Separator))
	for index := 0; index+2 < len(parts); index++ {
		if parts[index] == ".generations" {
			return parts[index+1] + "/" + parts[index+2]
		}
	}
	return ""
}

func (cache *fileDigestCache) get(key digestCacheKey, info os.FileInfo) (string, bool) {
	cache.mu.Lock()
	defer cache.mu.Unlock()
	entry, ok := cache.entries[key]
	return entry.digest, ok && os.SameFile(entry.info, info)
}

func (cache *fileDigestCache) put(key digestCacheKey, info os.FileInfo, digest string) {
	cache.mu.Lock()
	defer cache.mu.Unlock()
	if _, exists := cache.entries[key]; !exists {
		cache.order = append(cache.order, key)
	}
	cache.entries[key] = digestCacheEntry{info: info, digest: digest}
	for len(cache.order) > maxDigestCacheEntries {
		delete(cache.entries, cache.order[0])
		cache.order = cache.order[1:]
	}
}

func (cache *fileDigestCache) reset() {
	cache.mu.Lock()
	defer cache.mu.Unlock()
	cache.entries = map[digestCacheKey]digestCacheEntry{}
	cache.order = nil
}

func (cache *fileDigestCache) len() int {
	cache.mu.Lock()
	defer cache.mu.Unlock()
	return len(cache.entries)
}

func (s Status) BackendKeys(runtimeName string) []string {
	backends := s.runtimes[normalize(runtimeName)]
	if backends == nil {
		return nil
	}
	keys := make([]string, 0, len(backends))
	for backend := range backends {
		keys = append(keys, backend)
	}
	sort.Strings(keys)
	return keys
}

func (s Status) WorkingBackends() []BackendCombo {
	if !s.configured {
		return nil
	}

	var combos []BackendCombo
	for runtimeName, backendResults := range s.runtimes {
		for backend, result := range backendResults {
			if runtimeName == "litert" {
				var ok bool
				result, ok = s.AuthoritativeResult(runtimeName, backend)
				if !ok {
					continue
				}
			} else if !result.Working {
				continue
			}
			combos = append(combos, BackendCombo{
				Runtime: runtimeName,
				Backend: backend,
				Result:  result,
			})
		}
	}
	sort.Slice(combos, func(left int, right int) bool {
		if combos[left].Runtime == combos[right].Runtime {
			return combos[left].Backend < combos[right].Backend
		}
		return combos[left].Runtime < combos[right].Runtime
	})
	return combos
}

func signEvidence(key []byte, runtimeName, backend string, result BackendResult) string {
	result.Signature = ""
	payload, _ := json.Marshal(struct {
		Runtime string        `json:"runtime"`
		Backend string        `json:"backend"`
		Result  BackendResult `json:"result"`
	}{normalize(runtimeName), canonicalBackend(backend), result})
	mac := hmac.New(sha256.New, key)
	_, _ = mac.Write(payload)
	return hex.EncodeToString(mac.Sum(nil))
}

func readEvidenceKey(path string) []byte {
	key, _ := evidenceKey(path, false)
	return key
}

func evidenceKey(path string, create bool) ([]byte, error) {
	keyPath := path + ".evidence-key"
	key, err := os.ReadFile(keyPath)
	if err == nil {
		if len(key) != 32 {
			return nil, fmt.Errorf("backend evidence key has invalid length")
		}
		return key, nil
	}
	if !errors.Is(err, os.ErrNotExist) || !create {
		return nil, err
	}
	key = make([]byte, 32)
	if _, err := rand.Read(key); err != nil {
		return nil, fmt.Errorf("generate backend evidence key: %w", err)
	}
	file, err := os.OpenFile(keyPath, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600)
	if err != nil {
		return nil, fmt.Errorf("create backend evidence key: %w", err)
	}
	if _, err := file.Write(key); err != nil {
		_ = file.Close()
		_ = os.Remove(keyPath)
		return nil, fmt.Errorf("write backend evidence key: %w", err)
	}
	if err := file.Sync(); err != nil {
		_ = file.Close()
		_ = os.Remove(keyPath)
		return nil, fmt.Errorf("sync backend evidence key: %w", err)
	}
	if err := file.Close(); err != nil {
		return nil, fmt.Errorf("close backend evidence key: %w", err)
	}
	return key, nil
}

func normalize(value string) string {
	return strings.ToLower(strings.TrimSpace(value))
}

func canonicalBackend(value string) string {
	value = normalize(value)
	if value == "rocm" || value == "hip" || value == "opencl" {
		return "gpu"
	}
	if strings.HasPrefix(value, "cuda") && len(value) > len("cuda") {
		for _, digit := range value[len("cuda"):] {
			if digit < '0' || digit > '9' {
				return value
			}
		}
		return "cuda"
	}
	return value
}

func readFileConfig(path string) (fileConfig, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return fileConfig{
				Version:  1,
				Runtimes: map[string]map[string]BackendResult{},
			}, nil
		}
		return fileConfig{}, fmt.Errorf("read backend config: %w", err)
	}

	var decoded fileConfig
	if err := json.Unmarshal(data, &decoded); err != nil {
		return fileConfig{}, fmt.Errorf("decode backend config: %w", err)
	}
	return decoded, nil
}

func writeFileAtomic(path string, data []byte, mode os.FileMode) error {
	dir := filepath.Dir(path)
	tmp, err := os.CreateTemp(dir, "."+filepath.Base(path)+".*.tmp")
	if err != nil {
		return err
	}
	tmpPath := tmp.Name()
	defer func() {
		_ = os.Remove(tmpPath)
	}()

	if _, err := tmp.Write(data); err != nil {
		_ = tmp.Close()
		return err
	}
	if err := tmp.Chmod(mode); err != nil {
		_ = tmp.Close()
		return err
	}
	if err := tmp.Sync(); err != nil {
		_ = tmp.Close()
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	if err := os.Rename(tmpPath, path); err != nil {
		return err
	}
	if dirHandle, err := os.Open(dir); err == nil {
		_ = dirHandle.Sync()
		_ = dirHandle.Close()
	}
	return nil
}

func normalizedRuntimeResults(
	runtimes map[string]map[string]BackendResult,
) map[string]map[string]BackendResult {
	if runtimes == nil {
		return nil
	}

	normalized := make(map[string]map[string]BackendResult, len(runtimes))
	for runtimeName, backendResults := range runtimes {
		normalizedRuntime := normalize(runtimeName)
		if normalizedRuntime == "" {
			continue
		}
		if normalized[normalizedRuntime] == nil {
			normalized[normalizedRuntime] = map[string]BackendResult{}
		}
		for backend, result := range backendResults {
			normalizedBackend := normalize(backend)
			if normalizedBackend == "" {
				continue
			}
			normalized[normalizedRuntime][normalizedBackend] = result
		}
	}
	return normalized
}

func normalizedOverrides(overrides map[string]map[string]bool) map[string]map[string]bool {
	if overrides == nil {
		return nil
	}
	normalized := make(map[string]map[string]bool, len(overrides))
	for runtimeName, backends := range overrides {
		runtimeName = normalize(runtimeName)
		if runtimeName == "" {
			continue
		}
		for backend, value := range backends {
			backend = canonicalBackend(backend)
			if backend == "" {
				continue
			}
			if normalized[runtimeName] == nil {
				normalized[runtimeName] = map[string]bool{}
			}
			normalized[runtimeName][backend] = value
		}
	}
	return normalized
}
