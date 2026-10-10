package backfill

import (
	"context"
	"encoding/json"
	"net/url"
	"os"
	"testing"
	"time"

	"beike/internal/platform"

	"github.com/jackc/pgx/v5"
	"github.com/xuri/excelize/v2"
)

func TestApplyEndToEnd(t *testing.T) {
	ownerDSN, appDSN := runtimeDSN(t)
	ctx := context.Background()
	if err := resetTestDatabase(ctx, ownerDSN); err != nil {
		t.Skip(err)
	}
	t.Cleanup(func() {
		if platform.DB != nil {
			platform.DB.Close()
			platform.DB = nil
		}
		resetTestDatabase(context.Background(), ownerDSN)
	})
	testOwner := swapDatabase(t, ownerDSN, "beike_backfill_test")
	testApp := swapDatabase(t, appDSN, "beike_backfill_test")
	t.Setenv("OWNER_DATABASE_URL", testOwner)
	t.Setenv("ADMIN_PASSWORD", "123456")
	t.Setenv("SEED_SAMPLE_ORGS", "false")
	if err := platform.Initialize(ctx); err != nil {
		t.Fatal(err)
	}
	if err := platform.OpenPool(ctx, testApp); err != nil {
		t.Fatal(err)
	}
	actor := seedBackfillFixture(t, ctx)
	path := writeFixture(t)
	now := time.Date(2026, 10, 10, 12, 0, 0, 0, platform.Beijing)
	opt := Options{File: path, OrgID: actor.org, ActorID: actor.user, DataDir: t.TempDir(), Now: now, DryRun: true}
	report, err := Run(ctx, opt)
	if err != nil {
		t.Fatal(err)
	}
	assertReport(t, report)
	if report.ImportBatches[0].ID != 0 || report.DistributionBatchID != 0 {
		t.Fatal("演练不应保留新建 id")
	}
	var accounts int
	if err = platform.Transaction(ctx, platform.User{Role: platform.RoleSuperAdmin}, func(tx pgx.Tx) error {
		return tx.QueryRow(ctx, `SELECT count(*) FROM accounts`).Scan(&accounts)
	}); err != nil {
		t.Fatal(err)
	}
	if accounts != 1 {
		t.Fatalf("演练后应只剩夹具账号，实际 %d", accounts)
	}
	opt.DryRun = false
	opt.DataDir = t.TempDir()
	report, err = Run(ctx, opt)
	if err != nil {
		t.Fatal(err)
	}
	assertReport(t, report)
	if report.DistributionBatchID == 0 || len(report.Reclaimed) != 2 || report.Reclaimed[0].ToSourceRowID == 0 {
		t.Fatalf("正式写入缺少 id: %+v", report.Reclaimed)
	}
	assertStoredBehavior(t, ctx, actor.org)
	if _, err = Run(ctx, opt); err == nil || err.Error() != "该台账已经回填过，不能重复执行" {
		t.Fatal(err)
	}
}

type fixtureActor struct{ org, user int64 }

