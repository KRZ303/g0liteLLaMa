package launchrecovery

import (
	"context"
	"errors"
	"fmt"
	"reflect"
	"strings"
	"testing"
	"time"
)

var (
	recognized = Evidence{Port: 9482, PID: 41, Command: "/opt/g0/llama-server --port 9482", ProcessGroup: 41, Busy: true}
	released   = Evidence{Port: 9482}
)

type scriptedStrategy struct {
	inspections  []Evidence
	inspectErrs  []error
	inspectPorts []int
	terminates   []bool
	termErrs     []error
	processes    []bool
	processErrs  []error
}

func (s *scriptedStrategy) Inspect(_ context.Context, port int) (Evidence, error) {
	s.inspectPorts = append(s.inspectPorts, port)
	if len(s.inspections) == 0 {
		return Evidence{}, errors.New("unexpected inspect")
	}
	evidence := s.inspections[0]
	s.inspections = s.inspections[1:]
	var err error
	if len(s.inspectErrs) > 0 {
		err = s.inspectErrs[0]
		s.inspectErrs = s.inspectErrs[1:]
	}
	return evidence, err
}

func TestCandidatesInspectNormalizedConfiguredPortsOnly(t *testing.T) {
	strategy := &scriptedStrategy{inspections: []Evidence{{}, {}}}
	manager := New(Options{Ports: []int{9484, 0, 9482, 9484, 70000}, Strategy: strategy})

	if _, err := manager.Candidates(context.Background()); err != nil {
		t.Fatal(err)
	}
	if want := []int{9482, 9484}; !reflect.DeepEqual(strategy.inspectPorts, want) {
		t.Fatalf("inspected ports = %#v, want %#v", strategy.inspectPorts, want)
	}
}

func TestCandidateForPlannedPortIsOneShotAndDoesNotExpandDefaultScan(t *testing.T) {
	now := time.Unix(100, 0)
	custom := Evidence{Port: 9517, PID: 51, Command: "/opt/g0/llama-server --port 9517", ProcessGroup: 51, Busy: true}
	strategy := &scriptedStrategy{inspections: []Evidence{custom, custom, {Port: 9517}}}
	manager := newTestManager(strategy, &now)

	candidate, err := manager.CandidateForPlannedPort(context.Background(), 9517)
	if err != nil {
		t.Fatal(err)
	}
	if candidate == nil || !candidate.Killable || candidate.Port != 9517 || candidate.ConfirmationID == "" {
		t.Fatalf("planned candidate = %#v", candidate)
	}
	if result, err := manager.Recover(context.Background(), candidate.ConfirmationID); err != nil || !result.Released {
		t.Fatalf("planned recovery = %#v, %v", result, err)
	}
	if !reflect.DeepEqual(manager.ports, []int{9482}) {
		t.Fatalf("configured ports expanded = %#v", manager.ports)
	}
}

func (s *scriptedStrategy) Terminate(_ context.Context, _ Evidence, force bool) error {
	s.terminates = append(s.terminates, force)
	if len(s.termErrs) == 0 {
		return nil
	}
	err := s.termErrs[0]
	s.termErrs = s.termErrs[1:]
	return err
}

func (s *scriptedStrategy) ProcessExists(_ context.Context, _ Evidence) (bool, error) {
	var exists bool
	if len(s.processes) > 0 {
		exists = s.processes[0]
		s.processes = s.processes[1:]
	}
	var err error
	if len(s.processErrs) > 0 {
		err = s.processErrs[0]
		s.processErrs = s.processErrs[1:]
	}
	return exists, err
}

func newTestManager(strategy Strategy, now *time.Time) *Manager {
	sequence := 0
	manager := New(Options{
		Ports:              []int{9482},
		AllowedExecutables: []string{"/opt/g0/llama-server"},
		Strategy:           strategy,
		TTL:                time.Minute,
		Grace:              time.Millisecond,
	})
	manager.now = func() time.Time { return *now }
	manager.newID = func() (string, error) {
		sequence++
		return fmt.Sprintf("confirmation-%d", sequence), nil
	}
	manager.pause = func(context.Context, time.Duration) error { return nil }
	return manager
}

