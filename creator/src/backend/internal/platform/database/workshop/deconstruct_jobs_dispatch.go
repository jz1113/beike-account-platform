package workshop

import (
	"context"
	"database/sql"
	"time"
)

func FinalizeDeconstructJob(ctx context.Context, db *sql.DB, workspace, jobID string) error {
	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	var stop int
	var status string
	err = tx.QueryRowContext(ctx, `SELECT "status","stopRequested" FROM "DeconstructJob" WHERE "workspaceId" = ? AND "jobId" = ? AND "status" IN ('queued','running','stopping')`, workspace, jobID).Scan(&status, &stop)
	if err == sql.ErrNoRows {
		return tx.Commit()
	}
	if err != nil {
		return err
	}
	rows, err := tx.QueryContext(ctx, `SELECT "status" FROM "DeconstructJobItem" WHERE "workspaceId" = ? AND "jobId" = ?`, workspace, jobID)
	if err != nil {
		return err
	}
	var interrupted, failed, open bool
	for rows.Next() {
		var itemStatus string
		if err := rows.Scan(&itemStatus); err != nil {
			rows.Close()
			return err
		}
		switch itemStatus {
		case "running", "queued":
			open = true
		case "interrupted":
			interrupted = true
		case "error":
			failed = true
		}
	}
	if err := rows.Err(); err != nil {
		rows.Close()
		return err
	}
	rows.Close()
	if open {
		return tx.Commit()
	}
	next := "completed"
	if interrupted {
		next = "interrupted"
	} else if stop != 0 {
		next = "stopped"
	} else if failed {
		next = "failed"
	}
	now := time.Now().UTC().Format(time.RFC3339Nano)
	_, err = tx.ExecContext(ctx, `UPDATE "DeconstructJob" SET "status" = ?, "finishedAt" = ?, "updatedAt" = ? WHERE "workspaceId" = ? AND "jobId" = ?`, next, now, now, workspace, jobID)
	if err != nil {
		return err
	}
	return tx.Commit()
}

func StopDeconstructJob(ctx context.Context, db *sql.DB, workspace, jobID string) error {
	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	var status string
	err = tx.QueryRowContext(ctx, `SELECT "status" FROM "DeconstructJob" WHERE "workspaceId" = ? AND "jobId" = ?`, workspace, jobID).Scan(&status)
	if err == sql.ErrNoRows {
		return ErrJobMissing
	}
	if err != nil {
		return err
	}
	if status != "queued" && status != "running" && status != "stopping" {
		return tx.Commit()
	}
	now := time.Now().UTC().Format(time.RFC3339Nano)
	if _, err := tx.ExecContext(ctx, `UPDATE "DeconstructJob" SET "stopRequested" = 1, "status" = 'stopping', "updatedAt" = ? WHERE "workspaceId" = ? AND "jobId" = ?`, now, workspace, jobID); err != nil {
		return err
	}
	if _, err := tx.ExecContext(ctx, `UPDATE "DeconstructJobItem" SET "status" = 'stopped', "error" = '已停止，未派发模型请求', "finishedAt" = ?, "updatedAt" = ? WHERE "workspaceId" = ? AND "jobId" = ? AND "status" = 'queued'`, now, now, workspace, jobID); err != nil {
		return err
	}
	if err := tx.Commit(); err != nil {
		return err
	}
	return FinalizeDeconstructJob(ctx, db, workspace, jobID)
}

func RecoverDeconstructJobs(ctx context.Context, db *sql.DB) (int, error) {
	rows, err := db.QueryContext(ctx, `SELECT "workspaceId","jobId" FROM "DeconstructJob" WHERE "status" IN ('queued','running','stopping')`)
	if err != nil {
		return 0, err
	}
	type pair struct{ workspace, jobID string }
	var jobs []pair
	for rows.Next() {
		var item pair
		if err := rows.Scan(&item.workspace, &item.jobID); err != nil {
			rows.Close()
			return 0, err
		}
		jobs = append(jobs, item)
	}
	if err := rows.Err(); err != nil {
		rows.Close()
		return 0, err
	}
	rows.Close()
	now := time.Now().UTC().Format(time.RFC3339Nano)
	for _, job := range jobs {
		if _, err := db.ExecContext(ctx, `UPDATE "DeconstructJobItem" SET "status" = 'interrupted', "error" = '服务已重启，尚未派发的任务已暂停，请手动重试', "finishedAt" = ?, "updatedAt" = ? WHERE "workspaceId" = ? AND "jobId" = ? AND "status" IN ('queued','running') AND "dispatchedAt" IS NULL`, now, now, job.workspace, job.jobID); err != nil {
			return 0, err
		}
		if _, err := db.ExecContext(ctx, `UPDATE "DeconstructJobItem" SET "status" = 'interrupted', "error" = '服务已重启，模型请求结果未知；请核对资产库和审核候选，勿直接重复付费', "finishedAt" = ?, "updatedAt" = ? WHERE "workspaceId" = ? AND "jobId" = ? AND "status" = 'running' AND "dispatchedAt" IS NOT NULL`, now, now, job.workspace, job.jobID); err != nil {
			return 0, err
		}
		if _, err := db.ExecContext(ctx, `UPDATE "DeconstructJob" SET "status" = 'interrupted', "stopRequested" = 1, "finishedAt" = ?, "updatedAt" = ?, "error" = '服务重启后任务已暂停，请核对结果再手动重试；不会自动重放模型请求' WHERE "workspaceId" = ? AND "jobId" = ?`, now, now, job.workspace, job.jobID); err != nil {
			return 0, err
		}
	}
	return len(jobs), rows.Err()
}
