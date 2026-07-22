package tui

import (
	"fmt"
	"strings"

	"g0litellama/internal/catalog"
	"g0litellama/internal/control"
)

func (m Model) nextDownloadEntry() (catalog.Entry, bool) {
	for _, entry := range m.models {
		if !entry.Required {
			continue
		}
		switch entry.State {
		case catalog.StateMissing, catalog.StateError:
			return entry, true
		}
	}
	return catalog.Entry{}, false
}

func (m Model) modelDownloadRequest(id string, source catalog.DownloadSource) catalog.DownloadRequest {
	return catalog.DownloadRequest{ID: id, Source: source}
}

func (m Model) modelDownloadRequests(ids []string, source catalog.DownloadSource) []catalog.DownloadRequest {
	requests := make([]catalog.DownloadRequest, 0, len(ids))
	for _, id := range ids {
		if id = strings.TrimSpace(id); id != "" {
			requests = append(requests, m.modelDownloadRequest(id, source))
		}
	}
	return requests
}

func (m Model) missingRequiredModelDownloadRequests(source catalog.DownloadSource) []catalog.DownloadRequest {
	ids := make([]string, 0, len(m.models))
	for _, entry := range m.models {
		if entry.Required && (entry.State == catalog.StateMissing || entry.State == catalog.StateError) {
			ids = append(ids, entry.ID)
		}
	}
	return m.modelDownloadRequests(ids, source)
}

func (m Model) defaultSetupModelDownloadRequests(source catalog.DownloadSource) []catalog.DownloadRequest {
	return m.modelDownloadRequests(catalog.DefaultSetupModelIDs(), source)
}

func catalogRunnerSpec(entry catalog.Entry, preset runnerPreset) control.RunnerSpec {
	return control.RunnerSpec{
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

func modelCatalogLine(entry catalog.Entry) string {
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

func modelCatalogCardHeader(entry catalog.Entry) string {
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

func modelStateGlyph(state catalog.State) string {
	switch state {
	case catalog.StatePresent:
		return "●"
	case catalog.StateDownloading:
		return "◉"
	case catalog.StateError:
		return "!"
	default:
		return "○"
	}
}

func modelProgress(entry catalog.Entry) string {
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
