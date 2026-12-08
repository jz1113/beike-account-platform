package store

import (
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"meituan-novel-backend/internal/model"
)

func TestRebindPostgresSQL(t *testing.T) {
	cases := []struct {
		in   string
		want string
	}{
		{
			in:   "SELECT * FROM users WHERE username = ? AND status = ?",
			want: "SELECT * FROM users WHERE username = $1 AND status = $2",
		},
		{
			in:   "SELECT '?' AS literal, id FROM t WHERE name = ? AND note = 'it''s ? ok' -- ? ignored\n AND active = ?",
			want: "SELECT '?' AS literal, id FROM t WHERE name = $1 AND note = 'it''s ? ok' -- ? ignored\n AND active = $2",
		},
		{
			in:   `SELECT "col?" FROM tbl /* block ? comment */ WHERE a = ?`,
			want: `SELECT "col?" FROM tbl /* block ? comment */ WHERE a = $1`,
		},
	}
	for i, tc := range cases {
		if got := rebindPostgresSQL(tc.in); got != tc.want {
			t.Fatalf("case %d mismatch:\n got: %s\nwant: %s", i, got, tc.want)
		}
	}
}

func TestPostgresSchemaStaticCheck(t *testing.T) {
	upper := strings.ToUpper(postgresSchemaSQL)
	if strings.Contains(upper, "AUTOINCREMENT") {
		t.Fatal("postgresSchemaSQL 不得包含 SQLite 专有 AUTOINCREMENT")
	}
	if strings.Contains(upper, "INSERT OR IGNORE") {
		t.Fatal("postgresSchemaSQL 不得包含 INSERT OR IGNORE")
	}
	for _, tbl := range []string{
		"users", "books", "chapters", "quark_orgs", "quark_accounts",
		"quark_dedup_keys", "quark_authorizations", "jd_contents", "jd_sku_pool", "jd_visual_assets", "jd_visual_asset_usage_events", "biz_operation_logs",
		"biz_project_registry", "biz_import_templates", "biz_databank_batches", "biz_databank_items", "biz_databank_keys", "platform_pull_configs",
	} {
		if !strings.Contains(postgresSchemaSQL, "CREATE TABLE IF NOT EXISTS "+tbl+" ") {
			t.Fatalf("postgresSchemaSQL 缺少关键表 %s", tbl)
		}
	}
}

// TestConcurrentDedupClaimExactlyOneAccepted 验证 30 并发写入同一夸克达人时至多 1 人成功入库、其余转为重复
func TestConcurrentDedupClaimExactlyOneAccepted(t *testing.T) {
	st, err := New(filepath.Join(t.TempDir(), "concurrent.db"))
	if err != nil {
		t.Fatalf("初始化 Store 失败: %v", err)
	}
	defer st.Close()

	const workers = 30
	orgIDs := make([]int64, workers)
	for i := 0; i < workers; i++ {
		oid, oErr := st.SaveQuarkOrg(model.QuarkOrg{
			Name:   fmt.Sprintf("并发机构_%02d", i),
			Kind:   "SUPPLIER",
			Active: true,
		})
		if oErr != nil {
			t.Fatalf("创建机构 %d 失败: %v", i, oErr)
		}
		orgIDs[i] = oid
	}

	var wg sync.WaitGroup
	var mu sync.Mutex
	acceptedTotal := 0
	duplicateTotal := 0
	errs := make([]error, 0)

	headers := []string{"提报日期", "账号昵称", "账号id", "主页链接", "粉丝量", "作品数", "类目", "提报人"}
	start := make(chan struct{})
	for i := 0; i < workers; i++ {
		i := i
		wg.Add(1)
		go func() {
			defer wg.Done()
			sheetRows := [][]string{
				headers,
				{
					"2026-11-28",
					fmt.Sprintf("并发达人_%d", i),
					"RACE_UID_888",
					"https://www.douyin.com/user/MS4wLjABAAAAraceunique888",
					"12000",
					"80",
					"小说推文",
					fmt.Sprintf("提报员_%d", i),
				},
			}
			<-start
			res, impErr := st.ImportAccountsWorkbook(
				orgIDs[i], 0, int64(100+i), fmt.Sprintf("user_%d", i),
				"SUPPLIER", fmt.Sprintf("race_%d.xlsx", i), fmt.Sprintf("hash_%d", i),
				sheetRows, nil,
			)
			mu.Lock()
			defer mu.Unlock()
			if impErr != nil {
				errs = append(errs, impErr)
				return
			}
			acceptedTotal += res.Accepted
			duplicateTotal += res.Duplicates
		}()
	}

	close(start)
	wg.Wait()

	if len(errs) > 0 {
		t.Fatalf("并发提报出现意外错误: %v", errs)
	}
	if acceptedTotal != 1 || duplicateTotal != workers-1 {
		t.Fatalf("期望仅 1 笔通过、%d 笔判重，实际 accepted=%d duplicates=%d", workers-1, acceptedTotal, duplicateTotal)
	}
	var accCount int
	if err := st.db.QueryRow(`SELECT COUNT(*) FROM quark_accounts`).Scan(&accCount); err != nil || accCount != 1 {
		t.Fatalf("期望 quark_accounts 严格只有 1 条落库记录，实际 count=%d err=%v", accCount, err)
	}
}

