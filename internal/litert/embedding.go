package litert

import (
	"crypto/sha256"
	_ "embed"
	"encoding/hex"
	"os"
	"path/filepath"
	"strconv"
	"strings"
)

// EmbeddingServerScript preserves legacy single-graph EmbeddingGemma models.
// Native LiteRT-LM embeddings use a .litertlm bundle instead.
//
//go:embed embedding_server.py
var EmbeddingServerScript []byte

// EmbeddingServerScriptPath is the supervisor-owned script location for one
// runner under the runner runtime directory.
func EmbeddingServerScriptPath(runtimeDir string, runnerID string) string {
	if runtimeDir == "" {
		runtimeDir = filepath.Join(os.TempDir(), "g0litellama", "runners")
	}
	sum := sha256.Sum256([]byte(runnerID))
	return filepath.Join(runtimeDir, hex.EncodeToString(sum[:16]), "embedding_server.py")
}

// EmbeddingServerCommand is the only accepted managed LiteRT embedding argv.
// threads is optional; zero leaves the server default.
func EmbeddingServerCommand(python, script, host string, port int, model, tokenizer, modelID, backend string, threads int) []string {
	command := []string{
		python, script,
		"--host", host,
		"--port", strconv.Itoa(port),
		"--model", model,
		"--tokenizer", tokenizer,
		"--model-id", modelID,
		"--backend", backend,
	}
	if threads > 0 {
		command = append(command, "--threads", strconv.Itoa(threads))
	}
	return command
}

// IsNativeEmbeddingModel distinguishes LiteRT-LM bundles from legacy single-graph models.
func IsNativeEmbeddingModel(modelPath string) bool {
	return strings.EqualFold(filepath.Ext(modelPath), ".litertlm")
}