func seedBackfillFixture(t *testing.T, ctx context.Context) fixtureActor {
	t.Helper()
	var actor fixtureActor
	err := platform.Transaction(ctx, platform.User{Role: platform.RoleSuperAdmin}, func(tx pgx.Tx) error {
		var beike, admin int64
		if err := tx.QueryRow(ctx, `SELECT id FROM organizations WHERE kind='BEIKE'`).Scan(&beike); err != nil {
			return err
		}
		if err := tx.QueryRow(ctx, `SELECT id FROM users WHERE role='SUPER_ADMIN' ORDER BY id LIMIT 1`).Scan(&admin); err != nil {
			return err
		}
		if err := tx.QueryRow(ctx, `INSERT INTO organizations(name,kind) VALUES('荭芯','SUPPLIER') RETURNING id`).Scan(&actor.org); err != nil {
			return err
		}
		if err := tx.QueryRow(ctx, `INSERT INTO users(org_id,username,nickname,password_hash,role,can_import) VALUES($1,'荭芯','荭芯','x','ORG_ADMIN',true) RETURNING id`, actor.org).Scan(&actor.user); err != nil {
			return err
		}
		var otherOrg, otherUser int64
		if err := tx.QueryRow(ctx, `INSERT INTO organizations(name,kind) VALUES('别家','SUPPLIER') RETURNING id`).Scan(&otherOrg); err != nil {
			return err
		}
		if err := tx.QueryRow(ctx, `INSERT INTO users(org_id,username,nickname,password_hash,role,can_import) VALUES($1,'别家','别家','x','OPERATOR',true) RETURNING id`, otherOrg).Scan(&otherUser); err != nil {
			return err
		}
		var historyBatch, historyRow int64
		if err := tx.QueryRow(ctx, `INSERT INTO imports(org_id,actor_id,kind,filename,file_hash,blob_path,state,total,accepted,min_followers,min_followers_douyin,min_followers_xiaohongshu,min_works,batch_day,day_seq) VALUES($1,$2,'HISTORY','历史.xlsx','hist-hash','/tmp/hist.xlsx','COMPLETED',2,2,0,0,0,0,'2026-10-01',1) RETURNING id`, beike, admin).Scan(&historyBatch); err != nil {
			return err
		}
		if err := tx.QueryRow(ctx, `INSERT INTO source_rows(batch_id,org_id,row_no,raw,platform,nickname,account_id,homepage,url_key,outcome) VALUES($1,$2,2,'[]','抖音','历史账号','hist-id','https://www.douyin.com/user/histuser','https://www.douyin.com/user/histuser','ACCEPTED') RETURNING id`, historyBatch, beike).Scan(&historyRow); err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `INSERT INTO dedup_keys(platform,kind,key,source_row_id) VALUES('抖音','ID','hist-id',$1),('抖音','URL','https://www.douyin.com/user/histuser',$1),('抖音','ID','lib-id',$1),('抖音','URL','https://www.douyin.com/user/libuser',$1)`, historyRow); err != nil {
			return err
		}
		var otherBatch, otherRow int64
		if err := tx.QueryRow(ctx, `INSERT INTO imports(org_id,actor_id,kind,filename,file_hash,blob_path,state,total,accepted,min_followers,min_followers_douyin,min_followers_xiaohongshu,min_works,batch_day,day_seq) VALUES($1,$2,'SUPPLIER','别家.xlsx','other-hash','/tmp/other.xlsx','COMPLETED',1,1,0,0,0,0,'2026-10-02',1) RETURNING id`, otherOrg, otherUser).Scan(&otherBatch); err != nil {
			return err
		}
		if err := tx.QueryRow(ctx, `INSERT INTO source_rows(batch_id,org_id,row_no,raw,platform,nickname,account_id,homepage,url_key,outcome) VALUES($1,$2,2,'[]','抖音','别家账号','live-id','https://www.douyin.com/user/liveuser','https://www.douyin.com/user/liveuser','ACCEPTED') RETURNING id`, otherBatch, otherOrg).Scan(&otherRow); err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `INSERT INTO accounts(org_id,actor_id,source_row_id,platform,nickname,account_id,homepage,url_key,status,review_state) VALUES($1,$2,$3,'抖音','别家账号','live-id','https://www.douyin.com/user/liveuser','https://www.douyin.com/user/liveuser','READY','APPROVED')`, otherOrg, otherUser, otherRow); err != nil {
			return err
		}
		_, err := tx.Exec(ctx, `INSERT INTO dedup_keys(platform,kind,key,source_row_id) VALUES('抖音','ID','live-id',$1),('抖音','URL','https://www.douyin.com/user/liveuser',$1)`, otherRow)
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	return actor
}

func writeFixture(t *testing.T) string {
	t.Helper()
	f := excelize.NewFile()
	defer f.Close()
	header := []any{"提报日期", "平台", "账号昵称", "账号id", "主页链接", "粉丝量", "提报人", "备注", "上传日期", "后台审核", "备注", "账号等级", "同步等级时间"}
	if err := f.SetSheetRow("Sheet1", "A1", &header); err != nil {
		t.Fatal(err)
	}
	rows := [][]any{
		{"10.9", "抖音", "捞回", "hist-id", "https://www.douyin.com/user/histuser", "1.5w", "荭芯", "", "10.8", "待审核", "", "", ""},
		{"10.9", "抖音", "通过号", "fresh-id", "https://www.douyin.com/user/freshuser", "89", "荭芯", "", "2026.10.9", "通过", "", "\nS", "2026.10.9"},
		{"9.18", "抖音", "驳回号", "reject-id", "https://www.douyin.com/user/rejectuser", "8600个", "荭芯", "", "9.18", "不通过", "跨平台昵称重复", "", ""},
		{"10.5", "抖音", "待导出", "ready-id", "https://www.douyin.com/user/readyuser", "3000", "红帆", "", "", "", "", "", ""},
		{"10.8", "小红书", "待终审", "pending-id", "https://www.xiaohongshu.com/user/profile/pending", "", "荭芯", "", "未审核", "", "", "", ""},
		{"10.9", "抖音", "库内重复", "lib-id", "https://www.douyin.com/user/libuser", "1w", "荭芯", "", "", "", "", "", ""},
		{"10.9", "小红书", "坏链接", "bad-id", "https://www.xiaohongshu.com/explore/abc", "", "荭芯", "", "", "", "", "", ""},
		{"10.9", "抖音", "损坏主页", "broken-id", "https://www.douyin.com/user/MS4w@1.com :4pm", "2w", "荭芯", "", "10.8", "待审核", "系统审核不通过", "", ""},
		{"10.9", "小红书", "蒲公英", "pgy-id", "https://pgy.xiaohongshu.com/solar/pre-trade/blogger-detail/6004ddc5000000000101e58d?track_id=1", "1200", "荭芯", "", "", "", "", "", ""},
		{"10.9", "抖音", "捞回重复", "hist-id", "https://www.douyin.com/user/histuser", "1w", "荭芯", "", "", "", "", "", ""},
		{"10.9", "抖音", "别家占用", "live-id", "https://www.douyin.com/user/liveuser", "1w", "荭芯", "", "10.9", "待审核", "", "", ""},
	}
	for i, row := range rows {
		axis, _ := excelize.CoordinatesToCellName(1, i+2)
		if err := f.SetSheetRow("Sheet1", axis, &row); err != nil {
			t.Fatal(err)
		}
	}
	path := t.TempDir() + "/ledger.xlsx"
	if err := f.SaveAs(path); err != nil {
		t.Fatal(err)
	}
	return path
}

