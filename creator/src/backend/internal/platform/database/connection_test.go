package database

import (
	"context"
	"database/sql/driver"
	"errors"
	"os"
	"path/filepath"
	"sync"
	"testing"
	"time"
)

func TestOpenRequiredRejectsAbsentDatabase(t *testing.T) {
	db, err := OpenRequired("")
	if err == nil || db != nil || err.Error() != "missing database" {
		t.Fatalf("empty database: %v %v", db, err)
	}
}

func TestOpenWriteEscapesSpecialPathCharactersAndKeepsPragmas(t *testing.T) {
	dbPath := filepath.Join(t.TempDir(), "dir%23#1?test", "azhuo.db")
	if err := os.MkdirAll(filepath.Dir(dbPath), 0o755); err != nil {
		t.Fatal(err)
	}
	db, err := OpenWrite(dbPath)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	var foreignKeys int
	if err := db.QueryRow(`PRAGMA foreign_keys`).Scan(&foreignKeys); err != nil {
		t.Fatal(err)
	}
	if foreignKeys != 1 {
		t.Fatalf("expected foreign_keys pragma=1 even with ?/# in path, got %d", foreignKeys)
	}
	if _, err := os.Stat(dbPath); err != nil {
		t.Fatalf("requested file was not created: %v", err)
	}
}

func TestDatabaseMaintenanceUsesTheSameSpecialPath(t *testing.T) {
	dbPath := filepath.Join(t.TempDir(), "data%23#?.db")
	db, err := OpenWrite(dbPath)
	if err != nil {
		t.Fatal(err)
	}
	_, err = db.Exec(`CREATE TABLE "_BeikeMigration" (version TEXT); INSERT INTO "_BeikeMigration" VALUES ('test')`)
	db.Close()
	if err != nil {
		t.Fatal(err)
	}
	if err := Check(dbPath); err != nil {
		t.Fatalf("health read opened a different database: %v", err)
	}
	if err := Checkpoint(dbPath); err != nil {
		t.Fatal(err)
	}

}

func TestFailOrphanTasksHandlesPendingPlaceholdersAndStaleness(t *testing.T) {
	dbPath := filepath.Join(t.TempDir(), "orphans.db")
	db, err := OpenWrite(dbPath)
	if err != nil {
		t.Fatal(err)
	}
	oldTime := time.Now().Add(-40 * time.Minute).UTC().Format("2006-01-02T15:04:05.000Z")
	freshTime := time.Now().UTC().Format("2006-01-02T15:04:05.000Z")
	_, err = db.Exec(`
		CREATE TABLE "ImageTask" ("id" TEXT PRIMARY KEY, "taskId" TEXT, "status" TEXT, "failReason" TEXT, "updatedAt" TEXT);
		INSERT INTO "ImageTask" VALUES
			('empty', '', 'IN_PROGRESS', NULL, ?),
			('pending-stale', 'pending_abc', 'IN_PROGRESS', NULL, ?),
			('pending-fresh', 'pending_xyz', 'IN_PROGRESS', NULL, ?),
			('submitted', 'upstream-1', 'IN_PROGRESS', NULL, ?)
	`, freshTime, oldTime, freshTime, oldTime)
	_ = db.Close()
	if err != nil {
		t.Fatal(err)
	}
	count, err := FailStaleOrphanTasks(dbPath, time.Now().Add(-25*time.Minute))
	if err != nil || count != 2 {
		t.Fatalf("stale sweep count=%d err=%v", count, err)
	}
	db, err = OpenRequired(dbPath)
	if err != nil {
		t.Fatal(err)
	}
	status := map[string]string{}
	for _, id := range []string{"empty", "pending-stale", "pending-fresh", "submitted"} {
		var s string
		if err := db.QueryRow(`SELECT "status" FROM "ImageTask" WHERE "id" = ?`, id).Scan(&s); err != nil {
			t.Fatal(err)
		}
		status[id] = s
	}
	_ = db.Close()
	if status["empty"] != "FAILURE" || status["pending-stale"] != "FAILURE" || status["pending-fresh"] != "IN_PROGRESS" || status["submitted"] != "IN_PROGRESS" {
		t.Fatalf("unexpected statuses after stale sweep: %+v", status)
	}
	count, err = FailOrphanTasks(dbPath)
	if err != nil || count != 1 {
		t.Fatalf("startup sweep count=%d err=%v", count, err)
	}
}

