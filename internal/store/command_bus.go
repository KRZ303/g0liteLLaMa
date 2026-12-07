package store

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"sync"
	"time"
)

var ErrChatRevisionConflict = errors.New("chat session revision conflict")

// CommandBusOption configures a CommandBus.
type CommandBusOption func(*CommandBus)

// WithEventLog sets the event log backend for the CommandBus. Each dispatched
// action is recorded via AppendAction and AppendEvents.
func WithEventLog(el EventLog) CommandBusOption {
	return func(b *CommandBus) {
		b.eventLog = el
	}
}

// WithSnapshotStore sets the snapshot store backend for the CommandBus.
// Snapshots are throttled: at most one Save per snapshotInterval accepted
// non-proxy actions, plus one final Save on Close. Every accepted action is
// still appended to the event log, so replay reconstructs the tail between
// snapshots.
func WithSnapshotStore(ss SnapshotStore) CommandBusOption {
	return func(b *CommandBus) {
		b.snapshotStore = ss
	}
}

// defaultSnapshotInterval is the number of accepted non-proxy actions between
// throttled snapshot saves when no explicit interval is configured.
const defaultSnapshotInterval = 50

// defaultCommandBusLogLimit bounds the in-memory action history returned by
// Log. Durable event logs keep their own retention; subscribers still receive
// every accepted action before old in-memory entries are dropped.
const defaultCommandBusLogLimit = 4096

// WithSnapshotInterval sets how many accepted non-proxy actions may pass
// between snapshot saves. Values below 1 fall back to the default. A value of 1
// snapshots on every non-proxy action.
func WithSnapshotInterval(n int) CommandBusOption {
	return func(b *CommandBus) {
		if n < 1 {
			n = defaultSnapshotInterval
		}
		b.snapshotInterval = n
	}
}

// isProxyObservation reports whether an action is a streaming proxy observation
// action. These are dispatched on the hot path (one per streamed chunk) and
// must never trigger a snapshot save.
func isProxyObservation(t ActionType) bool {
	switch t {
	case ActionTypeProxyRequestStart,
		ActionTypeProxyResponseChunk,
		ActionTypeProxyResponseEnd,
		ActionTypeProxyResponseError:
		return true
	}
	return false
}

// CommandBus dispatches actions through the root reducer, appends them to the
// event log, and increments the state revision atomically.
type CommandBus struct {
	mu            sync.RWMutex
	state         AppState
	log           []StoredAction
	subs          []chan StoredAction
	eventLog      EventLog
	snapshotStore SnapshotStore

	snapshotInterval     int
	actionsSinceSnapshot int
	dirtySinceSnapshot   bool
}

// StoredAction is an action envelope paired with the revision at which it was
// committed.
type StoredAction struct {
	Action   ActionEnvelope `json:"action"`
	Revision StateRevision  `json:"revision"`
}

// NewCommandBus returns a CommandBus initialised with the given state and
// optional persistence backends.
func NewCommandBus(initial AppState, opts ...CommandBusOption) *CommandBus {
	b := &CommandBus{
		state:            MigrateChatState(initial),
		snapshotInterval: defaultSnapshotInterval,
	}
	for _, o := range opts {
		o(b)
	}
	if b.snapshotInterval < 1 {
		b.snapshotInterval = defaultSnapshotInterval
	}
	return b
}

// Dispatch applies the action through the root reducer, commits the result
// atomically, and returns the new state. Dispatch is safe for concurrent use.
func (b *CommandBus) Dispatch(_ context.Context, action ActionEnvelope) (AppState, error) {
	if action.ID == "" {
		id, err := newActionID()
		if err != nil {
			b.mu.RLock()
			state := cloneAppState(b.state)
			b.mu.RUnlock()
			return state, fmt.Errorf("generate action id: %w", err)
		}
		action.ID = id
	}
	if action.Time.IsZero() {
		action.Time = time.Now()
	}
	action = cloneActionEnvelope(action)

	b.mu.Lock()
	defer b.mu.Unlock()
	if err := validateChatRevision(b.state, action); err != nil {
		return cloneAppState(b.state), err
	}

	newState := RootReduce(cloneAppState(b.state), action)

	stored := StoredAction{Action: action, Revision: newState.Revision}
	plan, err := b.persistDispatchLocked(action, newState)
	if err != nil {
		return cloneAppState(b.state), err
	}
	b.commitDispatchLocked(newState, stored, action, plan)

	return cloneAppState(b.state), nil
}

func validateChatRevision(state AppState, action ActionEnvelope) error {
	var id string
	var expected *uint64
	switch action.Type {
	case ActionTypeRenameChatSession:
		var payload RenameChatSessionPayload
		if err := json.Unmarshal(action.Payload, &payload); err != nil {
			return fmt.Errorf("decode rename chat session payload: %w", err)
		}
		id, expected = payload.ID, payload.ExpectedRevision
	case ActionTypeCloseChatSession:
		var payload CloseChatSessionPayload
		if err := json.Unmarshal(action.Payload, &payload); err != nil {
			return fmt.Errorf("decode close chat session payload: %w", err)
		}
		id, expected = payload.ID, payload.ExpectedRevision
	case ActionTypeUpdateChatSession:
		var payload UpdateChatSessionPayload
		if err := json.Unmarshal(action.Payload, &payload); err != nil {
			return fmt.Errorf("decode update chat session payload: %w", err)
		}
		id, expected = payload.ID, payload.ExpectedRevision
	default:
		return nil
	}
	if expected == nil {
		return nil
	}
	session, ok := state.Chat.Sessions[id]
	if !ok || session.Revision != *expected {
		actual := uint64(0)
		if ok {
			actual = session.Revision
		}
		return fmt.Errorf("%w: session %q expected %d, actual %d", ErrChatRevisionConflict, id, *expected, actual)
	}
	return nil
}

