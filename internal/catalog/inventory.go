package catalog

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"runtime"
	"strconv"
	"strings"
)

type InventoryFile struct {
	RelativePath string `json:"relativePath"`
	SizeBytes    int64  `json:"sizeBytes"`
}

type ModelInventory struct {
	Models               []Entry  `json:"models"`
	Inventory            []Entry  `json:"inventory"`
	Suggestions          []Entry  `json:"suggestions"`
	ModelFolder          string   `json:"modelFolder"`
	DefaultSetupModelIDs []string `json:"defaultSetupModelIDs"`
	InventoryError       string   `json:"inventoryError,omitempty"`
}

// Inventory projects on-disk files independently of built-in suggestions.
func (c *Catalog) Inventory() ModelInventory {
	c.refresh()
	c.refreshMu.Lock()
	defer c.refreshMu.Unlock()
	suggestions := c.modelSuggestions()

	result := ModelInventory{
		Models: append([]Entry{}, suggestions...), Inventory: []Entry{}, Suggestions: suggestions,
		ModelFolder: c.modelRoot, DefaultSetupModelIDs: DefaultSetupModelIDs(),
	}
	files, problem := scanModelFiles(c.modelRoot)
	result.InventoryError = problem
	remaining := make(map[string]InventoryFile, len(files))
	for _, file := range files {
		remaining[modelPathKey(file.RelativePath)] = file
	}
	for _, suggestion := range suggestions {
		entry, found := c.inventorySuggestion(suggestion, remaining)
		if found {
			result.Inventory = append(result.Inventory, entry)
		}
	}
	groups := groupInventoryFiles(files, remaining)
	for _, group := range groups {
		entry := c.localModel(group)
		result.Inventory = append(result.Inventory, entry)
		if entry.LaunchUnavailableReason == "" {
			result.Models = append(result.Models, entry)
		}
	}
	return result
}

// Suggestions returns the built-in entries without scanning the models folder.
func (c *Catalog) Suggestions() []Entry {
	c.refresh()
	return c.modelSuggestions()
}

func (c *Catalog) HasSuggestion(id string) bool {
	c.mu.Lock()
	defer c.mu.Unlock()
	_, found := c.entries[id]
	return found
}

func (c *Catalog) modelSuggestions() []Entry {
	c.mu.Lock()
	entries := c.entriesLocked()
	c.mu.Unlock()
	root, err := os.OpenRoot(c.modelRoot)
	if err != nil {
		return entries
	}
	defer root.Close()
	for i, entry := range entries {
		files, err := c.managedFiles(root, entry, false)
		entries[i].Managed = err == nil && len(files) > 0
	}
	return entries
}

func scanModelFiles(root string) ([]InventoryFile, string) {
	walkRoot, err := filepath.EvalSymlinks(root)
	if errors.Is(err, os.ErrNotExist) {
		return nil, ""
	}
	if err != nil {
		return nil, "The model folder is unavailable."
	}
	var files []InventoryFile
	var problem string
	_ = filepath.WalkDir(walkRoot, func(name string, entry fs.DirEntry, err error) error {
		if err != nil {
			problem = "Some files in the model folder could not be read."
			return nil
		}
		base := strings.ToLower(entry.Name())
		internalPath := filepath.Dir(name) == walkRoot && (base == managedModelReceipts || strings.HasPrefix(base, ".g0litellama-hf-partial-"))
		if entry.IsDir() {
			if name != walkRoot && (base == ".git" || internalPath ||
				base == "huggingface" && strings.EqualFold(filepath.Base(filepath.Dir(name)), ".cache")) {
				return fs.SkipDir
			}
			return nil
		}
		if name == walkRoot {
			problem = "The configured model folder is a file."
			return nil
		}
		if strings.HasSuffix(base, ".part") || strings.HasSuffix(base, ".incomplete") || strings.HasSuffix(base, ".crdownload") ||
			base == ".git" || internalPath || base == ".ds_store" || base == "thumbs.db" || base == "desktop.ini" {
			return nil
		}
		info, err := entry.Info()
		if entry.Type()&fs.ModeSymlink != 0 {
			info, err = os.Stat(name)
		}
		if err != nil {
			if !errors.Is(err, fs.ErrNotExist) {
				problem = "Some files in the model folder could not be read."
			}
			return nil
		}
		if !info.Mode().IsRegular() {
			return nil
		}
		relative, err := filepath.Rel(walkRoot, name)
		if err == nil {
			files = append(files, InventoryFile{RelativePath: filepath.ToSlash(relative), SizeBytes: info.Size()})
		}
		return nil
	})
	return files, problem
}