func TestPoolReuseAndDeferCloseDoesNotBreakQueries(t *testing.T) {
	dbPath := filepath.Join(t.TempDir(), "pool-reuse.db")
	t.Cleanup(func() { ClosePath(dbPath) })

	db1, err := OpenWrite(dbPath)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := db1.Exec(`CREATE TABLE "kv" ("k" TEXT PRIMARY KEY, "v" INTEGER); INSERT INTO "kv" VALUES ('a', 1);`); err != nil {
		db1.Close()
		t.Fatal(err)
	}
	// 短生命周期调用方 defer db.Close() 后，池内应保留空闲连接且后续查询可复用。
	if err := db1.Close(); err != nil {
		t.Fatal(err)
	}

	p, err := getPool(dbPath, false, sqliteWriteOptions)
	if err != nil {
		t.Fatal(err)
	}
	p.mu.Lock()
	idleCount := len(p.idle)
	var firstConn any
	if idleCount > 0 {
		firstConn = p.idle[idleCount-1].conn
	}
	p.mu.Unlock()
	if idleCount == 0 || firstConn == nil {
		t.Fatalf("expected pooled idle connection after db1.Close(), got %d", idleCount)
	}

	db2, err := OpenRequired(dbPath)
	if err != nil {
		t.Fatal(err)
	}
	defer db2.Close()
	var val int
	if err := db2.QueryRow(`SELECT "v" FROM "kv" WHERE "k" = 'a'`).Scan(&val); err != nil || val != 1 {
		t.Fatalf("subsequent query after db1.Close() failed: val=%d err=%v", val, err)
	}
	// OpenWriteImmediate 也应复用同一写池并保持隔离正确性。
	db3, err := OpenWriteImmediate(dbPath)
	if err != nil {
		t.Fatal(err)
	}
	defer db3.Close()
	if _, err := db3.Exec(`UPDATE "kv" SET "v" = 2 WHERE "k" = 'a'`); err != nil {
		t.Fatal(err)
	}
	if err := db2.QueryRow(`SELECT "v" FROM "kv" WHERE "k" = 'a'`).Scan(&val); err != nil || val != 2 {
		t.Fatalf("expected updated value 2, got %d err=%v", val, err)
	}
}

func TestPoolSerializesConcurrentBeginTxWithoutBusySnapshot(t *testing.T) {
	dbPath := filepath.Join(t.TempDir(), "concurrent-tx.db")
	t.Cleanup(func() { ClosePath(dbPath) })

	db, err := OpenWrite(dbPath)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(`CREATE TABLE "counter" ("id" INTEGER PRIMARY KEY, "n" INTEGER); INSERT INTO "counter" VALUES (1, 0);`); err != nil {
		db.Close()
		t.Fatal(err)
	}
	_ = db.Close()

	const workers = 12
	const iters = 10
	var wg sync.WaitGroup
	errCh := make(chan error, workers*iters)
	for w := 0; w < workers; w++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for i := 0; i < iters; i++ {
				wdb, openErr := OpenRequired(dbPath)
				if openErr != nil {
					errCh <- openErr
					return
				}
				tx, txErr := wdb.BeginTx(context.Background(), nil)
				if txErr != nil {
					_ = wdb.Close()
					errCh <- txErr
					return
				}
				var cur int
				if scanErr := tx.QueryRow(`SELECT "n" FROM "counter" WHERE "id" = 1`).Scan(&cur); scanErr != nil {
					_ = tx.Rollback()
					_ = wdb.Close()
					errCh <- scanErr
					return
				}
				if _, updErr := tx.Exec(`UPDATE "counter" SET "n" = ? WHERE "id" = 1`, cur+1); updErr != nil {
					_ = tx.Rollback()
					_ = wdb.Close()
					errCh <- updErr
					return
				}
				if commitErr := tx.Commit(); commitErr != nil {
					_ = wdb.Close()
					errCh <- commitErr
					return
				}
				_ = wdb.Close()
			}
		}()
	}
	wg.Wait()
	close(errCh)
	for e := range errCh {
		t.Fatalf("concurrent RMW transaction failed: %v", e)
	}
	checkDB, err := OpenRequired(dbPath)
	if err != nil {
		t.Fatal(err)
	}
	defer checkDB.Close()
	var total int
	if err := checkDB.QueryRow(`SELECT "n" FROM "counter" WHERE "id" = 1`).Scan(&total); err != nil {
		t.Fatal(err)
	}
	if total != workers*iters {
		t.Fatalf("expected counter=%d, got %d", workers*iters, total)
	}
}

