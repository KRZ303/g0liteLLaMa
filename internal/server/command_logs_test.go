package server

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"g0litellama/internal/platform"
)

func TestHelperCommandStreamsRedactedOutputBeforeExit(t *testing.T) {
	const token = "fixture-hub-token"
	const index = "private=https://fixture-index-user:fixture%2Bpassword@example.invalid/simple"
	const password = "fixture-local-password"
	const explicitToken = "literal-token-value"
	const bearerToken = "literal-bearer-value"
	t.Setenv("HF_TOKEN", token)
	logs := NewLogBroadcaster(ActivityLogCapacity)
	ctx := platform.WithCommandLogs(t.Context(), logs.CommandWriter)
	ctx = platform.WithCommandLogSource(ctx, "probe:cpu")
	ctx = platform.WithCommandLogSource(ctx, "runtime:fixture")
	cmd := logCommandFixture(ctx, "wait", token, "--hf-token", explicitToken, "--header=Authorization: Bearer "+bearerToken)
	cmd.Env = append(cmd.Environ(), "UV_INDEX="+index, "G0LITELLAMA_FIXTURE_PASSWORD="+password, "HTTPS_PROXY=https://cpu:fixture-proxy-password@example.invalid")
	input, gate := io.Pipe()
	defer gate.Close()
	cmd.Stdin = input
	_, live, unsubscribe := logs.Subscribe()
	defer unsubscribe()
	type result struct {
		output []byte
		err    error
	}
	done := make(chan result, 1)
	go func() {
		output, err := platform.CombinedOutput(ctx, cmd)
		done <- result{output, err}
	}()
	awaitLog := func(stream string) LogEntry {
		t.Helper()
		select {
		case entry := <-live:
			if entry.Stream != stream || entry.Source != "probe:cpu" {
				t.Fatalf("log = %#v, want probe:cpu %s", entry, stream)
			}
			return entry
		case <-time.After(10 * time.Second):
			t.Fatalf("no %s log before the subprocess exited", stream)
			return LogEntry{}
		}
	}
	command := awaitLog("command")
	stdout := awaitLog("stdout")
	if !strings.Contains(command.Line, "wait [redacted] --hf-token [REDACTED] --header=Authorization: Bearer [REDACTED]") {
		t.Fatalf("command was not redacted: %q", command.Line)
	}
	if stdout.Line != "stdout [redacted] private=https://[redacted]@example.invalid/simple [redacted] [redacted] [redacted]" {
		t.Fatalf("stdout was not redacted: %q", stdout.Line)
	}
	if err := gate.Close(); err != nil {
		t.Fatal(err)
	}
	if stderr := awaitLog("stderr"); stderr.Line != "stderr [redacted]" {
		t.Fatalf("unterminated stderr line was not redacted: %q", stderr.Line)
	}
	if exit := awaitLog("exit"); !strings.HasPrefix(exit.Line, "exit code 7 (") || !strings.HasSuffix(exit.Line, ")") {
		t.Fatalf("exit = %q", exit.Line)
	}
	completed := <-done
	if completed.err == nil {
		t.Fatal("helper exited successfully, want status 7")
	}
	for _, raw := range []string{"stdout " + token + " " + index + " fixture+password " + explicitToken + " " + bearerToken + "\r\n", "stderr " + password} {
		if !strings.Contains(string(completed.output), raw) {
			t.Fatalf("helper capture lost bytes: %q", completed.output)
		}
	}
}

