package tui

import (
	"path/filepath"
	"strings"

	"g0litellama/tui/shapes"

	tea "charm.land/bubbletea/v2"
)

type InstallPage struct {
	model Model
	view  string
	hits  []buttonHit
}

func (m Model) installPage() InstallPage {
	page := InstallPage{model: m, view: m.installView()}
	page.hits = m.installHits()
	return page
}

func (p *InstallPage) Layout(shapes.Rect)     {}
func (p InstallPage) Bounds() shapes.Rect     { return pageBounds(p.model) }
func (p InstallPage) View() string            { return p.view }
func (p InstallPage) Hits() []buttonHit       { return append([]buttonHit{}, p.hits...) }
func (p InstallPage) Hit(row, col int) string { return hitActionAt(p.hits, row, col) }
func (p *InstallPage) Update(msg tea.Msg) tea.Cmd {
	if key, ok := msg.(tea.KeyPressMsg); ok {
		_, cmd, _ := p.model.updateInstallKey(key)
		return cmd
	}
	if click, ok := msg.(tea.MouseClickMsg); ok {
		if hit, ok := pageButtonHitAt(p.hits, click.X, click.Y); ok {
			_, cmd, _ := p.model.handleButtonHit(hit)
			return cmd
		}
	}
	return nil
}

func (m Model) updateInstallKey(msg tea.KeyPressMsg) (Model, tea.Cmd, bool) {
	value := keyValue(msg)
	switch value {
	case "H":
		return m.saveInstallModel(m.modelHomePath()), nil, true
	case "O":
		return m.saveInstallModel(m.modelAppPath()), nil, true
	case "N":
		return m.saveInstallModel(m.modelAdjacentPath()), nil, true
	case "U":
		return m.openModelPathEdit(), nil, true
	}
	switch strings.ToLower(value) {
	case "h":
		return m.saveInstallHome(m.applicationHome.DefaultPath), nil, true
	case "o":
		return m.saveInstallHome(m.applicationHome.AppPath), nil, true
	case "n":
		return m.saveInstallHome(m.applicationHome.AdjacentPath), nil, true
	case "u":
		return m.openApplicationHomeEdit(), nil, true
	default:
		return m, nil, false
	}
}

func (m Model) openApplicationHomeEdit() Model {
	edit := m.newSetupEdit("applicationHome", "application home", m.applicationHome.Path, false)
	edit.value = m.applicationHome.Path
	m.setupWorkspace.setupEdit = edit
	return m
}

func (m Model) openModelPathEdit() Model {
	edit := m.newSetupEdit("modelPath", "model folder", m.applicationHome.ModelPath, false)
	edit.value = m.applicationHome.ModelPath
	m.setupWorkspace.setupEdit = edit
	return m
}

func (m Model) installPanelSpecs() []panelSpec {
	return []panelSpec{
		{"Application Home", m.installStorageLines(), "214"},
		{"Model Folder", m.installModelStorageLines(), "214"},
		{"Install Readiness", []string{m.setupRuntimeReadinessLine(), m.setupModelReadinessLine()}, "45"},
		{"Runtimes", m.setupRuntimeLines(), "82"},
		{"Models", m.setupModelLines(), "82"},
	}
}

func (m Model) installView() string {
	rendered := make([]string, 0, 5)
	for _, spec := range m.installPanelSpecs() {
		rendered = append(rendered, renderPanelSpec(spec, m.width))
	}
	return joinPanels(rendered...)
}

func (m Model) installPanelPlacements() []panelPlacement {
	placements := []panelPlacement{}
	row := 0
	for _, spec := range m.installPanelSpecs() {
		rendered := renderPanelSpec(spec, m.width)
		placements = append(placements, panelPlacement{spec: spec, row: row, col: 0, width: m.width})
		row += viewLineCount(rendered) + 1
	}
	return placements
}

