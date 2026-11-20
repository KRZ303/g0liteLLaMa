package platform

import (
	"bytes"
	"context"
	"fmt"
	"io"
	"os"
	"os/exec"
	"sort"
	"strings"
	"sync"
	"time"

	"g0litellama/internal/redact"
)

type commandLogKey int

const (
	commandLogWriterKey commandLogKey = iota
	commandLogSourceKey
)

type commandLogWriter func(source, stream string, secrets []string) io.Writer

// WithCommandLogs links captured helper commands to this core's log writer.
func WithCommandLogs(ctx context.Context, writer func(source, stream string, secrets []string) io.Writer) context.Context {
	return context.WithValue(ctx, commandLogWriterKey, commandLogWriter(writer))
}

// WithCommandLogSource groups commands under the outermost operation.
func WithCommandLogSource(ctx context.Context, source string) context.Context {
	if ctx.Value(commandLogSourceKey) != nil {
		return ctx
	}
	return context.WithValue(ctx, commandLogSourceKey, source)
}

// CombinedOutput captures both streams and publishes the helper's activity.
func CombinedOutput(ctx context.Context, cmd *exec.Cmd) ([]byte, error) {
	if cmd.Stdout != nil || cmd.Stderr != nil {
		return cmd.CombinedOutput()
	}
	var output bytes.Buffer
	cmd.Stdout = &output
	cmd.Stderr = &output
	err := RunCapturedCommand(ctx, cmd)
	return output.Bytes(), err
}

// RunCapturedCommand keeps the caller's raw capture separate from published logs.
func RunCapturedCommand(ctx context.Context, cmd *exec.Cmd) error {
	writer, _ := ctx.Value(commandLogWriterKey).(commandLogWriter)
	if writer == nil {
		return cmd.Run()
	}
	source, _ := ctx.Value(commandLogSourceKey).(string)
	if source == "" {
		source = "system"
	}
	program := redact.CommandURL(cmd.Path)
	secrets := append(redact.EnvironmentSecrets(cmd.Environ()), os.Getenv("HF_TOKEN"), os.Getenv("HUGGING_FACE_HUB_TOKEN"))
	if program != cmd.Path {
		secrets = append(secrets, cmd.Path)
	}
	var args []string
	if len(cmd.Args) > 1 {
		var explicitSecrets []string
		args, explicitSecrets = redact.CommandArgs(cmd.Args[1:])
		secrets = append(secrets, explicitSecrets...)
	}
	sort.Slice(secrets, func(i, j int) bool { return len(secrets[i]) > len(secrets[j]) })
	logRecord := func(stream, text string) {
		line := strings.NewReplacer("\n", `\n`, "\r", `\r`).Replace(redact.Secrets(text, secrets...))
		_, _ = io.WriteString(writer(source, stream, nil), line+"\n")
	}
	stdout := writer(source, "stdout", secrets)
	stderr := writer(source, "stderr", secrets)
	stdoutLog, stderrLog := stdout, stderr
	var failedStdout, failedStderr bytes.Buffer
	if source == "system" {
		stdoutLog, stderrLog = &failedStdout, &failedStderr
	}
	var captureMu sync.Mutex
	cmd.Stdout = commandStream{&captureMu, cmd.Stdout, stdoutLog}
	cmd.Stderr = commandStream{&captureMu, cmd.Stderr, stderrLog}

	logRecord("command", strings.Join(append([]string{program}, args...), " "))
	start := time.Now()
	err := cmd.Run()
	duration := time.Since(start).Round(time.Millisecond)
	if source == "system" && err != nil {
		_, _ = failedStdout.WriteTo(stdout)
		_, _ = failedStderr.WriteTo(stderr)
	}
	for _, stream := range []io.Writer{stdout, stderr} {
		if flusher, ok := stream.(interface{ Flush() }); ok {
			flusher.Flush()
		}
	}
	if cmd.ProcessState == nil {
		logRecord("exit", fmt.Sprintf("failed to start (%s): %v", duration, err))
	} else {
		code := cmd.ProcessState.ExitCode()
		result := fmt.Sprintf("exit code %d (%s)", code, duration)
		if code == 0 && err != nil {
			result += ": " + err.Error()
		}
		logRecord("exit", result)
	}
	return err
}

type commandStream struct {
	mu      *sync.Mutex
	capture io.Writer
	log     io.Writer
}

func (s commandStream) Write(p []byte) (int, error) {
	if s.capture != nil {
		// exec.Cmd serializes shared stdout and stderr captures. Keep that guarantee.
		s.mu.Lock()
		n, err := s.capture.Write(p)
		s.mu.Unlock()
		if err != nil {
			return n, err
		}
		if n != len(p) {
			return n, io.ErrShortWrite
		}
	}
	_, _ = s.log.Write(p)
	return len(p), nil
}