func TestPoolDetectsInodeReplacementAndFlushesStaleConns(t *testing.T) {
	dir := t.TempDir()
	dbPath := filepath.Join(dir, "replace.db")
	nextPath := filepath.Join(dir, "replacement.db")
	t.Cleanup(func() { ClosePath(dbPath); ClosePath(nextPath) })

	dbOld, err := OpenWrite(dbPath)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := dbOld.Exec(`CREATE TABLE "tag" ("v" TEXT); INSERT INTO "tag" VALUES ('old');`); err != nil {
		dbOld.Close()
		t.Fatal(err)
	}
	_ = dbOld.Close()

	// 先在独立路径创建全新数据库并关闭连接，确保其具有不同 inode。
	dbNew, err := OpenWrite(nextPath)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := dbNew.Exec(`CREATE TABLE "tag" ("v" TEXT); INSERT INTO "tag" VALUES ('new');`); err != nil {
		dbNew.Close()
		t.Fatal(err)
	}
	_ = dbNew.Close()
	ClosePath(nextPath)
	_ = CheckpointTruncate(nextPath)

	// 直接用新文件覆盖目标路径（不手动调 ClosePath(dbPath)），验证池能感知 inode 变化。
	_ = os.Remove(dbPath + "-wal")
	_ = os.Remove(dbPath + "-shm")
	if err := os.Rename(nextPath, dbPath); err != nil {
		t.Fatal(err)
	}

	reopened, err := OpenRequired(dbPath)
	if err != nil {
		t.Fatal(err)
	}
	defer reopened.Close()
	var got string
	if err := reopened.QueryRow(`SELECT "v" FROM "tag"`).Scan(&got); err != nil {
		t.Fatal(err)
	}
	if got != "new" {
		t.Fatalf("expected pool to flush stale inode conn and read 'new', got %q", got)
	}
}

func TestCheckpointModes(t *testing.T) {
	dbPath := filepath.Join(t.TempDir(), "ckpt.db")
	t.Cleanup(func() { ClosePath(dbPath) })
	db, err := OpenWrite(dbPath)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(`CREATE TABLE "t" ("x" TEXT); INSERT INTO "t" VALUES ('hello');`); err != nil {
		db.Close()
		t.Fatal(err)
	}
	_ = db.Close()

	if err := Checkpoint(dbPath); err != nil {
		t.Fatalf("Checkpoint(PASSIVE) failed: %v", err)
	}
	if err := CheckpointTruncate(dbPath); err != nil {
		t.Fatalf("CheckpointTruncate failed: %v", err)
	}
	if info, statErr := os.Stat(dbPath + "-wal"); statErr == nil && info.Size() != 0 {
		t.Fatalf("expected WAL truncated to 0 bytes, got %d", info.Size())
	}
}

