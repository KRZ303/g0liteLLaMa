package runtimeinstaller

import (
	"bytes"
	"crypto/sha256"
	_ "embed"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	pathpkg "path"
	"path/filepath"
	"strings"
)

//go:embed litert-integrity.json
var managedLiteRTCompatibility []byte

// The marker and exported identity keys retain their legacy spelling for existing API readers.
// Schema 3 records unmodified upstream modules and never applies source patches.
const liteRTCompatibilityMarker = ".g0litellama-litert-compat.json"

var managedLiteRTCompatibilityPaths = []struct{ source, installed string }{
	{"python/litert_lm/engine.py", "litert_lm/engine.py"},
	{"python/litert_lm_cli/config_schema.json", "litert_lm_cli/config_schema.json"},
	{"python/litert_lm_cli/config.py", "litert_lm_cli/config.py"},
	{"python/litert_lm_cli/commands/serve/util.py", "litert_lm_cli/commands/serve/util.py"},
	{"python/litert_lm/embedding_engine.py", "litert_lm/embedding_engine.py"},
	{"python/litert_lm_cli/commands/serve/openai_embeddings.py", "litert_lm_cli/commands/serve/openai_embeddings.py"},
}

type liteRTIntegrityModule struct {
	SourcePath          string `json:"sourcePath"`
	InstalledModulePath string `json:"installedModulePath"`
	SHA256              string `json:"sha256"`
}

type liteRTCompatibilityContract struct {
	SchemaVersion  int                     `json:"schemaVersion"`
	PackageVersion string                  `json:"packageVersion"`
	UpstreamCommit string                  `json:"upstreamCommit"`
	Modules        []liteRTIntegrityModule `json:"modules"`
}

type liteRTIntegrityReceiptModule struct {
	ModulePath string `json:"modulePath"`
	SHA256     string `json:"sha256"`
}

type liteRTCompatibilityReceipt struct {
	SchemaVersion  int                            `json:"schemaVersion"`
	PackageVersion string                         `json:"packageVersion"`
	UpstreamCommit string                         `json:"upstreamCommit"`
	ContractSHA256 string                         `json:"contractSha256"`
	Modules        []liteRTIntegrityReceiptModule `json:"modules"`
}

// recordLiteRTIntegrity validates every module before writing only the integrity receipt.
func recordLiteRTIntegrity(target string, contractData []byte) error {
	receipt, err := liteRTIntegrityReceiptData(target, contractData)
	if err != nil {
		return err
	}
	path := filepath.Join(target, liteRTCompatibilityMarker)
	if _, err := os.Lstat(path); err == nil {
		return validateLiteRTIntegrityReceipt(target, receipt)
	} else if !errors.Is(err, os.ErrNotExist) {
		return err
	}
	return atomicReplaceFile(path, receipt, 0o600)
}

func validateLiteRTIntegrity(target string, contractData []byte) error {
	receipt, err := liteRTIntegrityReceiptData(target, contractData)
	if err != nil {
		return err
	}
	return validateLiteRTIntegrityReceipt(target, receipt)
}

func liteRTIntegrityReceiptData(target string, contractData []byte) ([]byte, error) {
	contract, err := parseLiteRTCompatibilityContract(contractData)
	if err != nil {
		return nil, err
	}
	targetInfo, err := os.Lstat(target)
	if err != nil {
		return nil, err
	}
	if !targetInfo.IsDir() || targetInfo.Mode()&os.ModeSymlink != 0 {
		return nil, errors.New("managed LiteRT-LM target is not a real directory")
	}
	receipt := liteRTCompatibilityReceipt{SchemaVersion: 3, PackageVersion: contract.PackageVersion, UpstreamCommit: contract.UpstreamCommit, ContractSHA256: sha256Hex(contractData)}
	for _, module := range contract.Modules {
		path, relative, err := findManagedLiteRTModule(target, module.InstalledModulePath)
		if err != nil {
			return nil, err
		}
		contents, _, err := readRegularFile(path)
		if err != nil {
			return nil, err
		}
		if got := sha256Hex(contents); got != module.SHA256 {
			return nil, fmt.Errorf("LiteRT-LM source SHA-256 for %s is %s, want official %s", module.SourcePath, got, module.SHA256)
		}
		receipt.Modules = append(receipt.Modules, liteRTIntegrityReceiptModule{ModulePath: relative, SHA256: module.SHA256})
	}
	data, err := json.Marshal(receipt)
	if err != nil {
		return nil, err
	}
	return append(data, '\n'), nil
}

