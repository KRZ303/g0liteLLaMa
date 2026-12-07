package appboot

import (
	"context"
	"errors"
	"fmt"
	"log"
	"net"
	"net/http"
	"sync/atomic"

	"g0litellama/internal/account"
	"g0litellama/internal/platform"
	"g0litellama/internal/server"
)

type desktopWorkspace struct {
	lifecycle applicationLifecycle
	handler   http.Handler
}

func runDesktopFirstRun(ctx context.Context, addr string, options applicationOptions) error {
	if options.desktopSession == nil {
		return errors.New("desktop service mode requires a desktop session")
	}
	defer options.desktopSession.Close()
	listener, err := net.Listen("tcp", addr)
	if err != nil {
		return fmt.Errorf("listen on %s: %w", addr, err)
	}
	defer listener.Close()
	origin := desktopBaseURL(listener)
	if err := validateDesktopDevOriginHost(options.desktopDevOrigin, origin); err != nil {
		return err
	}

	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	var preparing atomic.Bool
	var workspace atomic.Pointer[desktopWorkspace]
	stopping := &desktopWorkspace{}
	bootstrapOptions := appServerOptions(listener, options)
	bootstrapOptions.FirstRunSetup = func(username, password string, storage platform.HostConfigurationUpdate) error {
		if !preparing.CompareAndSwap(false, true) {
			return account.ErrAccountExists
		}
		defer preparing.Store(false)
		if err := ctx.Err(); err != nil {
			return err
		}
		if workspace.Load() != nil {
			return account.ErrAccountExists
		}

		var app *configuredApplication
		err := options.artifacts.hostConfiguration.Setup(storage, username, password, func(home platform.ApplicationHome) error {
			if err := ctx.Err(); err != nil {
				return err
			}
			selected := options
			selected.artifacts = applicationArtifactsForHome(home)
			if selected.modelFile == "" {
				selected.modelFile = selected.artifacts.defaultModelFile
			}
			var err error
			app, err = prepareConfiguredApplication(ctx, addr, selected, listener)
			if err != nil {
				log.Printf("prepare desktop workspace: %v", err)
				return err
			}
			return ctx.Err()
		})
		if err != nil {
			if app != nil {
				err = errors.Join(err, app.lifecycle.Close())
			}
			return err
		}

		// Ongoing requests finish on the bootstrap handler. New requests use
		// the prepared workspace on the same origin and desktop session.
		api := server.New(app.apiOptions)
		app.lifecycle.apiServer = api
		handler := api.Handler()
		ready := &desktopWorkspace{
			lifecycle: app.lifecycle,
			handler: http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				requestCtx := platform.WithCommandLogs(r.Context(), app.apiOptions.Logs.CommandWriter)
				handler.ServeHTTP(w, r.WithContext(requestCtx))
			}),
		}
		if !workspace.CompareAndSwap(nil, ready) {
			return errors.Join(context.Canceled, app.lifecycle.Close())
		}
		return nil
	}
	bootstrapAPI := server.New(bootstrapOptions)
	defer bootstrapAPI.Close()
	bootstrapHandler := bootstrapAPI.Handler()
	httpServer, done := serveHTTP(ctx, listener, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		app := workspace.Load()
		switch {
		case app == nil:
			bootstrapHandler.ServeHTTP(w, r)
		case app == stopping:
			http.Error(w, "desktop is stopping", http.StatusServiceUnavailable)
		default:
			app.handler.ServeHTTP(w, r)
		}
	}))
	log.Printf("g0liteLLaMa listening on %s", origin)
	if options.onListening != nil {
		options.onListening(origin)
	}

	var runErr error
	select {
	case <-ctx.Done():
	case runErr = <-done:
	}
	cancel()
	lifecycle := applicationLifecycle{shutdownTimeout: applicationShutdownTimeout}
	if app := workspace.Swap(stopping); app != nil {
		lifecycle = app.lifecycle
	}
	lifecycle.httpServer, lifecycle.serverDone = httpServer, done
	return errors.Join(runErr, lifecycle.Close())
}
