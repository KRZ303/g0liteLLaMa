package server

import (
	"errors"
	"net/http"
	"strings"

	"g0litellama/internal/benchmark"
	"g0litellama/internal/control"
	"g0litellama/internal/store"
)

type benchmarkStartRequest struct {
	RunnerID string `json:"runnerId"`
	Role     string `json:"role"`
	benchmark.EmbeddingOptions
}

type benchmarkMutationResponse struct {
	ActionID store.ActionID      `json:"actionId"`
	TaskID   store.TaskID        `json:"taskId"`
	Revision store.StateRevision `json:"revision"`
}

type benchmarkReadResponse struct {
	Task   *store.Task       `json:"task,omitempty"`
	Result *benchmark.Result `json:"result,omitempty"`
}

func (s *Server) handleBenchmarks(w http.ResponseWriter, r *http.Request) {
	switch r.Method {
	case http.MethodPost:
		s.handleBenchmarkStart(w, r)
	case http.MethodGet:
		task, ok := s.latestBenchmarkTask()
		if !ok {
			WriteActionJSON(w, benchmarkReadResponse{})
			return
		}
		var result *benchmark.Result
		if s.benchmark != nil {
			if value, found := s.benchmark.Result(string(task.ID)); found {
				result = &value
			}
		}
		s.writeBenchmarkRead(w, string(task.ID), result)
	default:
		WriteActionAPIError(w, ErrActionMethodNotAllowed)
	}
}

func (s *Server) latestBenchmarkTask() (store.Task, bool) {
	if s.commandBus == nil {
		return store.Task{}, false
	}
	var latest store.Task
	for _, task := range s.commandBus.State().Tasks.Items {
		if task.Kind != store.TaskKindBenchmark {
			continue
		}
		if latest.ID == "" || (taskActiveStatus(task.Status) && !taskActiveStatus(latest.Status)) ||
			(taskActiveStatus(task.Status) == taskActiveStatus(latest.Status) && task.UpdatedAt.After(latest.UpdatedAt)) {
			latest = task
		}
	}
	return latest, latest.ID != ""
}

func taskActiveStatus(status store.TaskStatus) bool {
	return status == store.TaskPending || status == store.TaskRunning
}

func (s *Server) handleBenchmarkStart(w http.ResponseWriter, r *http.Request) {
	if s.operations == nil || s.benchmark == nil {
		WriteActionAPIError(w, actionAPIError(http.StatusServiceUnavailable, "benchmark service is not configured"))
		return
	}
	var request benchmarkStartRequest
	if !decodeRESTJSON(w, r, &request) {
		return
	}
	request.RunnerID, request.Role = strings.TrimSpace(request.RunnerID), strings.TrimSpace(request.Role)
	if request.RunnerID == "" {
		WriteActionAPIError(w, badActionRequest("runnerId is required"))
		return
	}
	if request.Role != "main" && request.Role != "embedding" && request.Role != "reranking" {
		WriteActionAPIError(w, badActionRequest("role must be main, embedding, or reranking"))
		return
	}
	id, err := generateID()
	if err != nil {
		WriteActionAPIError(w, actionAPIError(http.StatusInternalServerError, "generate action id"))
		return
	}
	op, err := s.operations.StartBenchmark(r.Context(), control.OperationRequest{ID: id, Source: store.SourceAPI}, request.RunnerID, request.Role, request.EmbeddingOptions)
	if err != nil {
		if errors.Is(err, benchmark.ErrEmbeddingOptions) {
			WriteActionAPIError(w, badActionRequest(err.Error()))
			return
		}
		if errors.Is(err, control.ErrBenchmarkActive) {
			WriteActionAPIError(w, &ActionAPIError{Status: http.StatusConflict, Message: err.Error(), Code: "benchmark_active"})
			return
		}
		if errors.Is(err, control.ErrRunnerNotFound) || errors.Is(err, control.ErrRunnerExternal) ||
			errors.Is(err, control.ErrRunnerIncompatible) || errors.Is(err, control.ErrRunnerStopped) ||
			errors.Is(err, control.ErrRunnerUnready) {
			writeRunnerResolutionError(w, err)
			return
		}
		WriteActionAPIError(w, operationActionAPIError(err))
		return
	}
	op.Start()
	go finishOperation(op)
	WriteActionJSONStatus(w, http.StatusAccepted, benchmarkMutationResponse{ActionID: op.ActionID, TaskID: op.TaskID, Revision: op.Revision})
}

func (s *Server) handleBenchmarkResult(w http.ResponseWriter, r *http.Request) {
	if !RequireActionMethod(w, r, http.MethodGet) {
		return
	}
	taskID := strings.TrimSpace(r.PathValue("id"))
	if taskID == "" {
		WriteActionAPIError(w, badActionRequest("benchmark task id is required"))
		return
	}
	var result *benchmark.Result
	if s.benchmark != nil {
		if value, ok := s.benchmark.Result(taskID); ok {
			result = &value
		}
	}
	if s.commandBus == nil {
		WriteActionAPIError(w, actionAPIError(http.StatusServiceUnavailable, "command bus not available"))
		return
	}
	if task, ok := s.commandBus.State().Tasks.Items[taskID]; !ok || task.Kind != store.TaskKindBenchmark {
		WriteActionAPIError(w, &ActionAPIError{Status: http.StatusNotFound, Message: "benchmark task not found", Code: ErrCodeNotFound})
		return
	}
	s.writeBenchmarkRead(w, taskID, result)
}

func (s *Server) writeBenchmarkRead(w http.ResponseWriter, taskID string, result *benchmark.Result) {
	response := benchmarkReadResponse{Result: result}
	if s.commandBus != nil {
		if task, ok := s.commandBus.State().Tasks.Items[taskID]; ok {
			task = publicTask(task)
			response.Task = &task
		}
	}
	WriteActionJSON(w, response)
}
