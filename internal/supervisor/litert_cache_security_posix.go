//go:build !windows

package supervisor

import (
	"fmt"
	"os"
)

func createPrivateLiteRTCacheDirectory(path string) error {
	return os.Mkdir(path, 0o700)
}

func securePrivateLiteRTCacheDirectory(path string) error {
	return os.Chmod(path, 0o700)
}

func InspectLiteRTCacheSecurity(path string) (LiteRTCacheSecurityState, error) {
	info, err := os.Stat(path)
	if err != nil {
		return LiteRTCacheSecurityState{}, err
	}
	if !info.IsDir() || info.Mode().Perm() != 0o700 {
		return LiteRTCacheSecurityState{}, fmt.Errorf("cache directory mode = %s, want drwx------", info.Mode())
	}
	return LiteRTCacheSecurityState{DirectoryMode: fmt.Sprintf("%#o", info.Mode().Perm())}, nil
}
