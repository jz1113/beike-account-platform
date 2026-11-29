package app

import (
	"context"
	"errors"
	"fmt"
	"net/http"

	"beike.local/cloud/src/backend/internal/assistant"
	"beike.local/cloud/src/backend/internal/common/logging"
	"beike.local/cloud/src/backend/internal/config"
	"beike.local/cloud/src/backend/internal/generate/depth"
)

func Run(ctx context.Context, cfg config.Config) error {
	if err := cfg.ValidateProduction(); err != nil {
		return fmt.Errorf("[API] 生产安全配置无效，已阻止启动: %w", err)
	}
	logging.From(ctx).InfoContext(ctx, "api.configuration_loaded", "explicit_sources", cfg.Sources())
	maintenance, stopMaintenance := context.WithCancel(ctx)
	defer stopMaintenance()
	if cfg.DatabasePath != "" {
		if err := initializeDatabase(ctx, cfg); err != nil {
			return err
		}
		recoverSavedWork(maintenance, cfg)
		go maintain(maintenance, cfg)
	}
	server := &http.Server{Addr: cfg.Addr(), Handler: New(cfg), ReadHeaderTimeout: cfg.Policy.ReadHeaderTimeout}
	exited := make(chan error, 1)
	go func() {
		logging.From(ctx).InfoContext(ctx, "api.listening", "address", cfg.Addr())
		exited <- server.ListenAndServe()
	}()
	select {
	case err := <-exited:
		if !errors.Is(err, http.ErrServerClosed) {
			return err
		}
	case <-ctx.Done():
	}
	stopMaintenance()
	stopServer(ctx, cfg, server)
	return nil
}

func stopServer(ctx context.Context, cfg config.Config, server *http.Server) {
	wait, cancel := context.WithTimeout(context.WithoutCancel(ctx), cfg.Policy.ShutdownTimeout)
	defer cancel()
	if err := server.Shutdown(wait); err != nil {
		logging.From(ctx).WarnContext(ctx, "api.shutdown_timeout")
	}
	depth.DrainDepthVideo(cfg.Budget("BEIKE_WORKER_DRAIN_TIMEOUT"))
	assistant.FlushTelemetry()
	if cfg.DatabasePath != "" {
		if err := checkpointDatabase(cfg.DatabasePath); err != nil {
			logging.From(ctx).WarnContext(ctx, "database.shutdown_checkpoint_failed")
		}
	}
	closeDatabases()
}
