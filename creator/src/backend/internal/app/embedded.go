package app

import (
	"context"
	"net/http"

	"beike.local/cloud/src/backend/internal/assistant"
	"beike.local/cloud/src/backend/internal/common/logging"
	"beike.local/cloud/src/backend/internal/config"
	"beike.local/cloud/src/backend/internal/generate/depth"
)

// EmbeddedRuntime 封装嵌入式启动的贝壳云图 HTTP 处理器与后台维护生命周期。
type EmbeddedRuntime struct {
	Handler         http.Handler
	cfg             config.Config
	stopMaintenance context.CancelFunc
	maintainDone    chan struct{}
}

// StartEmbedded 在宿主进程内初始化云图数据库、清理任务并返回可直接挂载的 HTTP Handler。
func StartEmbedded(ctx context.Context, cfg config.Config) (*EmbeddedRuntime, error) {
	maintenance, stopMaintenance := context.WithCancel(ctx)
	var maintainDone chan struct{}
	if cfg.DatabasePath != "" {
		if err := initializeDatabase(ctx, cfg); err != nil {
			stopMaintenance()
			return nil, err
		}
		recoverSavedWork(maintenance, cfg)
		maintainDone = make(chan struct{})
		go func() {
			defer close(maintainDone)
			maintain(maintenance, cfg)
		}()
	}
	return &EmbeddedRuntime{
		Handler:         New(cfg),
		cfg:             cfg,
		stopMaintenance: stopMaintenance,
		maintainDone:    maintainDone,
	}, nil
}

// Shutdown 优雅停止云图后台维护协程、推理排空并执行 SQLite checkpoint。
func (r *EmbeddedRuntime) Shutdown(ctx context.Context) error {
	if r == nil {
		return nil
	}
	if r.stopMaintenance != nil {
		r.stopMaintenance()
	}
	if r.maintainDone != nil {
		select {
		case <-r.maintainDone:
		case <-ctx.Done():
		}
	}
	depth.DrainDepthVideo(r.cfg.Budget("BEIKE_WORKER_DRAIN_TIMEOUT"))
	assistant.FlushTelemetry()
	if r.cfg.DatabasePath != "" {
		if err := checkpointDatabase(r.cfg.DatabasePath); err != nil {
			logging.From(ctx).WarnContext(ctx, "yuntu.embedded_shutdown_checkpoint_failed")
		}
	}
	closeDatabases()
	return nil
}
