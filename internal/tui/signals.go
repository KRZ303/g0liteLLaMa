package tui

import (
	"fmt"
	"g0litellama/internal/backendreadiness"
	"g0litellama/internal/control"
	"sort"
	"strconv"
	"strings"

	"charm.land/lipgloss/v2"
)

func (m Model) logSignalLines() []string {
	sourceCount, streamCount := m.logSourceAndStreamCounts()
	latest := "none"
	if len(m.logEntries) > 0 {
		entry := m.logEntries[len(m.logEntries)-1]
		latest = fmt.Sprintf("#%d %s/%s", entry.Seq, entry.Source, entry.Stream)
	}

	return []string{
		formatSignalLine(
			"Entries",
			logSignalGlyph(len(m.logEntries)),
			fmt.Sprintf("%d cached", len(m.logEntries)),
			"latest: "+m.latestLogSource(),
		),
		formatSignalLine(
			"Sources",
			logSignalGlyph(sourceCount),
			fmt.Sprintf("%d sources", sourceCount),
			"LogBroadcaster.Snapshot",
		),
		formatSignalLine(
			"Streams",
			logSignalGlyph(streamCount),
			fmt.Sprintf("%d channels", streamCount),
			"logs.subscribe parity",
		),
		fmt.Sprintf("%-11s %s", "Latest", latest),
		"Legend      ● active  ◐ empty  ! attention",
	}
}

func (m Model) logSourceAndStreamCounts() (int, int) {
	sources := map[string]struct{}{}
	streams := map[string]struct{}{}
	for _, entry := range m.logEntries {
		sources[entry.Source] = struct{}{}
		streams[entry.Source+"/"+entry.Stream] = struct{}{}
	}
	return len(sources), len(streams)
}

type logSourceStat struct {
	source string
	stream string
	count  int
	latest uint64
}

func (m Model) logSourceActivityLines() []string {
	if len(m.logEntries) == 0 {
		return []string{"No logs yet."}
	}

	stats := map[string]logSourceStat{}
	for _, entry := range m.logEntries {
		key := entry.Source + "\x00" + entry.Stream
		stat := stats[key]
		stat.source = entry.Source
		stat.stream = entry.Stream
		stat.count++
		stat.latest = entry.Seq
		stats[key] = stat
	}

	keys := make([]string, 0, len(stats))
	for key := range stats {
		keys = append(keys, key)
	}
	sort.Strings(keys)

	lines := make([]string, 0, len(keys))
	for _, key := range keys {
		stat := stats[key]
		lines = append(lines, fmt.Sprintf(
			"%s %s %s %d entries latest #%d",
			logSignalGlyph(stat.count),
			stat.source,
			stat.stream,
			stat.count,
			stat.latest,
		))
	}
	lines = append(lines, "", "WebSocket logs.subscribe -> LogBroadcaster.Subscribe")
	return lines
}

func (m Model) recentLogEventLines(limit int) []string {
	if len(m.logEntries) == 0 {
		return []string{"No logs yet."}
	}
	start := len(m.logEntries) - 16
	if start < 0 {
		start = 0
	}
	if limit > 0 {
		start = len(m.logEntries) - limit
		if start < 0 {
			start = 0
		}
	}
	lines := make([]string, 0, len(m.logEntries[start:]))
	for _, entry := range m.logEntries[start:] {
		lines = append(lines, formatLogEntry(entry))
	}
	lines = append(lines, "", "WebSocket logs.subscribe -> LogBroadcaster.Subscribe")
	return lines
}

func statusBadge(state string) string {
	state = fallback(state, "unknown")
	color := win98MutedText
	switch strings.ToLower(state) {
	case "running", "available", "ready":
		color = win98Running
	case "starting", "created":
		color = win98Warning
	case "external":
		color = win98ActiveTitle
	case "stopped", "exited":
		color = win98MutedText
	case "unavailable", "error", "missing":
		color = win98Error
	}
	return coloredStatus(state, color)
}

func coloredStatus(state string, color string) string {
	return lipgloss.NewStyle().
		Bold(true).
		Foreground(lipgloss.Color(color)).
		Render(state)
}

