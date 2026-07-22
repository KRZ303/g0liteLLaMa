package tui

import (
	"fmt"
	"strings"
	"time"

	tea "charm.land/bubbletea/v2"

	"g0litellama/internal/tui/shapes"
)

type BenchmarkPage struct {
	model Model
	view  string
	hits  []buttonHit
}

func (m Model) benchmarkPage() BenchmarkPage {
	page := BenchmarkPage{model: m, view: m.benchmarkView()}
	page.hits = page.buildHits()
	return page
}

func (p *BenchmarkPage) Layout(shapes.Rect) {}
func (p BenchmarkPage) Bounds() shapes.Rect { return pageBounds(p.model) }
func (p BenchmarkPage) View() string        { return p.view }
func (p BenchmarkPage) Hits() []buttonHit   { return append([]buttonHit{}, p.hits...) }
func (p BenchmarkPage) Hit(row, col int) string {
	return hitActionAt(p.hits, row, col)
}
func (p *BenchmarkPage) Update(msg tea.Msg) tea.Cmd {
	if key, ok := msg.(tea.KeyPressMsg); ok {
		_, cmd, _ := p.model.updateBenchmarkKey(key)
		return cmd
	}
	return nil
}

func (m Model) benchmarkView() string {
	target := panelSpec{"Benchmark target", m.benchmarkTargetLines(), "45"}
	dataset := panelSpec{"Dataset", []string{
		syntheticBenchmarkName,
		fmt.Sprintf("%d documents | %d queries | one relevant document per query", len(syntheticBenchmarkDocuments), len(syntheticBenchmarkQueries)),
		"Embedding prompts: task: search result | query: ...",
		"Document prompts: title: none | text: ...",
		"Metrics: Hit@1, Recall@3, MRR, nDCG@10, throughput, p50, p95",
	}, "205"}
	results := panelSpec{"Results", m.benchmarkResultLines(), "82"}
	queryRanks := panelSpec{"Per-query ranks", m.benchmarkCaseLines(), "214"}
	return m.panelGrid(target, dataset, results, queryRanks)
}

func (m Model) benchmarkTargetLines() []string {
	roleButtons, _ := ButtonGroup{Buttons: []Button{
		{Label: "Main", Action: "benchmark-role", Payload: "main", State: actionButtonState{Selected: m.benchmarkWorkspace.role == "main"}},
		{Label: "Embedding", Action: "benchmark-role", Payload: "embedding", State: actionButtonState{Selected: m.benchmarkWorkspace.role == "embedding"}},
		{Label: "Reranking", Action: "benchmark-role", Payload: "reranking", State: actionButtonState{Selected: m.benchmarkWorkspace.role == "reranking"}},
	}, Palette: m.palette(), Gap: " "}.View()
	runner, ok := m.selectedBenchmarkRunner()
	runnerLabel := "none"
	if ok {
		runnerLabel = fmt.Sprintf("%s | %s | %s | %s", runner.ID, fallback(runner.ModelID, "model unset"), runner.Runtime, fallback(runner.State, "unknown"))
	}
	actions, _ := ButtonGroup{Buttons: []Button{
		{Label: "Prev", Action: "benchmark-prev", State: actionButtonState{Disabled: len(m.benchmarkRunners()) < 2}},
		{Label: "Next", Action: "benchmark-next", State: actionButtonState{Disabled: len(m.benchmarkRunners()) < 2}},
		{Label: "Run synthetic", Action: "benchmark-run", State: actionButtonState{Disabled: !ok || m.benchmarkWorkspace.busy}},
	}, Palette: m.palette(), Gap: " "}.View()
	status := "idle"
	if m.benchmarkWorkspace.busy {
		status = "running"
	}
	return []string{roleButtons, "Runner: " + runnerLabel, actions, "Status: " + status, "Keys: m/e/r role | p/n runner | Enter run"}
}

