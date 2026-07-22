package tui

import (
	"strings"
	"testing"

	"g0litellama/internal/catalog"
)

func TestSetupModelDownloadRequestHelpers(t *testing.T) {
	model := NewModel(ModelOptions{})
	model.models = []catalog.Entry{
		{ID: "gemma4-litert", Required: true, State: catalog.StateMissing},
		{ID: "qwen3-embedding-iq4-mungert", Required: true, State: catalog.StatePresent},
		{ID: "qwen3-reranker-q4km", Required: true, State: catalog.StateError},
		{ID: "extra", Required: false, State: catalog.StateMissing},
	}
	source := catalog.DownloadSource{Type: catalog.DownloadSourceNextcloud, PublicShareURL: "https://nextcloud.example/s/share-token"}

	one := model.modelDownloadRequest("gemma4-litert", source)
	if one.ID != "gemma4-litert" || one.Source.PublicShareURL != source.PublicShareURL {
		t.Fatalf("one request = %#v", one)
	}
	if got := requestIDs(model.modelDownloadRequests([]string{"gemma4-litert", "qwen3-reranker-q4km"}, source)); got != "gemma4-litert,qwen3-reranker-q4km" {
		t.Fatalf("selected request ids = %q", got)
	}
	if got := requestIDs(model.missingRequiredModelDownloadRequests(source)); got != "gemma4-litert,qwen3-reranker-q4km" {
		t.Fatalf("missing request ids = %q", got)
	}
	if got := requestIDs(model.defaultSetupModelDownloadRequests(source)); got != "gemma4-litert,qwen3-embedding-iq4-mungert,qwen3-reranker-q4km" {
		t.Fatalf("default request ids = %q", got)
	}
}

func requestIDs(requests []catalog.DownloadRequest) string {
	ids := make([]string, 0, len(requests))
	for _, request := range requests {
		ids = append(ids, request.ID)
	}
	return strings.Join(ids, ",")
}

func TestWrappedCatalogLineMatchesPanelRendering(t *testing.T) {
	entry := catalog.Entry{
		State:      catalog.StateMissing,
		Runtime:    "llamacpp",
		Role:       "main",
		ID:         "gemma4-gguf",
		TargetPath: `C:\Users\EXAMPL~1\AppData\Local\Temp\TestSetupScrolledHitsMatchVisibleRows2473424310\001\llamacpp\main\gemma-4-E2B-it-qat-UD-Q4_K_XL.gguf`,
	}
	line := modelCatalogLine(entry)
	width := 100
	got := len(wrapRenderedText(line, panelBodyWidth(width)))
	rendered := renderPanelSpec(panelSpec{title: "Models", lines: []string{line}, color: "82"}, width)
	want := viewLineCount(rendered) - 3 // border, title, border
	if got != want {
		t.Fatalf("wrapped catalog height = %d, rendered panel height = %d:\n%s", got, want, rendered)
	}
}
