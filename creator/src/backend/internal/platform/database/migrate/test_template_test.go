package migrate

import (
	"bytes"
	"database/sql"
	"errors"
	"fmt"
	"go/parser"
	"go/token"
	"os"
	"path/filepath"
	"strconv"
	"sync"
	"sync/atomic"
	"testing"

	"beike.local/cloud/src/backend/internal/platform/database"
)

func TestTestTemplateConcurrentIsolation(t *testing.T) {
	t.Setenv(disableTestTemplateEnv, "")
	resetTestTemplateCacheForTest()

	root := filepath.Clean(filepath.Join("..", "..", "..", "..", "..", ".."))
	wantMigrations := len(mustMigrations())

	const workers = 16
	baseDir := t.TempDir()
	dbPaths := make([]string, workers)
	for i := range workers {
		dir := filepath.Join(baseDir, fmt.Sprintf("worker-%02d", i))
		if err := os.MkdirAll(dir, 0o755); err != nil {
			t.Fatal(err)
		}
		dbPath := filepath.Join(dir, "a.db")
		dbPaths[i] = dbPath
		// 故意预置残留的 -wal 与 -shm，验证模板落盘前会清理它们。
		if i%2 == 0 {
			if err := os.WriteFile(dbPath+"-wal", []byte("stale-wal-garbage"), 0o600); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(dbPath+"-shm", []byte("stale-shm-garbage"), 0o600); err != nil {
				t.Fatal(err)
			}
		}
	}

	before := testTemplateMetrics()
	start := make(chan struct{})
	errCh := make(chan error, workers)
	var wg sync.WaitGroup
	for i := range workers {
		wg.Add(1)
		go func(idx int, dbPath string) {
			defer wg.Done()
			<-start
			if err := Run(dbPath, root, false); err != nil {
				errCh <- fmt.Errorf("worker %d Run 失败: %w", idx, err)
				return
			}
			info, err := os.Stat(dbPath)
			if err != nil {
				errCh <- fmt.Errorf("worker %d Stat 失败: %w", idx, err)
				return
			}
			if perm := info.Mode().Perm(); perm != 0o600 {
				errCh <- fmt.Errorf("worker %d 权限为 %04o，期望 0600", idx, perm)
				return
			}
			for _, suffix := range []string{"-wal", "-shm"} {
				if _, statErr := os.Stat(dbPath + suffix); !os.IsNotExist(statErr) {
					errCh <- fmt.Errorf("worker %d 模板落盘后不应残留 %s 文件: err=%v", idx, suffix, statErr)
					return
				}
			}
			if err := database.Check(dbPath); err != nil {
				errCh <- fmt.Errorf("worker %d database.Check 失败: %w", idx, err)
				return
			}
			db, err := database.OpenWrite(dbPath)
			if err != nil {
				errCh <- fmt.Errorf("worker %d OpenWrite 失败: %w", idx, err)
				return
			}
			defer func() {
				_ = db.Close()
				database.ClosePath(dbPath)
			}()

			var migCount int
			if err := db.QueryRow(`SELECT COUNT(*) FROM "_BeikeMigration"`).Scan(&migCount); err != nil {
				errCh <- fmt.Errorf("worker %d 读取迁移表失败: %w", idx, err)
				return
			}
			if migCount != wantMigrations {
				errCh <- fmt.Errorf("worker %d 迁移记录数=%d，期望=%d", idx, migCount, wantMigrations)
				return
			}

			uniqueID := fmt.Sprintf("scene-worker-%02d", idx)
			uniqueTitle := fmt.Sprintf("独立隔离标题-%02d", idx)
			if _, err := db.Exec(`INSERT INTO "SceneAsset"
				("id","workspaceId","title","description","lighting","category","tags","provenance","createdAt","updatedAt")
				VALUES (?,'local',?,'desc','soft','general','[]','manual','2026-12-10','2026-12-10')`,
				uniqueID, uniqueTitle); err != nil {
				errCh <- fmt.Errorf("worker %d 写入独立数据失败: %w", idx, err)
				return
			}

			var totalRows int
			if err := db.QueryRow(`SELECT COUNT(*) FROM "SceneAsset" WHERE "workspaceId"='local'`).Scan(&totalRows); err != nil {
				errCh <- fmt.Errorf("worker %d 统计本地数据失败: %w", idx, err)
				return
			}
			if totalRows != 1 {
				errCh <- fmt.Errorf("worker %d 本地数据行数为 %d，期望严格隔离为 1", idx, totalRows)
				return
			}
			var gotTitle string
			if err := db.QueryRow(`SELECT "title" FROM "SceneAsset" WHERE "id"=?`, uniqueID).Scan(&gotTitle); err != nil || gotTitle != uniqueTitle {
				errCh <- fmt.Errorf("worker %d 读回标题=%q err=%v，期望=%q", idx, gotTitle, err, uniqueTitle)
				return
			}
		}(i, dbPaths[i])
	}
	close(start)
	wg.Wait()
	close(errCh)
	for err := range errCh {
		t.Fatal(err)
	}

	after := testTemplateMetrics()
	if gotBuilds := after.Builds - before.Builds; gotBuilds != 1 {
		t.Fatalf("16 协程并发同 key 应仅构建 1 次模板，实际 Builds=%d", gotBuilds)
	}
	if gotHits := after.Hits - before.Hits; gotHits != workers-1 {
		t.Fatalf("16 协程并发应命中复用 %d 次，实际 Hits=%d", workers-1, gotHits)
	}
	if gotApplied := after.Applied - before.Applied; gotApplied != workers {
		t.Fatalf("16 协程并发模板落盘应为 %d 次，实际 Applied=%d", workers, gotApplied)
	}

	// 验证每个库在写入后依然彼此独立，无交叉污染。
	for i, dbPath := range dbPaths {
		db, err := sql.Open("sqlite", database.SQLiteDSN(dbPath, "mode=ro&_pragma=busy_timeout(5000)"))
		if err != nil {
			t.Fatalf("worker %d 只读复核打开失败: %v", i, err)
		}
		var gotID string
		err = db.QueryRow(`SELECT "id" FROM "SceneAsset" WHERE "workspaceId"='local'`).Scan(&gotID)
		_ = db.Close()
		wantID := fmt.Sprintf("scene-worker-%02d", i)
		if err != nil || gotID != wantID {
			t.Fatalf("worker %d 交叉隔离复核失败: got=%q want=%q err=%v", i, gotID, wantID, err)
		}
	}
}

