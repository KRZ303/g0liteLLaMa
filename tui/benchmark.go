package tui

import (
	"context"
	"fmt"
	"net/http"
	"time"

	tea "charm.land/bubbletea/v2"

	"g0litellama/tui/apidata"
	"g0litellama/tui/clientstate"
)

var syntheticBenchmarkName = apidata.BenchmarkDatasetName

type benchmarkWorkspace struct {
	role      string
	runnerIDs map[string]string
	taskID    string
	taskSeq   uint64
	report    apidata.BenchmarkReport
	err       string
}

type benchmarkResultMsg struct {
	report apidata.BenchmarkReport
	taskID string
	err    error
}

// benchmarkStartedMsg is emitted when the HTTP API accepts a benchmark start
// request. The TUI stores the taskID and begins polling for the result.
type benchmarkStartedMsg struct {
	taskID   string
	runnerID string
}

func (m Model) benchmarkRunners() []apidata.RunnerSnapshot {
	runners := make([]apidata.RunnerSnapshot, 0)
	for _, runner := range m.snapshot.Runners {
		if runner.Role == m.benchmarkWorkspace.role || (m.benchmarkWorkspace.role == "reranking" && runner.Role == "main") {
			runners = append(runners, runner)
		}
	}
	return runners
}

func (m Model) selectedBenchmarkRunner() (apidata.RunnerSnapshot, bool) {
	runners := m.benchmarkRunners()
	selected := m.benchmarkWorkspace.runnerIDs[m.benchmarkWorkspace.role]
	for _, runner := range runners {
		if runner.ID == selected {
			return runner, true
		}
	}
	if len(runners) == 0 {
		return apidata.RunnerSnapshot{}, false
	}
	return runners[0], true
}

func (m *Model) setBenchmarkRole(role string) {
	if role == "main" || role == "embedding" || role == "reranking" {
		m.benchmarkWorkspace.role = role
		m.benchmarkWorkspace.err = ""
	}
}

func (m *Model) cycleBenchmarkRunner(delta int) {
	runners := m.benchmarkRunners()
	if len(runners) == 0 {
		return
	}
	selected, _ := m.selectedBenchmarkRunner()
	index := 0
	for i := range runners {
		if runners[i].ID == selected.ID {
			index = i
			break
		}
	}
	index = (index + delta) % len(runners)
	if index < 0 {
		index += len(runners)
	}
	m.benchmarkWorkspace.runnerIDs[m.benchmarkWorkspace.role] = runners[index].ID
}

func (m Model) benchmarkBusy() bool {
	if m.benchmarkWorkspace.taskID == "" || m.mirror == nil {
		return false
	}
	state := m.mirror.State()
	for _, task := range state.Tasks {
		if task.ID == m.benchmarkWorkspace.taskID {
			return task.Status == clientstate.TaskPending || task.Status == clientstate.TaskRunning
		}
	}
	return false
}

func (m Model) benchmarkTask() (clientstate.Task, bool) {
	if m.benchmarkWorkspace.taskID == "" || m.mirror == nil {
		return clientstate.Task{}, false
	}
	state := m.mirror.State()
	for _, task := range state.Tasks {
		if task.ID == m.benchmarkWorkspace.taskID {
			return task, true
		}
	}
	return clientstate.Task{}, false
}

func (m Model) startBenchmark() (Model, tea.Cmd) {
	if m.benchmarkBusy() {
		return m, nil
	}
	runner, ok := m.selectedBenchmarkRunner()
	if !ok {
		m.benchmarkWorkspace.err = "no runner for " + m.benchmarkWorkspace.role
		return m, nil
	}
	return m.startBenchmarkHTTP(runner)
}

// startBenchmarkHTTP starts a benchmark through the HTTP API and returns a
// benchmarkStartedMsg so the TUI can track its completion via the mirror.
func (m Model) startBenchmarkHTTP(runner apidata.RunnerSnapshot) (Model, tea.Cmd) {
	role := m.benchmarkWorkspace.role
	return m, func() tea.Msg {
		ctx := context.Background()
		body := map[string]string{
			"runnerId": runner.ID,
			"role":     role,
		}
		var resp struct {
			TaskID   string `json:"taskId"`
			ActionID string `json:"actionId"`
		}
		_, err := m.apiClient.RequestJSON(ctx, http.MethodPost, "/g0litellama/v1/benchmarks", body, &resp)
		if err != nil {
			return benchmarkResultMsg{taskID: "", err: err}
		}
		return benchmarkStartedMsg{
			taskID:   resp.TaskID,
			runnerID: runner.ID,
		}
	}
}

// pollBenchmarkHTTP fetches the benchmark result from the API and returns
// a benchmarkResultMsg. It polls until the task completes or fails.
func (m Model) pollBenchmarkHTTP(taskID string) tea.Cmd {
	return func() tea.Msg {
		ctx := context.Background()
		deadline := time.Now().Add(5 * time.Minute)
		for {
			var readResp struct {
				Task *struct {
					ID     string `json:"id"`
					Status string `json:"status"`
				} `json:"task,omitempty"`
				Result *apidata.BenchmarkReport `json:"result,omitempty"`
			}
			path := fmt.Sprintf("/g0litellama/v1/benchmarks/%s", taskID)
			_, err := m.apiClient.RequestJSON(ctx, http.MethodGet, path, nil, &readResp)
			if err != nil {
				return benchmarkResultMsg{taskID: taskID, err: err}
			}
			if readResp.Task != nil {
				switch readResp.Task.Status {
				case "completed":
					report := apidata.BenchmarkReport{}
					if readResp.Result != nil {
						report = *readResp.Result
					}
					return benchmarkResultMsg{taskID: taskID, report: report}
				case "failed":
					return benchmarkResultMsg{taskID: taskID, err: fmt.Errorf("benchmark failed")}
				case "cancelled":
					return benchmarkResultMsg{taskID: taskID, err: fmt.Errorf("benchmark cancelled")}
				}
			}
			select {
			case <-ctx.Done():
				return benchmarkResultMsg{taskID: taskID, err: ctx.Err()}
			case <-time.After(2 * time.Second):
			}
			if time.Now().After(deadline) {
				return benchmarkResultMsg{taskID: taskID, err: fmt.Errorf("benchmark timed out")}
			}
		}
	}
}

func (m Model) cancelBenchmark() Model {
	if !m.benchmarkBusy() {
		return m
	}
	ctx := context.Background()
	path := fmt.Sprintf("/g0litellama/v1/tasks/%s/cancel", m.benchmarkWorkspace.taskID)
	body := map[string]string{"message": "benchmark cancellation requested"}
	if _, err := m.apiClient.RequestBytes(ctx, http.MethodPost, path, body); err != nil {
		m.benchmarkWorkspace.err = err.Error()
	}
	return m
}
