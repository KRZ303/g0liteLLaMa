package store

import (
	"testing"

	"g0litellama/internal/catalog"
)

func TestCloneAppStateOwnsModelMetadata(t *testing.T) {
	state := AppState{Models: ModelsState{Models: []catalog.Entry{{
		ID:              "embeddinggemma2-gguf",
		InputModalities: []string{"text", "image"},
		Companions:      []catalog.Companion{{TargetPath: "/models/projector.gguf"}},
	}}}}
	cloned := CloneAppState(state)
	cloned.Models.Models[0].InputModalities[0] = "changed"
	cloned.Models.Models[0].Companions[0].TargetPath = "/changed"
	if state.Models.Models[0].InputModalities[0] != "text" || state.Models.Models[0].Companions[0].TargetPath != "/models/projector.gguf" {
		t.Fatal("cloned model metadata shares mutable storage")
	}
}
