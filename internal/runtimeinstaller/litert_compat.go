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

//go:embed litert-v015-gpu-decode-compat.json
var managedLiteRTCompatibility []byte

const liteRTCompatibilityMarker = ".g0litellama-litert-v015-compat.json"

var managedLiteRTCompatibilityPaths = []struct {
	source    string
	installed string
}{
	{"python/litert_lm/engine.py", "litert_lm/engine.py"},
	{"python/litert_lm_cli/config_schema.json", "litert_lm_cli/config_schema.json"},
	{"python/litert_lm_cli/config.py", "litert_lm_cli/config.py"},
	{"python/litert_lm_cli/commands/serve_util.py", "litert_lm_cli/commands/serve_util.py"},
}

type liteRTCompatibilityReplacement struct {
	Old string `json:"old"`
	New string `json:"new"`
}

type liteRTCompatibilityPatch struct {
	SourcePath          string                           `json:"sourcePath"`
	InstalledModulePath string                           `json:"installedModulePath"`
	BeforeSHA256        string                           `json:"beforeSha256"`
	AfterSHA256         string                           `json:"afterSha256"`
	Replacements        []liteRTCompatibilityReplacement `json:"replacements"`
}

type liteRTCompatibilityContract struct {
	SchemaVersion  int                        `json:"schemaVersion"`
	PackageVersion string                     `json:"packageVersion"`
	UpstreamCommit string                     `json:"upstreamCommit"`
	Patches        []liteRTCompatibilityPatch `json:"patches"`
}

type liteRTCompatibilityReceiptPatch struct {
	ModulePath   string `json:"modulePath"`
	BeforeSHA256 string `json:"beforeSha256"`
	AfterSHA256  string `json:"afterSha256"`
}

type liteRTCompatibilityReceipt struct {
	SchemaVersion  int                               `json:"schemaVersion"`
	PackageVersion string                            `json:"packageVersion"`
	UpstreamCommit string                            `json:"upstreamCommit"`
	ContractSHA256 string                            `json:"contractSha256"`
	Patches        []liteRTCompatibilityReceiptPatch `json:"patches"`
}

type preparedLiteRTCompatibilityPatch struct {
	contract   liteRTCompatibilityPatch
	path       string
	modulePath string
	before     []byte
	after      []byte
	mode       os.FileMode
	changed    bool
}

type liteRTCompatibilityWriter func(string, []byte, os.FileMode) error

func applyLiteRTCompatibility(target string, contractData []byte) error {
	return applyLiteRTCompatibilityWithWriter(target, contractData, atomicReplaceFile)
}

func applyLiteRTCompatibilityWithWriter(target string, contractData []byte, writer liteRTCompatibilityWriter) error {
	contract, err := parseLiteRTCompatibilityContract(contractData)
	if err != nil {
		return err
	}
	prepared, err := prepareLiteRTCompatibility(target, contract)
	if err != nil {
		return err
	}
	receipt, err := liteRTCompatibilityReceiptData(prepared, contract, contractData)
	if err != nil {
		return err
	}
	changed := make([]preparedLiteRTCompatibilityPatch, 0, len(prepared))
	for _, patch := range prepared {
		if !patch.changed {
			continue
		}
		if err := writer(patch.path, patch.after, patch.mode); err != nil {
			return rollbackLiteRTCompatibility(changed, writer, fmt.Errorf("apply LiteRT-LM 0.15 compatibility patch %s: %w", patch.contract.SourcePath, err))
		}
		changed = append(changed, patch)
	}
	if len(changed) == 0 {
		return validateLiteRTCompatibilityReceipt(target, receipt)
	}
	if err := writer(filepath.Join(target, liteRTCompatibilityMarker), receipt, 0o600); err != nil {
		return rollbackLiteRTCompatibility(changed, writer, fmt.Errorf("write LiteRT-LM 0.15 compatibility receipt: %w", err))
	}
	return nil
}

