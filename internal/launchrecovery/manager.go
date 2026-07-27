package launchrecovery

import (
	"context"
	"crypto/rand"
	"encoding/base64"
	"errors"
	"fmt"
	"path"
	"sort"
	"strings"
	"sync"
	"time"
)

var (
	ErrConfirmationNotFound = errors.New("recovery confirmation not found")
	ErrConfirmationExpired  = errors.New("recovery confirmation expired")
	ErrConfirmationUsed     = errors.New("recovery confirmation already used")
	ErrRecoveryInProgress   = errors.New("recovery already in progress")
	ErrProcessChanged       = errors.New("recovery candidate changed")
	ErrProcessNotEligible   = errors.New("process is not eligible for recovery")
	ErrPermissionDenied     = errors.New("process termination permission denied")
	ErrResidue              = errors.New("process or listener remained after recovery")
)

var defaultPorts = [...]int{9482, 9483, 9484}

type Evidence struct {
	Port         int
	PID          int
	Command      string
	ProcessGroup int
	Busy         bool
}

type Candidate struct {
	ConfirmationID string     `json:"confirmationId,omitempty"`
	ExpiresAt      *time.Time `json:"expiresAt,omitempty"`
	Port           int        `json:"port"`
	PID            int        `json:"pid,omitempty"`
	Command        string     `json:"command,omitempty"`
	Killable       bool       `json:"killable"`
	Reason         string     `json:"reason,omitempty"`
}

type Result struct {
	Port      int  `json:"port"`
	PID       int  `json:"pid"`
	Released  bool `json:"released"`
	Escalated bool `json:"escalated"`
}

type Strategy interface {
	Inspect(context.Context, int) (Evidence, error)
	Terminate(context.Context, Evidence, bool) error
	ProcessExists(context.Context, Evidence) (bool, error)
}

type Options struct {
	Ports              []int
	AllowedExecutables []string
	Strategy           Strategy
	TTL                time.Duration
	Grace              time.Duration
}

type confirmation struct {
	evidence  Evidence
	expiresAt time.Time
	used      bool
}

type Manager struct {
	ports    []int
	strategy Strategy
	ttl      time.Duration
	grace    time.Duration
	now      func() time.Time
	newID    func() (string, error)
	pause    func(context.Context, time.Duration) error
	allowed  map[string]struct{}

	mu            sync.Mutex
	confirmations map[string]confirmation
	recovering    map[int]struct{}
}

func New(options Options) *Manager {
	ports := normalizedPorts(options.Ports)
	if len(ports) == 0 {
		ports = append([]int(nil), defaultPorts[:]...)
	}
	strategy := options.Strategy
	if strategy == nil {
		strategy = NewPlatformStrategy()
	}
	ttl := options.TTL
	if ttl <= 0 {
		ttl = 30 * time.Second
	}
	grace := options.Grace
	if grace <= 0 {
		grace = 2 * time.Second
	}
	return &Manager{
		ports:         ports,
		strategy:      strategy,
		ttl:           ttl,
		grace:         grace,
		now:           time.Now,
		newID:         randomID,
		pause:         pauseContext,
		allowed:       normalizedExecutables(options.AllowedExecutables),
		confirmations: make(map[string]confirmation),
		recovering:    make(map[int]struct{}),
	}
}

