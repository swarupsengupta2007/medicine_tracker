package main

import (
	"context"
	"errors"
	"log"
	"net/http"
	"os/signal"
	"syscall"
	"time"

	"github.com/swarup/medicine_tracker/backend/internal/api"
	"github.com/swarup/medicine_tracker/backend/internal/auth"
	"github.com/swarup/medicine_tracker/backend/internal/config"
	"github.com/swarup/medicine_tracker/backend/internal/db"
	"github.com/swarup/medicine_tracker/backend/internal/lookup"
	"github.com/swarup/medicine_tracker/backend/internal/notify"
	"github.com/swarup/medicine_tracker/backend/internal/scheduler"
)

func main() {
	cfg := config.Load()

	database, err := db.Open(cfg.DBPath)
	if err != nil {
		log.Fatalf("failed to open database: %v", err)
	}
	defer database.Close()

	authSvc := auth.NewService(database, cfg)
	passkeySvc, err := auth.NewPasskeyService(database, cfg)
	if err != nil {
		log.Fatalf("failed to initialize webauthn: %v", err)
	}
	lookupSvc := lookup.NewService(database, cfg)
	notifier := notify.NewMultiSender()
	sched := scheduler.NewService(database, notifier, cfg.SchedulerInterval)

	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	defer stop()

	go sched.Start(ctx)

	router := api.NewRouter(database, cfg, authSvc, passkeySvc, lookupSvc, notifier)
	srv := &http.Server{
		Addr:              ":" + cfg.Port,
		Handler:           router,
		ReadHeaderTimeout: 10 * time.Second,
	}

	go func() {
		log.Printf("medicine-tracker listening on :%s (db=%s)", cfg.Port, cfg.DBPath)
		if err := srv.ListenAndServe(); err != nil && !errors.Is(err, http.ErrServerClosed) {
			log.Fatalf("http server error: %v", err)
		}
	}()

	<-ctx.Done()
	shutdownCtx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	if err := srv.Shutdown(shutdownCtx); err != nil {
		log.Printf("graceful shutdown error: %v", err)
	}
}