func rollbackLiteRTCompatibility(changed []preparedLiteRTCompatibilityPatch, writer liteRTCompatibilityWriter, applyErr error) error {
	errs := []error{applyErr}
	for index := len(changed) - 1; index >= 0; index-- {
		patch := changed[index]
		if err := writer(patch.path, patch.before, patch.mode); err != nil {
			errs = append(errs, fmt.Errorf("roll back LiteRT-LM 0.15 compatibility patch %s: %w", patch.contract.SourcePath, err))
		}
	}
	return errors.Join(errs...)
}

func validateLiteRTCompatibility(target string, contractData []byte) error {
	contract, err := parseLiteRTCompatibilityContract(contractData)
	if err != nil {
		return err
	}
	prepared, err := prepareLiteRTCompatibility(target, contract)
	if err != nil {
		return err
	}
	for _, patch := range prepared {
		if patch.changed {
			return fmt.Errorf("LiteRT-LM 0.15 patched source SHA-256 for %s is %s, want %s", patch.contract.SourcePath, patch.contract.BeforeSHA256, patch.contract.AfterSHA256)
		}
	}
	receipt, err := liteRTCompatibilityReceiptData(prepared, contract, contractData)
	if err != nil {
		return err
	}
	return validateLiteRTCompatibilityReceipt(target, receipt)
}

func prepareLiteRTCompatibility(target string, contract liteRTCompatibilityContract) ([]preparedLiteRTCompatibilityPatch, error) {
	targetInfo, err := os.Lstat(target)
	if err != nil {
		return nil, err
	}
	if !targetInfo.IsDir() || targetInfo.Mode()&os.ModeSymlink != 0 {
		return nil, errors.New("managed LiteRT-LM target is not a real directory")
	}
	receiptPath := filepath.Join(target, liteRTCompatibilityMarker)
	if receiptInfo, err := os.Lstat(receiptPath); err == nil && !receiptInfo.Mode().IsRegular() {
		return nil, errors.New("managed LiteRT-LM compatibility receipt is not a regular file")
	} else if err != nil && !errors.Is(err, os.ErrNotExist) {
		return nil, err
	}
	prepared := make([]preparedLiteRTCompatibilityPatch, 0, len(contract.Patches))
	for _, patch := range contract.Patches {
		path, modulePath, err := findManagedLiteRTModule(target, patch.InstalledModulePath)
		if err != nil {
			return nil, err
		}
		contents, info, err := readRegularFile(path)
		if err != nil {
			return nil, err
		}
		preparedPatch := preparedLiteRTCompatibilityPatch{
			contract: patch, path: path, modulePath: modulePath, before: contents, after: contents, mode: info.Mode().Perm(),
		}
		switch digest := sha256Hex(contents); digest {
		case patch.BeforeSHA256:
			postimage := append([]byte(nil), contents...)
			for _, replacement := range patch.Replacements {
				old := []byte(replacement.Old)
				if count := bytes.Count(postimage, old); count != 1 {
					return nil, fmt.Errorf("LiteRT-LM 0.15 compatibility replacement count for %s is %d, want 1", patch.SourcePath, count)
				}
				postimage = bytes.Replace(postimage, old, []byte(replacement.New), 1)
			}
			if got := sha256Hex(postimage); got != patch.AfterSHA256 {
				return nil, fmt.Errorf("LiteRT-LM 0.15 patched source SHA-256 for %s is %s, want %s", patch.SourcePath, got, patch.AfterSHA256)
			}
			preparedPatch.after = postimage
			preparedPatch.changed = true
		case patch.AfterSHA256:
		default:
			return nil, fmt.Errorf("LiteRT-LM 0.15 source SHA-256 for %s is %s, want official %s or managed %s", patch.SourcePath, digest, patch.BeforeSHA256, patch.AfterSHA256)
		}
		prepared = append(prepared, preparedPatch)
	}
	return prepared, nil
}

