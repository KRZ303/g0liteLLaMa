package sqlite

import (
	"fmt"
	"os"
	"path/filepath"
)

// envOverride is checked first. If set, its value is used as the DB path
// directly. Tests and portable/debug runs set G0LITELLAMA_DB_PATH.
const envOverride = "G0LITELLAMA_DB_PATH"

// defaultDir returns the default application home.
func defaultDir() (string, error) {
	home, err := os.UserHomeDir()
	if err != nil {
		return "", fmt.Errorf("user home dir: %w", err)
	}
	return filepath.Join(home, ".g0liteLLaMa"), nil
}

// DBPath returns the database file path. It checks G0LITELLAMA_DB_PATH first,
// then falls back to the platform default. The parent directory is created if
// it does not exist.
func DBPath() (string, error) {
	return DBPathForRoot("")
}

// DBPathForRoot resolves persistence under the selected application home.
func DBPathForRoot(root string) (string, error) {
	if p := os.Getenv(envOverride); p != "" {
		dir := filepath.Dir(p)
		if err := os.MkdirAll(dir, 0755); err != nil {
			return "", fmt.Errorf("create db dir %s: %w", dir, err)
		}
		return p, nil
	}

	dir := filepath.Clean(root)
	if root == "" {
		var err error
		dir, err = defaultDir()
		if err != nil {
			return "", err
		}
	}
	if err := os.MkdirAll(dir, 0755); err != nil {
		return "", fmt.Errorf("create db dir %s: %w", dir, err)
	}
	return filepath.Join(dir, "g0litellama.db"), nil
}
