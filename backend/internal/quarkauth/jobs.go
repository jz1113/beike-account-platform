package quarkauth

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"time"

	"beike/internal/importtemplate"
	"beike/internal/platform"
	"github.com/jackc/pgx/v5"
)

const chunkSize = 250

var customerWake = make(chan struct{}, 1)

func wakeCustomerWorker() {
	select {
	case customerWake <- struct{}{}:
	default:
	}
}

// CustomerImport preserves the synchronous receipt for older clients. New
// clients request async=1: the workbook is durable before the 202 response.
func CustomerImport(w http.ResponseWriter, r *http.Request, u platform.User) error {
	if err := platform.RequireSuper(u); err != nil {
		return err
	}
	if !beginWrite(w) {
		return nil
	}
	id, err := enqueueCustomer(r, u)
	<-writeSlots
	if err != nil {
		return err
	}
	wakeCustomerWorker()
	if r.URL.Query().Get("async") == "1" {
		platform.Respond(w, 202, map[string]any{"job_id": id})
		return nil
	}
	ticker := time.NewTicker(300 * time.Millisecond)
	defer ticker.Stop()
	for {
		job, err := customerJob(r.Context(), u, id)
		if err != nil {
			return err
		}
		switch job["state"] {
		case "COMPLETED":
			platform.Respond(w, 200, map[string]any{"batch_id": job["batch_id"], "total": job["total"], "matched": job["matched"], "created": job["created"], "rejected": job["rejected"], "pending": job["pending"], "sheet_issues": job["sheet_issues"]})
			return nil
		case "FAILED":
			return platform.Invalid(fmt.Sprint(job["error"]))
		}
		select {
		case <-r.Context().Done():
			return r.Context().Err()
		case <-ticker.C:
		}
	}
}

func enqueueCustomer(r *http.Request, u platform.User) (int64, error) {
	path, err := formAuthorizationFile(r, true)
	if err != nil {
		return 0, err
	}
	defer os.Remove(path)
	body, err := os.ReadFile(path)
	if err != nil {
		return 0, err
	}
	hash := sha256.New()
	if filepath.Ext(path) == ".csv" {
		// CSV files previously renamed to .xlsx may already have a failed Excel job.
		// Keep those jobs and all existing Excel hashes intact.
		hash.Write([]byte("csv\x00"))
	}
	hash.Write(body)
	fileHash := hex.EncodeToString(hash.Sum(nil))
	ctx := r.Context()
	var id int64
	err = platform.Transaction(ctx, u, func(tx pgx.Tx) error {
		const existing = `SELECT id FROM quark_customer_jobs WHERE org_id=$1 AND file_hash=$2`
		// The worker can hold a row lock while preparing or processing the job.
		// A repeat upload only needs the committed job ID.
		err := tx.QueryRow(ctx, existing, u.OrgID, fileHash).Scan(&id)
		if !errors.Is(err, pgx.ErrNoRows) {
			return err
		}
		err = tx.QueryRow(ctx, `INSERT INTO quark_customer_jobs(org_id,actor_id,filename,file_hash,workbook)
		 VALUES($1,$2,$3,$4,$5) ON CONFLICT(org_id,file_hash) DO NOTHING RETURNING id`, u.OrgID, u.ID, filenameOf(r, "file"), fileHash, body).Scan(&id)
		if !errors.Is(err, pgx.ErrNoRows) {
			return err
		}
		// A concurrent first upload committed after the initial lookup.
		return tx.QueryRow(ctx, existing, u.OrgID, fileHash).Scan(&id)
	})
	return id, err
}

const jobSelect = `SELECT j.id,j.filename,j.replay_of,c.state,c.batch_id,c.processed,COALESCE(b.total,c.total) AS total,c.error,
 COALESCE(b.matched,0) AS matched,COALESCE(b.created_count,0) AS created,COALESCE(b.rejected,0) AS rejected,
 COALESCE(b.pending,0) AS pending,COALESCE(b.sheet_issues,0) AS sheet_issues,j.created_at,c.updated_at
 FROM quark_customer_jobs j JOIN quark_customer_jobs c ON c.id=COALESCE(j.replay_of,j.id)
 LEFT JOIN quark_batches b ON b.id=c.batch_id `

