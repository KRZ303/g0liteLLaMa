//go:build webassets

package webassets

import (
	"bytes"
	"io/fs"
	"net/http"
	"net/http/httptest"
	"regexp"
	"strings"
	"testing"

	"g0litellama/internal/server"
)

func TestProductionBuildEmbedsHashedWebAssets(t *testing.T) {
	assets := Assets()
	index, err := fs.ReadFile(assets, "index.html")
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(index), "/assets/index-") {
		t.Fatalf("index does not reference hashed assets: %q", index)
	}
	entries, err := fs.ReadDir(assets, "assets")
	if err != nil {
		t.Fatal(err)
	}
	if len(entries) == 0 {
		t.Fatal("embedded asset directory is empty")
	}
}

func TestProductionAssetsServeThroughRealServer(t *testing.T) {
	assets := Assets()
	index, err := fs.ReadFile(assets, "index.html")
	if err != nil {
		t.Fatal(err)
	}
	match := regexp.MustCompile(`src="(/assets/index-[^"]+\.js)"`).FindSubmatch(index)
	if len(match) != 2 {
		t.Fatalf("index has no hashed script reference: %q", index)
	}
	assetPath := string(match[1])
	expectedAsset, err := fs.ReadFile(assets, strings.TrimPrefix(assetPath, "/"))
	if err != nil {
		t.Fatalf("read referenced asset: %v", err)
	}

	appServer := server.New(server.Options{ServeUI: true, UIAssets: assets})
	t.Cleanup(appServer.Close)
	handler := appServer.Handler()

	for _, route := range []string{"/", "/runners/history"} {
		recorder := httptest.NewRecorder()
		handler.ServeHTTP(recorder, httptest.NewRequest(http.MethodGet, route, nil))
		if recorder.Code != http.StatusOK || !bytes.Equal(recorder.Body.Bytes(), index) {
			t.Fatalf("SPA route %s = %d body=%q", route, recorder.Code, recorder.Body.String())
		}
	}

	recorder := httptest.NewRecorder()
	handler.ServeHTTP(recorder, httptest.NewRequest(http.MethodGet, assetPath, nil))
	if recorder.Code != http.StatusOK || !bytes.Equal(recorder.Body.Bytes(), expectedAsset) {
		t.Fatalf("hashed asset %s = %d bytes=%d", assetPath, recorder.Code, recorder.Body.Len())
	}
	if recorder.Header().Get("Cache-Control") != "public, max-age=31536000, immutable" {
		t.Fatalf("hashed asset cache = %q", recorder.Header().Get("Cache-Control"))
	}
}
