package app

import (
	"context"
	"time"

	"beike.local/cloud/src/backend/internal/assets"
	"beike.local/cloud/src/backend/internal/assistant/sessions"
	"beike.local/cloud/src/backend/internal/auth"
	"beike.local/cloud/src/backend/internal/common/logging"
	"beike.local/cloud/src/backend/internal/config"
	"beike.local/cloud/src/backend/internal/library"
	"beike.local/cloud/src/backend/internal/platform/database"
	learning "beike.local/cloud/src/backend/internal/platform/database/learning"
	"beike.local/cloud/src/backend/internal/platform/submission"
	"beike.local/cloud/src/backend/internal/relay"
	"beike.local/cloud/src/backend/internal/system"
)

func recoverSavedWork(ctx context.Context, cfg config.Config) {
	log := logging.From(ctx)
	if err := database.Check(cfg.DatabasePath); err != nil {
		log.WarnContext(ctx, "database.startup_check_failed")
	}
	count, err := database.FailOrphanTasks(cfg.DatabasePath)
	reportMaintenance(ctx, "generate.orphan_tasks", count, err)
	count, err = submission.FailInterrupted(cfg.SQLiteFile())
	reportMaintenance(ctx, "submission.interrupted", count, err)
	count, err = relay.RetrySettlements(ctx, cfg)
	reportMaintenance(ctx, "relay.settlement_replay", count, err)
	count, err = relay.RefundOrphanSyncReservations(ctx, cfg, time.Time{})
	reportMaintenance(ctx, "relay.orphan_refunds", count, err)

	recoverLearning(ctx, cfg)
	sweep(ctx, cfg)
	count, err = library.RecoverDeconstructJobs(cfg)
	reportMaintenance(ctx, "library.interrupted_jobs", count, err)
}

func recoverLearning(ctx context.Context, cfg config.Config) {
	db, err := database.OpenRequired(cfg.SQLiteFile())
	if err == nil {
		defer db.Close()
		bounded, cancel := context.WithTimeout(ctx, cfg.Budget("BEIKE_MAINTENANCE_IO_TIMEOUT"))
		defer cancel()
		err = learning.RecoverRuns(bounded, db)
	}
	if err != nil {
		logging.From(ctx).WarnContext(ctx, "learning.recovery_failed")
	}
}

func reportMaintenance(ctx context.Context, event string, count int, err error) {
	log := logging.From(ctx)
	if err != nil {
		log.WarnContext(ctx, event, "outcome", "failed")
	} else if count > 0 {
		log.InfoContext(ctx, event, "count", count)
	}
}

func maintain(ctx context.Context, cfg config.Config) {
	ticker := time.NewTicker(cfg.Budget("BEIKE_MAINTENANCE_INTERVAL"))
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case now := <-ticker.C:
			maintainOnce(ctx, cfg, now)
		}
	}
}

func maintainOnce(ctx context.Context, cfg config.Config, now time.Time) {
	count, err := database.FailStaleOrphanTasks(cfg.DatabasePath, now.Add(-cfg.Budget("BEIKE_ORPHAN_GENERATION_AGE")))
	reportMaintenance(ctx, "generate.stale_orphan_tasks", count, err)
	count, err = submission.FailStalePending(cfg.SQLiteFile(), now.Add(-cfg.Budget("BEIKE_PENDING_RECEIPT_AGE")))
	reportMaintenance(ctx, "submission.stale_pending", count, err)
	count, err = relay.RetrySettlements(ctx, cfg)
	reportMaintenance(ctx, "relay.settlement_replay", count, err)
	count, err = relay.RefundOrphanSyncReservations(ctx, cfg, now.Add(-cfg.Budget("BEIKE_ORPHAN_RESERVATION_AGE")))
	reportMaintenance(ctx, "relay.stale_orphan_refunds", count, err)
	if err := database.Checkpoint(cfg.DatabasePath); err != nil {
		logging.From(ctx).WarnContext(ctx, "database.maintenance_checkpoint_failed")
	}
	sweep(ctx, cfg)
}

func sweep(ctx context.Context, cfg config.Config) {
	now := time.Now()
	if cfg.Production() {
		bounded, cancel := context.WithTimeout(ctx, cfg.Budget("BEIKE_MAINTENANCE_IO_TIMEOUT"))
		files, records, err := assets.ExpireImages(bounded, cfg, now, false)
		cancel()
		logger := logging.From(ctx)
		if err != nil {
			logger.WarnContext(ctx, "assets.retention_failed")
		} else if files > 0 || records > 0 {
			logger.InfoContext(ctx, "assets.retention_completed", "files", files, "records", records)
		}
	}
	bounded, cancel := context.WithTimeout(ctx, cfg.Budget("BEIKE_MAINTENANCE_IO_TIMEOUT"))
	_, err := sessions.ExpireSessions(bounded, cfg, now)
	cancel()
	if err != nil {
		logging.From(ctx).WarnContext(ctx, "assistant.session_cleanup_failed")
	}
	bounded, cancel = context.WithTimeout(ctx, cfg.Budget("BEIKE_MAINTENANCE_IO_TIMEOUT"))
	if authErr := auth.PurgeExpiredState(bounded, cfg, now); authErr != nil {
		logging.From(ctx).WarnContext(ctx, "auth.expired_state_cleanup_failed")
	}
	cancel()
	reportMaintenance(ctx, "media.expired_reviews", system.PurgeExpiredMediaReviews(cfg.MediaReviewRoot(), now), nil)
	system.PurgeExpiredProxyCache()
	assets.CleanupAssistantMedia(cfg.StorageRoot(), now)
	reportMaintenance(ctx, "generate.expired_receipts", int(assets.CleanupTempReceipts(cfg, now)), nil)
}