func TestCandidatesFailClosedWithoutExecutableAllowlist(t *testing.T) {
	strategy := &scriptedStrategy{inspections: []Evidence{recognized, recognized}}
	manager := New(Options{Ports: []int{9482}, Strategy: strategy})
	candidates, err := manager.Candidates(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if len(candidates) != 1 || candidates[0].Killable || candidates[0].ConfirmationID != "" || candidates[0].Reason != "unrelated_process" {
		t.Fatalf("candidate = %#v", candidates)
	}
	if manager.AllowExecutable("/tmp/not-a-runner") || !manager.AllowExecutable("/opt/g0/llama-server") {
		t.Fatal("dynamic allowlist accepted an unrelated path or rejected a managed runner")
	}
	candidates, err = manager.Candidates(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if len(candidates) != 1 || !candidates[0].Killable || candidates[0].ConfirmationID == "" {
		t.Fatalf("dynamically admitted candidate = %#v", candidates)
	}
}

func TestCandidatesRecognizeOnlyExactManagedRunnerCommands(t *testing.T) {
	now := time.Unix(100, 0)
	strategy := &scriptedStrategy{inspections: []Evidence{
		recognized,
		{Port: 9483, PID: 42, Command: "unrelated-llama-server-wrapper", ProcessGroup: 42, Busy: true},
		{Port: 9484, Busy: true},
	}}
	manager := newTestManager(strategy, &now)
	manager.ports = []int{9482, 9483, 9484}

	candidates, err := manager.Candidates(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if len(candidates) != 3 {
		t.Fatalf("candidates = %d, want 3", len(candidates))
	}
	if !candidates[0].Killable || candidates[0].ConfirmationID == "" || candidates[0].Command != recognized.Command {
		t.Fatalf("recognized candidate = %#v", candidates[0])
	}
	if candidates[1].Killable || candidates[1].Reason != "unrelated_process" || candidates[1].ConfirmationID != "" {
		t.Fatalf("unrelated candidate = %#v", candidates[1])
	}
	if candidates[2].Killable || candidates[2].Reason != "missing_pid" || candidates[2].ConfirmationID != "" {
		t.Fatalf("missing PID candidate = %#v", candidates[2])
	}
}

func TestCandidatesInspectOnlyConfiguredPortsAndExecutableAllowlist(t *testing.T) {
	now := time.Unix(100, 0)
	strategy := &scriptedStrategy{inspections: []Evidence{recognized}}
	manager := newTestManager(strategy, &now)
	manager.allowed = normalizedExecutables([]string{"/opt/other/llama-server"})

	candidates, err := manager.Candidates(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if len(candidates) != 1 || candidates[0].Killable || candidates[0].Reason != "unrelated_process" {
		t.Fatalf("candidate = %#v", candidates)
	}
	if len(strategy.inspections) != 0 {
		t.Fatalf("unconfigured ports inspected: %#v", strategy.inspections)
	}
}

func TestCandidatesAllowConfiguredExecutablePath(t *testing.T) {
	now := time.Unix(100, 0)
	strategy := &scriptedStrategy{inspections: []Evidence{recognized}}
	manager := New(Options{
		Ports:              []int{9482},
		AllowedExecutables: []string{"/opt/g0/llama-server"},
		Strategy:           strategy,
	})
	manager.now = func() time.Time { return now }
	manager.newID = func() (string, error) { return "opaque", nil }

	candidates, err := manager.Candidates(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if len(candidates) != 1 || !candidates[0].Killable || candidates[0].ConfirmationID != "opaque" {
		t.Fatalf("candidate = %#v", candidates)
	}
}

func TestCandidatesMatchWindowsExecutablePathsCaseInsensitively(t *testing.T) {
	evidence := Evidence{Port: 9482, PID: 73, Command: `c:\g0\LLAMA-SERVER.EXE --port 9482`, ProcessGroup: 73, Busy: true}
	strategy := &scriptedStrategy{inspections: []Evidence{evidence}}
	manager := New(Options{
		Ports:              []int{9482},
		AllowedExecutables: []string{`C:\G0\llama-server.exe`},
		Strategy:           strategy,
	})
	candidates, err := manager.Candidates(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if len(candidates) != 1 || !candidates[0].Killable {
		t.Fatalf("Windows candidate = %#v", candidates)
	}
}

func TestRecoverRevalidatesIdentityAndSingleUseExpiry(t *testing.T) {
	tests := []struct {
		name       string
		current    Evidence
		advance    time.Duration
		want       error
		wantSignal bool
	}{
		{name: "missing pid", current: Evidence{Port: 9482, Busy: true}, want: ErrProcessNotEligible},
		{name: "pid reuse", current: Evidence{Port: 9482, PID: 99, Command: recognized.Command, ProcessGroup: 99, Busy: true}, want: ErrProcessChanged},
		{name: "command change", current: Evidence{Port: 9482, PID: 41, Command: "/opt/g0/litert-lm --port 9482", ProcessGroup: 41, Busy: true}, want: ErrProcessChanged},
		{name: "group change", current: Evidence{Port: 9482, PID: 41, Command: recognized.Command, ProcessGroup: 44, Busy: true}, want: ErrProcessChanged},
		{name: "expired", current: recognized, advance: time.Minute, want: ErrConfirmationExpired},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			now := time.Unix(100, 0)
			strategy := &scriptedStrategy{inspections: []Evidence{recognized, tc.current}}
			manager := newTestManager(strategy, &now)
			candidates, err := manager.Candidates(context.Background())
			if err != nil {
				t.Fatal(err)
			}
			now = now.Add(tc.advance)
			_, err = manager.Recover(context.Background(), candidates[0].ConfirmationID)
			if !errors.Is(err, tc.want) {
				t.Fatalf("Recover error = %v, want %v", err, tc.want)
			}
			if got := len(strategy.terminates) > 0; got != tc.wantSignal {
				t.Fatalf("termination attempted = %t, want %t", got, tc.wantSignal)
			}
		})
	}

	now := time.Unix(100, 0)
	strategy := &scriptedStrategy{inspections: []Evidence{recognized, recognized, released}}
	manager := newTestManager(strategy, &now)
	candidates, err := manager.Candidates(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if _, err := manager.Recover(context.Background(), candidates[0].ConfirmationID); err != nil {
		t.Fatal(err)
	}
	if _, err := manager.Recover(context.Background(), candidates[0].ConfirmationID); !errors.Is(err, ErrConfirmationUsed) {
		t.Fatalf("duplicate Recover error = %v, want used", err)
	}
}

func TestRecoverConsumesSiblingConfirmationForSameEvidence(t *testing.T) {
	now := time.Unix(100, 0)
	strategy := &scriptedStrategy{inspections: []Evidence{recognized, recognized, recognized, released}}
	manager := newTestManager(strategy, &now)
	first, err := manager.Candidates(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	second, err := manager.Candidates(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if _, err := manager.Recover(context.Background(), first[0].ConfirmationID); err != nil {
		t.Fatal(err)
	}
	if _, err := manager.Recover(context.Background(), second[0].ConfirmationID); !errors.Is(err, ErrConfirmationUsed) {
		t.Fatalf("sibling Recover error = %v, want used", err)
	}
}

func TestExpiredConfirmationDoesNotConsumeNewerSibling(t *testing.T) {
	now := time.Unix(100, 0)
	strategy := &scriptedStrategy{inspections: []Evidence{recognized, recognized, recognized, released}}
	manager := newTestManager(strategy, &now)
	first, err := manager.Candidates(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	now = now.Add(30 * time.Second)
	second, err := manager.Candidates(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	now = now.Add(30 * time.Second)
	if _, err := manager.Recover(context.Background(), first[0].ConfirmationID); !errors.Is(err, ErrConfirmationExpired) {
		t.Fatalf("expired Recover error = %v", err)
	}
	if _, err := manager.Recover(context.Background(), second[0].ConfirmationID); err != nil {
		t.Fatalf("newer sibling Recover error = %v", err)
	}
}

func TestCandidateIssuedDuringRecoveryCannotBeConfirmed(t *testing.T) {
	now := time.Unix(100, 0)
	strategy := &scriptedStrategy{inspections: []Evidence{recognized, recognized}}
	manager := newTestManager(strategy, &now)
	first, err := manager.Candidates(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	claim, err := manager.consume(first[0].ConfirmationID)
	if err != nil {
		t.Fatal(err)
	}
	defer manager.release(claim.evidence.Port)

	during, err := manager.Candidates(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if len(during) != 1 || during[0].Killable || during[0].Reason != "recovery_in_progress" || during[0].ConfirmationID != "" {
		t.Fatalf("candidate during recovery = %#v", during)
	}
}

func TestAmbiguousListenerOwnershipIsNotKillable(t *testing.T) {
	if pid := parseLsofPID("p41\np42\n"); pid != 0 {
		t.Fatalf("ambiguous lsof PID = %d", pid)
	}
	if pid, _ := parseSSProcess(`users:(("llama-server",pid=41,fd=3),("sentinel",pid=42,fd=4))`); pid != 0 {
		t.Fatalf("ambiguous ss PID = %d", pid)
	}
}

func TestRecoverGracefulEscalationPermissionAndResidue(t *testing.T) {
	tests := []struct {
		name        string
		inspect     []Evidence
		termErrs    []error
		wantResult  Result
		wantErr     error
		wantSignals []bool
	}{
		{
			name:        "graceful exit",
			inspect:     []Evidence{recognized, recognized, released},
			wantResult:  Result{Port: 9482, PID: 41, Released: true},
			wantSignals: []bool{false},
		},
		{
			name:        "forced escalation",
			inspect:     []Evidence{recognized, recognized, recognized, released},
			wantResult:  Result{Port: 9482, PID: 41, Released: true, Escalated: true},
			wantSignals: []bool{false, true},
		},
		{
			name:        "permission failure",
			inspect:     []Evidence{recognized, recognized},
			termErrs:    []error{ErrPermissionDenied},
			wantResult:  Result{Port: 9482, PID: 41},
			wantErr:     ErrPermissionDenied,
			wantSignals: []bool{false},
		},
		{
			name:        "residue",
			inspect:     []Evidence{recognized, recognized, recognized, recognized},
			wantResult:  Result{Port: 9482, PID: 41, Escalated: true},
			wantErr:     ErrResidue,
			wantSignals: []bool{false, true},
		},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			now := time.Unix(100, 0)
			strategy := &scriptedStrategy{inspections: append([]Evidence(nil), tc.inspect...), termErrs: tc.termErrs}
			manager := newTestManager(strategy, &now)
			candidates, err := manager.Candidates(context.Background())
			if err != nil {
				t.Fatal(err)
			}
			result, err := manager.Recover(context.Background(), candidates[0].ConfirmationID)
			if !errors.Is(err, tc.wantErr) {
				t.Fatalf("Recover error = %v, want %v", err, tc.wantErr)
			}
			if result != tc.wantResult {
				t.Fatalf("result = %#v, want %#v", result, tc.wantResult)
			}
			if !reflect.DeepEqual(strategy.terminates, tc.wantSignals) {
				t.Fatalf("signals = %#v, want %#v", strategy.terminates, tc.wantSignals)
			}
		})
	}
}

func TestRecoverRejectsListenerReleaseWithLiveProcessResidue(t *testing.T) {
	now := time.Unix(100, 0)
	strategy := &scriptedStrategy{inspections: []Evidence{recognized, recognized, released}, processes: []bool{true}}
	manager := newTestManager(strategy, &now)
	candidates, err := manager.Candidates(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	result, err := manager.Recover(context.Background(), candidates[0].ConfirmationID)
	if !errors.Is(err, ErrResidue) || result.Released {
		t.Fatalf("Recover = %#v, %v; want process residue", result, err)
	}
}

type commandCall struct {
	name string
	args []string
}

type fakeCommands struct {
	responses map[string][]byte
	errors    map[string]error
	calls     []commandCall
}

func (f *fakeCommands) run(_ context.Context, name string, args ...string) ([]byte, error) {
	f.calls = append(f.calls, commandCall{name: name, args: append([]string(nil), args...)})
	key := name
	return f.responses[key], f.errors[key]
}

func TestPlatformStrategiesInspectAndTerminateExactOwners(t *testing.T) {
	tests := []struct {
		name      string
		goos      string
		responses map[string][]byte
		errors    map[string]error
		wantNames []string
		wantCmd   string
	}{
		{
			name: "macOS lsof",
			goos: "darwin",
			responses: map[string][]byte{
				"lsof": []byte("p71\n"),
				"ps":   []byte(" 71 /opt/llama-server --port 9482\n"),
			},
			wantNames: []string{"lsof", "ps", "kill"},
			wantCmd:   "/opt/llama-server --port 9482",
		},
		{
			name: "Linux ss secondary",
			goos: "linux",
			responses: map[string][]byte{
				"ss": []byte(`LISTEN 0 4096 127.0.0.1:9482 0.0.0.0:* users:(("litert-lm",pid=72,fd=3))`),
				"ps": []byte(" 72 /opt/litert-lm --host 127.0.0.1\n"),
			},
			errors:    map[string]error{"lsof": errors.New("missing")},
			wantNames: []string{"lsof", "ss", "ps", "kill"},
			wantCmd:   "/opt/litert-lm --host 127.0.0.1",
		},
		{
			name: "Windows targeted process tree",
			goos: "windows",
			responses: map[string][]byte{
				"powershell.exe": []byte(`{"pid":73,"command":"C:\\g0\\llama-server.exe --port 9482","name":"llama-server.exe"}`),
			},
			wantNames: []string{"powershell.exe", "taskkill.exe"},
			wantCmd:   `C:\g0\llama-server.exe --port 9482`,
		},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			commands := &fakeCommands{responses: tc.responses, errors: tc.errors}
			strategy := commandStrategy{goos: tc.goos, run: commands.run, busy: func(int) bool { return true }}
			evidence, err := strategy.Inspect(context.Background(), 9482)
			if err != nil {
				t.Fatal(err)
			}
			if evidence.PID <= 0 || evidence.ProcessGroup != evidence.PID || evidence.Command != tc.wantCmd {
				t.Fatalf("evidence = %#v", evidence)
			}
			if err := strategy.Terminate(context.Background(), evidence, true); err != nil {
				t.Fatal(err)
			}
			names := make([]string, len(commands.calls))
			for index, call := range commands.calls {
				names[index] = call.name
				if strings.Contains(strings.ToLower(call.name), "pkill") {
					t.Fatalf("broad termination command used: %#v", call)
				}
			}
			if !reflect.DeepEqual(names, tc.wantNames) {
				t.Fatalf("commands = %#v, want %#v", names, tc.wantNames)
			}
			assertTargetedCommandShapes(t, tc.goos, commands.calls)
		})
	}
}

func TestPlatformStrategiesVerifyProcessExit(t *testing.T) {
	for _, tc := range []struct {
		name, goos, output string
		want               bool
	}{
		{name: "macOS live", goos: "darwin", output: "S+\n", want: true},
		{name: "Linux zombie gone", goos: "linux", output: "Z\n", want: false},
		{name: "Windows live", goos: "windows", output: "true\r\n", want: true},
		{name: "Windows gone", goos: "windows", output: "false\r\n", want: false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			command := "ps"
			if tc.goos == "windows" {
				command = "powershell.exe"
			}
			commands := &fakeCommands{responses: map[string][]byte{command: []byte(tc.output)}, errors: map[string]error{}}
			strategy := commandStrategy{goos: tc.goos, run: commands.run, busy: func(int) bool { return false }}
			exists, err := strategy.ProcessExists(context.Background(), Evidence{PID: 73, ProcessGroup: 73})
			if err != nil {
				t.Fatal(err)
			}
			if exists != tc.want {
				t.Fatalf("ProcessExists = %t, want %t", exists, tc.want)
			}
			if len(commands.calls) != 1 || commands.calls[0].name != command {
				t.Fatalf("commands = %#v", commands.calls)
			}
		})
	}
}

func assertTargetedCommandShapes(t *testing.T, goos string, calls []commandCall) {
	t.Helper()
	if goos == "windows" {
		if got := calls[len(calls)-1]; got.name != "taskkill.exe" || !reflect.DeepEqual(got.args, []string{"/PID", "73", "/T", "/F"}) {
			t.Fatalf("Windows termination = %#v", got)
		}
		inspect := calls[0]
		if !reflect.DeepEqual(inspect.args[:3], []string{"-NoProfile", "-NonInteractive", "-Command"}) ||
			!strings.Contains(inspect.args[3], "Get-NetTCPConnection -LocalPort 9482 -State Listen") ||
			!strings.Contains(inspect.args[3], "ProcessId=") {
			t.Fatalf("Windows inspection = %#v", inspect)
		}
		return
	}
	wantLsof := []string{"-nP", "-iTCP:9482", "-sTCP:LISTEN", "-Fp"}
	if !reflect.DeepEqual(calls[0].args, wantLsof) {
		t.Fatalf("lsof args = %#v, want %#v", calls[0].args, wantLsof)
	}
	index := 1
	if goos == "linux" {
		wantSS := []string{"-H", "-ltnp", "sport = :9482"}
		if !reflect.DeepEqual(calls[index].args, wantSS) {
			t.Fatalf("ss args = %#v, want %#v", calls[index].args, wantSS)
		}
		index++
	}
	pid := "71"
	if goos == "linux" {
		pid = "72"
	}
	wantPS := []string{"-p", pid, "-o", "pgid=", "-o", "command="}
	if !reflect.DeepEqual(calls[index].args, wantPS) {
		t.Fatalf("ps args = %#v, want %#v", calls[index].args, wantPS)
	}
	wantKill := []string{"-KILL", "--", "-" + pid}
	if !reflect.DeepEqual(calls[index+1].args, wantKill) {
		t.Fatalf("kill args = %#v, want %#v", calls[index+1].args, wantKill)
	}
}

func TestPlatformTerminationGracefulAndSafetyShapes(t *testing.T) {
	tests := []struct {
		goos string
		name string
		args []string
	}{
		{goos: "darwin", name: "kill", args: []string{"-TERM", "--", "-73"}},
		{goos: "linux", name: "kill", args: []string{"-TERM", "--", "-73"}},
		{goos: "windows", name: "taskkill.exe", args: []string{"/PID", "73", "/T"}},
	}
	for _, tc := range tests {
		t.Run(tc.goos, func(t *testing.T) {
			commands := &fakeCommands{responses: map[string][]byte{}, errors: map[string]error{}}
			strategy := commandStrategy{goos: tc.goos, run: commands.run, busy: func(int) bool { return true }}
			if err := strategy.Terminate(context.Background(), Evidence{PID: 73, ProcessGroup: 73}, false); err != nil {
				t.Fatal(err)
			}
			if got := commands.calls[0]; got.name != tc.name || !reflect.DeepEqual(got.args, tc.args) {
				t.Fatalf("termination = %#v, want %s %#v", got, tc.name, tc.args)
			}
			if err := strategy.Terminate(context.Background(), Evidence{PID: 73, ProcessGroup: 74}, true); !errors.Is(err, ErrProcessNotEligible) {
				t.Fatalf("unsafe group error = %v", err)
			}
			if len(commands.calls) != 1 {
				t.Fatalf("unsafe group invoked command: %#v", commands.calls[1:])
			}
		})
	}
}

func TestPlatformStrategyClassifiesPermissionFailure(t *testing.T) {
	commands := &fakeCommands{
		responses: map[string][]byte{"taskkill.exe": []byte("ERROR: Access is denied.")},
		errors:    map[string]error{"taskkill.exe": errors.New("exit status 1")},
	}
	strategy := commandStrategy{goos: "windows", run: commands.run, busy: func(int) bool { return true }}
	err := strategy.Terminate(context.Background(), Evidence{PID: 73, ProcessGroup: 73}, false)
	if !errors.Is(err, ErrPermissionDenied) {
		t.Fatalf("Terminate error = %v, want permission denied", err)
	}
}

func TestWindowsGracefulForceRequiredResponseContinuesToEscalation(t *testing.T) {
	message := []byte("ERROR: The process with PID 73 could not be terminated.\r\nReason: This process can only be terminated forcefully (with /F option).\r\n")
	commands := &fakeCommands{
		responses: map[string][]byte{"taskkill.exe": message},
		errors:    map[string]error{"taskkill.exe": errors.New("exit status 255")},
	}
	strategy := commandStrategy{goos: "windows", run: commands.run, busy: func(int) bool { return true }}
	evidence := Evidence{PID: 73, ProcessGroup: 73}
	if err := strategy.Terminate(context.Background(), evidence, false); err != nil {
		t.Fatalf("graceful force-required response = %v", err)
	}
	if err := strategy.Terminate(context.Background(), evidence, true); err == nil {
		t.Fatal("forced termination error was masked")
	}
}