func TestPostgresLiveOptional(t *testing.T) {
	pgURL := strings.TrimSpace(os.Getenv("TEST_POSTGRES_URL"))
	if pgURL == "" {
		t.Skip("未配置 TEST_POSTGRES_URL，跳过真实 PostgreSQL 集成测试")
	}
	st, err := NewWithConfig(Config{
		DatabaseURL: pgURL,
		DataDir:     t.TempDir(),
	})
	if err != nil {
		t.Fatalf("连接测试 PostgreSQL 失败: %v", err)
	}
	defer st.Close()
	if st.Dialect() != DialectPostgres {
		t.Fatalf("期望方言=%s，实际=%s", DialectPostgres, st.Dialect())
	}
	if err := st.Ping(); err != nil {
		t.Fatalf("PostgreSQL Ping 失败: %v", err)
	}
}

func TestProductionSeedAndDashboardAnalyticsCompatibility(t *testing.T) {
	t.Setenv("BEIKE_ENV", "production")
	dataRoot := t.TempDir()
	st, err := NewWithConfig(Config{
		DBPath:  filepath.Join(dataRoot, "prod.db"),
		DataDir: dataRoot,
	})
	if err != nil {
		t.Fatalf("初始化生产模式 Store 失败: %v", err)
	}
	defer st.Close()

	cfg, err := st.GetConfig()
	if err != nil {
		t.Fatalf("读取 configs 失败: %v", err)
	}
	if cfg.AppSecret != "" || cfg.AppSeverAuthStaticKey != "" {
		t.Fatalf("生产模式空白库严禁填入默认示例美团密钥，实际 secret=%q static=%q", cfg.AppSecret, cfg.AppSeverAuthStaticKey)
	}

	credFile := filepath.Join(dataRoot, "admin-init-password.txt")
	if _, statErr := os.Stat(credFile); statErr != nil {
		t.Fatalf("生产模式初始超管密码应写入数据目录 %s，实际错误=%v", credFile, statErr)
	}

	if _, qErr := st.GetQuarkDashboardAnalytics(0, "", "", ""); qErr != nil {
		t.Fatalf("GetQuarkDashboardAnalytics 执行失败: %v", qErr)
	}
	if _, mErr := st.GetBizDashboardAnalytics("meituan_novel", 0); mErr != nil {
		t.Fatalf("GetBizDashboardAnalytics(meituan_novel) 执行失败: %v", mErr)
	}
	if _, jErr := st.GetBizDashboardAnalytics("jd_graphic", 0); jErr != nil {
		t.Fatalf("GetBizDashboardAnalytics(jd_graphic) 执行失败: %v", jErr)
	}
}

func TestPostgresDeliveryClaimsOptional(t *testing.T) {
	url := strings.TrimSpace(os.Getenv("TEST_POSTGRES_URL"))
	if url == "" {
		t.Skip("未配置独立测试 PostgreSQL")
	}
	st, err := NewWithConfig(Config{DatabaseURL: url, DataDir: t.TempDir()})
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	key := fmt.Sprintf("delivery-test-%d", time.Now().UnixNano())
	orders, err := st.CreateBizWorkOrdersBatch([]model.BizWorkOrder{{BizLine: "jd_graphic", Title: "待投递工单", IdempotencyKey: key}, {BizLine: "jd_graphic", Title: "待投递工单", IdempotencyKey: key}})
	if err != nil || len(orders) != 2 || orders[0].ID != orders[1].ID {
		t.Fatalf("工单幂等失败 %v", err)
	}
	order := orders[0].ID
	defer st.db.Exec("DELETE FROM biz_work_orders WHERE id=?", order)
	defer st.db.Exec("DELETE FROM delivery_idempotency WHERE user_id=? AND idempotency_key=?", 1, key)
	var calls atomic.Int32
	write := func(w *DeliveryWriter) (string, string, error) {
		calls.Add(1)
		id, err := w.InsertJd(model.JdContentItem{BizType: "graphic", Title: key, AuditStatus: "pending"})
		if err != nil {
			return "", "", err
		}
		return strconv.FormatInt(id, 10), "ok", nil
	}
	defer st.db.Exec("DELETE FROM jd_contents WHERE title=?", key)
	var workers sync.WaitGroup
	for range 6 {
		workers.Add(1)
		go func() {
			defer workers.Done()
			result, err := st.CommitProjectDelivery(1, key, "jd_graphic", order, write)
			if err != nil || result != "ok" {
				t.Errorf("并发回执错误 %v", err)
			}
		}()
	}
	workers.Wait()
	if calls.Load() != 1 {
		t.Fatalf("落库次数 %d", calls.Load())
	}
	if _, err := st.CommitProjectDelivery(1, key+"-other", "jd_graphic", order, write); err == nil {
		t.Fatal("不同键不能重复完成同一工单")
	}
}
