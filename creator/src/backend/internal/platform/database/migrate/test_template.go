package migrate

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"errors"
	"flag"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"

	"beike.local/cloud/src/backend/internal/common/logging"
	"beike.local/cloud/src/backend/internal/platform/database"
)

const disableTestTemplateEnv = "BEIKE_DISABLE_TEST_DB_TEMPLATE"

var (
	errTestTemplateTargetExists = errors.New("目标数据库文件已存在")
	// testTemplatePublishMu 串行化目标路径的“判空 → 清池/清侧车 → 硬链原子发布”极短临界区，
	// 防止同路径并发时后发协程驱逐先发协程的连接池或误删活跃 WAL/SHM。
	testTemplatePublishMu sync.Mutex
)

type testTemplateKey struct {
	cleanRoot   string
	seedAbsPath string
	seedState   string
}

type testTemplateEntry struct {
	done chan struct{}
	data []byte
	err  error
}

type testTemplateStats struct {
	Builds  int64
	Hits    int64
	Applied int64
}

type testTemplateCache struct {
	mu      sync.Mutex
	entries map[testTemplateKey]*testTemplateEntry
	builds  atomic.Int64
	hits    atomic.Int64
	applied atomic.Int64
}

var globalTestTemplateCache = &testTemplateCache{
	entries: map[testTemplateKey]*testTemplateEntry{},
}

func testTemplateMetrics() testTemplateStats {
	return testTemplateStats{
		Builds:  globalTestTemplateCache.builds.Load(),
		Hits:    globalTestTemplateCache.hits.Load(),
		Applied: globalTestTemplateCache.applied.Load(),
	}
}

func resetTestTemplateCacheForTest() {
	globalTestTemplateCache.mu.Lock()
	globalTestTemplateCache.entries = map[testTemplateKey]*testTemplateEntry{}
	globalTestTemplateCache.mu.Unlock()
	globalTestTemplateCache.builds.Store(0)
	globalTestTemplateCache.hits.Store(0)
	globalTestTemplateCache.applied.Store(0)
}

// canUseTestTemplate 判定当前调用是否满足使用进程级只读 SQLite 预迁移模板的安全条件。
// 严禁导入 testing 包，仅通过 go test 注入的 test.v 标志位确保生产二进制永远不会启用此路径。
func canUseTestTemplate(databasePath string, adoptLocal bool) bool {
	if flag.Lookup("test.v") == nil {
		return false
	}
	if adoptLocal {
		return false
	}
	if os.Getenv(disableTestTemplateEnv) == "1" {
		return false
	}
	trimmed := strings.TrimSpace(databasePath)
	if trimmed == "" || trimmed == ":memory:" || strings.HasPrefix(trimmed, "file:") {
		return false
	}
	if _, err := os.Stat(databasePath); !errors.Is(err, os.ErrNotExist) {
		return false
	}
	if _, err := os.Stat(databasePath + ".catalog-reset"); !errors.Is(err, os.ErrNotExist) {
		return false
	}
	return true
}

func buildTestTemplateKey(root string) (testTemplateKey, error) {
	cleanRoot := filepath.Clean(root)
	seedPath := filepath.Join(root, "src/shared/data/officialMasterRecipes.json")
	absSeedPath, err := filepath.Abs(seedPath)
	if err != nil {
		absSeedPath = filepath.Clean(seedPath)
	}
	raw, err := os.ReadFile(seedPath)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return testTemplateKey{
				cleanRoot:   cleanRoot,
				seedAbsPath: absSeedPath,
				seedState:   "missing",
			}, nil
		}
		return testTemplateKey{}, err
	}
	sum := sha256.Sum256(raw)
	return testTemplateKey{
		cleanRoot:   cleanRoot,
		seedAbsPath: absSeedPath,
		seedState:   "sha256:" + hex.EncodeToString(sum[:]),
	}, nil
}

func (c *testTemplateCache) getOrBuild(key testTemplateKey, root string) ([]byte, error) {
	c.mu.Lock()
	if c.entries == nil {
		c.entries = map[testTemplateKey]*testTemplateEntry{}
	}
	if entry, ok := c.entries[key]; ok {
		c.mu.Unlock()
		<-entry.done
		if entry.err != nil || len(entry.data) == 0 {
			if entry.err != nil {
				return nil, entry.err
			}
			return nil, errors.New("预迁移模板数据为空")
		}
		c.hits.Add(1)
		return entry.data, nil
	}
	entry := &testTemplateEntry{done: make(chan struct{})}
	c.entries[key] = entry
	c.mu.Unlock()

	finished := false
	defer func() {
		if !finished {
			c.mu.Lock()
			if c.entries[key] == entry {
				delete(c.entries, key)
			}
			c.mu.Unlock()
			if entry.err == nil {
				entry.err = errors.New("测试数据库模板构建异常中断")
			}
			close(entry.done)
		}
	}()

	data, err := buildTestTemplate(root)
	entry.data = data
	entry.err = err
	if err != nil {
		c.mu.Lock()
		if c.entries[key] == entry {
			delete(c.entries, key)
		}
		c.mu.Unlock()
		finished = true
		close(entry.done)
		return nil, err
	}

	c.builds.Add(1)
	finished = true
	close(entry.done)
	return data, nil
}

