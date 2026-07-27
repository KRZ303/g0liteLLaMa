package main

import (
	"bufio"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"os/exec"
	"strconv"
	"strings"
	"sync/atomic"
	"time"
)

const (
	capability = "desktop-fixture-capability"
	session    = "desktop-fixture-session"
)

func main() {
	if len(os.Args) > 1 {
		switch os.Args[1] {
		case "--fixture-child":
			logEvent("tree-child")
			for {
				time.Sleep(time.Hour)
			}
		case "--hold-port":
			holdPort()
			return
		}
	}

	mode := os.Getenv("G0LITELLAMA_DESKTOP_FIXTURE_MODE")
	if mode == "" {
		mode = "healthy"
	}
	logEvent("start mode=" + mode)
	switch mode {
	case "early-exit":
		logEvent("early-exit")
		os.Exit(7)
	case "invalid-readiness":
		logEvent("invalid-readiness")
		_ = json.NewEncoder(os.Stdout).Encode(map[string]any{
			"protocolVersion": 99,
			"pid":             os.Getpid(),
			"baseURL":         "http://127.0.0.1:1",
			"capability":      capability,
		})
		waitForControl(true)
		return
	case "chatty-timeout":
		for i := 0; ; i++ {
			fmt.Fprintf(os.Stderr, "desktop fixture still starting %d\n", i)
			time.Sleep(25 * time.Millisecond)
		}
	case "healthy", "long-stream", "chat-hide-show", "stubborn-tree", "port-collision":
		serve(mode)
	default:
		fatalf("unknown fixture mode %q", mode)
	}
}

func serve(mode string) {
	address := "127.0.0.1:0"
	if port := os.Getenv("G0LITELLAMA_DESKTOP_FIXTURE_PORT"); port != "" {
		address = net.JoinHostPort("127.0.0.1", port)
	}
	listener, err := net.Listen("tcp", address)
	if err != nil {
		logEvent("bind-error")
		os.Exit(8)
	}
	defer listener.Close()

	if mode == "stubborn-tree" {
		child := exec.Command(os.Args[0], "--fixture-child")
		child.Env = os.Environ()
		if err := child.Start(); err != nil {
			fatalf("start tree child: %v", err)
		}
		logEvent("tree-pid=" + strconv.Itoa(child.Process.Pid))
	}

	server := &http.Server{Handler: handler(mode), ReadHeaderTimeout: 2 * time.Second}
	done := make(chan error, 1)
	go func() { done <- server.Serve(listener) }()
	baseURL := "http://" + listener.Addr().String()
	if err := json.NewEncoder(os.Stdout).Encode(map[string]any{
		"protocolVersion": 1,
		"pid":             os.Getpid(),
		"baseURL":         baseURL,
		"capability":      capability,
	}); err != nil {
		fatalf("write readiness: %v", err)
	}
	logEvent("ready url=" + baseURL)

	if waitForControl(mode == "stubborn-tree") == "ignored" {
		select {}
	}
	ctx, cancel := context.WithTimeout(context.Background(), time.Second)
	defer cancel()
	_ = server.Shutdown(ctx)
	select {
	case <-done:
	case <-ctx.Done():
	}
	logEvent("stopped")
}