func (m Model) benchmarkResultLines() []string {
	if m.benchmarkWorkspace.err != "" {
		return []string{"Error: " + m.benchmarkWorkspace.err}
	}
	report := m.benchmarkWorkspace.report
	if report.RunnerID == "" {
		return []string{"Run the selected runner against the complete built-in dataset."}
	}
	unit := "docs/s"
	if report.Role == "embedding" {
		unit = "texts/s"
	}
	return []string{
		fmt.Sprintf("Runner: %s (%s)", report.RunnerID, report.Role),
		fmt.Sprintf("Total: %s | Throughput: %.2f %s", shortBenchmarkDuration(report.Duration), report.Throughput, unit),
		fmt.Sprintf("Latency: p50 %s | p95 %s", shortBenchmarkDuration(report.P50), shortBenchmarkDuration(report.P95)),
		fmt.Sprintf("Hit@1: %.3f | Recall@3: %.3f", report.Hit1, report.Recall3),
		fmt.Sprintf("MRR: %.3f | nDCG@10: %.3f", report.MRR, report.NDCG10),
	}
}

func (m Model) benchmarkCaseLines() []string {
	if len(m.benchmarkWorkspace.report.Cases) == 0 {
		return []string{"Per-query ranks appear after a run; rank 1 is best."}
	}
	lines := make([]string, 0, len(m.benchmarkWorkspace.report.Cases))
	for index, result := range m.benchmarkWorkspace.report.Cases {
		rank := "miss"
		if result.Rank > 0 {
			rank = fmt.Sprintf("#%d", result.Rank)
		}
		lines = append(lines, fmt.Sprintf("%02d %-5s %s", index+1, rank, result.Query))
	}
	return lines
}

func shortBenchmarkDuration(value time.Duration) string {
	if value < time.Second {
		return value.Round(time.Millisecond).String()
	}
	return value.Round(10 * time.Millisecond).String()
}

func (p BenchmarkPage) buildHits() []buttonHit {
	panels := []panelSpec{
		{"Benchmark target", p.model.benchmarkTargetLines(), "45"},
		{"Dataset", []string{"placeholder"}, "205"},
		{"Results", []string{"placeholder"}, "82"},
		{"Per-query ranks", []string{"placeholder"}, "214"},
	}
	placements := p.model.panelGridPlacements(panels...)
	if len(placements) == 0 {
		return nil
	}
	target := placements[0]
	hits := []buttonHit{}
	roleButtons := []Button{
		{Label: "Main", Action: "benchmark-role", Payload: "main"},
		{Label: "Embedding", Action: "benchmark-role", Payload: "embedding"},
		{Label: "Reranking", Action: "benchmark-role", Payload: "reranking"},
	}
	_, rolePlacements := ButtonGroup{Buttons: roleButtons, Palette: p.model.palette(), Row: p.model.contentScreenRow(target.contentRow(0)), Col: target.contentCol(), Gap: " "}.View()
	for _, placement := range rolePlacements {
		hits = append(hits, placement.Hit())
	}
	_, ok := p.model.selectedBenchmarkRunner()
	actions := []Button{
		{Label: "Prev", Action: "benchmark-prev", State: actionButtonState{Disabled: len(p.model.benchmarkRunners()) < 2}},
		{Label: "Next", Action: "benchmark-next", State: actionButtonState{Disabled: len(p.model.benchmarkRunners()) < 2}},
		{Label: "Run synthetic", Action: "benchmark-run", State: actionButtonState{Disabled: !ok || p.model.benchmarkWorkspace.busy}},
	}
	_, actionPlacements := ButtonGroup{Buttons: actions, Palette: p.model.palette(), Row: p.model.contentScreenRow(target.contentRow(2)), Col: target.contentCol(), Gap: " "}.View()
	for _, placement := range actionPlacements {
		if !placement.Button.State.Disabled {
			hits = append(hits, placement.Hit())
		}
	}
	return hits
}

func (m Model) updateBenchmarkKey(msg tea.KeyPressMsg) (Model, tea.Cmd, bool) {
	if m.activeTabID() != string(WorkspaceBenchmark) {
		return m, nil, false
	}
	switch strings.ToLower(keyValue(msg)) {
	case "m":
		m.setBenchmarkRole("main")
	case "e":
		m.setBenchmarkRole("embedding")
	case "r":
		m.setBenchmarkRole("reranking")
	case "p", "[":
		m.cycleBenchmarkRunner(-1)
	case "n", "]":
		m.cycleBenchmarkRunner(1)
	default:
		if msg.Key().Code == tea.KeyEnter {
			m, cmd := m.startBenchmark()
			return m, cmd, true
		}
		return m, nil, false
	}
	return m, nil, true
}
