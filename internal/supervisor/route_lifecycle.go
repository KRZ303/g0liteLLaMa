package supervisor

import "fmt"

// applyRouteForRecordLocked is the single owner for automatic route lifecycle.
// Caller must hold s.mu. RouteRunner still owns explicit operator route changes.
func (s *Supervisor) applyRouteForRecordLocked(record *runnerRecord) {
	if record == nil {
		return
	}
	role := record.snapshot.Role
	id := record.snapshot.ID
	if !runnerCanRoute(record.snapshot) {
		if s.routes[role] == id {
			delete(s.routes, role)
		}
		return
	}
	if s.selectedRoutes[role] == id {
		s.routes[role] = id
		return
	}
	if s.selectedRoutes[role] != "" {
		return
	}
	if s.routes[role] == "" || s.routes[role] == id {
		s.routes[role] = id
	}
}

// replaceRouteForRecordLocked applies an explicit route replacement for a
// caller-owned operation such as creating an external runner.
// Caller must hold s.mu.
func (s *Supervisor) replaceRouteForRecordLocked(record *runnerRecord) {
	if record == nil || !runnerCanRoute(record.snapshot) {
		return
	}
	s.selectedRoutes[record.snapshot.Role] = record.snapshot.ID
	s.routes[record.snapshot.Role] = record.snapshot.ID
}

// routeRecordLocked applies an explicit operator route selection.
// Caller must hold s.mu.
func (s *Supervisor) routeRecordLocked(role Role, id string) (RunnerSnapshot, error) {
	record := s.runners[id]
	if record == nil {
		return RunnerSnapshot{}, errRunnerNotFound(id)
	}
	if record.snapshot.Role != role {
		return RunnerSnapshot{}, errRouteRoleMismatch(id, record.snapshot.Role, role)
	}
	s.selectedRoutes[role] = id
	if runnerCanRoute(record.snapshot) {
		s.routes[role] = id
	} else if s.serviceMode || role == RoleDecision {
		delete(s.routes, role)
	}
	return cloneRunnerSnapshot(record.snapshot), nil
}

func fileRunnerLocked(id string) error {
	return fmt.Errorf("%w: unlock runner %q to edit the service file", ErrFileRunnerLocked, id)
}

// removeRecordLocked removes a runner and only drops a route still owned by it.
// Caller must hold s.mu.
func (s *Supervisor) removeRecordLocked(id string) {
	record := s.runners[id]
	if record == nil {
		return
	}
	if s.routes[record.snapshot.Role] == id {
		delete(s.routes, record.snapshot.Role)
	}
	if s.selectedRoutes[record.snapshot.Role] == id {
		delete(s.selectedRoutes, record.snapshot.Role)
	}
	delete(s.runners, id)
}

func (s *Supervisor) removeRouteForRoleLocked(role Role, id string) {
	if s.routes[role] == id {
		delete(s.routes, role)
	}
	if s.selectedRoutes[role] == id {
		delete(s.selectedRoutes, role)
	}
}

func errRunnerNotFound(id string) error {
	return fmt.Errorf("runner %q not found", id)
}

func errRouteRoleMismatch(id string, got Role, want Role) error {
	return fmt.Errorf("runner %q role %q does not match route %q", id, got, want)
}
