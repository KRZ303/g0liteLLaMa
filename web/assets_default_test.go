//go:build !webassets

package webassets

import "testing"

func TestSourceBuildHasNoGeneratedWebAssets(t *testing.T) {
	if Assets() != nil {
		t.Fatal("source build unexpectedly registered generated web assets")
	}
}