func parseLiteRTCompatibilityContract(data []byte) (liteRTCompatibilityContract, error) {
	var contract liteRTCompatibilityContract
	decoder := json.NewDecoder(bytes.NewReader(data))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(&contract); err != nil {
		return contract, fmt.Errorf("decode LiteRT-LM compatibility contract: %w", err)
	}
	if err := decoder.Decode(&struct{}{}); !errors.Is(err, io.EOF) {
		return contract, errors.New("decode LiteRT-LM compatibility contract: trailing data")
	}
	if contract.UpstreamCommit != managedLiteRTCommit {
		return contract, fmt.Errorf("LiteRT-LM compatibility upstream commit is %q, want %s", contract.UpstreamCommit, managedLiteRTCommit)
	}
	if contract.SchemaVersion != 2 || contract.PackageVersion != managedLiteRTVersion || len(contract.Patches) != len(managedLiteRTCompatibilityPaths) {
		return contract, errors.New("invalid LiteRT-LM compatibility contract")
	}
	seenSources := make(map[string]bool, len(contract.Patches))
	seenModules := make(map[string]bool, len(contract.Patches))
	for index, patch := range contract.Patches {
		if err := validateCompatibilityPath(patch.SourcePath); err != nil {
			return contract, fmt.Errorf("invalid LiteRT-LM compatibility source path: %w", err)
		}
		if err := validateCompatibilityPath(patch.InstalledModulePath); err != nil {
			return contract, fmt.Errorf("invalid LiteRT-LM compatibility module path: %w", err)
		}
		if seenSources[patch.SourcePath] || seenModules[patch.InstalledModulePath] {
			return contract, errors.New("duplicate LiteRT-LM compatibility source or module path")
		}
		seenSources[patch.SourcePath] = true
		seenModules[patch.InstalledModulePath] = true
		want := managedLiteRTCompatibilityPaths[index]
		if patch.SourcePath != want.source || patch.InstalledModulePath != want.installed || len(patch.Replacements) == 0 {
			return contract, errors.New("invalid LiteRT-LM compatibility patch order or path")
		}
		if err := validateSHA256(patch.BeforeSHA256); err != nil {
			return contract, errors.New("invalid LiteRT-LM compatibility before SHA-256")
		}
		if err := validateSHA256(patch.AfterSHA256); err != nil {
			return contract, errors.New("invalid LiteRT-LM compatibility after SHA-256")
		}
		for _, replacement := range patch.Replacements {
			if replacement.Old == "" || replacement.Old == replacement.New {
				return contract, errors.New("invalid LiteRT-LM compatibility replacement")
			}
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
		return "", "", fmt.Errorf("managed LiteRT-LM 0.15 module %q matches %d files, want 1", filepath.ToSlash(module), len(matches))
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

func liteRTCompatibilityReceiptData(prepared []preparedLiteRTCompatibilityPatch, contract liteRTCompatibilityContract, contractData []byte) ([]byte, error) {
	patches := make([]liteRTCompatibilityReceiptPatch, len(prepared))
	for index, patch := range prepared {
		patches[index] = liteRTCompatibilityReceiptPatch{
			ModulePath: patch.modulePath, BeforeSHA256: patch.contract.BeforeSHA256, AfterSHA256: patch.contract.AfterSHA256,
		}
	}
	receipt := liteRTCompatibilityReceipt{
		SchemaVersion: 2, PackageVersion: contract.PackageVersion, UpstreamCommit: contract.UpstreamCommit,
		ContractSHA256: sha256Hex(contractData), Patches: patches,
	}
	data, err := json.Marshal(receipt)
	if err != nil {
		return nil, err
	}
	return append(data, '\n'), nil
}

func validateLiteRTCompatibilityReceipt(target string, want []byte) error {
	data, _, err := readRegularFile(filepath.Join(target, liteRTCompatibilityMarker))
	if err != nil {
		return fmt.Errorf("read LiteRT-LM compatibility receipt: %w", err)
	}
	if !bytes.Equal(data, want) {
		return errors.New("LiteRT-LM compatibility receipt does not match the managed patch contract")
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
