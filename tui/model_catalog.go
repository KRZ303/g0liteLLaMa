package tui

import (
	"fmt"
	"strings"

	"g0litellama/tui/apidata"
)

func (m Model) nextDownloadEntry() (apidata.CatalogEntry, bool) {
	for _, entry := range m.models {
		if !entry.Required {
			continue
		}
		switch entry.State {
		case apidata.StateMissing, apidata.StateError:
			return entry, true
		}
	}
	return apidata.CatalogEntry{}, false
}

func (m Model) modelDownloadRequest(id string, source apidata.DownloadSource) apidata.DownloadRequest {
	return apidata.DownloadRequest{ID: id, Source: source}
}

func (m Model) modelDownloadRequests(ids []string, source apidata.DownloadSource) []apidata.DownloadRequest {
	requests := make([]apidata.DownloadRequest, 0, len(ids))
	for _, id := range ids {
		if id = strings.TrimSpace(id); id != "" {
			requests = append(requests, m.modelDownloadRequest(id, source))
		}
	}
	return requests
}

func (m Model) missingRequiredModelDownloadRequests(source apidata.DownloadSource) []apidata.DownloadRequest {
	ids := make([]string, 0, len(m.models))
	for _, entry := range m.models {
		if entry.Required && (entry.State == apidata.StateMissing || entry.State == apidata.StateError) {
			ids = append(ids, entry.ID)
		}
	}
	return m.modelDownloadRequests(ids, source)
}

func (m Model) defaultSetupModelDownloadRequests(source apidata.DownloadSource) []apidata.DownloadRequest {
	return m.modelDownloadRequests(apidata.DefaultSetupModelIDs(), source)
}

func catalogRunnerSpec(entry apidata.CatalogEntry, preset runnerPreset) apidata.RunnerSpec {
	return apidata.RunnerSpec{
		ID:         preset.id,
		Runtime:    entry.Runtime,
		Role:       preset.role,
		Backend:    fallback(preset.backend, "cpu"),
		Executable: preset.exe,
		ModelPath:  entry.TargetPath,
		ModelID:    preset.modelID,
		Host:       "127.0.0.1",
		Port:       preset.port,
		Launch:     true,
	}
}

func modelCatalogLine(entry apidata.CatalogEntry) string {
	return fmt.Sprintf(
		"%s %s  %s/%s  %s  %s",
		modelStateGlyph(entry.State),
		statusBadge(string(entry.State)),
		fallback(entry.Runtime, "runtime"),
		fallback(entry.Role, "role"),
		entry.ID,
		modelProgress(entry),
	)
}

func modelCatalogCardHeader(entry apidata.CatalogEntry) string {
	return fmt.Sprintf(
		"%s %-11s %-18s %s",
		modelStateGlyph(entry.State),
		string(entry.State),
		fallback(entry.Runtime, "runtime")+"/"+fallback(entry.Role, "role"),
		entry.ID,
	)
}

func modelMissingGlyph(missing int) string {
	if missing == 0 {
		return "●"
	}
	return "!"
}

func modelStateGlyph(state apidata.CatalogState) string {
	switch state {
	case apidata.StatePresent:
		return "●"
	case apidata.StateDownloading:
		return "◉"
	case apidata.StateError:
		return "!"
	default:
		return "○"
	}
}

func modelProgress(entry apidata.CatalogEntry) string {
	if entry.SizeBytes <= 0 {
		return fallback(entry.TargetPath, "no target path")
	}
	if entry.BytesDownloaded < 1024 && entry.SizeBytes < 1024 {
		return fmt.Sprintf("%d/%d B", entry.BytesDownloaded, entry.SizeBytes)
	}
	return fmt.Sprintf(
		"%s/%s",
		formatBytes(entry.BytesDownloaded),
		formatBytes(entry.SizeBytes),
	)
}

func formatBytes(value int64) string {
	if value < 1024 {
		return fmt.Sprintf("%d B", value)
	}
	if value < 1024*1024 {
		return fmt.Sprintf("%.1f KiB", float64(value)/1024)
	}
	return fmt.Sprintf("%.1f MiB", float64(value)/(1024*1024))
}