func customerJob(ctx context.Context, u platform.User, id int64) (map[string]any, error) {
	items, err := platform.QueryRecords(ctx, u, jobSelect+"WHERE j.id=$1", id)
	if err != nil {
		return nil, err
	}
	if len(items) == 0 {
		return nil, pgx.ErrNoRows
	}
	return items[0], nil
}
func CustomerJob(w http.ResponseWriter, r *http.Request, u platform.User) error {
	if err := platform.RequireSuper(u); err != nil {
		return err
	}
	job, err := customerJob(r.Context(), u, platform.PathID(r))
	if err != nil {
		return err
	}
	platform.Respond(w, 200, job)
	return nil
}
func CustomerJobs(w http.ResponseWriter, r *http.Request, u platform.User) error {
	if err := platform.RequireSuper(u); err != nil {
		return err
	}
	// Include all active jobs, even when more than 50 newer uploads exist.
	items, err := platform.QueryRecords(r.Context(), u, jobSelect+`WHERE c.state IN ('QUEUED','RUNNING','FAILED') OR j.id IN
	(SELECT id FROM quark_customer_jobs ORDER BY id DESC LIMIT 50) ORDER BY j.id DESC`)
	if err != nil {
		return err
	}
	platform.Respond(w, 200, map[string]any{"items": items})
	return nil
}
func RetryCustomerJob(w http.ResponseWriter, r *http.Request, u platform.User) error {
	if err := platform.RequireSuper(u); err != nil {
		return err
	}
	err := platform.Transaction(r.Context(), u, func(tx pgx.Tx) error {
		var id int64
		err := tx.QueryRow(r.Context(), `UPDATE quark_customer_jobs SET state=CASE WHEN batch_id IS NULL THEN 'QUEUED' ELSE 'RUNNING' END,
		error='',actor_id=$2,updated_at=now() WHERE id=(SELECT COALESCE(replay_of,id) FROM quark_customer_jobs WHERE id=$1)
		AND state='FAILED' AND org_id=$3 RETURNING id`, platform.PathID(r), u.ID, u.OrgID).Scan(&id)
		if err != nil {
			return err
		}
		return platform.Audit(r.Context(), tx, u, "重试授权校准任务", map[string]any{"job_id": id})
	})
	if err != nil {
		return err
	}
	wakeCustomerWorker()
	platform.Respond(w, 200, map[string]bool{"ok": true})
	return nil
}

// A row lock claims a job for exactly one step, with no in-memory ownership or
// lease to recover. Termination rolls back the current step and releases the lock.
func CustomerWorker(ctx context.Context) {
	for ctx.Err() == nil {
		found, err := customerStep(ctx)
		if err != nil && ctx.Err() == nil {
			log.Printf("授权任务后台暂时不可用：%v", err)
		}
		if found && err == nil {
			continue
		}
		select {
		case <-ctx.Done():
			return
		case <-customerWake:
		case <-time.After(time.Second):
		}
	}
}

func customerStep(ctx context.Context) (bool, error) {
	var id int64
	system := platform.User{Role: platform.RoleSuperAdmin}
	err := platform.Transaction(ctx, system, func(tx pgx.Tx) error {
		var batch *int64
		var filename string
		var org, actor int64
		err := tx.QueryRow(ctx, `SELECT id,org_id,actor_id,filename,batch_id FROM quark_customer_jobs
		WHERE state IN ('QUEUED','RUNNING') ORDER BY id LIMIT 1 FOR UPDATE SKIP LOCKED`).Scan(&id, &org, &actor, &filename, &batch)
		if errors.Is(err, pgx.ErrNoRows) {
			return nil
		}
		if err != nil {
			return err
		}
		u := platform.User{ID: actor, OrgID: org, Role: platform.RoleSuperAdmin}
		err = withSavepoint(ctx, tx, "job_step", func() error {
			var allowed bool
			err := tx.QueryRow(ctx, `SELECT u.role='SUPER_ADMIN' AND u.active AND o.active AND NOT u.must_change_password
				FROM users u JOIN organizations o ON o.id=u.org_id WHERE u.id=$1 AND o.id=$2 FOR SHARE OF u,o`, actor, org).Scan(&allowed)
			if err != nil && !errors.Is(err, pgx.ErrNoRows) {
				return err
			}
			if !allowed {
				return errors.New("提交账号已停用、降权或需改密，请由本机构高级管理员重试")
			}
			if batch == nil {
				return prepareCustomer(ctx, tx, u, id, filename)
			}
			return commitCustomerChunk(ctx, tx, u, id, *batch)
		})
		if err == nil {
			return nil
		}
		if ctx.Err() != nil {
			return ctx.Err()
		}
		log.Printf("授权校准任务 %d 失败：%v", id, err)
		message := []rune(err.Error())
		if len(message) > 400 {
			message = message[:400]
		}
		_, err = tx.Exec(ctx, `UPDATE quark_customer_jobs SET state='FAILED',error=$2,updated_at=now() WHERE id=$1`, id, string(message))
		return err
	})
	return id != 0, err
}

func parseStoredCustomerFile(ctx context.Context, tx pgx.Tx, id int64, filename string) ([]CustomerRow, []Exception, error) {
	var body []byte
	if err := tx.QueryRow(ctx, "SELECT workbook FROM quark_customer_jobs WHERE id=$1", id).Scan(&body); err != nil {
		return nil, nil, err
	}
	layouts, err := importtemplate.Load(ctx, tx, importtemplate.QuarkCustomer)
	if err != nil {
		return nil, nil, err
	}
	if strings.EqualFold(filepath.Ext(filename), ".csv") {
		return ParseCustomerCSV(ctx, body, layouts)
	}
	f, err := os.CreateTemp("", "quark-job-*.xlsx")
	if err != nil {
		return nil, nil, err
	}
	defer os.Remove(f.Name())
	_, err = f.Write(body)
	closeErr := f.Close()
	if err != nil {
		return nil, nil, err
	}
	if closeErr != nil {
		return nil, nil, closeErr
	}
	return ParseCustomer(ctx, f.Name(), layouts)
}

