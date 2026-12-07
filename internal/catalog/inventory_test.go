package catalog

import (
	"os"
	"path/filepath"
	"slices"
	"testing"
)

func TestInventoryDiscoversModelsWithoutCatalogEntries(t *testing.T) {
	root := t.TempDir()
	models := NewDefault(root, WithEntrySHA256("gemma4-litert", testSHA256("model")))
	if got := models.Inventory(); len(got.Inventory) != 0 || got.ModelFolder != root || len(got.Suggestions) != 12 {
		t.Fatalf("empty inventory = %+v", got)
	}
	const standalone = "My Model.LITERTLM"
	const unknown = "nested/unknown.model"
	const embedding = "huggingface/example/repo/embedding/Model.GGUF"
	const pinned = "litert/main/gemma-4-E2B-it.litertlm"
	const matchingFilename = "copied/gemma-4-E2B-it.litertlm"
	for _, relative := range []string{standalone, unknown, embedding, pinned, matchingFilename, "download.part", "model.incomplete", ".git/objects/file", "nested/.cache/huggingface/data", ".g0litellama-hf-partial-wip/new.gguf"} {
		writeInventoryFile(t, root, relative)
	}
	snapshot := models.Inventory()
	if len(snapshot.Inventory) != 5 {
		t.Fatalf("inventory = %+v", snapshot.Inventory)
	}
	local := inventoryEntry(t, snapshot.Inventory, standalone)
	if local.Runtime != "litert" || local.Role != "main" || local.State != StatePresent || local.Managed || local.LaunchUnavailableReason != "" {
		t.Fatalf("loose LiteRT model = %+v", local)
	}
	if entry := inventoryEntry(t, snapshot.Inventory, unknown); entry.LaunchUnavailableReason == "" {
		t.Fatalf("unsupported model = %+v", entry)
	}
	if entry := inventoryEntry(t, snapshot.Inventory, embedding); entry.Runtime != "llamacpp" || entry.Role != "embedding" || entry.Repo != "example/repo" {
		t.Fatalf("downloaded embedding model = %+v", entry)
	}
	if entry := inventoryEntry(t, snapshot.Inventory, pinned); entry.ID != "gemma4-litert" || entry.Verification != VerificationVerified || entry.Managed {
		t.Fatalf("built-in entry = %+v", entry)
	}
	if len(snapshot.Models) != len(snapshot.Suggestions)+3 {
		t.Fatalf("compatible model count = %d, suggestions = %d", len(snapshot.Models), len(snapshot.Suggestions))
	}
	copy := inventoryEntry(t, snapshot.Inventory, matchingFilename)
	if copy.Managed || copy.ID == "gemma4-litert" {
		t.Fatalf("copy acquired managed identity: %+v", copy)
	}
	if _, err := models.PreflightDownload(copy.ID); err == nil {
		t.Fatal("an inventory-only model accepted a built-in download")
	}
	if _, err := models.Delete(t.Context(), copy.ID); err == nil {
		t.Fatal("an inventory-only model accepted built-in deletion")
	}
	if entry := inventoryEntry(t, NewDefault(root).Inventory().Inventory, standalone); entry.ID != local.ID {
		t.Fatalf("model ID after re-opening = %q, want %q", entry.ID, local.ID)
	}
	if err := os.Remove(filepath.Join(root, standalone)); err != nil {
		t.Fatal(err)
	}
	if slices.ContainsFunc(models.Entries(), func(entry Entry) bool { return entry.ID == local.ID }) {
		t.Fatal("removed model is still launchable")
	}
}

func TestInventoryGroupsShardsAndCompanionFiles(t *testing.T) {
	root := t.TempDir()
	models := NewDefault(root)
	const first = "nested/model-00001-of-00002.gguf"
	const second = "nested/model-00002-of-00002.gguf"
	for _, relative := range []string{second, "nested/mmproj-model.gguf", "nested/tokenizer.json", "nested/README.md", "other/model-00001-of-00002.safetensors", "other/model-00002-of-00002.safetensors"} {
		writeInventoryFile(t, root, relative)
	}
	snapshot := models.Inventory()
	incomplete := inventoryEntry(t, snapshot.Inventory, second)
	if incomplete.LaunchUnavailableReason != "Model shards are missing." || len(incomplete.Files) != 4 || len(snapshot.Inventory) != 2 {
		t.Fatalf("incomplete inventory = %+v", snapshot.Inventory)
	}
	writeInventoryFile(t, root, first)
	snapshot = models.Inventory()
	complete := inventoryEntry(t, snapshot.Inventory, first)
	if complete.ID != incomplete.ID || complete.Filename != "model.gguf" || len(complete.Files) != 5 || complete.Runtime != "llamacpp" || complete.LaunchUnavailableReason != "" {
		t.Fatalf("complete model = %+v", complete)
	}
	if !slices.ContainsFunc(snapshot.Models, func(entry Entry) bool { return entry.ID == complete.ID }) {
		t.Fatal("complete GGUF is missing from launch inventory")
	}
	other := inventoryEntry(t, snapshot.Inventory, "other/model-00001-of-00002.safetensors")
	if len(other.Files) != 2 || other.LaunchUnavailableReason == "" {
		t.Fatalf("unsupported shard group = %+v", other)
	}
}

func TestInventoryReportsAnUnavailableModelFolder(t *testing.T) {
	parent := t.TempDir()
	root := filepath.Join(parent, "file")
	writeInventoryFile(t, parent, "file")
	snapshot := NewDefault(root).Inventory()
	if snapshot.InventoryError == "" || len(snapshot.Inventory) != 0 || len(snapshot.Suggestions) != 12 {
		t.Fatalf("unavailable inventory = %+v", snapshot)
	}
}

func writeInventoryFile(t *testing.T, root, relative string) {
	t.Helper()
	name := filepath.Join(root, filepath.FromSlash(relative))
	if err := os.MkdirAll(filepath.Dir(name), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(name, []byte("model"), 0o600); err != nil {
		t.Fatal(err)
	}
}

func inventoryEntry(t *testing.T, entries []Entry, relative string) Entry {
	t.Helper()
	for _, entry := range entries {
		if entry.RelativePath == relative {
			return entry
		}
	}
	t.Fatalf("inventory path %q missing from %+v", relative, entries)
	return Entry{}
}