func TestPoolReadOnlyTxCloseAndResetDoNotReleaseWriteLock(t *testing.T) {
	dbPath := filepath.Join(t.TempDir(), "ro-tx-lock.db")
	t.Cleanup(func() { ClosePath(dbPath) })

	db, err := OpenWrite(dbPath)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(`CREATE TABLE "t" ("v" INTEGER); INSERT INTO "t" VALUES (1);`); err != nil {
		db.Close()
		t.Fatal(err)
	}
	defer db.Close()

	p, err := getPool(dbPath, false, sqliteWriteOptions)
	if err != nil {
		t.Fatal(err)
	}
	conn := &pooledConnector{pool: p}

	// 1) 写连接持有池写锁
	writer, err := conn.Connect(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	wtx, err := writer.(*pooledConn).BeginTx(context.Background(), driver.TxOptions{ReadOnly: false})
	if err != nil {
		t.Fatal(err)
	}
	defer func() {
		_ = wtx.Rollback()
		_ = writer.Close()
	}()

	// 2) 只读事务未提交直接 ResetSession 和 Close，绝不能偷放池写锁
	roConn1, err := conn.Connect(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if _, err := roConn1.(*pooledConn).BeginTx(context.Background(), driver.TxOptions{ReadOnly: true}); err != nil {
		t.Fatal(err)
	}
	if err := roConn1.(*pooledConn).ResetSession(context.Background()); err != nil {
		t.Fatalf("readonly ResetSession failed: %v", err)
	}
	_ = roConn1.Close()

	roConn2, err := conn.Connect(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if _, err := roConn2.(*pooledConn).BeginTx(context.Background(), driver.TxOptions{ReadOnly: true}); err != nil {
		t.Fatal(err)
	}
	if err := roConn2.Close(); err != nil {
		t.Fatalf("readonly Close failed: %v", err)
	}

	// 3) 此时池写锁必须仍被 writer 独占，新的写锁请求必须超时阻塞
	tryCtx, cancel := context.WithTimeout(context.Background(), 40*time.Millisecond)
	defer cancel()
	if err := p.acquireWrite(tryCtx); !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("expected pool write lock to remain held by active writer, got err=%v", err)
	}
}

func TestPoolQueryContextReturningSerializesWrites(t *testing.T) {
	dbPath := filepath.Join(t.TempDir(), "returning-write.db")
	t.Cleanup(func() { ClosePath(dbPath) })

	db, err := OpenWrite(dbPath)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(`CREATE TABLE "seq" ("id" INTEGER PRIMARY KEY, "n" INTEGER); INSERT INTO "seq" VALUES (1, 0);`); err != nil {
		db.Close()
		t.Fatal(err)
	}
	_ = db.Close()

	const workers = 10
	const iters = 10
	var wg sync.WaitGroup
	errCh := make(chan error, workers*iters)
	for w := 0; w < workers; w++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for i := 0; i < iters; i++ {
				wdb, openErr := OpenRequired(dbPath)
				if openErr != nil {
					errCh <- openErr
					return
				}
				var next int
				err := wdb.QueryRowContext(context.Background(), `UPDATE "seq" SET "n" = "n" + 1 WHERE "id" = 1 RETURNING "n"`).Scan(&next)
				_ = wdb.Close()
				if err != nil {
					errCh <- err
					return
				}
			}
		}()
	}
	wg.Wait()
	close(errCh)
	for e := range errCh {
		t.Fatalf("concurrent UPDATE RETURNING failed: %v", e)
	}

	checkDB, err := OpenRequired(dbPath)
	if err != nil {
		t.Fatal(err)
	}
	defer checkDB.Close()
	var total int
	if err := checkDB.QueryRow(`SELECT "n" FROM "seq" WHERE "id" = 1`).Scan(&total); err != nil || total != workers*iters {
		t.Fatalf("expected total=%d, got %d err=%v", workers*iters, total, err)
	}
}

type failingTx struct{ err error }

func (f failingTx) Commit() error   { return f.err }
func (f failingTx) Rollback() error { return f.err }

func TestPoolTxCommitOrRollbackErrorMarksConnDirty(t *testing.T) {
	c1 := &pooledConn{}
	tx1 := &pooledTx{conn: c1, inner: failingTx{err: errors.New("commit failed")}}
	if err := tx1.Commit(); err == nil || !c1.dirty {
		t.Fatalf("expected Commit error to mark conn dirty, got err=%v dirty=%v", err, c1.dirty)
	}
	c2 := &pooledConn{}
	tx2 := &pooledTx{conn: c2, inner: failingTx{err: errors.New("rollback failed")}}
	if err := tx2.Rollback(); err == nil || !c2.dirty {
		t.Fatalf("expected Rollback error to mark conn dirty, got err=%v dirty=%v", err, c2.dirty)
	}
}