func runnerStateGlyph(state string) string {
	switch strings.ToLower(state) {
	case "running", "available", "ready":
		return "●"
	case "starting":
		return "◉"
	case "created":
		return "◐"
	case "external":
		return "◆"
	case "unavailable", "error", "missing":
		return "!"
	default:
		return "○"
	}
}

func statusMeter(active int, total int) string {
	if total <= 0 {
		return "[----------] 0/0 running"
	}

	width := 10
	filled := active * width / total
	if active > 0 && filled == 0 {
		filled = 1
	}
	if filled > width {
		filled = width
	}
	return fmt.Sprintf(
		"[%s%s] %d/%d running",
		strings.Repeat("#", filled),
		strings.Repeat("-", width-filled),
		active,
		total,
	)
}

func formatSignalLine(label string, glyph string, state string, detail string) string {
	return fmt.Sprintf("%-11s %s %-11s %s", label, glyph, state, detail)
}

func runtimeSignalGlyph(state string) string {
	switch strings.ToLower(state) {
	case "running", "available", "ready":
		return "●"
	case "unavailable", "error", "missing":
		return "!"
	default:
		return "◐"
	}
}

func runtimeSignalMeter(state string) string {
	switch strings.ToLower(state) {
	case "running", "available", "ready":
		return "[##########] serving"
	case "starting":
		return "[######----] starting"
	case "unavailable", "error", "missing":
		return "[##--------] needs attention"
	default:
		return "[#####-----] waiting"
	}
}

func runnerSignalGlyph(active int, total int) string {
	if active > 0 {
		return "●"
	}
	if total > 0 {
		return "◐"
	}
	return "!"
}

func routeSignalGlyph(routes int) string {
	if routes > 0 {
		return "●"
	}
	return "!"
}

func routeSignalMeter(routes int, runners int) string {
	total := runners
	if total < routes {
		total = routes
	}
	if total <= 0 {
		return "[----------] 0/0 routed"
	}

	filled := routes * 10 / total
	if routes > 0 && filled == 0 {
		filled = 1
	}
	if filled > 10 {
		filled = 10
	}
	return fmt.Sprintf(
		"[%s%s] %d/%d routed",
		strings.Repeat("#", filled),
		strings.Repeat("-", 10-filled),
		routes,
		total,
	)
}

func modelSignalGlyph(present int, required int) string {
	if required > 0 && present == required {
		return "●"
	}
	if present > 0 {
		return "◐"
	}
	return "!"
}

func modelSignalMeter(present int, required int) string {
	if required <= 0 {
		return "[----------] no required models"
	}

	filled := present * 10 / required
	if present > 0 && filled == 0 {
		filled = 1
	}
	if filled > 10 {
		filled = 10
	}
	return fmt.Sprintf(
		"[%s%s] required ready",
		strings.Repeat("#", filled),
		strings.Repeat("-", 10-filled),
	)
}

func logSignalGlyph(count int) string {
	if count > 0 {
		return "●"
	}
	return "◐"
}

func readinessSignalGlyph(report backendreadiness.Report) string {
	ready, total := readinessReadyCount(report)
	if total == 0 {
		return "◐"
	}
	if ready == total {
		return "●"
	}
	if ready > 0 {
		return "◐"
	}
	return "!"
}

func readinessSignalState(report backendreadiness.Report) string {
	ready, total := readinessReadyCount(report)
	if total == 0 {
		return "unknown"
	}
	if len(report.DoctorMessages) > 0 {
		return fmt.Sprintf("%d/%d ready, %d doctor", ready, total, len(report.DoctorMessages))
	}
	return fmt.Sprintf("%d/%d ready", ready, total)
}

func readinessSignalMeter(report backendreadiness.Report) string {
	ready, total := readinessReadyCount(report)
	if total == 0 {
		return "[----------] no readiness"
	}
	filled := ready * 10 / total
	if ready > 0 && filled == 0 {
		filled = 1
	}
	return fmt.Sprintf("[%s%s] backends", strings.Repeat("#", filled), strings.Repeat("-", 10-filled))
}

func readinessReadyCount(report backendreadiness.Report) (int, int) {
	ready := 0
	for _, record := range report.Backends {
		if record.State == backendreadiness.StateAvailable || record.State == backendreadiness.StateLikely {
			ready++
		}
	}
	return ready, len(report.Backends)
}