// Close persists a final snapshot of the current state on graceful shutdown,
// capturing any accepted actions that occurred since the last throttled
// snapshot. It is a no-op when no snapshot store is configured or when no state
// has changed since the last save. Close does not close the underlying stores;
// callers own their lifecycle.
func (b *CommandBus) Close() error {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.saveCloseSnapshotLocked()
}

// State returns a copy of the current application state.
func (b *CommandBus) State() AppState {
	b.mu.RLock()
	defer b.mu.RUnlock()
	return cloneAppState(b.state)
}

func (b *CommandBus) DismissedModelSuggestions() []string {
	b.mu.RLock()
	defer b.mu.RUnlock()
	return slices.Clone(b.state.DismissedModelSuggestions)
}

// Reset clears in-memory state and asks persistence backends to clear durable
// actions, events, and snapshots. It is safe for concurrent use.
func (b *CommandBus) Reset(ctx context.Context) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	b.mu.Lock()
	defer b.mu.Unlock()
	if err := b.resetPersistenceLocked(); err != nil {
		return err
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	b.state = AppState{}
	b.log = nil
	b.actionsSinceSnapshot = 0
	b.dirtySinceSnapshot = false
	return nil
}

func (b *CommandBus) resetPersistenceLocked() error {
	if r, ok := b.eventLog.(resetter); ok {
		if err := r.Reset(); err != nil {
			return err
		}
	}
	if samePersistenceBackend(b.eventLog, b.snapshotStore) {
		return nil
	}
	if r, ok := b.snapshotStore.(resetter); ok {
		return r.Reset()
	}
	return nil
}

// Log returns a copy of the bounded recent committed action history in order.
func (b *CommandBus) Log() []StoredAction {
	b.mu.RLock()
	defer b.mu.RUnlock()
	out := make([]StoredAction, len(b.log))
	for i := range b.log {
		out[i] = cloneStoredAction(b.log[i])
	}
	return out
}

// Subscribe returns a channel that receives every committed action. The
// channel has a small buffer; slow readers may miss actions.
func (b *CommandBus) Subscribe() <-chan StoredAction {
	ch, _ := b.SubscribeFromCurrent()
	return ch
}

// SubscribeFromCurrent subscribes to future committed actions and returns the
// current revision captured under the same lock.
func (b *CommandBus) SubscribeFromCurrent() (<-chan StoredAction, StateRevision) {
	ch := make(chan StoredAction, 64)
	b.mu.Lock()
	b.subs = append(b.subs, ch)
	revision := b.state.Revision
	b.mu.Unlock()
	return ch, revision
}

// Unsubscribe removes a previously subscribed channel so it no longer receives
// committed actions. It is safe to call multiple times with the same channel.
func (b *CommandBus) Unsubscribe(ch <-chan StoredAction) {
	b.mu.Lock()
	defer b.mu.Unlock()
	for i, sub := range b.subs {
		if sub == ch {
			b.subs = append(b.subs[:i], b.subs[i+1:]...)
			return
		}
	}
}

// HasEventLog reports whether replay from persisted events is available.
func (b *CommandBus) HasEventLog() bool {
	b.mu.RLock()
	defer b.mu.RUnlock()
	return b.eventLog != nil
}

// PersistenceError reports a sticky event-log backend error when supported.
func (b *CommandBus) PersistenceError() error {
	b.mu.RLock()
	eventLog := b.eventLog
	b.mu.RUnlock()
	reporter, ok := eventLog.(interface{ Err() error })
	if !ok {
		return nil
	}
	return reporter.Err()
}

// EventsSince returns all stored events with a revision greater than after.
// When the CommandBus has no EventLog backend it returns an empty slice.
func (b *CommandBus) EventsSince(after StateRevision) ([]StoredEvent, error) {
	b.mu.RLock()
	el := b.eventLog
	b.mu.RUnlock()
	if el == nil {
		return nil, nil
	}
	events, err := el.Since(after)
	if err != nil {
		return nil, err
	}
	out := make([]StoredEvent, len(events))
	for i := range events {
		out[i] = cloneStoredEvent(events[i])
	}
	return out, nil
}

// Replay rebuilds AppState by running a set of actions through RootReduce
// starting from a zero state. It returns the final state and the number of
// actions that were applied.
func Replay(actions []ActionEnvelope) (AppState, int) {
	state := AppState{}
	for _, a := range actions {
		state = RootReduce(state, a)
	}
	return state, len(actions)
}

// MustPayload is a helper that marshals a value into json.RawMessage, panicking
// on error. Use in tests and setup code.
func MustPayload(v any) json.RawMessage {
	data, err := json.Marshal(v)
	if err != nil {
		panic(err)
	}
	return data
}

func cloneActionEnvelope(action ActionEnvelope) ActionEnvelope {
	action.Payload = cloneRawMessage(action.Payload)
	return action
}

func cloneStoredAction(action StoredAction) StoredAction {
	action.Action = cloneActionEnvelope(action.Action)
	return action
}

func cloneStoredEvent(event StoredEvent) StoredEvent {
	event.Payload = cloneRawMessage(event.Payload)
	return event
}

func cloneRawMessage(payload json.RawMessage) json.RawMessage {
	if payload == nil {
		return nil
	}
	return append(json.RawMessage(nil), payload...)
}

func newActionID() (ActionID, error) {
	b := make([]byte, 16)
	if _, err := rand.Read(b); err != nil {
		return "", err
	}
	return ActionID(hex.EncodeToString(b)), nil
}