func (m Model) installStorageLines() []string {
	home := m.applicationHome
	current := fallback(home.Path, "not configured")
	dbPath := filepath.Join(current, "g0litellama.db")
	litertPath := filepath.Join(current, "litert-runtimes")
	llamaPath := filepath.Join(current, "llama-runtimes")
	// When apiClient is configured, use server-provided host-config evidence.
	if m.apiClient != nil && m.apiHostConfig != nil {
		hcfg := m.apiHostConfig
		current = fallback(hcfg.ApplicationHome.Current, "not configured")
		dbPath = hcfg.Database.Path
		litertPath = hcfg.LiteRTRuntimes.Path
		llamaPath = hcfg.LlamaRuntimes.Path
	}
	lines := []string{
		"Current: " + current,
		"Source: " + fallback(home.Source, "default"),
		"Database: " + dbPath,
		"LiteRT: " + litertPath,
		"llama.cpp: " + llamaPath,
		setupActionButtonsLine(m, []actionButtonHitSpec{
			{label: "Home", action: "install-home", payload: home.DefaultPath, selected: sameCleanPath(current, home.DefaultPath)},
			{label: "App/repo", action: "install-app", payload: home.AppPath, selected: sameCleanPath(current, home.AppPath)},
			{label: "Next to repo", action: "install-next", payload: home.AdjacentPath, selected: sameCleanPath(current, home.AdjacentPath)},
			{label: "Custom", action: "install-custom"},
		}),
		"Keys: H Home, O App/repo, N Next to repo, U Custom.",
		"Changes apply after restart; existing files are never moved.",
	}
	if m.setupWorkspace.setupPendingHome != "" {
		lines = append(lines, "Next start: "+m.setupWorkspace.setupPendingHome)
	}
	if home.Source == "flag" || home.Source == "environment" {
		lines = append(lines, "Active "+home.Source+" override wins until removed.")
	}
	return lines
}

func (m Model) installModelStorageLines() []string {
	home := m.applicationHome
	current := fallback(home.ModelPath, filepath.Join(home.Path, "models"))
	source := fallback(home.ModelSource, "application home")
	// When apiClient is configured, use server-provided host-config evidence.
	if m.apiClient != nil && m.apiHostConfig != nil {
		hcfg := m.apiHostConfig
		current = fallback(hcfg.ModelFolder.Current, filepath.Join(home.Path, "models"))
		source = fallback(hcfg.ModelFolder.Source, "application home")
	}
	lines := []string{
		"Current: " + current,
		"Source: " + source,
		setupActionButtonsLine(m, []actionButtonHitSpec{
			{label: "Home", action: "install-model-home", payload: m.modelHomePath(), selected: sameCleanPath(current, m.modelHomePath())},
			{label: "App/repo", action: "install-model-app", payload: m.modelAppPath(), selected: sameCleanPath(current, m.modelAppPath())},
			{label: "Next to repo", action: "install-model-next", payload: m.modelAdjacentPath(), selected: sameCleanPath(current, m.modelAdjacentPath())},
			{label: "Custom", action: "install-model-custom"},
		}),
		"Keys: Shift+H Home, Shift+O App/repo, Shift+N Next to repo, Shift+U Custom.",
		"Changes apply after restart; existing model files are never moved.",
	}
	if m.setupWorkspace.setupPendingModel != "" {
		lines = append(lines, "Next start: "+m.setupWorkspace.setupPendingModel)
	}
	return lines
}

func (m Model) modelHomePath() string {
	return filepath.Join(m.applicationHome.DefaultPath, "models")
}

func (m Model) modelAppPath() string {
	return filepath.Join(m.applicationHome.AppPath, "models")
}

func (m Model) modelAdjacentPath() string {
	return filepath.Join(m.applicationHome.AdjacentPath, "models")
}

func sameCleanPath(a, b string) bool {
	return a != "" && b != "" && filepath.Clean(a) == filepath.Clean(b)
}