func TestTestTemplateDisableAndGuardConditions(t *testing.T) {
	root := filepath.Clean(filepath.Join("..", "..", "..", "..", "..", ".."))

	t.Run("disable-env-bypasses-template", func(t *testing.T) {
		t.Setenv(disableTestTemplateEnv, "1")
		dbPath := filepath.Join(t.TempDir(), "disabled.db")
		if canUseTestTemplate(dbPath, false) {
			t.Fatal("设置 BEIKE_DISABLE_TEST_DB_TEMPLATE=1 时不应启用模板缓存")
		}
		before := testTemplateMetrics()
		if err := Run(dbPath, root, false); err != nil {
			t.Fatalf("禁用模板时 Run 失败: %v", err)
		}
		after := testTemplateMetrics()
		if after != before {
			t.Fatalf("禁用模板时不应产生模板计数变化: before=%+v after=%+v", before, after)
		}
		if err := database.Check(dbPath); err != nil {
			t.Fatalf("禁用模板建库后校验失败: %v", err)
		}
	})

	t.Run("existing-db-never-overwritten", func(t *testing.T) {
		t.Setenv(disableTestTemplateEnv, "")
		dbPath := filepath.Join(t.TempDir(), "existing.db")
		if err := Run(dbPath, root, false); err != nil {
			t.Fatal(err)
		}
		db, err := database.OpenWrite(dbPath)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := db.Exec(`INSERT INTO "SceneAsset"
			("id","workspaceId","title","description","lighting","category","tags","provenance","createdAt","updatedAt")
			VALUES ('keep-me','local','绝不可覆盖','desc','soft','general','[]','manual','2026-12-10','2026-12-10')`); err != nil {
			_ = db.Close()
			t.Fatal(err)
		}
		_ = db.Close()
		database.ClosePath(dbPath)

		if canUseTestTemplate(dbPath, false) {
			t.Fatal("目标数据库已存在时绝不可走模板缓存")
		}
		before := testTemplateMetrics()
		if err := Run(dbPath, root, false); err != nil {
			t.Fatalf("对已存在库再次 Run 失败: %v", err)
		}
		after := testTemplateMetrics()
		if after != before {
			t.Fatalf("已存在库不应触发模板缓存: before=%+v after=%+v", before, after)
		}

		verifyDB, err := sql.Open("sqlite", database.SQLiteDSN(dbPath, "mode=ro&_pragma=busy_timeout(5000)"))
		if err != nil {
			t.Fatal(err)
		}
		defer verifyDB.Close()
		var title string
		if err := verifyDB.QueryRow(`SELECT "title" FROM "SceneAsset" WHERE "id"='keep-me'`).Scan(&title); err != nil || title != "绝不可覆盖" {
			t.Fatalf("已有数据被异常修改或覆盖: title=%q err=%v", title, err)
		}
	})

	t.Run("adopt-local-bypasses-template", func(t *testing.T) {
		t.Setenv(disableTestTemplateEnv, "")
		dbPath := filepath.Join(t.TempDir(), "adopt-local.db")
		if canUseTestTemplate(dbPath, true) {
			t.Fatal("adoptLocal=true 时不应走模板缓存")
		}
		before := testTemplateMetrics()
		if err := Run(dbPath, root, true); err != nil {
			t.Fatalf("adoptLocal=true 执行 Run 失败: %v", err)
		}
		after := testTemplateMetrics()
		if after != before {
			t.Fatalf("adoptLocal=true 不应触发模板缓存: before=%+v after=%+v", before, after)
		}
	})

	t.Run("catalog-reset-marker-bypasses-template", func(t *testing.T) {
		t.Setenv(disableTestTemplateEnv, "")
		seedRoot := t.TempDir()
		seedDir := filepath.Join(seedRoot, "src", "shared", "data")
		if err := os.MkdirAll(seedDir, 0o755); err != nil {
			t.Fatal(err)
		}
		seedJSON := `[{"id":"official-r1","name":"模板一","category":"cat","tag":"tag","desc":"d","promptSnippet":"p"}]`
		if err := os.WriteFile(filepath.Join(seedDir, "officialMasterRecipes.json"), []byte(seedJSON), 0o600); err != nil {
			t.Fatal(err)
		}

		dbPath := filepath.Join(t.TempDir(), "reset.db")
		if err := os.WriteFile(dbPath+".catalog-reset", []byte("1"), 0o600); err != nil {
			t.Fatal(err)
		}
		if canUseTestTemplate(dbPath, false) {
			t.Fatal("存在 .catalog-reset 标记文件时不应走模板缓存")
		}
		before := testTemplateMetrics()
		if err := Run(dbPath, seedRoot, false); err != nil {
			t.Fatalf("带 .catalog-reset 标记执行 Run 失败: %v", err)
		}
		after := testTemplateMetrics()
		if after != before {
			t.Fatalf("带 .catalog-reset 标记不应走模板缓存: before=%+v after=%+v", before, after)
		}
		verifyDB, err := sql.Open("sqlite", database.SQLiteDSN(dbPath, "mode=ro&_pragma=busy_timeout(5000)"))
		if err != nil {
			t.Fatal(err)
		}
		defer verifyDB.Close()
		var cnt int
		if err := verifyDB.QueryRow(`SELECT COUNT(*) FROM "StyleRecipe" WHERE "workspaceId"='official'`).Scan(&cnt); err != nil || cnt != 0 {
			t.Fatalf("存在 .catalog-reset 时不应写入官方种子: cnt=%d err=%v", cnt, err)
		}
	})
}

