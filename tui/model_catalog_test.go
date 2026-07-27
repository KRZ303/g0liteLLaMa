package tui

import (
	"strings"
	"testing"

	"g0litellama/tui/apidata"
)

func TestSetupModelDownloadRequestHelpers(t *testing.T) {
	model := NewModel(ModelOptions{})
	model.models = []apidata.CatalogEntry{
		{ID: "gemma4-litert", Required: true, State: apidata.StateMissing},
		{ID: "qwen3-embedding-iq4-mungert", Required: true, State: apidata.StatePresent},
		{ID: "qwen3-reranker-q4km", Required: true, State: apidata.StateError},
		{ID: "extra", Required: false, State: apidata.StateMissing},
	}
	source := apidata.DownloadSource{Type: apidata.DownloadSourceNextcloud, PublicShareURL: "https://nextcloud.example/s/share-token"}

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

func requestIDs(requests []apidata.DownloadRequest) string {
	ids := make([]string, 0, len(requests))
	for _, request := range requests {
		ids = append(ids, request.ID)
	}
	return strings.Join(ids, ",")
}

func TestWrappedCatalogLineMatchesPanelRendering(t *testing.T) {
	entry := apidata.CatalogEntry{
		State:      apidata.StateMissing,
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
