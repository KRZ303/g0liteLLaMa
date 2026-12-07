package appboot

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"time"

	"g0litellama/internal/control"
	"g0litellama/internal/filelock"
	"g0litellama/internal/server"
	"g0litellama/internal/store"
	"g0litellama/internal/store/sqlite"
	"g0litellama/internal/supervisor"
	"g0litellama/internal/supervisoradapter"
)

const applicationShutdownTimeout = 5 * time.Second

func newSharedCommandBus(root string) (*store.CommandBus, io.Closer, error) {
	dbPath, err := sqlite.DBPathForRoot(root)
	if err != nil {
		return nil, nil, err
	}
	dbPath, err = resolveDatabasePath(dbPath)
	if err != nil {
		return nil, nil, fmt.Errorf("resolve database path: %w", err)
	}
	if strings.ContainsRune(dbPath, '?') {
		return nil, nil, fmt.Errorf("database path %q contains the SQLite query separator '?'", dbPath)
	}
	lock, err := filelock.Acquire(dbPath+".lock", false)
	if err != nil {
		return nil, nil, err
	}
	bus, persistence, err := sqlite.OpenCommandBus(dbPath)
	if err != nil {
		return nil, nil, errors.Join(err, lock.Close())
	}
	return bus, sharedCommandBusCloser{bus: bus, store: persistence, lock: lock}, nil
}

func resolveDatabasePath(path string) (string, error) {
	resolved, err := filepath.EvalSymlinks(path)
	if err == nil {
		return filepath.Abs(resolved)
	}
	if !os.IsNotExist(err) {
		return "", err
	}
	// A new database has no final path to resolve. Refuse a dangling symlink.
	if _, statErr := os.Lstat(path); statErr == nil {
		resolved, err := filepath.EvalSymlinks(path)
		if err != nil {
			return "", err
		}
		return filepath.Abs(resolved)
	} else if !os.IsNotExist(statErr) {
		return "", statErr
	}
	directory, err := filepath.EvalSymlinks(filepath.Dir(path))
	if err != nil {
		return "", err
	}
	return filepath.Abs(filepath.Join(directory, filepath.Base(path)))
}

func persistRunnerRegistry(commandBus *store.CommandBus) supervisoradapter.RegistryPersistence {
	return func(ctx context.Context, registry store.RunnerRegistry) error {
		_, err := commandBus.Dispatch(ctx, store.ActionEnvelope{
			Type:    store.ActionTypeRunnerRegistrySet,
			Source:  store.SourceSystem,
			Payload: store.MustPayload(store.RunnerRegistrySetPayload{Registry: registry}),
		})
		return err
	}
}

type sharedCommandBusCloser struct {
	bus   *store.CommandBus
	store io.Closer
	lock  io.Closer
}

func (c sharedCommandBusCloser) Close() error {
	var busErr error
	if c.bus != nil {
		busErr = c.bus.Close()
	}
	var storeErr error
	if c.store != nil {
		storeErr = c.store.Close()
	}
	var lockErr error
	if c.lock != nil {
		lockErr = c.lock.Close()
	}
	return errors.Join(busErr, storeErr, lockErr)
}

type applicationLifecycle struct {
	cancel            context.CancelFunc
	apiServer         *server.Server
	httpServer        *http.Server
	runtimeSupervisor *supervisor.Supervisor
	operations        control.Operations
	commandBusCloser  io.Closer
	serverDone        <-chan error
	runnerStartDone   <-chan struct{}
	shutdownTimeout   time.Duration
}

func closeStartupResources(cancel context.CancelFunc, runtimeSupervisor *supervisor.Supervisor, commandBusCloser io.Closer) error {
	if cancel != nil {
		cancel()
	}
	if runtimeSupervisor != nil {
		runtimeSupervisor.Close()
	}
	if commandBusCloser != nil {
		return commandBusCloser.Close()
	}
	return nil
}

func (a applicationLifecycle) Close() error {
	if a.cancel != nil {
		a.cancel()
	}
	// Let the deferred runner start observe the cancelled context and unwind
	// before the supervisor is torn down underneath it.
	if a.runnerStartDone != nil {
		select {
		case <-a.runnerStartDone:
		case <-time.After(a.shutdownTimeout):
		}
	}
	if a.runtimeSupervisor != nil {
		a.runtimeSupervisor.Close()
	}
	if a.operations != nil {
		a.operations.Close()
	}
	if a.apiServer != nil {
		a.apiServer.Close()
	}

	var shutdownErr error
	if a.httpServer != nil {
		ctx, cancel := context.WithTimeout(context.Background(), a.shutdownTimeout)
		shutdownErr = a.httpServer.Shutdown(ctx)
		cancel()
		if shutdownErr != nil {
			shutdownErr = errors.Join(shutdownErr, a.httpServer.Close())
		}
	}
	serverErr := joinApplicationGoroutine("HTTP server", a.serverDone)

	var runnerErr error
	if a.runtimeSupervisor != nil {
		ctx, cancel := context.WithTimeout(context.Background(), a.shutdownTimeout)
		runnerErr = closeManagedRunners(ctx, a.runtimeSupervisor)
		cancel()
	}
	var persistenceErr error
	if a.commandBusCloser != nil {
		persistenceErr = a.commandBusCloser.Close()
	}
	return errors.Join(shutdownErr, serverErr, runnerErr, persistenceErr)
}

func joinApplicationGoroutine(name string, done <-chan error) error {
	if done == nil {
		return nil
	}
	var joined error
	for err := range done {
		if err != nil && !errors.Is(err, context.Canceled) && !errors.Is(err, http.ErrServerClosed) {
			joined = errors.Join(joined, fmt.Errorf("%s: %w", name, err))
		}
	}
	return joined
}

func closeManagedRunners(ctx context.Context, runtimeSupervisor *supervisor.Supervisor) error {
	var joined error
	for _, runner := range runtimeSupervisor.Snapshot().Runners {
		if !runner.Launch {
			continue
		}
		if _, err := runtimeSupervisor.CloseRunner(ctx, runner.ID); err != nil && !errors.Is(err, context.Canceled) {
			joined = errors.Join(joined, fmt.Errorf("close runner %s: %w", runner.ID, err))
		}
	}
	return joined
}