// AllowExecutable admits an exact runner path learned from a validated launch
// plan. Unknown basenames and empty paths remain fail-closed.
func (m *Manager) AllowExecutable(executable string) bool {
	normalized := normalizedExecutable(executable)
	if normalized == "" || !recognizedRunnerName(executableName(executable)) {
		return false
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.allowed == nil {
		m.allowed = make(map[string]struct{})
	}
	m.allowed[normalized] = struct{}{}
	return true
}

func (m *Manager) Candidates(ctx context.Context) ([]Candidate, error) {
	candidates := make([]Candidate, 0, len(m.ports))
	for _, port := range m.ports {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		candidate, err := m.candidateForPort(ctx, port)
		if err != nil {
			return nil, err
		}
		if candidate == nil {
			continue
		}
		candidates = append(candidates, *candidate)
	}
	return candidates, nil
}

// CandidateForPlannedPort inspects one server-validated blocked launch port.
// Transport request data must never be passed here directly.
func (m *Manager) CandidateForPlannedPort(ctx context.Context, port int) (*Candidate, error) {
	if port < 1 || port > 65535 {
		return nil, ErrProcessNotEligible
	}
	return m.candidateForPort(ctx, port)
}

func (m *Manager) candidateForPort(ctx context.Context, port int) (*Candidate, error) {
	evidence, err := m.strategy.Inspect(ctx, port)
	if err != nil {
		if errors.Is(err, context.Canceled) || errors.Is(err, context.DeadlineExceeded) {
			return nil, err
		}
		return &Candidate{Port: port, Killable: false, Reason: "inspection_failed"}, nil
	}
	if !evidence.Busy {
		return nil, nil
	}
	evidence.Port = port
	candidate := m.candidateFromEvidence(evidence)
	if candidate.Killable {
		id, expiresAt, err := m.issue(evidence)
		if errors.Is(err, ErrRecoveryInProgress) {
			candidate.Killable = false
			candidate.Reason = "recovery_in_progress"
			return &candidate, nil
		}
		if err != nil {
			return nil, fmt.Errorf("issue recovery confirmation: %w", err)
		}
		candidate.ConfirmationID = id
		candidate.ExpiresAt = &expiresAt
	}
	return &candidate, nil
}

func (m *Manager) Recover(ctx context.Context, confirmationID string) (Result, error) {
	claim, err := m.consume(strings.TrimSpace(confirmationID))
	if err != nil {
		return Result{}, err
	}
	defer m.release(claim.evidence.Port)
	result := Result{Port: claim.evidence.Port, PID: claim.evidence.PID}

	current, err := m.strategy.Inspect(ctx, claim.evidence.Port)
	if err != nil {
		return result, fmt.Errorf("reinspect recovery candidate: %w", err)
	}
	if err := m.validateCurrent(claim.evidence, current); err != nil {
		return result, err
	}
	if err := m.strategy.Terminate(ctx, current, false); err != nil {
		return result, classifyTerminationError(err)
	}
	if err := m.pause(ctx, m.grace); err != nil {
		return result, err
	}

	afterGrace, err := m.strategy.Inspect(ctx, claim.evidence.Port)
	if err != nil {
		return result, fmt.Errorf("inspect after graceful termination: %w", err)
	}
	if !afterGrace.Busy {
		if err := m.requireProcessGone(ctx, claim.evidence); err != nil {
			return result, err
		}
		result.Released = true
		return result, nil
	}
	if err := m.validateCurrent(claim.evidence, afterGrace); err != nil {
		return result, err
	}

	result.Escalated = true
	if err := m.strategy.Terminate(ctx, afterGrace, true); err != nil {
		return result, classifyTerminationError(err)
	}
	if err := m.pause(ctx, m.grace); err != nil {
		return result, err
	}
	afterForce, err := m.strategy.Inspect(ctx, claim.evidence.Port)
	if err != nil {
		return result, fmt.Errorf("inspect after forced termination: %w", err)
	}
	if !afterForce.Busy {
		if err := m.requireProcessGone(ctx, claim.evidence); err != nil {
			return result, err
		}
		result.Released = true
		return result, nil
	}
	if sameEvidence(claim.evidence, afterForce) {
		return result, ErrResidue
	}
	return result, ErrProcessChanged
}

func (m *Manager) requireProcessGone(ctx context.Context, evidence Evidence) error {
	exists, err := m.strategy.ProcessExists(ctx, evidence)
	if err != nil {
		return fmt.Errorf("verify recovered process exit: %w", err)
	}
	if exists {
		return ErrResidue
	}
	return nil
}

func (m *Manager) issue(evidence Evidence) (string, time.Time, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	now := m.now()
	m.pruneLocked(now)
	if _, busy := m.recovering[evidence.Port]; busy {
		return "", time.Time{}, ErrRecoveryInProgress
	}
	for attempts := 0; attempts < 4; attempts++ {
		id, err := m.newID()
		if err != nil {
			return "", time.Time{}, err
		}
		id = strings.TrimSpace(id)
		if id == "" {
			continue
		}
		if _, exists := m.confirmations[id]; exists {
			continue
		}
		expiresAt := now.Add(m.ttl)
		m.confirmations[id] = confirmation{evidence: evidence, expiresAt: expiresAt}
		return id, expiresAt, nil
	}
	return "", time.Time{}, errors.New("could not allocate unique confirmation")
}

func (m *Manager) consume(id string) (confirmation, error) {
	if id == "" {
		return confirmation{}, ErrConfirmationNotFound
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	claim, ok := m.confirmations[id]
	if !ok {
		return confirmation{}, ErrConfirmationNotFound
	}
	if claim.used {
		return confirmation{}, ErrConfirmationUsed
	}
	claim.used = true
	m.confirmations[id] = claim
	if !m.now().Before(claim.expiresAt) {
		return confirmation{}, ErrConfirmationExpired
	}
	if _, busy := m.recovering[claim.evidence.Port]; busy {
		return confirmation{}, ErrRecoveryInProgress
	}
	for siblingID, sibling := range m.confirmations {
		if siblingID != id && !sibling.used && sameEvidence(claim.evidence, sibling.evidence) {
			sibling.used = true
			m.confirmations[siblingID] = sibling
		}
	}
	m.recovering[claim.evidence.Port] = struct{}{}
	return claim, nil
}

func (m *Manager) release(port int) {
	m.mu.Lock()
	delete(m.recovering, port)
	m.mu.Unlock()
}

func (m *Manager) pruneLocked(now time.Time) {
	for id, claim := range m.confirmations {
		if now.After(claim.expiresAt.Add(m.ttl)) {
			delete(m.confirmations, id)
		}
	}
}

func (m *Manager) candidateFromEvidence(evidence Evidence) Candidate {
	reason := m.ineligibleReason(evidence)
	return Candidate{
		Port:     evidence.Port,
		PID:      evidence.PID,
		Command:  strings.TrimSpace(evidence.Command),
		Killable: reason == "",
		Reason:   reason,
	}
}

func (m *Manager) validateCurrent(expected Evidence, current Evidence) error {
	if !current.Busy || current.PID <= 0 {
		return ErrProcessNotEligible
	}
	if !sameEvidence(expected, current) {
		return ErrProcessChanged
	}
	if m.ineligibleReason(current) != "" {
		return ErrProcessNotEligible
	}
	return nil
}

func sameEvidence(left Evidence, right Evidence) bool {
	return left.Port == right.Port &&
		left.PID == right.PID &&
		left.ProcessGroup == right.ProcessGroup &&
		strings.TrimSpace(left.Command) == strings.TrimSpace(right.Command)
}

func (m *Manager) ineligibleReason(evidence Evidence) string {
	if evidence.PID <= 0 {
		return "missing_pid"
	}
	if !m.knownRunnerCommand(evidence.Command) {
		return "unrelated_process"
	}
	// Managed runners are process-group leaders. Refusing another group avoids
	// terminating the parent shell or unrelated siblings.
	if evidence.ProcessGroup <= 0 || evidence.ProcessGroup != evidence.PID {
		return "unsafe_process_group"
	}
	return ""
}

func (m *Manager) knownRunnerCommand(command string) bool {
	if !recognizedRunnerName(executableName(command)) {
		return false
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	_, allowed := m.allowed[normalizedExecutable(command)]
	return allowed
}

func recognizedRunnerName(name string) bool {
	switch strings.ToLower(strings.TrimSpace(name)) {
	case "litert-lm", "litert-lm.exe", "llama-server", "llama-server.exe":
		return true
	default:
		return false
	}
}

func normalizedExecutables(executables []string) map[string]struct{} {
	if len(executables) == 0 {
		return nil
	}
	result := make(map[string]struct{}, len(executables))
	for _, executable := range executables {
		if normalized := normalizedExecutable(executable); normalized != "" {
			result[normalized] = struct{}{}
		}
	}
	return result
}

func normalizedExecutable(command string) string {
	executable := commandExecutable(command)
	if executable == "" {
		return ""
	}
	normalized := path.Clean(strings.ReplaceAll(executable, "\\", "/"))
	if len(normalized) >= 3 && normalized[1] == ':' && normalized[2] == '/' {
		normalized = strings.ToLower(normalized)
	}
	return normalized
}

func executableName(command string) string {
	executable := commandExecutable(command)
	if executable == "" {
		return ""
	}
	executable = strings.ReplaceAll(executable, "\\", "/")
	return path.Base(executable)
}

func commandExecutable(command string) string {
	command = strings.TrimSpace(command)
	if command == "" {
		return ""
	}
	executable := command
	if command[0] == '"' || command[0] == '\'' {
		quote := command[0]
		if end := strings.IndexByte(command[1:], quote); end >= 0 {
			executable = command[1 : end+1]
		}
	} else if fields := strings.Fields(command); len(fields) > 0 {
		executable = fields[0]
	}
	return executable
}

func normalizedPorts(ports []int) []int {
	seen := make(map[int]struct{}, len(ports))
	out := make([]int, 0, len(ports))
	for _, port := range ports {
		if port < 1 || port > 65535 {
			continue
		}
		if _, exists := seen[port]; exists {
			continue
		}
		seen[port] = struct{}{}
		out = append(out, port)
	}
	sort.Ints(out)
	return out
}

func randomID() (string, error) {
	value := make([]byte, 32)
	if _, err := rand.Read(value); err != nil {
		return "", err
	}
	return base64.RawURLEncoding.EncodeToString(value), nil
}

func pauseContext(ctx context.Context, duration time.Duration) error {
	timer := time.NewTimer(duration)
	defer timer.Stop()
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-timer.C:
		return nil
	}
}

func classifyTerminationError(err error) error {
	if errors.Is(err, ErrPermissionDenied) {
		return ErrPermissionDenied
	}
	return err
}
