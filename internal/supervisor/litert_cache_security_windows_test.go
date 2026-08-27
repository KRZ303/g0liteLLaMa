//go:build windows

package supervisor

import (
	"os"
	"path/filepath"
	"testing"
)

func TestEnsureLiteRTCacheDirAppliesOwnerOnlyWindowsACL(t *testing.T) {
	for _, existing := range []bool{false, true} {
		name := "created"
		if existing {
			name = "existing"
		}
		t.Run(name, func(t *testing.T) {
			cachePath := filepath.Join(t.TempDir(), "cache")
			if existing {
				if err := os.Mkdir(cachePath, 0o755); err != nil {
					t.Fatal(err)
				}
			}
			if err := ensureLiteRTCacheDir(cachePath); err != nil {
				t.Fatal(err)
			}
			_, currentSID, err := privateLiteRTCacheSecurityDescriptor()
			if err != nil {
				t.Fatal(err)
			}
			if err := validatePrivateLiteRTCacheDirectory(cachePath, currentSID); err != nil {
				t.Fatal(err)
			}
			state, err := InspectLiteRTCacheSecurity(cachePath)
			if err != nil {
				t.Fatal(err)
			}
			if !state.OwnerOnlyProtectedACL || state.DirectoryMode != "" {
				t.Fatalf("Windows cache security state = %#v", state)
			}
		})
	}
}
