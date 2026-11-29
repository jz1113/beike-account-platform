package generate

import (
	"context"
	"time"

	"beike.local/cloud/src/backend/internal/common/logging"
	"beike.local/cloud/src/backend/internal/config"
	"beike.local/cloud/src/backend/internal/relay"
	relaydomain "beike.local/cloud/src/backend/internal/relay/domain"
)

// Save the task result and its accounting evidence together. If local delivery or
// receipt storage fails, confirmed provider usage must still be journaled.
func saveMediaReceipt(ctx context.Context, cfg config.Config, workspace, recordID string, draft imageTaskDraft, route relaydomain.ResolvedRoute, result *relaydomain.Settlement) (id string, err error) {
	ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 5*time.Second)
	defer cancel()
	accounting := route.Mode == "platform" && result != nil
	if accounting {
		defer func() {
			if err != nil {
				relay.CompleteCall(ctx, cfg, route, *result)
			} else if applyErr := relay.ApplyQueuedSettlement(ctx, cfg, route.ReservationID); applyErr != nil {
				logging.From(ctx).ErrorContext(ctx, "generate.receipt_settlement_pending", "reservation_id", route.ReservationID)
			}
		}()
	}
	db, err := openTaskDB(cfg)
	if err != nil {
		return "", err
	}
	defer db.Close()
	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		return "", err
	}
	defer tx.Rollback()
	if accounting {
		if err = relay.QueueTaskSettlement(ctx, tx, route, *result); err != nil {
			return "", err
		}
	}
	id = recordID
	if draft.MediaType == "audio" {
		id, err = insertImageTask(ctx, tx, workspace, draft)
	} else {
		err = settleImageSubmission(ctx, tx, recordID, draft)
	}
	if err != nil {
		return "", err
	}
	return id, tx.Commit()
}