func runnerRouteGlyph(runner control.RunnerSnapshot) string {
	if strings.TrimSpace(runner.Upstream) == "" {
		return "!"
	}
	if runnerRoleRoute(runner.Role) == "/v1/*" {
		return "◐"
	}
	return "●"
}

func runnerProcessGlyph(runner control.RunnerSnapshot) string {
	if runner.PID > 0 {
		return "●"
	}
	if runner.Launch {
		return "◐"
	}
	return "!"
}

func runnerProcessState(runner control.RunnerSnapshot) string {
	if runner.PID > 0 {
		return "pid " + strconv.Itoa(runner.PID)
	}
	if runner.Launch {
		return "not running"
	}
	return "external"
}

func runnerModelGlyph(runner control.RunnerSnapshot) string {
	if strings.TrimSpace(runner.ModelID) != "" && strings.TrimSpace(runner.ModelPath) != "" {
		return "●"
	}
	if strings.TrimSpace(runner.ModelID) != "" || strings.TrimSpace(runner.ModelPath) != "" {
		return "◐"
	}
	return "!"
}

func runnerCapabilitiesGlyph(runner control.RunnerSnapshot) string {
	if len(runner.Capabilities) > 0 {
		return "●"
	}
	return "◐"
}

func runnerLogsGlyph(runner control.RunnerSnapshot, cached int) string {
	if runner.LogSequence > 0 || cached > 0 {
		return "●"
	}
	return "◐"
}

func runnerNextAction(runner control.RunnerSnapshot) string {
	switch strings.ToLower(runner.State) {
	case "running":
		return "use x/r for process control or edit b/p/h/i/m/e/u/f/C/l/v/t/o"
	case "starting":
		return "wait for health, then inspect logs if it stalls"
	case "created", "stopped", "exited":
		return "press s to start or edit b/p/h/i/m/e/u/f/C/l/v/t/o"
	case "unavailable", "error", "missing":
		return "inspect Last error, model path, executable, and logs"
	default:
		return "review settings, route, and logs"
	}
}

func runnerHealthMeter(runner control.RunnerSnapshot) string {
	switch strings.ToLower(runner.State) {
	case "running":
		return "[##########] serving"
	case "starting":
		return "[######----] starting"
	case "created":
		return "[#####-----] ready to start"
	case "external":
		return "[#####-----] external upstream"
	case "unavailable", "error":
		return "[##--------] needs attention"
	default:
		return "[---.......] idle"
	}
}

func runnerLaunchMode(runner control.RunnerSnapshot) string {
	if !runner.Launch {
		return "external upstream"
	}
	return "managed by g0liteLLaMa"
}

func runnerSpecLaunchMode(spec control.RunnerSpec) string {
	if !spec.Launch {
		return "external upstream"
	}
	return "managed by g0liteLLaMa"
}

func runnerCommandLine(command []string) string {
	if len(command) == 0 {
		return ""
	}
	parts := make([]string, 0, len(command))
	for _, arg := range command {
		if strings.TrimSpace(arg) == "" {
			continue
		}
		parts = append(parts, shellQuoteArg(arg))
	}
	return strings.Join(parts, " ")
}

func runnerRoleRoute(role string) string {
	switch strings.ToLower(role) {
	case "main":
		return "/v1/chat/completions"
	case "embedding":
		return "/v1/embeddings"
	case "reranking":
		return "/v1/rerank"
	default:
		return "/v1/*"
	}
}

func endpointPath(upstream string, path string) string {
	if strings.TrimSpace(upstream) == "" || upstream == "unavailable" {
		return "unavailable"
	}
	return strings.TrimRight(upstream, "/") + path
}

func formatLogEntry(entry control.LogEntry) string {
	return fmt.Sprintf(
		"#%d %s %s %s",
		entry.Seq,
		entry.Source,
		entry.Stream,
		entry.Line,
	)
}

func capabilitiesLine(capabilities map[string]string) string {
	if len(capabilities) == 0 {
		return "none advertised"
	}

	keys := make([]string, 0, len(capabilities))
	for key := range capabilities {
		keys = append(keys, key)
	}
	sort.Strings(keys)

	parts := make([]string, 0, len(keys))
	for _, key := range keys {
		parts = append(parts, key+"="+capabilities[key])
	}
	return strings.Join(parts, ", ")
}
