package server

import (
	"net/http"
	"slices"
	"strings"

	"g0litellama/internal/catalog"
	"g0litellama/internal/store"
)

func (s *Server) handleModelSuggestionDismiss(w http.ResponseWriter, r *http.Request) {
	if !RequireActionMethod(w, r, http.MethodPost) {
		return
	}
	var request store.ModelSuggestionDismissPayload
	if !decodeRESTJSON(w, r, &request) {
		return
	}
	if strings.TrimSpace(request.ID) == "" {
		WriteActionAPIError(w, badActionRequest("model id is required"))
		return
	}
	if s.modelCatalog == nil || s.commandBus == nil {
		WriteActionAPIError(w, actionAPIError(http.StatusServiceUnavailable, "model suggestions are not configured"))
		return
	}
	if !s.modelCatalog.HasSuggestion(request.ID) {
		WriteActionAPIError(w, actionAPIError(http.StatusNotFound, "model suggestion not found"))
		return
	}
	if !slices.Contains(s.commandBus.DismissedModelSuggestions(), request.ID) {
		_, err := s.commandBus.Dispatch(r.Context(), store.ActionEnvelope{
			Type:    store.ActionTypeModelSuggestionDismiss,
			Source:  store.SourceAPI,
			Payload: store.MustPayload(request),
		})
		if err != nil {
			WriteActionAPIError(w, actionAPIError(http.StatusInternalServerError, "save dismissed model suggestion"))
			return
		}
	}
	w.WriteHeader(http.StatusNoContent)
}

func hideDismissedSuggestions(inventory catalog.ModelInventory, dismissed []string) catalog.ModelInventory {
	if len(dismissed) == 0 {
		return inventory
	}
	inventory.Suggestions = slices.DeleteFunc(inventory.Suggestions, func(entry catalog.Entry) bool {
		return slices.Contains(dismissed, entry.ID)
	})
	inventory.DefaultSetupModelIDs = slices.DeleteFunc(inventory.DefaultSetupModelIDs, func(id string) bool {
		return slices.Contains(dismissed, id)
	})
	inventory.Models = hideDismissedMissingModels(inventory.Models, dismissed)
	return inventory
}

func hideDismissedMissingModels(models []catalog.Entry, dismissed []string) []catalog.Entry {
	if len(dismissed) == 0 {
		return models
	}
	return slices.DeleteFunc(models, func(entry catalog.Entry) bool {
		return entry.State != catalog.StatePresent && slices.Contains(dismissed, entry.ID)
	})
}
