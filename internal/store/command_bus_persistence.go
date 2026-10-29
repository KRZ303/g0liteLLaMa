package store

import (
	"errors"
	"fmt"
	"reflect"
)

type dispatchPersistencePlan struct {
	events           []StoredEvent
	saveNow          bool
	sameBackend      bool
	previousSnapshot *AppState
}

func (b *CommandBus) newDispatchPersistencePlan(action ActionEnvelope, newState AppState) dispatchPersistencePlan {
	plan := dispatchPersistencePlan{}
	if b.eventLog != nil {
		plan.events = []StoredEvent{cloneStoredEvent(StoredEvent{
			Revision:  newState.Revision,
			ActionID:  action.ID,
			Type:      action.Type,
			Source:    action.Source,
			Payload:   action.Payload,
			CreatedAt: action.Time.UnixNano(),
		})}
	}
	if b.snapshotStore != nil && !isProxyObservation(action.Type) {
		plan.saveNow = b.actionsSinceSnapshot+1 >= b.snapshotInterval
	}
	plan.sameBackend = samePersistenceBackend(b.eventLog, b.snapshotStore)
	return plan
}

func (b *CommandBus) persistDispatchLocked(action ActionEnvelope, newState AppState) (dispatchPersistencePlan, error) {
	plan := b.newDispatchPersistencePlan(action, newState)
	if err := b.saveSnapshotBeforeEventAppend(&plan, newState); err != nil {
		return plan, err
	}
	if err := b.appendDispatchEvents(action, plan); err != nil {
		if rollbackErr := b.rollbackSnapshotForPlan(plan); rollbackErr != nil {
			return plan, errors.Join(err, fmt.Errorf("rollback snapshot: %w", rollbackErr))
		}
		return plan, err
	}
	if err := b.saveSnapshotAfterEventAppend(plan, newState); err != nil {
		return plan, err
	}
	return plan, nil
}

func (b *CommandBus) saveSnapshotBeforeEventAppend(plan *dispatchPersistencePlan, newState AppState) error {
	if !plan.saveNow || b.eventLog == nil || plan.sameBackend {
		return nil
	}
	previous, _, err := b.snapshotStore.LoadLatest()
	if err != nil {
		// Without a readable rollback point, a pre-saved snapshot could
		// outlive a failed event append and run ahead of the log. Skip the
		// pre-save and let the event log remain the source of truth.
		plan.saveNow = false
		return nil
	}
	plan.previousSnapshot = &previous
	if err := b.snapshotStore.Save(cloneAppState(newState)); err != nil {
		return fmt.Errorf("save snapshot: %w", err)
	}
	return nil
}

func (b *CommandBus) appendDispatchEvents(action ActionEnvelope, plan dispatchPersistencePlan) error {
	if b.eventLog == nil {
		return nil
	}
	if appender, ok := b.eventLog.(atomicEventLog); ok {
		if err := appender.AppendActionAndEvents(cloneActionEnvelope(action), plan.events); err != nil {
			return fmt.Errorf("append action events: %w", err)
		}
		return nil
	}
	if err := b.eventLog.AppendAction(cloneActionEnvelope(action)); err != nil {
		return fmt.Errorf("append action: %w", err)
	}
	if err := b.eventLog.AppendEvents(plan.events); err != nil {
		return fmt.Errorf("append events: %w", err)
	}
	return nil
}

func (b *CommandBus) saveSnapshotAfterEventAppend(plan dispatchPersistencePlan, newState AppState) error {
	if !plan.saveNow || (b.eventLog != nil && !plan.sameBackend) {
		return nil
	}
	if err := b.snapshotStore.Save(cloneAppState(newState)); err != nil {
		return fmt.Errorf("save snapshot: %w", err)
	}
	return nil
}

func (b *CommandBus) rollbackSnapshotForPlan(plan dispatchPersistencePlan) error {
	if plan.saveNow && b.snapshotStore != nil && !plan.sameBackend {
		return b.rollbackSnapshot(plan.previousSnapshot)
	}
	return nil
}

func (b *CommandBus) commitDispatchLocked(newState AppState, stored StoredAction, action ActionEnvelope, plan dispatchPersistencePlan) {
	b.state = newState
	b.appendStoredActionLocked(stored)
	b.trackSnapshotDirtyState(action, plan.saveNow)
	b.publishStoredAction(stored)
}

func (b *CommandBus) appendStoredActionLocked(stored StoredAction) {
	b.log = append(b.log, stored)
	if len(b.log) <= defaultCommandBusLogLimit {
		return
	}
	drop := len(b.log) - defaultCommandBusLogLimit
	copy(b.log, b.log[drop:])
	b.log = b.log[:defaultCommandBusLogLimit]
}

func (b *CommandBus) trackSnapshotDirtyState(action ActionEnvelope, saveNow bool) {
	if b.snapshotStore == nil {
		return
	}
	switch {
	case saveNow:
		b.actionsSinceSnapshot = 0
		b.dirtySinceSnapshot = false
	case isProxyObservation(action.Type):
		// Proxy actions change state but never count toward the interval;
		// mark dirty so Close persists a final snapshot on shutdown.
		b.dirtySinceSnapshot = true
	default:
		b.actionsSinceSnapshot++
		b.dirtySinceSnapshot = true
	}
}

func (b *CommandBus) publishStoredAction(stored StoredAction) {
	for _, sub := range b.subs {
		select {
		case sub <- cloneStoredAction(stored):
		default:
		}
	}
}

func (b *CommandBus) saveCloseSnapshotLocked() error {
	if b.snapshotStore == nil || !b.dirtySinceSnapshot {
		return nil
	}
	if err := b.snapshotStore.Save(cloneAppState(b.state)); err != nil {
		return fmt.Errorf("save snapshot on close: %w", err)
	}
	b.actionsSinceSnapshot = 0
	b.dirtySinceSnapshot = false
	return nil
}

func (b *CommandBus) rollbackSnapshot(previous *AppState) error {
	if b.snapshotStore == nil || previous == nil {
		return nil
	}
	return b.snapshotStore.Save(cloneAppState(*previous))
}

func samePersistenceBackend(eventLog EventLog, snapshotStore SnapshotStore) bool {
	if eventLog == nil || snapshotStore == nil {
		return false
	}
	left := reflect.ValueOf(eventLog)
	right := reflect.ValueOf(snapshotStore)
	return left.IsValid() &&
		right.IsValid() &&
		left.Kind() == reflect.Pointer &&
		right.Kind() == reflect.Pointer &&
		left.Type() == right.Type() &&
		left.Pointer() == right.Pointer()
}