func (c *Catalog) inventorySuggestion(entry Entry, files map[string]InventoryFile) (Entry, bool) {
	var present []InventoryFile
	var size int64
	for _, artifact := range append([]Entry{entry}, companionEntries(entry)...) {
		if file, found := takeInventoryFile(files, c.modelRelativePath(artifact)); found {
			present = append(present, file)
			size += file.SizeBytes
		}
	}
	if len(present) == 0 {
		return Entry{}, false
	}
	entry.RelativePath = present[0].RelativePath
	entry.TargetPath = filepath.Join(c.modelRoot, filepath.FromSlash(entry.RelativePath))
	entry.Filename = path.Base(entry.RelativePath)
	entry.SizeBytes = size
	if len(entry.Companions) != 0 {
		entry.Files = present
	}
	if !entry.Managed {
		entry.Source = "local"
	}
	if entry.State != StatePresent {
		entry.LaunchUnavailableReason = "Model or companion files are unavailable."
	}
	entry.State = StatePresent
	return entry, true
}

func takeInventoryFile(files map[string]InventoryFile, relative string) (InventoryFile, bool) {
	key := modelPathKey(relative)
	file, found := files[key]
	delete(files, key)
	return file, found
}

func modelPathKey(relative string) string {
	key := filepath.ToSlash(relative)
	if runtime.GOOS == "windows" {
		return strings.ToLower(key)
	}
	return key
}

type inventoryGroup struct {
	key       string
	filename  string
	primary   InventoryFile
	files     []InventoryFile
	problem   string
	partCount int
}

var shardName = regexp.MustCompile(`(?i)^(.+)-([0-9]{5})-of-([0-9]{5})(\.(?:gguf|safetensors))$`)

func groupInventoryFiles(files []InventoryFile, remaining map[string]InventoryFile) []*inventoryGroup {
	var groups []*inventoryGroup
	byKey := make(map[string]*inventoryGroup)
	byDirectory := make(map[string][]*inventoryGroup)
	var companions []InventoryFile
	for _, file := range files {
		if _, present := remaining[modelPathKey(file.RelativePath)]; !present {
			continue
		}
		filename := path.Base(file.RelativePath)
		directory := path.Dir(file.RelativePath)
		if companionModelFile(filename) {
			companions = append(companions, file)
			continue
		}
		key := modelPathKey(file.RelativePath)
		part, partCount := 0, 0
		var problem string
		if match := shardName.FindStringSubmatch(filename); match != nil {
			part, _ = strconv.Atoi(match[2])
			partCount, _ = strconv.Atoi(match[3])
			if part < 1 || part > partCount {
				part, partCount = 0, 0
				problem = "The model shard filename is invalid."
			} else {
				filename = match[1] + match[4]
				key = "shards\x00" + modelPathKey(path.Join(directory, match[1]+"-of-"+match[3]+match[4]))
			}
		}
		group := byKey[key]
		if group == nil {
			group = &inventoryGroup{key: key, filename: filename, primary: file, problem: problem, partCount: partCount}
			groups = append(groups, group)
			byKey[key] = group
			if isInventoryWeight(filename) {
				byDirectory[modelPathKey(directory)] = append(byDirectory[modelPathKey(directory)], group)
			}
		}
		if part == 1 {
			group.primary = file
		}
		if file.SizeBytes == 0 {
			group.problem = "The model file is empty."
		}
		group.files = append(group.files, file)
	}
	for _, group := range groups {
		if group.partCount > 0 && len(group.files) != group.partCount {
			group.problem = "Model shards are missing."
		}
	}
	for _, file := range companions {
		choices := byDirectory[modelPathKey(path.Dir(file.RelativePath))]
		if len(choices) == 1 && (!projectorModelFile(path.Base(file.RelativePath)) || strings.EqualFold(path.Ext(choices[0].filename), ".gguf")) {
			choices[0].files = append(choices[0].files, file)
		} else {
			groups = append(groups, &inventoryGroup{
				key: modelPathKey(file.RelativePath), filename: path.Base(file.RelativePath), primary: file,
				files: []InventoryFile{file}, problem: "This companion file needs a model.",
			})
		}
	}
	return groups
}