func assertReport(t *testing.T, report *Report) {
	t.Helper()
	if report.Total != 11 || report.Accepted != 7 || report.Rejected != 1 || report.DuplicateFile != 1 || report.DuplicateLibrary != 2 {
		t.Fatalf("分类不对: %+v", report)
	}
	if report.PendingReview != 1 || report.ReadyExport != 2 || report.Exported != 4 {
		t.Fatalf("状态不对: %+v", report)
	}
	if report.PendingDistribution != 2 || report.CustomerApproved != 1 || report.CustomerRejected != 1 {
		t.Fatalf("客户结果不对: %+v", report)
	}
	if report.ReclaimedRows != 1 || report.ReclaimedKeys != 2 || report.InsertedKeys != 11 || report.BlockedByLiveAccount != 1 {
		t.Fatalf("查重键不对: %+v", report)
	}
	if report.PgyConverted != 1 || report.BrokenHomepageKept != 1 || len(report.ImportBatches) != 4 || len(report.ExportBatches) != 3 {
		t.Fatalf("批次不对: %+v", report)
	}
}

func assertStoredBehavior(t *testing.T, ctx context.Context, org int64) {
	t.Helper()
	err := platform.Transaction(ctx, platform.User{Role: platform.RoleSuperAdmin, OrgID: org}, func(tx pgx.Tx) error {
		var readyDupes int
		if err := tx.QueryRow(ctx, `SELECT count(*) FROM accounts a WHERE a.org_id=$1 AND a.status='READY' AND a.review_state='APPROVED' AND EXISTS(SELECT 1 FROM dedup_keys d WHERE d.platform=a.platform AND d.source_row_id<>a.source_row_id AND ((d.kind='ID' AND d.key=a.account_id) OR (d.kind='URL' AND d.key=a.url_key)))`, org).Scan(&readyDupes); err != nil {
			return err
		}
		if readyDupes != 0 {
			t.Fatal("待导出账号被自己的查重键判成重复")
		}
		var exportSet bool
		var ownerKind string
		if err := tx.QueryRow(ctx, `SELECT d.export_id IS NOT NULL, i.kind FROM dedup_keys d JOIN source_rows s ON s.id=d.source_row_id JOIN imports i ON i.id=s.batch_id WHERE d.platform='抖音' AND d.kind='ID' AND d.key='hist-id'`).Scan(&exportSet, &ownerKind); err != nil {
			return err
		}
		if !exportSet || ownerKind != "SUPPLIER" {
			t.Fatalf("捞回后的键应属于本次交付，实际 %v %s", exportSet, ownerKind)
		}
		var liveOrg string
		if err := tx.QueryRow(ctx, `SELECT o.name FROM dedup_keys d JOIN source_rows s ON s.id=d.source_row_id JOIN organizations o ON o.id=s.org_id WHERE d.key='live-id' AND d.kind='ID'`).Scan(&liveOrg); err != nil {
			return err
		}
		if liveOrg != "别家" {
			t.Fatal("别家的查重键被转走了", liveOrg)
		}
		var level, status, homepage, works string
		var followers *int64
		var created time.Time
		if err := tx.QueryRow(ctx, `SELECT a.customer_level,a.customer_audit_status,a.homepage,a.followers,a.created_at,s.raw->>5 FROM accounts a JOIN source_rows s ON s.id=a.source_row_id WHERE a.account_id='fresh-id'`).Scan(&level, &status, &homepage, &followers, &created, &works); err != nil {
			return err
		}
		if level != "S" || status != customerApproved || followers != nil || works != "" || created.In(platform.Beijing).Format(platform.DateLayout) != "2026-10-09" {
			t.Fatalf("通过号字段不对 %s %s %v %q %s", level, status, followers, works, created)
		}
		if homepage != "https://www.douyin.com/user/freshuser" {
			t.Fatal(homepage)
		}
		var matched int
		if err := tx.QueryRow(ctx, `SELECT count(*) FROM accounts WHERE status='EXPORTED' AND url_key='https://www.douyin.com/user/freshuser'`).Scan(&matched); err != nil {
			return err
		}
		if matched != 1 {
			t.Fatal("已导出账号不能按主页对上")
		}
		var pendingID, pendingSource int64
		if err := tx.QueryRow(ctx, `SELECT id,source_row_id FROM accounts WHERE account_id='pending-id' AND status='READY' AND review_state='PENDING'`).Scan(&pendingID, &pendingSource); err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `UPDATE accounts SET review_state='REJECTED',status='REJECTED',reason='测试驳回' WHERE id=$1`, pendingID); err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `DELETE FROM dedup_keys WHERE source_row_id=$1 AND export_id IS NULL`, pendingSource); err != nil {
			return err
		}
		var pendingKeys, reclaimedKeys int
		if err := tx.QueryRow(ctx, `SELECT count(*) FROM dedup_keys WHERE source_row_id=$1`, pendingSource).Scan(&pendingKeys); err != nil {
			return err
		}
		if err := tx.QueryRow(ctx, `SELECT count(*) FROM dedup_keys WHERE key='hist-id'`).Scan(&reclaimedKeys); err != nil {
			return err
		}
		if pendingKeys != 0 || reclaimedKeys != 1 {
			t.Fatalf("终审释放了不该释放的键 pending=%d reclaimed=%d", pendingKeys, reclaimedKeys)
		}
		var pgyHome string
		if err := tx.QueryRow(ctx, `SELECT homepage FROM accounts WHERE account_id='pgy-id'`).Scan(&pgyHome); err != nil {
			return err
		}
		if pgyHome != "https://www.xiaohongshu.com/user/profile/6004ddc5000000000101e58d" {
			t.Fatal(pgyHome)
		}
		var brokenKeys int
		var brokenURL string
		if err := tx.QueryRow(ctx, `SELECT count(*),max(a.url_key) FROM accounts a JOIN dedup_keys d ON d.source_row_id=a.source_row_id WHERE a.account_id='broken-id'`).Scan(&brokenKeys, &brokenURL); err != nil {
			return err
		}
		if brokenKeys != 1 || brokenURL != "" {
			t.Fatalf("损坏主页应只登记 ID，实际 %d %q", brokenKeys, brokenURL)
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
}

func runtimeDSN(t *testing.T) (string, string) {
	t.Helper()
	body, err := os.ReadFile("../../../.runtime/config.json")
	if err != nil {
		t.Skip(err)
	}
	var cfg struct {
		Owner string `json:"OWNER_DATABASE_URL"`
		App   string `json:"DATABASE_URL"`
	}
	if err = json.Unmarshal(body, &cfg); err != nil || cfg.Owner == "" || cfg.App == "" {
		t.Fatal(err)
	}
	return cfg.Owner, cfg.App
}

func swapDatabase(t *testing.T, dsn, name string) string {
	t.Helper()
	parsed, err := url.Parse(dsn)
	if err != nil {
		t.Fatal(err)
	}
	parsed.Path = "/" + name
	return parsed.String()
}

func resetTestDatabase(ctx context.Context, ownerDSN string) error {
	parsed, err := url.Parse(ownerDSN)
	if err != nil {
		return err
	}
	parsed.Path = "/postgres"
	conn, err := pgx.Connect(ctx, parsed.String())
	if err != nil {
		return err
	}
	defer conn.Close(ctx)
	if _, err = conn.Exec(ctx, `SELECT pg_terminate_backend(pid) FROM pg_stat_activity WHERE datname='beike_backfill_test' AND pid<>pg_backend_pid()`); err != nil {
		return err
	}
	_, err = conn.Exec(ctx, `DROP DATABASE IF EXISTS beike_backfill_test`)
	return err
}