func (m Model) installHits() []buttonHit {
	hits := []buttonHit{}
	placements := m.installPanelPlacements()
	find := func(title string) (panelPlacement, bool) {
		for _, placement := range placements {
			if placement.spec.title == title {
				return placement, true
			}
		}
		return panelPlacement{}, false
	}
	if placement, ok := find("Application Home"); ok {
		hits = append(hits, m.actionButtonHits(m.contentScreenRow(placement.contentRow(5)), placement.contentCol(), " ",
			actionButtonHitSpec{label: "Home", action: "install-home", payload: m.applicationHome.DefaultPath},
			actionButtonHitSpec{label: "App/repo", action: "install-app", payload: m.applicationHome.AppPath},
			actionButtonHitSpec{label: "Next to repo", action: "install-next", payload: m.applicationHome.AdjacentPath},
			actionButtonHitSpec{label: "Custom", action: "install-custom"},
		)...)
	}
	if placement, ok := find("Model Folder"); ok {
		hits = append(hits, m.actionButtonHits(m.contentScreenRow(placement.contentRow(2)), placement.contentCol(), " ",
			actionButtonHitSpec{label: "Home", action: "install-model-home", payload: m.modelHomePath()},
			actionButtonHitSpec{label: "App/repo", action: "install-model-app", payload: m.modelAppPath()},
			actionButtonHitSpec{label: "Next to repo", action: "install-model-next", payload: m.modelAdjacentPath()},
			actionButtonHitSpec{label: "Custom", action: "install-model-custom"},
		)...)
	}
	if placement, ok := find("Runtimes"); ok {
		line := 1
		for _, candidate := range m.runtimeInstallCandidates {
			if specs := m.setupRuntimeButtonSpecs(candidate); len(specs) > 0 {
				hits = append(hits, m.actionButtonHits(m.contentScreenRow(placement.contentRow(line+1)), placement.contentCol(), " ", specs...)...)
				line++
			}
			line += 2
		}
	}
	if placement, ok := find("Models"); ok {
		sourceSpecs := []actionButtonHitSpec{
			{label: "Set Nextcloud", action: "setup-source-edit"},
			{label: "Clear Source", action: "setup-source-clear"},
			{label: "Defaults", action: "setup-model-defaults"},
			{label: "Required", action: "setup-model-required"},
		}
		hits = append(hits, m.actionButtonHits(m.contentScreenRow(placement.contentRow(1)), placement.contentCol(), " ", sourceSpecs...)...)
		line := 4
		for _, entry := range m.models {
			entryHeight := len(wrapRenderedText(modelCatalogLine(entry), panelBodyWidth(m.width)))
			if entryHeight < 1 {
				entryHeight = 1
			}
			if task, ok := m.taskByStatePath(modelDownloadStatePath(entry.ID)); ok && taskActive(task.Status) {
				if specs := m.setupModelButtonSpecs(entry); len(specs) > 0 {
					hits = append(hits, m.actionButtonHits(m.contentScreenRow(placement.contentRow(line+entryHeight+1)), placement.contentCol(), " ", specs...)...)
					line++
				}
				line += entryHeight + 1
				continue
			}
			if specs := m.setupModelButtonSpecs(entry); len(specs) > 0 {
				hits = append(hits, m.actionButtonHits(m.contentScreenRow(placement.contentRow(line+entryHeight)), placement.contentCol(), " ", specs...)...)
				line += entryHeight + 1
				continue
			}
			line += entryHeight
		}
	}
	return hits
}

func (m Model) saveInstallHome(path string) Model {
	if strings.TrimSpace(path) == "" {
		m.notice = "application home is empty"
		return m
	}
	// The write goes out as a tea.Cmd; the pending path is shown optimistically
	// and reverted by hostConfigSaveMsg if the core rejects it.
	if m.apiClient != nil {
		m.setupWorkspace.setupPendingHome = path
		m.notice = "application home saved; restart required"
		if m.applicationHome.Source == "flag" || m.applicationHome.Source == "environment" {
			m.notice = "future application home saved; remove override and restart"
		}
		(&m).queueCmd(m.hostConfigSaveCmd(hostConfigFieldHome, path))
		return m
	}
	m.notice = "save application home failed: api client is not configured"
	return m
}

func (m Model) saveInstallModel(path string) Model {
	if strings.TrimSpace(path) == "" {
		m.notice = "model folder is empty"
		return m
	}
	// The write goes out as a tea.Cmd; the pending path is shown optimistically
	// and reverted by hostConfigSaveMsg if the core rejects it.
	if m.apiClient != nil {
		m.setupWorkspace.setupPendingModel = path
		m.notice = "model folder saved; restart required"
		(&m).queueCmd(m.hostConfigSaveCmd(hostConfigFieldModel, path))
		return m
	}
	m.notice = "save model folder failed: api client is not configured"
	return m
}
