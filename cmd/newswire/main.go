// Command newswire runs the NewsWire news aggregator web server.
package main

import (
	"context"
	"errors"
	"fmt"
	"log"
	"net/http"
	"os"
	"os/signal"
	"sync"
	"syscall"
	"time"

	"newswire/internal/collector"
	"newswire/internal/config"
	"newswire/internal/db"
	"newswire/internal/web"
)

func main() {
	if err := run(); err != nil {
		log.Fatal(err)
	}
}

func run() error {
	cfg, err := config.Load()
	if err != nil {
		return err
	}

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	conn, err := db.Open(ctx, cfg.DBPath)
	if err != nil {
		return err
	}
	defer conn.Close()

	version, err := db.SchemaVersion(ctx, conn)
	if err != nil {
		return err
	}
	log.Printf("database ready at %s (schema version %d)", cfg.DBPath, version)

	app, err := web.New(conn, web.AdminCredentials{User: cfg.AdminUser, Password: cfg.AdminPassword})
	if err != nil {
		return err
	}
	app.SetShutdownContext(ctx)
	if cfg.AdminPassword == "" {
		log.Println("admin interface disabled: set NEWSWIRE_ADMIN_PASSWORD to enable /admin")
	} else if cfg.WeakAdminPassword() {
		log.Printf("warning: NEWSWIRE_ADMIN_PASSWORD is shorter than %d characters; use a longer one", config.MinAdminPasswordLength)
	}

	// Background collection shares the admin's collector, so a scheduled run
	// and a manual fetch never fetch the same source at once. It stops when
	// ctx is cancelled (Ctrl+C or SIGTERM).
	var background sync.WaitGroup
	if cfg.FetchInterval > 0 {
		scheduler := collector.NewScheduler(app.Collector(), cfg.FetchInterval)
		background.Add(1)
		go func() {
			defer background.Done()
			scheduler.Run(ctx)
		}()
	} else {
		log.Println("automatic collection disabled (NEWSWIRE_FETCH_INTERVAL=off); fetch from /admin instead")
	}
	// Wait for the scheduler to finish before the deferred conn.Close runs,
	// so no collection writes to a closed database.
	defer background.Wait()
	defer stop() // cancels ctx if the server exits on its own, stopping the scheduler

	srv := &http.Server{
		Addr:              cfg.Addr,
		Handler:           app.Routes(),
		ReadHeaderTimeout: 5 * time.Second,
		ReadTimeout:       10 * time.Second,
		WriteTimeout:      15 * time.Second,
		IdleTimeout:       60 * time.Second,
	}

	errCh := make(chan error, 1)
	go func() {
		log.Printf("listening on %s", cfg.Addr)
		errCh <- srv.ListenAndServe()
	}()

	select {
	case err := <-errCh:
		if !errors.Is(err, http.ErrServerClosed) {
			return err
		}
	case <-ctx.Done():
		// Restore default signal handling, so a second Ctrl+C exits at once
		// instead of waiting for the graceful shutdown below.
		stop()
		log.Println("shutting down...")
		shutdownCtx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		if err := srv.Shutdown(shutdownCtx); err != nil {
			// Some requests did not finish in time; close their connections
			// so their handlers stop as soon as possible.
			srv.Close()
			return fmt.Errorf("graceful shutdown: %w", err)
		}
	}
	log.Println("stopped")
	return nil
}