func isInventoryWeight(filename string) bool {
	switch strings.ToLower(path.Ext(filename)) {
	case ".gguf", ".litertlm", ".safetensors", ".onnx", ".tflite", ".bin", ".pth", ".ckpt", ".pt":
		return true
	default:
		return false
	}
}

func projectorModelFile(filename string) bool {
	filename = strings.ToLower(filename)
	return strings.HasPrefix(filename, "mmproj") && path.Ext(filename) == ".gguf"
}

func companionModelFile(filename string) bool {
	if projectorModelFile(filename) {
		return true
	}
	switch strings.ToLower(filename) {
	case "config.json", "generation_config.json", "tokenizer.json", "tokenizer_config.json", "tokenizer.model", "special_tokens_map.json", "model.safetensors.index.json", "pytorch_model.bin.index.json",
		"readme", "readme.md", "license", "license.md", "license.txt", ".gitattributes":
		return true
	default:
		return false
	}
}

func (c *Catalog) localModel(group *inventoryGroup) Entry {
	digest := sha256.Sum256([]byte(group.key))
	entry := Entry{
		ID: "local-" + hex.EncodeToString(digest[:12]), Filename: group.filename, State: StatePresent,
		RelativePath: group.primary.RelativePath, TargetPath: filepath.Join(c.modelRoot, filepath.FromSlash(group.primary.RelativePath)),
		Source: "local", LaunchUnavailableReason: group.problem,
	}
	for _, file := range group.files {
		entry.SizeBytes += file.SizeBytes
	}
	if len(group.files) > 1 || group.partCount > 0 {
		entry.Files = group.files
	}
	if parts := strings.Split(entry.RelativePath, "/"); len(parts) >= 5 && parts[0] == "huggingface" {
		entry.Repo = parts[1] + "/" + parts[2]
		if parts[1] == "_legacy" {
			entry.Repo = parts[2]
		}
		entry.Source = DownloadSourceHuggingFace
		if len(parts) >= 6 && hubCommit.MatchString(parts[4]) {
			entry.Revision = parts[4]
		}
	}
	if companionModelFile(group.filename) {
		return entry
	}
	switch strings.ToLower(path.Ext(entry.Filename)) {
	case ".gguf":
		entry.Runtime = "llamacpp"
		entry.Role = localModelRole(entry.RelativePath)
	case ".litertlm":
		entry.Runtime = "litert"
		entry.Role = localModelRole(entry.RelativePath)
		if entry.Role != "main" && entry.Role != "embedding" && entry.LaunchUnavailableReason == "" {
			entry.LaunchUnavailableReason = "LiteRT-LM does not support this runner role."
		}
	default:
		if entry.LaunchUnavailableReason == "" {
			entry.LaunchUnavailableReason = "No supported runtime can load this file format."
		}
	}
	return entry
}

func localModelRole(relative string) string {
	parts := strings.Split(relative, "/")
	var role string
	switch {
	case len(parts) >= 5 && parts[0] == "huggingface":
		role = parts[3]
	case len(parts) >= 3 && (strings.EqualFold(parts[0], "litert") || strings.EqualFold(parts[0], "llamacpp")):
		role = parts[1]
	case len(parts) >= 2:
		role = parts[0]
	}
	switch role = strings.ToLower(role); role {
	case "embedding", "reranking", "decision":
		return role
	default:
		return "main"
	}
}