func TestTestTemplateSeedChangeInvalidationAndNoFailurePoisoning(t *testing.T) {
	t.Setenv(disableTestTemplateEnv, "")
	resetTestTemplateCacheForTest()

	seedRoot := t.TempDir()
	seedFile := filepath.Join(seedRoot, "src", "shared", "data", "officialMasterRecipes.json")

	readOfficialRecipeNames := func(t *testing.T, dbPath string) []string {
		t.Helper()
		db, err := sql.Open("sqlite", database.SQLiteDSN(dbPath, "mode=ro&_pragma=busy_timeout(5000)"))
		if err != nil {
			t.Fatal(err)
		}
		defer db.Close()
		rows, err := db.Query(`SELECT "name" FROM "StyleRecipe" WHERE "workspaceId"='official' ORDER BY "id"`)
		if err != nil {
			t.Fatal(err)
		}
		defer rows.Close()
		var names []string
		for rows.Next() {
			var name string
			if err := rows.Scan(&name); err != nil {
				t.Fatal(err)
			}
			names = append(names, name)
		}
		if err := rows.Err(); err != nil {
			t.Fatal(err)
		}
		return names
	}

	// 1. 种子文件尚不存在 -> 应正常构建模板且官方配方为空。
	db1 := filepath.Join(t.TempDir(), "v0.db")
	if err := Run(db1, seedRoot, false); err != nil {
		t.Fatalf("无种子文件建库失败: %v", err)
	}
	if names := readOfficialRecipeNames(t, db1); len(names) != 0 {
		t.Fatalf("无种子文件时官方配方应为空，实际=%v", names)
	}

	// 2. 在同一 root 下新增种子文件 v1 -> 不应命中旧缓存。
	if err := os.MkdirAll(filepath.Dir(seedFile), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(seedFile, []byte(`[{"id":"r1","name":"配方V1","category":"c","tag":"t","desc":"d","promptSnippet":"p"}]`), 0o600); err != nil {
		t.Fatal(err)
	}
	db2 := filepath.Join(t.TempDir(), "v1.db")
	if err := Run(db2, seedRoot, false); err != nil {
		t.Fatalf("新增种子 v1 建库失败: %v", err)
	}
	if names := readOfficialRecipeNames(t, db2); len(names) != 1 || names[0] != "配方V1" {
		t.Fatalf("新增种子 v1 后期望读取到 配方V1，实际=%v", names)
	}

	// 3. 在同一 root 下修改种子文件内容为 v2（即时覆盖）-> 缓存键内容哈希变化，不得命中 v1。
	if err := os.WriteFile(seedFile, []byte(`[{"id":"r1","name":"配方V2","category":"c","tag":"t","desc":"d","promptSnippet":"p"}]`), 0o600); err != nil {
		t.Fatal(err)
	}
	db3 := filepath.Join(t.TempDir(), "v2.db")
	if err := Run(db3, seedRoot, false); err != nil {
		t.Fatalf("更新种子 v2 建库失败: %v", err)
	}
	if names := readOfficialRecipeNames(t, db3); len(names) != 1 || names[0] != "配方V2" {
		t.Fatalf("更新种子 v2 后期望读取到 配方V2，实际=%v", names)
	}

	// 4. 写入非法 JSON 触发构建失败 -> 必须返回错误，且失败键绝不滞留在缓存表中。
	if err := os.WriteFile(seedFile, []byte(`{invalid-json`), 0o600); err != nil {
		t.Fatal(err)
	}
	brokenKey, err := buildTestTemplateKey(seedRoot)
	if err != nil {
		t.Fatalf("构造损坏种子缓存键失败: %v", err)
	}
	db4 := filepath.Join(t.TempDir(), "broken.db")
	if err := Run(db4, seedRoot, false); err == nil {
		t.Fatal("损坏的官方种子 JSON 必须返回错误")
	}
	if hasCachedTemplateKey(brokenKey) {
		t.Fatalf("损坏种子构建失败后缓存键 %+v 不应滞留在缓存中", brokenKey)
	}

	// 5. 同一缓存键真实构建失败后不毒化：临时破坏 TMPDIR 令模板构建失败并自动回退真实迁移，
	//    恢复 TMPDIR 后使用完全相同的 root 与种子（同一 testTemplateKey）重试应成功建模板并命中复用。
	if err := os.WriteFile(seedFile, []byte(`[{"id":"r1","name":"配方V3","category":"c","tag":"t","desc":"d","promptSnippet":"p"}]`), 0o600); err != nil {
		t.Fatal(err)
	}
	v3Key, err := buildTestTemplateKey(seedRoot)
	if err != nil {
		t.Fatalf("构造 v3 缓存键失败: %v", err)
	}
	if hasCachedTemplateKey(v3Key) {
		t.Fatalf("v3 缓存键 %+v 首次使用前不应存在", v3Key)
	}
	missingTmpDir := filepath.Join(t.TempDir(), "nonexistent", "tmp")
	dbFallback := filepath.Join(t.TempDir(), "v3-fallback.db")
	dbRetry1 := filepath.Join(t.TempDir(), "v3-retry-1.db")
	dbRetry2 := filepath.Join(t.TempDir(), "v3-retry-2.db")

	t.Run("same-key-build-failure-fallback", func(t *testing.T) {
		t.Setenv("TMPDIR", missingTmpDir)
		beforeFallback := testTemplateMetrics()
		if err := Run(dbFallback, seedRoot, false); err != nil {
			t.Fatalf("模板构建失败时应自动回退真实迁移并成功: %v", err)
		}
		afterFallback := testTemplateMetrics()
		if afterFallback != beforeFallback {
			t.Fatalf("模板构建失败回退路径不应增加模板计数: before=%+v after=%+v", beforeFallback, afterFallback)
		}
		if hasCachedTemplateKey(v3Key) {
			t.Fatalf("同一缓存键 %+v 构建失败后绝不可滞留在缓存中", v3Key)
		}
		if names := readOfficialRecipeNames(t, dbFallback); len(names) != 1 || names[0] != "配方V3" {
			t.Fatalf("回退真实迁移后期望读取到 配方V3，实际=%v", names)
		}
	})

	retryKey, err := buildTestTemplateKey(seedRoot)
	if err != nil {
		t.Fatalf("恢复 TMPDIR 后重新计算 v3 缓存键失败: %v", err)
	}
	if retryKey != v3Key {
		t.Fatalf("重试阶段必须命中完全相同的缓存键: got=%+v want=%+v", retryKey, v3Key)
	}
	beforeRetry := testTemplateMetrics()
	if err := Run(dbRetry1, seedRoot, false); err != nil {
		t.Fatalf("恢复 TMPDIR 后同一缓存键重试建库失败（疑似缓存被毒化）: %v", err)
	}
	afterRetry := testTemplateMetrics()
	if afterRetry.Builds != beforeRetry.Builds+1 || afterRetry.Applied != beforeRetry.Applied+1 || afterRetry.Hits != beforeRetry.Hits {
		t.Fatalf("同一缓存键恢复后首次建库应触发 Builds+1/Applied+1: before=%+v after=%+v", beforeRetry, afterRetry)
	}
	if !hasCachedTemplateKey(v3Key) {
		t.Fatalf("同一缓存键 %+v 重试成功后应写入缓存", v3Key)
	}
	if names := readOfficialRecipeNames(t, dbRetry1); len(names) != 1 || names[0] != "配方V3" {
		t.Fatalf("同一缓存键重试建库后期望读取到 配方V3，实际=%v", names)
	}

	// 6. 同一缓存键再次建库 -> 应稳定命中内存缓存（Builds 不变，Hits +1，Applied +1）。
	beforeReuse := testTemplateMetrics()
	if err := Run(dbRetry2, seedRoot, false); err != nil {
		t.Fatalf("复用 v3 缓存建库失败: %v", err)
	}
	afterReuse := testTemplateMetrics()
	if afterReuse.Builds != beforeReuse.Builds || afterReuse.Hits != beforeReuse.Hits+1 || afterReuse.Applied != beforeReuse.Applied+1 {
		t.Fatalf("相同缓存键应命中缓存而非重建: before=%+v after=%+v", beforeReuse, afterReuse)
	}
	if names := readOfficialRecipeNames(t, dbRetry2); len(names) != 1 || names[0] != "配方V3" {
		t.Fatalf("复用缓存建库后期望读取到 配方V3，实际=%v", names)
	}
}

func hasCachedTemplateKey(key testTemplateKey) bool {
	globalTestTemplateCache.mu.Lock()
	defer globalTestTemplateCache.mu.Unlock()
	_, ok := globalTestTemplateCache.entries[key]
	return ok
}

func TestTestTemplateConcurrentSamePathPreservesWrites(t *testing.T) {
	t.Setenv(disableTestTemplateEnv, "")
	root := filepath.Clean(filepath.Join("..", "..", "..", "..", "..", ".."))

	// 先预热模板缓存，让后续并发协程在同一时间窗口内同时竞争发布同一个 databasePath。
	warmPath := filepath.Join(t.TempDir(), "warm.db")
	if err := Run(warmPath, root, false); err != nil {
		t.Fatalf("预热模板缓存失败: %v", err)
	}

	const rounds = 3
	const workers = 12
	for round := range rounds {
		dir := t.TempDir()
		samePath := filepath.Join(dir, "shared.db")
		t.Cleanup(func() { database.ClosePath(samePath) })

		before := testTemplateMetrics()
		start := make(chan struct{})
		errCh := make(chan error, workers)
		var wrote atomic.Bool
		var wg sync.WaitGroup

		for i := range workers {
			wg.Add(1)
			go func(idx int) {
				defer wg.Done()
				<-start
				if err := Run(samePath, root, false); err != nil {
					errCh <- fmt.Errorf("round %d worker %d Run 失败: %w", round, idx, err)
					return
				}
				if wrote.CompareAndSwap(false, true) {
					db, err := database.OpenWrite(samePath)
					if err != nil {
						errCh <- fmt.Errorf("round %d 首个写入协程 OpenWrite 失败: %w", round, err)
						return
					}
					_, execErr := db.Exec(`INSERT INTO "SceneAsset"
						("id","workspaceId","title","description","lighting","category","tags","provenance","createdAt","updatedAt")
						VALUES ('same-path-sentinel','local','不可被同路径并发覆盖','desc','soft','general','[]','manual','2026-12-10','2026-12-10')`)
					closeErr := db.Close()
					if execErr != nil {
						errCh <- fmt.Errorf("round %d 写入业务哨兵失败: %w", round, execErr)
						return
					}
					if closeErr != nil {
						errCh <- fmt.Errorf("round %d 关闭写入连接失败: %w", round, closeErr)
						return
					}
				}
			}(i)
		}
		close(start)
		wg.Wait()
		close(errCh)
		for err := range errCh {
			t.Fatal(err)
		}
		if !wrote.Load() {
			t.Fatalf("round %d 没有任何协程完成写入", round)
		}

		after := testTemplateMetrics()
		if gotApplied := after.Applied - before.Applied; gotApplied != 1 {
			t.Fatalf("round %d 同路径并发应仅允许 1 次模板发布，实际 Applied=%d", round, gotApplied)
		}
		if err := database.Check(samePath); err != nil {
			t.Fatalf("round %d database.Check 失败: %v", round, err)
		}
		verifyDB, err := sql.Open("sqlite", database.SQLiteDSN(samePath, "mode=ro&_pragma=busy_timeout(5000)"))
		if err != nil {
			t.Fatalf("round %d 只读打开复核失败: %v", round, err)
		}
		var title string
		err = verifyDB.QueryRow(`SELECT "title" FROM "SceneAsset" WHERE "id"='same-path-sentinel'`).Scan(&title)
		_ = verifyDB.Close()
		if err != nil || title != "不可被同路径并发覆盖" {
			t.Fatalf("round %d 同路径并发写入记录被破坏或丢失: title=%q err=%v", round, title, err)
		}
		leftovers, err := filepath.Glob(filepath.Join(dir, ".beike-migrate-tmpl-*.db"))
		if err != nil || len(leftovers) != 0 {
			t.Fatalf("round %d 同目录残留临时文件: leftovers=%v err=%v", round, leftovers, err)
		}
	}
}

func TestWriteTestTemplateFailsWhenSidecarRemovalBlocked(t *testing.T) {
	dir := t.TempDir()
	dbPath := filepath.Join(dir, "blocked.db")
	// 使用非空目录占据 -wal 路径，模拟非 ErrNotExist 的侧车文件删除失败。
	walDir := dbPath + "-wal"
	if err := os.MkdirAll(walDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(walDir, "blocker"), []byte("busy"), 0o600); err != nil {
		t.Fatal(err)
	}

	err := writeTestTemplate(dbPath, []byte("template-bytes"))
	if err == nil {
		t.Fatal("侧车 -wal 删除失败时 writeTestTemplate 必须返回错误，绝不可静默发布模板")
	}
	if _, statErr := os.Stat(dbPath); !os.IsNotExist(statErr) {
		t.Fatalf("侧车清理失败时目标数据库不应被创建: statErr=%v", statErr)
	}
	leftovers, globErr := filepath.Glob(filepath.Join(dir, ".beike-migrate-tmpl-*.db"))
	if globErr != nil || len(leftovers) != 0 {
		t.Fatalf("writeTestTemplate 失败后不应残留临时文件: leftovers=%v err=%v", leftovers, globErr)
	}
}

func TestWriteTestTemplateConcurrentSamePathSingleWinnerNoOverwrite(t *testing.T) {
	dir := t.TempDir()
	samePath := filepath.Join(dir, "race-publish.db")

	const workers = 16
	payloads := make([][]byte, workers)
	for i := range workers {
		payloads[i] = bytes.Repeat([]byte(fmt.Sprintf("winner-%02d|", i)), 256)
	}

	start := make(chan struct{})
	results := make([]error, workers)
	var wg sync.WaitGroup
	for i := range workers {
		wg.Add(1)
		go func(idx int) {
			defer wg.Done()
			<-start
			results[idx] = writeTestTemplate(samePath, payloads[idx])
		}(i)
	}
	close(start)
	wg.Wait()

	winner := -1
	for i, err := range results {
		if err == nil {
			if winner != -1 {
				t.Fatalf("同路径并发发布出现多个成功者: %d 与 %d", winner, i)
			}
			winner = i
			continue
		}
		if !errors.Is(err, errTestTemplateTargetExists) {
			t.Fatalf("落败协程 %d 期望 errTestTemplateTargetExists，实际: %v", i, err)
		}
	}
	if winner == -1 {
		t.Fatal("同路径并发发布应有且仅有 1 个成功者")
	}

	got, err := os.ReadFile(samePath)
	if err != nil {
		t.Fatalf("读取已发布文件失败: %v", err)
	}
	if !bytes.Equal(got, payloads[winner]) {
		t.Fatalf("文件内容与唯一成功者 %d 不一致，疑似被落败协程覆盖", winner)
	}
	info, err := os.Stat(samePath)
	if err != nil {
		t.Fatal(err)
	}
	if perm := info.Mode().Perm(); perm != 0o600 {
		t.Fatalf("发布文件权限为 %04o，期望 0600", perm)
	}
	leftovers, err := filepath.Glob(filepath.Join(dir, ".beike-migrate-tmpl-*.db"))
	if err != nil || len(leftovers) != 0 {
		t.Fatalf("同路径并发发布后残留临时文件: leftovers=%v err=%v", leftovers, err)
	}
}

func TestProductionMigrateFilesDoNotImportTesting(t *testing.T) {
	entries, err := os.ReadDir(".")
	if err != nil {
		t.Fatal(err)
	}
	fset := token.NewFileSet()
	foundTemplateFile := false
	for _, entry := range entries {
		name := entry.Name()
		if entry.IsDir() || filepath.Ext(name) != ".go" || len(name) > 8 && name[len(name)-8:] == "_test.go" {
			continue
		}
		if name == "test_template.go" {
			foundTemplateFile = true
		}
		fileAST, err := parser.ParseFile(fset, name, nil, parser.ImportsOnly)
		if err != nil {
			t.Fatalf("解析 %s 失败: %v", name, err)
		}
		for _, imp := range fileAST.Imports {
			unquoted, err := strconv.Unquote(imp.Path.Value)
			if err != nil {
				t.Fatalf("解析 import 路径失败 (%s): %v", name, err)
			}
			if unquoted == "testing" {
				t.Fatalf("生产源码 %s 严禁导入 testing 包", name)
			}
		}
	}
	if !foundTemplateFile {
		t.Fatal("缺少生产文件 test_template.go")
	}
}
