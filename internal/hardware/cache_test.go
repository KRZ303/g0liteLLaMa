package hardware

import (
	"context"
	"errors"
	"testing"
)

func TestCacheRetriesCancelledScan(t *testing.T) {
	t.Parallel()

	initial, cancel := context.WithCancel(t.Context())
	defer cancel()
	scans := 0
	cache := NewCache(func(context.Context) (Inventory, error) {
		scans++
		if scans == 1 {
			cancel()
			return Inventory{}, nil
		}
		return Inventory{OS: "windows"}, nil
	})
	if _, err := cache.Inventory(initial); !errors.Is(err, context.Canceled) {
		t.Fatalf("cancelled scan error = %v", err)
	}
	for range 2 {
		want, err := cache.Inventory(t.Context())
		if err != nil || want.OS != "windows" {
			t.Fatalf("complete scan = %+v, %v", want, err)
		}
	}
	if scans != 2 {
		t.Fatalf("hardware scans = %d, want 2", scans)
	}
}