func prepareCustomer(ctx context.Context, tx pgx.Tx, u platform.User, id int64, filename string) error {
	rows, issues, err := parseStoredCustomerFile(ctx, tx, id, filename)
	if err != nil {
		return err
	}
	hash, err := batchFingerprint(rows, issues)
	if err != nil {
		return err
	}
	var result applyResult
	found, err := loadReplay(ctx, tx, u.OrgID, sourceCustomer, hash, &result)
	if err != nil {
		return err
	}
	if found {
		// A differently encoded workbook can point to a running job, or to a
		// historical synchronous batch. Both return the canonical receipt.
		_, err = tx.Exec(ctx, `UPDATE quark_customer_jobs SET state='COMPLETED',workbook=NULL,batch_id=$2,total=$3,processed=$3,
		replay_of=(SELECT id FROM quark_customer_jobs WHERE batch_id=$2 AND replay_of IS NULL ORDER BY id LIMIT 1),updated_at=now() WHERE id=$1`, id, result.BatchID, result.Total)
		return err
	}
	sheetIssues := 0
	for _, issue := range issues {
		if issue.RowNo <= 1 {
			sheetIssues++
		}
	}
	rejected := len(issues) - sheetIssues
	total := len(rows) + rejected
	batch, err := insertBatch(ctx, tx, u.OrgID, u.ID, sourceCustomer, filename, total, 0, 0, rejected, issues, hash)
	if err != nil {
		return err
	}
	if _, err = tx.Exec(ctx, `UPDATE quark_batches SET sheet_issues=$2 WHERE id=$1`, batch, sheetIssues); err != nil {
		return err
	}
	for start := 0; start < len(rows); start += chunkSize {
		body, err := json.Marshal(rows[start:min(start+chunkSize, len(rows))])
		if err != nil {
			return err
		}
		if _, err = tx.Exec(ctx, `INSERT INTO quark_customer_chunks(job_id,part,payload) VALUES($1,$2,$3::jsonb)`, id, start/chunkSize, body); err != nil {
			return err
		}
	}
	state := "RUNNING"
	if len(rows) == 0 {
		state = "COMPLETED"
	}
	_, err = tx.Exec(ctx, `UPDATE quark_customer_jobs SET state=$2,workbook=NULL,batch_id=$3,total=$4,processed=$5,updated_at=now() WHERE id=$1`, id, state, batch, total, rejected)
	if err == nil && state == "COMPLETED" {
		err = platform.Audit(ctx, tx, u, "夸克授权客户校准", map[string]any{"job_id": id, "batch_id": batch, "total": total})
	}
	return err
}

func commitCustomerChunk(ctx context.Context, tx pgx.Tx, u platform.User, id, batch int64) error {
	if err := lockAuthorizationWrites(ctx, tx); err != nil {
		return err
	}
	var part int
	var payload []byte
	if err := tx.QueryRow(ctx, `SELECT part,payload FROM quark_customer_chunks WHERE job_id=$1 ORDER BY part LIMIT 1`, id).Scan(&part, &payload); err != nil {
		return err
	}
	var rows []CustomerRow
	if err := json.Unmarshal(payload, &rows); err != nil {
		return err
	}
	result, issues, err := applyCustomerChunk(ctx, tx, u, batch, rows)
	if err != nil {
		return err
	}
	notes := "[]"
	if len(issues) > 0 {
		notes, _ = packExceptions(issues)
	}
	_, err = tx.Exec(ctx, `UPDATE quark_batches SET matched=matched+$2,created_count=created_count+$3,rejected=rejected+$4,pending=pending+$5,
	 exceptions=CASE WHEN $6::jsonb='[]'::jsonb THEN exceptions ELSE COALESCE(NULLIF(exceptions,'null'::jsonb),'[]'::jsonb)||$6::jsonb END WHERE id=$1`, batch, result.Matched, result.Created, result.Rejected, result.Pending, notes)
	if err != nil {
		return err
	}
	if _, err = tx.Exec(ctx, "DELETE FROM quark_customer_chunks WHERE job_id=$1 AND part=$2", id, part); err != nil {
		return err
	}
	var state string
	err = tx.QueryRow(ctx, `UPDATE quark_customer_jobs SET processed=processed+$2,state=CASE WHEN processed+$2=total THEN 'COMPLETED' ELSE 'RUNNING' END,
	updated_at=now() WHERE id=$1 RETURNING state`, id, len(rows)).Scan(&state)
	if err == nil && state == "COMPLETED" {
		err = platform.Audit(ctx, tx, u, "夸克授权客户校准", map[string]any{"job_id": id, "batch_id": batch})
	}
	return err
}