func handler(mode string) http.Handler {
	mux := http.NewServeMux()
	var windowState atomic.Int32
	mux.HandleFunc("POST /g0litellama/v1/desktop/session", func(w http.ResponseWriter, r *http.Request) {
		var request struct {
			Capability string `json:"capability"`
		}
		if json.NewDecoder(http.MaxBytesReader(w, r.Body, 4096)).Decode(&request) != nil || request.Capability != capability {
			http.Error(w, "invalid capability", http.StatusForbidden)
			return
		}
		http.SetCookie(w, &http.Cookie{Name: "g0litellama_session", Value: session, Path: "/", HttpOnly: true, SameSite: http.SameSiteStrictMode})
		w.WriteHeader(http.StatusNoContent)
		logEvent("session")
	})
	mux.HandleFunc("GET /g0litellama/v1/health", func(w http.ResponseWriter, r *http.Request) {
		cookie, err := r.Cookie("g0litellama_session")
		if err != nil || cookie.Value != session {
			http.Error(w, "unauthorized", http.StatusUnauthorized)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"ok":true}`))
		logEvent("health")
	})
	mux.HandleFunc("GET /", func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		if mode == "chat-hide-show" {
			_, _ = fmt.Fprint(w, `<!doctype html><title>g0liteLLaMa Chat lifecycle fixture</title><main><p id="user">You: Keep streaming while hidden.</p><p id="assistant" aria-live="polite"></p><p id="status">streaming</p></main><script src="/fixture/chat.js"></script>`)
			return
		}
		if mode == "long-stream" {
			_, _ = fmt.Fprint(w, `<!doctype html><title>g0liteLLaMa stream fixture</title><main id="status">streaming</main><script>fetch('/fixture/stream').then(r=>r.text()).then(body=>fetch('/fixture/complete',{method:'POST',body})).then(()=>document.getElementById('status').textContent='complete')</script>`)
			return
		}
		_, _ = fmt.Fprint(w, `<!doctype html><title>g0liteLLaMa fixture</title><main>desktop fixture ready</main>`)
	})
	mux.HandleFunc("GET /fixture/chat.js", func(w http.ResponseWriter, r *http.Request) {
		if mode != "chat-hide-show" {
			http.NotFound(w, r)
			return
		}
		w.Header().Set("Content-Type", "text/javascript; charset=utf-8")
		_, _ = fmt.Fprint(w, chatLifecycleScript)
	})
	mux.HandleFunc("POST /g0litellama/v1/runners/fixture-main/chat/completions", func(w http.ResponseWriter, r *http.Request) {
		if mode != "chat-hide-show" {
			http.NotFound(w, r)
			return
		}
		var request struct {
			Model    string `json:"model"`
			Messages []struct {
				Role    string `json:"role"`
				Content string `json:"content"`
			} `json:"messages"`
			Stream bool `json:"stream"`
		}
		if json.NewDecoder(http.MaxBytesReader(w, r.Body, 4096)).Decode(&request) != nil ||
			request.Model != "fixture-main" || !request.Stream || len(request.Messages) != 1 ||
			request.Messages[0].Role != "user" || request.Messages[0].Content != "Keep streaming while hidden." {
			http.Error(w, "invalid chat request", http.StatusBadRequest)
			return
		}
		logEvent("chat-request")
		w.Header().Set("Content-Type", "text/event-stream")
		w.Header().Set("Cache-Control", "no-cache")
		flusher, ok := w.(http.Flusher)
		if !ok {
			http.Error(w, "streaming unsupported", http.StatusInternalServerError)
			return
		}
		for index, content := range []string{"The ", "selected ", "runner ", "finished."} {
			if index == 1 && !waitForWindowState(r.Context(), &windowState, 1, 5*time.Second) {
				logEvent("chat-error=window was not hidden before the remaining stream")
				return
			}
			encoded, _ := json.Marshal(map[string]any{"choices": []any{map[string]any{"delta": map[string]string{"content": content}}}})
			_, _ = fmt.Fprintf(w, "data: %s\n\n", encoded)
			flusher.Flush()
			if index == 0 {
				logEvent("chat-first-delta-served")
			} else if index == 1 {
				logEvent("chat-post-hide-delta-served")
			}
			time.Sleep(streamDelay())
		}
		_, _ = fmt.Fprint(w, "data: [DONE]\n\n")
		flusher.Flush()
		logEvent("chat-stream-served")
	})
	mux.HandleFunc("GET /fixture/window-state", func(w http.ResponseWriter, r *http.Request) {
		if mode != "chat-hide-show" {
			http.NotFound(w, r)
			return
		}
		state := "unknown"
		if windowState.Load() == 1 {
			state = "hidden"
		} else if windowState.Load() == 2 {
			state = "shown"
		}
		_, _ = fmt.Fprint(w, state)
	})
	mux.HandleFunc("POST /fixture/window-state", func(w http.ResponseWriter, r *http.Request) {
		if mode != "chat-hide-show" {
			http.NotFound(w, r)
			return
		}
		state, ok := readFixtureText(w, r)
		if !ok || state != "hidden" && state != "shown" {
			http.Error(w, "invalid window state", http.StatusBadRequest)
			return
		}
		if state == "hidden" {
			windowState.Store(1)
		} else {
			windowState.Store(2)
		}
		logEvent("window-state=" + state)
		w.WriteHeader(http.StatusNoContent)
	})
	for path, event := range map[string]string{
		"/fixture/chat-first-delta": "chat-first-delta-rendered",
		"/fixture/chat-hidden":      "chat-hidden-observed",
	} {
		mux.HandleFunc("POST "+path, func(w http.ResponseWriter, r *http.Request) {
			if mode != "chat-hide-show" {
				http.NotFound(w, r)
				return
			}
			body, ok := readFixtureText(w, r)
			if !ok {
				return
			}
			if event == "chat-first-delta-rendered" && body != "The " {
				http.Error(w, "invalid first delta", http.StatusBadRequest)
				logEvent("chat-error=unexpected first delta " + body)
				return
			}
			logEvent(event)
			w.WriteHeader(http.StatusNoContent)
		})
	}
	for path, event := range map[string]string{
		"/fixture/chat-complete": "chat-transcript-complete",
		"/fixture/chat-restored": "chat-transcript-restored",
	} {
		mux.HandleFunc("POST "+path, func(w http.ResponseWriter, r *http.Request) {
			if mode != "chat-hide-show" {
				http.NotFound(w, r)
				return
			}
			transcript, ok := readFixtureText(w, r)
			if !ok {
				return
			}
			if transcript != chatLifecycleTranscript {
				http.Error(w, "invalid transcript", http.StatusBadRequest)
				logEvent("chat-error=unexpected transcript " + transcript)
				return
			}
			logEvent(event + "=" + transcript)
			w.WriteHeader(http.StatusNoContent)
		})
	}
	mux.HandleFunc("POST /fixture/chat-error", func(w http.ResponseWriter, r *http.Request) {
		message, ok := readFixtureText(w, r)
		if !ok {
			return
		}
		logEvent("chat-error=" + strings.ReplaceAll(message, "\n", " "))
		w.WriteHeader(http.StatusNoContent)
	})
	mux.HandleFunc("GET /fixture/stream", func(w http.ResponseWriter, _ *http.Request) {
		logEvent("stream-start")
		flusher, _ := w.(http.Flusher)
		for i := 0; i < 20; i++ {
			_, _ = fmt.Fprintf(w, "chunk-%02d\n", i)
			if flusher != nil {
				flusher.Flush()
			}
			time.Sleep(streamDelay())
		}
		logEvent("stream-served")
	})
	mux.HandleFunc("POST /fixture/complete", func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusNoContent)
		logEvent("stream-complete")
	})
	return mux
}

const chatLifecycleTranscript = "The selected runner finished."

const chatLifecycleScript = `
const assistant = document.getElementById('assistant');
const status = document.getElementById('status');
let completed = false;
let hiddenObserved = false;
let restored = false;

async function report(path, body = '') {
  const response = await fetch(path, { method: 'POST', body });
  if (!response.ok) throw new Error(path + ' returned ' + response.status);
}

async function pollWindowState() {
  try {
    const state = await fetch('/fixture/window-state', { cache: 'no-store' }).then((response) => response.text());
    if (state === 'hidden' && !hiddenObserved) {
      hiddenObserved = true;
      await report('/fixture/chat-hidden');
    }
    if (state === 'shown' && hiddenObserved && completed && !restored) {
      restored = true;
      await report('/fixture/chat-restored', assistant.textContent || '');
      status.textContent = 'restored';
    }
  } catch (error) {
    await report('/fixture/chat-error', String(error)).catch(() => {});
  }
  setTimeout(pollWindowState, 50);
}

async function streamChat() {
  const response = await fetch('/g0litellama/v1/runners/fixture-main/chat/completions', {
    method: 'POST',
    headers: { 'content-type': 'application/json' },
    body: JSON.stringify({
      model: 'fixture-main',
      messages: [{ role: 'user', content: 'Keep streaming while hidden.' }],
      stream: true,
    }),
  });
  if (!response.ok || !response.body) throw new Error('chat request returned ' + response.status);
  const reader = response.body.getReader();
  const decoder = new TextDecoder();
  let carry = '';
  let sawDone = false;
  let firstDelta = true;
  while (!sawDone) {
    const { value, done } = await reader.read();
    if (done) break;
    carry += decoder.decode(value, { stream: true });
    const lines = carry.split('\n');
    carry = lines.pop() || '';
    for (const rawLine of lines) {
      const line = rawLine.trim();
      if (!line.startsWith('data:')) continue;
      const data = line.slice(5).trim();
      if (data === '[DONE]') {
        sawDone = true;
        break;
      }
      const delta = JSON.parse(data).choices?.[0]?.delta?.content || '';
      if (!delta) continue;
      assistant.textContent += delta;
      if (firstDelta) {
        firstDelta = false;
        await report('/fixture/chat-first-delta', assistant.textContent || '');
      }
    }
  }
  if (!sawDone) throw new Error('chat stream ended before [DONE]');
  completed = true;
  status.textContent = 'complete';
  await report('/fixture/chat-complete', assistant.textContent || '');
}

pollWindowState();
streamChat().catch((error) => report('/fixture/chat-error', String(error)).catch(() => {}));
`

func readFixtureText(w http.ResponseWriter, r *http.Request) (string, bool) {
	body, err := io.ReadAll(io.LimitReader(r.Body, 4097))
	if err != nil || len(body) > 4096 {
		http.Error(w, "invalid fixture body", http.StatusBadRequest)
		return "", false
	}
	return string(body), true
}

func waitForWindowState(ctx context.Context, state *atomic.Int32, want int32, timeout time.Duration) bool {
	deadline := time.NewTimer(timeout)
	defer deadline.Stop()
	ticker := time.NewTicker(10 * time.Millisecond)
	defer ticker.Stop()
	for {
		if state.Load() == want {
			return true
		}
		select {
		case <-ctx.Done():
			return false
		case <-deadline.C:
			return false
		case <-ticker.C:
		}
	}
}

func streamDelay() time.Duration {
	if value, err := strconv.Atoi(os.Getenv("G0LITELLAMA_DESKTOP_FIXTURE_STREAM_MS")); err == nil && value > 0 {
		return time.Duration(value) * time.Millisecond
	}
	return 100 * time.Millisecond
}

func waitForControl(ignoreQuit bool) string {
	scanner := bufio.NewScanner(os.Stdin)
	for scanner.Scan() {
		if strings.TrimSpace(scanner.Text()) != "quit" {
			continue
		}
		if ignoreQuit {
			logEvent("control=quit-ignored")
			return "ignored"
		}
		logEvent("control=quit")
		return "quit"
	}
	logEvent("control=eof")
	return "eof"
}

func holdPort() {
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		fatalf("hold port: %v", err)
	}
	fmt.Println(listener.Addr().String())
	for {
		time.Sleep(time.Hour)
	}
}

func logEvent(event string) {
	path := os.Getenv("G0LITELLAMA_DESKTOP_FIXTURE_LOG")
	if path == "" {
		return
	}
	file, err := os.OpenFile(path, os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o600)
	if err != nil {
		return
	}
	defer file.Close()
	_, _ = fmt.Fprintf(file, "%d\t%d\t%s\n", time.Now().UnixMilli(), os.Getpid(), event)
}

func fatalf(format string, values ...any) {
	message := fmt.Sprintf(format, values...)
	logEvent("fatal=" + strings.ReplaceAll(message, "\n", " "))
	fmt.Fprintln(os.Stderr, message)
	os.Exit(2)
}