func parseLiteRTCompatibilityContract(data []byte) (liteRTCompatibilityContract, error) {
	var contract liteRTCompatibilityContract
	decoder := json.NewDecoder(bytes.NewReader(data))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(&contract); err != nil {
		return contract, fmt.Errorf("decode LiteRT-LM integrity contract: %w", err)
	}
	if err := decoder.Decode(&struct{}{}); !errors.Is(err, io.EOF) {
		return contract, errors.New("decode LiteRT-LM integrity contract: trailing data")
	}
	if contract.UpstreamCommit != managedLiteRTCommit {
		return contract, fmt.Errorf("LiteRT-LM integrity upstream commit is %q, want %s", contract.UpstreamCommit, managedLiteRTCommit)
	}
	if contract.SchemaVersion != 3 || contract.PackageVersion != managedLiteRTVersion || len(contract.Modules) != len(managedLiteRTCompatibilityPaths) {
		return contract, errors.New("invalid LiteRT-LM integrity contract")
	}
	seenSources, seenModules := map[string]bool{}, map[string]bool{}
	for index, module := range contract.Modules {
		if err := validateCompatibilityPath(module.SourcePath); err != nil {
			return contract, fmt.Errorf("invalid LiteRT-LM integrity source path: %w", err)
		}
		if err := validateCompatibilityPath(module.InstalledModulePath); err != nil {
			return contract, fmt.Errorf("invalid LiteRT-LM integrity module path: %w", err)
		}
		if seenSources[module.SourcePath] || seenModules[module.InstalledModulePath] {
			return contract, errors.New("duplicate LiteRT-LM integrity source or module path")
		}
		seenSources[module.SourcePath], seenModules[module.InstalledModulePath] = true, true
		want := managedLiteRTCompatibilityPaths[index]
		if module.SourcePath != want.source || module.InstalledModulePath != want.installed {
			return contract, errors.New("invalid LiteRT-LM integrity module order or path")
		}
		if err := validateSHA256(module.SHA256); err != nil {
			return contract, errors.New("invalid LiteRT-LM integrity SHA-256")
		}
	}
	return contract, nil
}

func validateCompatibilityPath(value string) error {
	if value == "" || pathpkg.IsAbs(value) || pathpkg.Clean(value) != value || value == "." || strings.HasPrefix(value, "../") || strings.ContainsAny(value, `\*?[`) {
		return fmt.Errorf("unsafe path %q", value)
	}
	return nil
}

func validateSHA256(value string) error {
	if len(value) != sha256.Size*2 || value != strings.ToLower(value) {
		return errors.New("invalid SHA-256")
	}
	_, err := hex.DecodeString(value)
	return err
}

func findManagedLiteRTEngine(target, module string) (string, string, error) {
	return findManagedLiteRTModule(target, module)
}

func findManagedLiteRTModule(target, module string) (string, string, error) {
	if err := validateCompatibilityPath(module); err != nil {
		return "", "", fmt.Errorf("invalid managed LiteRT-LM module path: %w", err)
	}
	module = filepath.FromSlash(module)
	patterns := []string{
		filepath.Join(target, "tool", "litert-lm", "lib", "python*", "site-packages", module),
		filepath.Join(target, "tool", "litert-lm", "Lib", "site-packages", module),
	}
	var matches []string
	for _, pattern := range patterns {
		found, err := filepath.Glob(pattern)
		if err != nil {
			return "", "", err
		}
		matches = append(matches, found...)
	}
	if len(matches) != 1 {
		return "", "", fmt.Errorf("managed LiteRT-LM module %q matches %d files, want 1", filepath.ToSlash(module), len(matches))
	}
	resolved := filepath.Clean(matches[0])
	if err := ensureInside(target, resolved); err != nil {
		return "", "", err
	}
	if err := rejectSymlinkParent(target, resolved); err != nil {
		return "", "", fmt.Errorf("managed LiteRT-LM module path: %w", err)
	}
	relative, err := filepath.Rel(target, resolved)
	if err != nil {
		return "", "", err
	}
	return resolved, filepath.ToSlash(relative), nil
}

func readRegularFile(path string) ([]byte, os.FileInfo, error) {
	info, err := os.Lstat(path)
	if err != nil {
		return nil, nil, err
	}
	if !info.Mode().IsRegular() {
		return nil, nil, fmt.Errorf("LiteRT-LM source %q is not a regular file", path)
	}
	contents, err := os.ReadFile(path)
	return contents, info, err
}

func validateLiteRTIntegrityReceipt(target string, want []byte) error {
	data, _, err := readRegularFile(filepath.Join(target, liteRTCompatibilityMarker))
	if err != nil {
		return fmt.Errorf("read LiteRT-LM integrity receipt: %w", err)
	}
	if !bytes.Equal(data, want) {
		return errors.New("LiteRT-LM integrity receipt does not match the official module contract")
	}
	return nil
}

func atomicReplaceFile(path string, data []byte, mode os.FileMode) error {
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}
	temporary, err := os.CreateTemp(filepath.Dir(path), "."+filepath.Base(path)+".compat-*")
	if err != nil {
		return err
	}
	temporaryPath := temporary.Name()
	defer os.Remove(temporaryPath)
	if err := temporary.Chmod(mode); err != nil {
		temporary.Close()
		return err
	}
	if _, err := temporary.Write(data); err != nil {
		temporary.Close()
		return err
	}
	if err := temporary.Sync(); err != nil {
		temporary.Close()
		return err
	}
	if err := temporary.Close(); err != nil {
		return err
	}
	return os.Rename(temporaryPath, path)
}

func sha256Hex(data []byte) string {
	sum := sha256.Sum256(data)
	return strings.ToLower(hex.EncodeToString(sum[:]))
}