func TestSystemHelperPublishesOutputOnlyAfterFailure(t *testing.T) {
	for _, mode := range []string{"success", "failure", "missing"} {
		t.Run(mode, func(t *testing.T) {
			logs := NewLogBroadcaster(ActivityLogCapacity)
			ctx := platform.WithCommandLogs(t.Context(), logs.CommandWriter)
			cmd := logCommandFixture(ctx, mode)
			if mode == "missing" {
				cmd = platform.CommandContext(ctx, filepath.Join(t.TempDir(), "missing"))
			}
			output, err := platform.CombinedOutput(ctx, cmd)
			if (err == nil) != (mode == "success") {
				t.Fatalf("helper error = %v", err)
			}
			if mode != "missing" && !strings.Contains(string(output), "fixture stdout\n") {
				t.Fatalf("helper capture = %q", output)
			}
			entries := logs.Snapshot()
			wantStreams := "command,exit"
			if mode == "failure" {
				wantStreams = "command,stdout,stderr,exit"
			}
			var streams []string
			for _, entry := range entries {
				if entry.Source != "system" {
					t.Fatalf("log source = %q, want system", entry.Source)
				}
				streams = append(streams, entry.Stream)
			}
			if got := strings.Join(streams, ","); got != wantStreams {
				t.Fatalf("streams = %q, want %q", got, wantStreams)
			}
			if mode == "missing" && !strings.HasPrefix(entries[len(entries)-1].Line, "failed to start (") {
				t.Fatalf("missing command result = %q", entries[len(entries)-1].Line)
			}
		})
	}
}

func TestActivityLogsKeepNewestBurstInReplayAndLiveSubscription(t *testing.T) {
	logs := NewLogBroadcaster(ActivityLogCapacity)
	_, live, unsubscribe := logs.Subscribe()
	defer unsubscribe()
	for range ActivityLogCapacity + 3 {
		logs.Publish("runtime:fixture", "stdout", "output")
	}
	exit := logs.Publish("runtime:fixture", "exit", "exit code 0 (2ms)")
	replay, _, unsubscribeReplay := logs.Subscribe()
	defer unsubscribeReplay()
	if len(replay) != 2_000 || len(live) != 2_000 {
		t.Fatalf("replay len = %d, live len = %d, want %d each", len(replay), len(live), ActivityLogCapacity)
	}
	if replay[0].Seq != 5 || replay[len(replay)-1] != exit {
		t.Fatalf("first seq = %d, last seq = %d", replay[0].Seq, replay[len(replay)-1].Seq)
	}
	for _, want := range replay {
		if got := <-live; got != want {
			t.Fatalf("live entry = %#v, want %#v", got, want)
		}
	}
}

func TestLogsOmitOversizedLinesAndKeepTheNextLine(t *testing.T) {
	logs := NewLogBroadcaster(8)
	writer := logs.Writer("runtime:fixture", "stdout", nil)
	chunk := strings.Repeat("\x01", maxLogLineBytes)
	_, _ = io.WriteString(writer, chunk)
	_, _ = io.WriteString(writer, chunk)
	_, _ = io.WriteString(writer, "\nnext line\n"+chunk+"\n")
	entries := logs.Snapshot()
	if len(entries) != 3 || entries[0].Line != omittedLogLine || entries[1].Line != "next line" || entries[2].Line != chunk {
		t.Fatalf("log line bounds were not preserved, got %d entries", len(entries))
	}
	wire, err := json.Marshal(entries[2])
	if err != nil || len(wire) >= 1<<20 {
		t.Fatalf("escaped line produced %d bytes, error %v", len(wire), err)
	}
}

func logCommandFixture(ctx context.Context, mode string, args ...string) *exec.Cmd {
	return platform.CommandContext(ctx, os.Args[0], append([]string{"-test.run=^TestLogCommandFixture$", "--", "command-log-fixture", mode}, args...)...)
}

func TestLogCommandFixture(t *testing.T) {
	if len(os.Args) < 5 || os.Args[3] != "command-log-fixture" {
		return
	}
	switch os.Args[4] {
	case "wait":
		_, bearer, _ := strings.Cut(os.Args[8], "Bearer ")
		fmt.Fprintf(os.Stdout, "stdout %s %s fixture+password %s %s\r\n", os.Getenv("HF_TOKEN"), os.Getenv("UV_INDEX"), os.Args[7], bearer)
		fmt.Fprint(os.Stderr, "stderr "+os.Getenv("G0LITELLAMA_FIXTURE_PASSWORD"))
		_, _ = io.Copy(io.Discard, os.Stdin)
	case "success", "failure":
		fmt.Fprintln(os.Stdout, "fixture stdout")
		fmt.Fprint(os.Stderr, "fixture stderr")
	}
	if os.Args[4] == "success" {
		os.Exit(0)
	}
	os.Exit(7)
}