func buildTestTemplate(root string) ([]byte, error) {
	tmpDir, err := os.MkdirTemp("", "beike-migrate-tmpl-*")
	if err != nil {
		return nil, err
	}
	defer os.RemoveAll(tmpDir)

	tmplPath := filepath.Join(tmpDir, "template.db")
	db, err := sql.Open("sqlite", database.SQLiteDSN(tmplPath, "_pragma=busy_timeout(10000)"))
	if err != nil {
		return nil, err
	}
	closed := false
	defer func() {
		if !closed {
			_ = db.Close()
		}
	}()

	ctx := context.Background()
	if err := runSchemaAndSeed(ctx, db, tmplPath, root); err != nil {
		return nil, err
	}
	// migrateDatabase 期间需要同时占用主事务连接与 VACUUM INTO 备份连接，
	// 迁移结束后释放多余空闲连接，确保 WAL 截断检查点无并发读快照阻塞。
	db.SetMaxIdleConns(0)

	var busy, logPages, checkpointed int
	if err := db.QueryRowContext(ctx, `PRAGMA wal_checkpoint(TRUNCATE)`).Scan(&busy, &logPages, &checkpointed); err != nil {
		return nil, fmt.Errorf("测试模板 WAL 截断失败: %w", err)
	}
	if busy != 0 {
		return nil, fmt.Errorf("测试模板 WAL 截断未完成: busy=%d log=%d checkpointed=%d", busy, logPages, checkpointed)
	}
	if err := db.Close(); err != nil {
		return nil, fmt.Errorf("关闭测试模板库失败: %w", err)
	}
	closed = true

	if info, statErr := os.Stat(tmplPath + "-wal"); statErr == nil && info.Size() > 0 {
		return nil, fmt.Errorf("测试模板仍存在未合并 WAL 数据 (%d bytes)", info.Size())
	}
	data, err := os.ReadFile(tmplPath)
	if err != nil {
		return nil, err
	}
	if len(data) == 0 {
		return nil, errors.New("测试模板文件为空")
	}
	return data, nil
}

func writeTestTemplate(databasePath string, data []byte) error {
	dir := filepath.Dir(databasePath)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return err
	}

	tmpFile, err := os.CreateTemp(dir, ".beike-migrate-tmpl-*.db")
	if err != nil {
		return err
	}
	tmpPath := tmpFile.Name()
	closed := false
	defer func() {
		if !closed {
			_ = tmpFile.Close()
		}
		_ = os.Remove(tmpPath)
	}()

	if err := tmpFile.Chmod(0o600); err != nil {
		return err
	}
	if _, err := tmpFile.Write(data); err != nil {
		return err
	}
	if err := tmpFile.Sync(); err != nil {
		return err
	}
	if err := tmpFile.Close(); err != nil {
		return err
	}
	closed = true

	return publishTestTemplate(tmpPath, databasePath)
}

func publishTestTemplate(tmpPath, databasePath string) error {
	testTemplatePublishMu.Lock()
	defer testTemplatePublishMu.Unlock()

	if _, statErr := os.Stat(databasePath); statErr == nil {
		return errTestTemplateTargetExists
	} else if !errors.Is(statErr, os.ErrNotExist) {
		return statErr
	}

	database.ClosePath(databasePath)
	for _, suffix := range []string{"-wal", "-shm"} {
		if rmErr := os.Remove(databasePath + suffix); rmErr != nil && !errors.Is(rmErr, os.ErrNotExist) {
			return rmErr
		}
	}
	if err := os.Link(tmpPath, databasePath); err != nil {
		if errors.Is(err, os.ErrExist) {
			return errTestTemplateTargetExists
		}
		return err
	}
	return nil
}

func tryApplyTestTemplate(ctx context.Context, databasePath, root string, adoptLocal bool) bool {
	if !canUseTestTemplate(databasePath, adoptLocal) {
		return false
	}
	key, err := buildTestTemplateKey(root)
	if err != nil {
		return false
	}
	data, err := globalTestTemplateCache.getOrBuild(key, root)
	if err != nil {
		return false
	}
	if err := writeTestTemplate(databasePath, data); err != nil {
		return false
	}
	globalTestTemplateCache.applied.Add(1)
	logging.From(ctx).InfoContext(ctx, "database.migrations_verified", "database_path", databasePath, "template_cached", true)
	return true
}
