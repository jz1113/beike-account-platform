package main

import (
	"context"
	"database/sql"
	"encoding/json"
	"flag"
	"fmt"
	"log"
	"os"
	"path/filepath"
	"strings"
	"time"

	_ "github.com/jackc/pgx/v5/stdlib"

	"meituan-novel-backend/internal/quarknorm"
	"meituan-novel-backend/internal/store"
)

type tableCountReport struct {
	SourceTable string `json:"sourceTable"`
	TargetTable string `json:"targetTable"`
	SourceCount int64  `json:"sourceCount"`
	TargetCount int64  `json:"targetCount"`
	Match       bool   `json:"match"`
}

type statusBreakdownRow struct {
	Key         string `json:"key"`
	SourceCount int64  `json:"sourceCount"`
	TargetCount int64  `json:"targetCount"`
	Match       bool   `json:"match"`
}

type migrationReport struct {
	TargetConflict    string               `json:"targetConflict,omitempty"`
	Mode              string               `json:"mode"`
	CheckedAt         string               `json:"checkedAt"`
	SourceReadOnly    bool                 `json:"sourceReadOnly"`
	Tables            []tableCountReport   `json:"tables"`
	StatusBreakdown   []statusBreakdownRow `json:"statusBreakdown,omitempty"`
	StatusDistMatched bool                 `json:"statusDistMatched"`
	UsersMapped       []string             `json:"usersMapped"`
	UploadFilesTotal  int                  `json:"uploadFilesTotal"`
	UploadBytesTotal  int64                `json:"uploadBytesTotal"`
	MissingImportFile int                  `json:"missingImportFiles"`
	AllTablesMatched  bool                 `json:"allTablesMatched"`
	ElapsedSeconds    float64              `json:"elapsedSeconds"`
}

func firstNonEmpty(vals ...string) string {
	for _, v := range vals {
		if strings.TrimSpace(v) != "" {
			return strings.TrimSpace(v)
		}
	}
	return ""
}

func main() {
	sourcePG := flag.String("source-pg", "", "旧夸克 PostgreSQL 连接串（默认读取 SOURCE_PG 环境变量，仅以只读事务访问）")
	targetPG := flag.String("target-pg", "", "新平台 PostgreSQL 连接串（默认读取 TARGET_PG 或 DATABASE_URL，apply 模式写入）")
	sourceFiles := flag.String("source-files", "/srv/beike-platform/app", "旧夸克上传附件目录（只读巡检）")
	targetDataDir := flag.String("target-data-dir", "/mnt/data/beike-aigc/data", "新平台 DATA_DIR")
	mode := flag.String("mode", "dry-run", "运行模式：dry-run（纯只读验证）或 apply（向目标库补录数据并对账，账号冲突须先核对）")
	reportOut := flag.String("report", "", "可选 JSON 报告输出路径")
	flag.Parse()

	srcDSN := firstNonEmpty(*sourcePG, os.Getenv("SOURCE_PG"))
	dstDSN := firstNonEmpty(*targetPG, os.Getenv("TARGET_PG"), os.Getenv("DATABASE_URL"))

	if srcDSN == "" {
		log.Fatal("必须通过 -source-pg 或 SOURCE_PG 环境变量提供源库连接串")
	}
	if *mode != "dry-run" && *mode != "apply" {
		log.Fatalf("无效 -mode=%q，仅支持 dry-run 或 apply", *mode)
	}
	if *mode == "apply" && dstDSN == "" {
		log.Fatal("apply 模式必须通过 -target-pg / TARGET_PG / DATABASE_URL 提供目标库连接串")
	}

	started := time.Now()
	ctx := context.Background()

	// 打开源库并强制在会话层面限制为只读，从引擎层杜绝任何写入可能
	srcDB, err := sql.Open("pgx", srcDSN)
	if err != nil {
		log.Fatalf("连接源库失败: %v", err)
	}
	defer srcDB.Close()
	srcDB.SetMaxOpenConns(2)
	if err := srcDB.PingContext(ctx); err != nil {
		log.Fatalf("连通源库失败: %v", err)
	}

	roTx, err := srcDB.BeginTx(ctx, &sql.TxOptions{ReadOnly: true, Isolation: sql.LevelRepeatableRead})
	if err != nil {
		log.Fatalf("开启源库只读快照事务失败: %v", err)
	}
	defer roTx.Rollback()

	var isRO string
	if err := roTx.QueryRowContext(ctx, `SHOW transaction_read_only`).Scan(&isRO); err != nil || isRO != "on" {
		log.Fatalf("源库未能确认处于只读事务模式 (transaction_read_only=%q, err=%v)", isRO, err)
	}

	rep := migrationReport{
		Mode:           *mode,
		CheckedAt:      time.Now().Format(time.RFC3339),
		SourceReadOnly: true,
	}

	// 1. 只读统计源库 21 张业务表行数与上传附件巡检
	pairs := [][2]string{
		{"organizations", "quark_orgs"},
		{"groups", "quark_groups"},
		{"users", "users"},
		{"settings", "quark_settings"},
		{"import_template_revisions", "quark_import_templates"},
		{"imports", "quark_imports"},
		{"source_rows", "quark_source_rows"},
		{"accounts", "quark_accounts"},
		{"dedup_keys", "quark_dedup_keys"},
		{"account_reviews", "quark_account_reviews"},
		{"exports", "quark_exports"},
		{"export_items", "quark_export_items"},
		{"distribution_batches", "quark_distribution_batches"},
		{"account_customer_edits", "quark_customer_edits"},
		{"rating_calibration_levels", "quark_rating_calibration"},
		{"quark_batches", "quark_batches"},
		{"quark_authorizations", "quark_authorizations"},
		{"quark_auth_library", "quark_auth_library"},
		{"quark_auth_events", "quark_auth_events"},
		{"high_value_accounts", "quark_high_value"},
		{"high_value_events", "quark_hv_events"},
	}

	for _, p := range pairs {
		var cnt int64
		if err := roTx.QueryRowContext(ctx, `SELECT COUNT(*) FROM `+p[0]).Scan(&cnt); err != nil {
			log.Fatalf("统计源表 %s 失败: %v", p[0], err)
		}
		rep.Tables = append(rep.Tables, tableCountReport{
			SourceTable: p[0],
			TargetTable: p[1],
			SourceCount: cnt,
		})
	}

	// 巡检用户映射
	uRows, err := roTx.QueryContext(ctx, `
		SELECT u.id, u.org_id, COALESCE(u.group_id,0), u.username, u.nickname, u.role, COALESCE(o.name,'')
		FROM users u LEFT JOIN organizations o ON o.id = u.org_id ORDER BY u.id ASC`)
	if err != nil {
		log.Fatalf("读取源库用户列表失败: %v", err)
	}
	for uRows.Next() {
		var id, orgID, groupID int64
		var uname, nick, role, orgName string
		if err := uRows.Scan(&id, &orgID, &groupID, &uname, &nick, &role, &orgName); err != nil {
			log.Fatalf("扫描用户行失败: %v", err)
		}
		mUname, mRole, mBiz, mDept, _ := mapUserFields(id, orgID, uname, nick, role, orgName)
		rep.UsersMapped = append(rep.UsersMapped, fmt.Sprintf("id=%d %s(%s) -> username=%s role=%s biz=%s dept=%s orgId=%d grpId=%d",
			id, uname, role, mUname, mRole, mBiz, mDept, mapOrgID(id, orgID), mapGroupID(id, orgID, groupID)))
	}
	if err := uRows.Err(); err != nil {
		uRows.Close()
		log.Fatalf("读取迁移快照失败: %v", err)
	}
	uRows.Close()

	// 巡检附件目录可读性与 imports.blob_path 命中率
	if *sourceFiles != "" {
		if info, err := os.Stat(*sourceFiles); err == nil && info.IsDir() {
			uploadsDir := filepath.Join(*sourceFiles, "uploads")
			if ents, err := os.ReadDir(uploadsDir); err == nil {
				for _, e := range ents {
					if e.IsDir() {
						continue
					}
					rep.UploadFilesTotal++
					if fi, err := e.Info(); err == nil {
						rep.UploadBytesTotal += fi.Size()
					}
				}
			}
			bRows, err := roTx.QueryContext(ctx, `SELECT DISTINCT blob_path FROM imports WHERE blob_path <> ''`)
			if err == nil {
				for bRows.Next() {
					var bp string
					if bRows.Scan(&bp) == nil {
						full := filepath.Join(*sourceFiles, bp)
						if _, sErr := os.Stat(full); sErr != nil {
							// 尝试 uploads/<basename>
							alt := filepath.Join(*sourceFiles, "uploads", filepath.Base(bp))
							if _, aErr := os.Stat(alt); aErr != nil {
								rep.MissingImportFile++
							}
						}
					}
				}
				if err := bRows.Err(); err != nil {
					bRows.Close()
					log.Fatalf("读取迁移快照失败: %v", err)
				}
				bRows.Close()
			}
		}
	}

	if *mode == "dry-run" {
		if explicitTarget := firstNonEmpty(*targetPG, os.Getenv("TARGET_PG")); explicitTarget != "" {
			if err := checkMigrationTarget(ctx, roTx, explicitTarget); err != nil {
				rep.TargetConflict = err.Error()
				rep.ElapsedSeconds = time.Since(started).Seconds()
				printAndSaveReport(rep, *reportOut)
				log.Fatalf("目标预检失败: %v", err)
			}
		}
		rep.ElapsedSeconds = time.Since(started).Seconds()
		printAndSaveReport(rep, *reportOut)
		return
	}

	// ==================== apply 模式：向隔离新库写入并严格逐表对账 ====================
	dstDB, err := sql.Open("pgx", dstDSN)
	if err != nil {
		log.Fatalf("连接目标库失败: %v", err)
	}
	defer dstDB.Close()
	if err := dstDB.PingContext(ctx); err != nil {
		log.Fatalf("连通目标库失败: %v", err)
	}

	// 同一实例、数据库的不同连接串也必须在初始化目标表前拒绝。
	const identitySQL = `SELECT current_database(), COALESCE(inet_server_addr()::text, ''), current_setting('port'), EXTRACT(EPOCH FROM pg_postmaster_start_time())::text`
	var sourceID, targetID [4]string
	if err := roTx.QueryRowContext(ctx, identitySQL).Scan(&sourceID[0], &sourceID[1], &sourceID[2], &sourceID[3]); err != nil {
		log.Fatalf("无法辨认源库: %v", err)
	}
	if err := dstDB.QueryRowContext(ctx, identitySQL).Scan(&targetID[0], &targetID[1], &targetID[2], &targetID[3]); err != nil {
		log.Fatalf("无法辨认目标库: %v", err)
	}
	if srcDSN == dstDSN || sourceID[0] == targetID[0] && sourceID[2] == targetID[2] && sourceID[3] == targetID[3] {
		log.Fatal("源库与目标库相同，取消迁移")
	}

	var emptyBeforeInit bool
	if err := dstDB.QueryRowContext(ctx, `SELECT NOT EXISTS (SELECT 1 FROM pg_class WHERE relnamespace=current_schema()::regnamespace AND relkind IN ('r','p'))`).Scan(&emptyBeforeInit); err != nil {
		log.Fatalf("识别目标库失败: %v", err)
	}
	if emptyBeforeInit {
		st, err := store.NewWithConfig(store.Config{DatabaseURL: dstDSN, DataDir: *targetDataDir, MaxOpenConns: 16})
		if err != nil {
			log.Fatalf("初始化新平台目标库失败: %v", err)
		}
		if err := st.Close(); err != nil {
			log.Fatal(err)
		}
	}
	dst, err := dstDB.BeginTx(ctx, nil)
	if err != nil {
		log.Fatalf("开启目标迁移事务失败: %v", err)
	}
	defer dst.Rollback()
	writer := &migrationTarget{tx: dst}
	if emptyBeforeInit {
		// 新建库只包含 Store 刚生成的两个占位行；在同一事务中用源业务记录初始化。
		if _, err := dst.ExecContext(ctx, `DELETE FROM quark_orgs WHERE id=1 AND name='贝壳'`); err != nil {
			log.Fatal(err)
		}
		if _, err := dst.ExecContext(ctx, `DELETE FROM quark_settings WHERE id=1`); err != nil {
			log.Fatal(err)
		}
	}
	if err := migrateBusinessTables(ctx, roTx, writer, emptyBeforeInit); err != nil {
		rep.TargetConflict = err.Error()
		_ = dst.Rollback()
		printAndSaveReport(rep, *reportOut)
		log.Fatalf("迁移未提交: %v", err)
	}

	// 逐表精确对账
	allOK := true
	for i := range rep.Tables {
		var tCnt int64
		if err := dst.QueryRowContext(ctx, `SELECT COUNT(*) FROM `+rep.Tables[i].TargetTable).Scan(&tCnt); err != nil {
			log.Fatalf("统计目标表 %s 失败: %v", rep.Tables[i].TargetTable, err)
		}
		rep.Tables[i].TargetCount = tCnt
		if rep.Tables[i].TargetTable == "users" {
			// 目标库允许保留其他非夸克业务额外账号，因此目标行数 >= 源行数即对齐
			rep.Tables[i].Match = tCnt >= rep.Tables[i].SourceCount
		} else {
			rep.Tables[i].Match = tCnt == rep.Tables[i].SourceCount
		}
		if !rep.Tables[i].Match {
			allOK = false
		}
	}
	rep.AllTablesMatched = allOK

	// 校验 accounts vs quark_accounts 状态分布一致性
	statusDistOK, breakdown, err := verifyAccountStatusBreakdown(ctx, roTx, dst)
	if err != nil {
		log.Fatalf("核验账号状态分布失败: %v", err)
	}
	rep.StatusBreakdown = breakdown
	rep.StatusDistMatched = statusDistOK
	rep.ElapsedSeconds = time.Since(started).Seconds()
	if !allOK || !statusDistOK {
		_ = dst.Rollback()
		printAndSaveReport(rep, *reportOut)
		log.Fatalf("迁移对账未全部通过（allTablesMatched=%v, statusDistMatched=%v），请核查上述不匹配项！", allOK, statusDistOK)
	}
	// 推进全部 BIGSERIAL 自增序列
	serialTables := []string{
		"users", "quark_orgs", "quark_groups", "quark_imports",
		"quark_source_rows", "quark_accounts", "quark_account_reviews", "quark_exports",
		"quark_distribution_batches", "quark_customer_edits", "quark_authorizations",
		"quark_auth_library", "quark_auth_events", "quark_high_value", "quark_hv_events",
		"quark_batches",
	}
	for _, tbl := range serialTables {
		_, err := dst.ExecContext(ctx, `WITH seq AS (SELECT pg_get_serial_sequence('`+tbl+`','id')::regclass AS name), top AS (SELECT MAX(id) AS id FROM `+tbl+`) SELECT setval(name, id, true) FROM seq, top WHERE id > COALESCE(pg_sequence_last_value(name),0)`)
		if err != nil {
			log.Fatalf("同步序列 %s 失败: %v", tbl, err)
		}
	}

	if err := dst.Commit(); err != nil {
		log.Fatalf("提交目标库迁移失败: %v", err)
	}
	printAndSaveReport(rep, *reportOut)
}

func mapOrgID(userID, orgID int64) int64 {
	if userID == 2 {
		return 0
	}
	return orgID
}

func mapGroupID(userID, orgID, groupID int64) int64 {
	if userID == 2 || orgID <= 1 {
		return 0
	}
	return groupID
}

func mapUserFields(id, orgID int64, uname, nick, srcRole, orgName string) (username, role, bizLine, deptCode, projScopes string) {
	if id == 2 && uname == "18354116822" && nick == "金卓" && orgID == 1 && srcRole == "SUPER_ADMIN" {
		return "金卓", "admin", "ALL", "platform", "*"
	}
	if orgID == 1 && srcRole == "SUPER_ADMIN" {
		return uname, "biz_lead", "quark_account", "ali", "quark_account"
	}
	if srcRole == "ORG_ADMIN" {
		return uname, "biz_lead", "quark_supplier", "supplier", "quark_account"
	}
	return uname, "biz_uploader", "quark_supplier", "supplier", "quark_account"
}

func migrateBusinessTables(ctx context.Context, src *sql.Tx, dst *migrationTarget, fresh bool) error {
	if err := migrateBaseTables(ctx, src, dst, fresh); err != nil {
		return err
	}
	for _, step := range []func(context.Context, *sql.Tx, *migrationTarget) error{migrateImports, migrateSourceRows, migrateAccounts, migrateDedupKeys, migrateReviewExportDist, migrateQuarkAuthAndHV} {
		if err := step(ctx, src, dst); err != nil {
			return err
		}
	}
	return nil
}

func migrateBaseTables(ctx context.Context, src *sql.Tx, dst *migrationTarget, emptyBeforeInit bool) error {
	// 1. organizations -> quark_orgs
	rows, err := src.QueryContext(ctx, `
		SELECT id, name, kind, CASE WHEN active THEN 1 ELSE 0 END, (EXTRACT(EPOCH FROM created_at)*1000)::bigint
		FROM organizations ORDER BY id ASC`)
	if err != nil {
		return err
	}
	for rows.Next() {
		var id, active, createdAt int64
		var name, kind string
		if err := rows.Scan(&id, &name, &kind, &active, &createdAt); err != nil {
			rows.Close()
			return err
		}
		if err := dst.row(ctx, "quark_orgs",
			`id, name, kind, biz_line, project_scopes, active, created_at`,
			id, name, kind, "quark_account", "quark_account", active, createdAt,
		); err != nil {
			rows.Close()
			return err
		}
	}
	if err := rows.Err(); err != nil {
		rows.Close()
		return err
	}
	rows.Close()

	// 2. groups -> quark_groups
	gRows, err := src.QueryContext(ctx, `SELECT id, org_id, name FROM groups ORDER BY id ASC`)
	if err != nil {
		return err
	}
	nowMs := time.Now().UnixMilli()
	for gRows.Next() {
		var id, orgID int64
		var name string
		if err := gRows.Scan(&id, &orgID, &name); err != nil {
			gRows.Close()
			return err
		}
		if err := dst.row(ctx, "quark_groups",
			`id, org_id, name, created_at`,
			id, orgID, name, nowMs,
		); err != nil {
			gRows.Close()
			return err
		}
	}
	if err := gRows.Err(); err != nil {
		gRows.Close()
		return err
	}
	gRows.Close()

	// 只允许移除本次建空库所生成的占位管理员；已经投入使用的目标账号必须保留。
	var hasMappedAdmin bool
	if err := src.QueryRowContext(ctx, `SELECT EXISTS (SELECT 1 FROM users WHERE id=2 AND org_id=1 AND username='18354116822' AND nickname='金卓' AND role='SUPER_ADMIN')`).Scan(&hasMappedAdmin); err != nil {
		return err
	}
	if emptyBeforeInit && hasMappedAdmin && !dst.checkOnly {
		if _, err := dst.tx.ExecContext(ctx, `DELETE FROM users WHERE username = '金卓' AND id = 1 AND last_login_at = 0`); err != nil {
			return err
		}
	}
	uRows, err := src.QueryContext(ctx, `
		SELECT u.id, u.org_id, COALESCE(u.group_id,0), u.username, u.nickname, u.password_hash, u.role,
		       CASE WHEN u.active THEN 1 ELSE 0 END,
		       CASE WHEN u.must_change_password THEN 1 ELSE 0 END,
		       (EXTRACT(EPOCH FROM u.created_at)*1000)::bigint,
		       COALESCE(o.name, '')
		FROM users u LEFT JOIN organizations o ON o.id = u.org_id ORDER BY u.id ASC`)
	if err != nil {
		return err
	}
	for uRows.Next() {
		var id, orgID, groupID, status, mustPwd, createdAt int64
		var uname, nick, pwdHash, srcRole, orgName string
		if err := uRows.Scan(&id, &orgID, &groupID, &uname, &nick, &pwdHash, &srcRole, &status, &mustPwd, &createdAt, &orgName); err != nil {
			uRows.Close()
			return err
		}
		mUname, mRole, mBiz, mDept, mScopes := mapUserFields(id, orgID, uname, nick, srcRole, orgName)
		if id == 2 && mRole != "admin" {
			uRows.Close()
			return fmt.Errorf("旧库成员映射与预期平台管理员身份不符，取消迁移")
		}

		phone := ""
		dept := orgName
		title := "提报人"
		if id == 2 || mRole == "admin" {
			phone = uname
			dept = "平台管理部"
			title = "平台总负责人"
		} else if orgID == 1 {
			dept = "阿里业务部"
			title = "项目主管"
		} else if mRole == "biz_lead" {
			title = "机构管理员"
		}
		if err := dst.row(ctx, "users",
			`id, username, password, salt, nickname, email, phone, department, title, avatar_color, bio, role, biz_line, dept_code, project_scopes, org_id, group_id, status, token_version, must_change_pwd, last_login_at, created_at`,
			id, mUname, pwdHash, "", nick, "", phone, dept, title, "#1677ff", "", mRole, mBiz, mDept, mScopes, mapOrgID(id, orgID), mapGroupID(id, orgID, groupID), status, 0, mustPwd, 0, createdAt,
		); err != nil {
			uRows.Close()
			return err
		}

	}
	if err := uRows.Err(); err != nil {
		uRows.Close()
		return err
	}
	uRows.Close()

	// 4. settings -> quark_settings
	var sID, dy, xhs, bili, works int64
	if err := src.QueryRowContext(ctx, `
		SELECT id, min_followers_douyin, min_followers_xiaohongshu, min_followers_bilibili, min_works
		FROM settings WHERE id = 1`).Scan(&sID, &dy, &xhs, &bili, &works); err != nil {
		return err
	}
	if err := dst.row(ctx, "quark_settings",
		`id, min_followers_douyin, min_followers_xiaohongshu, min_followers_bilibili, min_works`,
		sID, dy, xhs, bili, works,
	); err != nil {
		return err
	}

	// 5. import_template_revisions -> quark_import_templates
	tRows, err := src.QueryContext(ctx, `
		SELECT kind, version, columns::text, workbook, (EXTRACT(EPOCH FROM updated_at)*1000)::bigint
		FROM import_template_revisions ORDER BY kind, version`)
	if err != nil {
		return err
	}
	for tRows.Next() {
		var kind, colsJSON string
		var ver, updatedAt int64
		var wb []byte
		if err := tRows.Scan(&kind, &ver, &colsJSON, &wb, &updatedAt); err != nil {
			tRows.Close()
			return err
		}
		if err := dst.row(ctx, "quark_import_templates",
			`kind, version, columns_json, workbook, updated_at`,
			kind, ver, colsJSON, wb, updatedAt,
		); err != nil {
			tRows.Close()
			return err
		}
	}
	tRows.Close()
	return tRows.Err()
}

func migrateImports(ctx context.Context, src *sql.Tx, dst *migrationTarget) error {
	rows, err := src.QueryContext(ctx, `
		SELECT i.id, i.org_id, COALESCE(i.group_id,0), i.actor_id, COALESCE(u.nickname,''),
		       i.kind, i.filename, i.file_hash, i.state, i.total, i.accepted, i.rejected, i.duplicates, i.keys_added,
		       i.min_followers_douyin, i.min_followers_xiaohongshu, i.min_followers_bilibili, i.min_works,
		       i.error, (EXTRACT(EPOCH FROM i.created_at)*1000)::bigint
		FROM imports i LEFT JOIN users u ON u.id = i.actor_id ORDER BY i.id ASC`)
	if err != nil {
		return err
	}
	defer rows.Close()

	for rows.Next() {
		var id, orgID, groupID, actorID, total, acc, rej, dup, keysAdd, dy, xhs, bili, works, createdAt int64
		var actorName, kind, fname, fhash, state, errMsg string
		if err := rows.Scan(&id, &orgID, &groupID, &actorID, &actorName,
			&kind, &fname, &fhash, &state, &total, &acc, &rej, &dup, &keysAdd,
			&dy, &xhs, &bili, &works, &errMsg, &createdAt); err != nil {
			return err
		}
		if err := dst.row(ctx, "quark_imports",
			`id, org_id, group_id, actor_id, actor_name, kind, filename, file_hash, state, total, accepted, rejected, duplicates, keys_added, min_followers_douyin, min_followers_xiaohongshu, min_followers_bilibili, min_works, error, created_at`,
			id, orgID, groupID, actorID, actorName, kind, fname, fhash, state, total, acc, rej, dup, keysAdd, dy, xhs, bili, works, errMsg, createdAt,
		); err != nil {
			return err
		}
	}
	return rows.Err()
}

func migrateSourceRows(ctx context.Context, src *sql.Tx, dst *migrationTarget) error {
	var lastID int64
	for {
		rows, err := src.QueryContext(ctx, `
			SELECT sr.id, sr.batch_id, sr.org_id, sr.row_no, sr.raw::text, sr.platform, sr.nickname, sr.account_id,
			       sr.homepage, sr.url_key, sr.followers, sr.category, sr.reporter, sr.outcome, sr.reason,
			       COALESCE(to_jsonb(sr)->>'works', ''), COALESCE(i.kind = 'SUPPLIER' AND i.min_works > 0, false)
			FROM source_rows sr LEFT JOIN imports i ON i.id = sr.batch_id
			WHERE sr.id > $1 ORDER BY sr.id ASC LIMIT 2000`, lastID)
		if err != nil {
			return err
		}
		batch := make([][]any, 0, 2000)
		for rows.Next() {
			var id, batchID, orgID, rowNo int64
			var followers *int64
			var requiredWorks bool
			var rawJSON, platform, nick, accID, hp, urlKey, cat, rep, outcome, reason, works string
			if err := rows.Scan(&id, &batchID, &orgID, &rowNo, &rawJSON, &platform, &nick, &accID, &hp, &urlKey, &followers, &cat, &rep, &outcome, &reason, &works, &requiredWorks); err != nil {
				rows.Close()
				return err
			}
			if strings.TrimSpace(works) == "" && requiredWorks {
				works = quarknorm.LegacySupplierWorks(rawJSON, nick, accID, hp, followers, cat, rep)
			}
			batch = append(batch, []any{id, batchID, orgID, rowNo, rawJSON, platform, nick, accID, hp, urlKey, followers, works, cat, rep, outcome, reason})
			lastID = id
		}
		if err := rows.Err(); err != nil {
			rows.Close()
			return err
		}
		rows.Close()
		if len(batch) == 0 {
			break
		}
		if err := dst.batch(ctx, "quark_source_rows",
			`id, batch_id, org_id, row_no, raw_json, platform, nickname, account_id, homepage, url_key, followers, works, category, reporter, outcome, reason`, batch); err != nil {
			return err
		}
	}
	return nil
}

func migrateAccounts(ctx context.Context, src *sql.Tx, dst *migrationTarget) error {
	var lastID int64
	for {
		rows, err := src.QueryContext(ctx, `
			SELECT a.id, a.org_id, COALESCE(a.group_id,0), a.actor_id, COALESCE(sr.batch_id,0), a.source_row_id,
			       a.platform, a.nickname, a.account_id, a.homepage, a.url_key, a.followers,
			       a.category, a.reporter, COALESCE(NULLIF(trim(to_jsonb(a)->>'works'), ''), to_jsonb(sr)->>'works', ''),
			       CASE WHEN imp.kind = 'SUPPLIER' AND imp.min_works > 0 THEN COALESCE(sr.raw::text, '') ELSE '' END,
			       a.status, a.review_state, a.reason,
			       a.customer_level, a.customer_audit_status,
			       COALESCE(to_char(a.distribute_time AT TIME ZONE 'Asia/Shanghai', 'YYYY-MM-DD HH24:MI:SS'), ''),
			       a.customer_reject_reason, a.customer_note,
			       CASE WHEN a.customer_manual THEN 1 ELSE 0 END,
			       COALESCE((EXTRACT(EPOCH FROM a.customer_manual_at)*1000)::bigint, 0),
			       COALESCE((EXTRACT(EPOCH FROM a.distributed_at)*1000)::bigint, 0),
			       COALESCE((EXTRACT(EPOCH FROM imp.created_at)*1000)::bigint, (EXTRACT(EPOCH FROM a.created_at)*1000)::bigint),
			       (EXTRACT(EPOCH FROM a.created_at)*1000)::bigint
			FROM accounts a
			LEFT JOIN source_rows sr ON sr.id = a.source_row_id
			LEFT JOIN imports imp ON imp.id = sr.batch_id
			WHERE a.id > $1 ORDER BY a.id ASC LIMIT 1500`, lastID)
		if err != nil {
			return err
		}
		batch := make([][]any, 0, 1500)
		for rows.Next() {
			var id, orgID, groupID, actorID, batchID, srcRowID, custManual, custManualAt, distAt, importedAt, createdAt int64
			var followers *int64
			var platform, nick, accID, hp, urlKey, cat, rep, works, rawJSON, status, revState, reason, cLevel, cAudit, distTime, cRej, cNote string
			if err := rows.Scan(
				&id, &orgID, &groupID, &actorID, &batchID, &srcRowID,
				&platform, &nick, &accID, &hp, &urlKey, &followers,
				&cat, &rep, &works, &rawJSON, &status, &revState, &reason,
				&cLevel, &cAudit, &distTime, &cRej, &cNote,
				&custManual, &custManualAt, &distAt, &importedAt, &createdAt,
			); err != nil {
				rows.Close()
				return err
			}
			if strings.TrimSpace(works) == "" {
				works = quarknorm.LegacySupplierWorks(rawJSON, nick, accID, hp, followers, cat, rep)
			}
			batch = append(batch, []any{
				id, orgID, groupID, actorID, batchID, srcRowID,
				platform, nick, accID, hp, urlKey, followers, works, cat, rep,
				status, revState, reason, cLevel, cAudit, distTime, cRej, cNote,
				custManual, custManualAt, distAt, importedAt, createdAt,
			})
			lastID = id
		}
		if err := rows.Err(); err != nil {
			rows.Close()
			return err
		}
		rows.Close()
		if len(batch) == 0 {
			break
		}
		if err := dst.batch(ctx, "quark_accounts", `id, org_id, group_id, actor_id, batch_id, source_row_id, platform, nickname, account_id, homepage, url_key, followers, works, category, reporter, status, review_state, reason, customer_level, customer_audit_status, distribute_time, customer_reject_reason, customer_note, customer_manual, customer_manual_at, distributed_at, imported_at, created_at`, batch); err != nil {
			return err
		}
	}
	return nil
}

func migrateDedupKeys(ctx context.Context, src *sql.Tx, dst *migrationTarget) error {
	var lastP, lastK, lastV string
	first := true
	for {
		var rows *sql.Rows
		var err error
		if first {
			rows, err = src.QueryContext(ctx, `
				SELECT platform, kind, key, source_row_id, COALESCE(export_id,0), CASE WHEN confirmed THEN 1 ELSE 0 END
				FROM dedup_keys ORDER BY platform ASC, kind ASC, key ASC LIMIT 4000`)
			first = false
		} else {
			rows, err = src.QueryContext(ctx, `
				SELECT platform, kind, key, source_row_id, COALESCE(export_id,0), CASE WHEN confirmed THEN 1 ELSE 0 END
				FROM dedup_keys WHERE (platform, kind, key) > ($1, $2, $3) ORDER BY platform ASC, kind ASC, key ASC LIMIT 4000`,
				lastP, lastK, lastV)
		}
		if err != nil {
			return err
		}
		batch := make([][]any, 0, 4000)
		for rows.Next() {
			var p, k, v string
			var srcRowID, expID, conf int64
			if err := rows.Scan(&p, &k, &v, &srcRowID, &expID, &conf); err != nil {
				rows.Close()
				return err
			}
			batch = append(batch, []any{p, k, v, srcRowID, expID, conf})
			lastP, lastK, lastV = p, k, v
		}
		if err := rows.Err(); err != nil {
			rows.Close()
			return err
		}
		rows.Close()
		if len(batch) == 0 {
			break
		}
		if err := dst.batch(ctx, "quark_dedup_keys",
			`platform, kind, key_val, source_row_id, export_id, confirmed`, batch); err != nil {
			return err
		}
	}
	return nil
}

func migrateReviewExportDist(ctx context.Context, src *sql.Tx, dst *migrationTarget) error {
	// account_reviews -> quark_account_reviews
	var lastRevID int64
	for {
		rows, err := src.QueryContext(ctx, `
			SELECT r.id, r.account_id, r.org_id, r.actor_id, COALESCE(u.nickname,''), r.decision, r.note,
			       (EXTRACT(EPOCH FROM r.created_at)*1000)::bigint
			FROM account_reviews r LEFT JOIN users u ON u.id = r.actor_id
			WHERE r.id > $1 ORDER BY r.id ASC LIMIT 3000`, lastRevID)
		if err != nil {
			return err
		}
		batch := make([][]any, 0, 3000)
		for rows.Next() {
			var id, accID, orgID, actorID, createdAt int64
			var revName, dec, note string
			if err := rows.Scan(&id, &accID, &orgID, &actorID, &revName, &dec, &note, &createdAt); err != nil {
				rows.Close()
				return err
			}
			batch = append(batch, []any{id, accID, orgID, actorID, revName, dec, note, createdAt})
			lastRevID = id
		}
		if err := rows.Err(); err != nil {
			rows.Close()
			return err
		}
		rows.Close()
		if len(batch) == 0 {
			break
		}
		if err := dst.batch(ctx, "quark_account_reviews",
			`id, account_id, org_id, actor_id, reviewer, decision, note, created_at`, batch); err != nil {
			return err
		}
	}

	// exports -> quark_exports
	expRows, err := src.QueryContext(ctx, `
		SELECT e.id, e.actor_id, COALESCE(u.nickname,''), e.request_key,
		       CASE WHEN e.auto_confirm THEN 1 ELSE 0 END, e.note, e.accepted, e.rejected, e.content,
		       (EXTRACT(EPOCH FROM e.created_at)*1000)::bigint
		FROM exports e LEFT JOIN users u ON u.id = e.actor_id ORDER BY e.id ASC`)
	if err != nil {
		return err
	}
	for expRows.Next() {
		var id, actorID, autoConf, acc, rej, createdAt int64
		var actorName, reqKey, note string
		var content []byte
		if err := expRows.Scan(&id, &actorID, &actorName, &reqKey, &autoConf, &note, &acc, &rej, &content, &createdAt); err != nil {
			expRows.Close()
			return err
		}
		if err := dst.row(ctx, "quark_exports",
			`id, actor_id, actor_name, request_key, auto_confirm, note, accepted, rejected, org_name, content, created_at`,
			id, actorID, actorName, reqKey, autoConf, note, acc, rej, "", content, createdAt,
		); err != nil {
			expRows.Close()
			return err
		}
	}
	if err := expRows.Err(); err != nil {
		expRows.Close()
		return err
	}
	expRows.Close()

	// export_items -> quark_export_items
	var lastExpID, lastAccID int64
	first := true
	for {
		var rows *sql.Rows
		if first {
			rows, err = src.QueryContext(ctx, `SELECT export_id, account_id FROM export_items ORDER BY export_id ASC, account_id ASC LIMIT 5000`)
			first = false
		} else {
			rows, err = src.QueryContext(ctx, `SELECT export_id, account_id FROM export_items WHERE (export_id, account_id) > ($1, $2) ORDER BY export_id ASC, account_id ASC LIMIT 5000`, lastExpID, lastAccID)
		}
		if err != nil {
			return err
		}
		batch := make([][]any, 0, 5000)
		for rows.Next() {
			var eid, aid int64
			if err := rows.Scan(&eid, &aid); err != nil {
				rows.Close()
				return err
			}
			batch = append(batch, []any{eid, aid})
			lastExpID, lastAccID = eid, aid
		}
		if err := rows.Err(); err != nil {
			rows.Close()
			return err
		}
		rows.Close()
		if len(batch) == 0 {
			break
		}
		if err := dst.batch(ctx, "quark_export_items",
			`export_id, account_id`, batch); err != nil {
			return err
		}
	}

	// distribution_batches -> quark_distribution_batches
	dRows, err := src.QueryContext(ctx, `
		SELECT d.id, d.actor_id, COALESCE(u.nickname,''), d.filename, d.total, d.matched, d.synced, d.approved, d.rejected,
		       (EXTRACT(EPOCH FROM d.created_at)*1000)::bigint
		FROM distribution_batches d LEFT JOIN users u ON u.id = d.actor_id ORDER BY d.id ASC`)
	if err != nil {
		return err
	}
	for dRows.Next() {
		var id, actorID, total, matched, synced, approved, rejected, createdAt int64
		var actorName, filename string
		if err := dRows.Scan(&id, &actorID, &actorName, &filename, &total, &matched, &synced, &approved, &rejected, &createdAt); err != nil {
			dRows.Close()
			return err
		}
		if err := dst.row(ctx, "quark_distribution_batches",
			`id, actor_id, actor_name, filename, total, matched, synced, skipped_unexported, approved, rejected, created_at`,
			id, actorID, actorName, filename, total, matched, synced, 0, approved, rejected, createdAt,
		); err != nil {
			dRows.Close()
			return err
		}
	}
	if err := dRows.Err(); err != nil {
		dRows.Close()
		return err
	}
	dRows.Close()

	// account_customer_edits -> quark_customer_edits
	eRows, err := src.QueryContext(ctx, `
		SELECT e.id, e.account_id, e.org_id, e.actor_id, COALESCE(u.nickname,''), e.source, e.before::text, e.after::text, e.reason,
		       (EXTRACT(EPOCH FROM e.created_at)*1000)::bigint
		FROM account_customer_edits e LEFT JOIN users u ON u.id = e.actor_id ORDER BY e.id ASC`)
	if err != nil {
		return err
	}
	for eRows.Next() {
		var id, accID, orgID, actorID, createdAt int64
		var actorName, source, beforeJSON, afterJSON, reason string
		if err := eRows.Scan(&id, &accID, &orgID, &actorID, &actorName, &source, &beforeJSON, &afterJSON, &reason, &createdAt); err != nil {
			eRows.Close()
			return err
		}
		if err := dst.row(ctx, "quark_customer_edits",
			`id, account_id, org_id, actor_id, actor_name, source, before_json, after_json, reason, created_at`,
			id, accID, orgID, actorID, actorName, source, beforeJSON, afterJSON, reason, createdAt,
		); err != nil {
			eRows.Close()
			return err
		}
	}
	if err := eRows.Err(); err != nil {
		eRows.Close()
		return err
	}
	eRows.Close()

	// rating_calibration_levels -> quark_rating_calibration
	rcRows, err := src.QueryContext(ctx, `
		SELECT url_key, platform, homepage, nickname, level, audit_status,
		       (EXTRACT(EPOCH FROM updated_at)*1000)::bigint
		FROM rating_calibration_levels`)
	if err != nil {
		return err
	}
	rcBatch := make([][]any, 0, 1000)
	for rcRows.Next() {
		var uk, p, hp, nick, lvl, st string
		var upd int64
		if err := rcRows.Scan(&uk, &p, &hp, &nick, &lvl, &st, &upd); err != nil {
			rcRows.Close()
			return err
		}
		rcBatch = append(rcBatch, []any{uk, p, hp, nick, lvl, st, upd})
		if len(rcBatch) >= 1000 {
			if err := dst.batch(ctx, "quark_rating_calibration",
				`url_key, platform, homepage, nickname, level, audit_status, updated_at`, rcBatch); err != nil {
				rcRows.Close()
				return err
			}
			rcBatch = rcBatch[:0]
		}
	}
	if err := rcRows.Err(); err != nil {
		rcRows.Close()
		return err
	}
	rcRows.Close()
	if len(rcBatch) > 0 {
		if err := dst.batch(ctx, "quark_rating_calibration",
			`url_key, platform, homepage, nickname, level, audit_status, updated_at`, rcBatch); err != nil {
			return err
		}
	}
	return nil
}

func migrateQuarkAuthAndHV(ctx context.Context, src *sql.Tx, dst *migrationTarget) error {
	// quark_batches
	bRows, err := src.QueryContext(ctx, `
		SELECT qb.id, qb.org_id, qb.kind, qb.filename, COALESCE(o.name,''), COALESCE(u.nickname,''),
		       qb.total, qb.matched, qb.created_count, qb.rejected, qb.sheet_issues, qb.exceptions::text,
		       (EXTRACT(EPOCH FROM qb.created_at)*1000)::bigint
		FROM quark_batches qb
		LEFT JOIN organizations o ON o.id = qb.org_id
		LEFT JOIN users u ON u.id = qb.actor_id ORDER BY qb.id ASC`)
	if err != nil {
		return err
	}
	for bRows.Next() {
		var id, orgID, total, matched, createdCnt, rej, issues, createdAt int64
		var kind, fname, supName, opName, exJSON string
		if err := bRows.Scan(&id, &orgID, &kind, &fname, &supName, &opName, &total, &matched, &createdCnt, &rej, &issues, &exJSON, &createdAt); err != nil {
			bRows.Close()
			return err
		}
		if err := dst.row(ctx, "quark_batches",
			`id, org_id, kind, filename, supplier_name, operator_name, total, matched, created_count, rejected, sheet_issues, exceptions_json, created_at`,
			id, orgID, kind, fname, supName, opName, total, matched, createdCnt, rej, issues, exJSON, createdAt,
		); err != nil {
			bRows.Close()
			return err
		}
	}
	if err := bRows.Err(); err != nil {
		bRows.Close()
		return err
	}
	bRows.Close()

	// quark_authorizations
	var lastAuthID int64
	for {
		rows, err := src.QueryContext(ctx, `
			SELECT qa.id, qa.org_id, COALESCE(o.name,''), qa.nature, qa.reporter, qa.quark_nickname, qa.quark_id,
			       qa.domain, qa.platform, qa.external_nickname, qa.external_id, qa.homepage, qa.url_key,
			       qa.supplier_level,
			       COALESCE(to_char(qa.submit_auth_at AT TIME ZONE 'Asia/Shanghai', 'YYYY-MM-DD HH24:MI:SS'), ''),
			       COALESCE(to_char(qa.linked_at AT TIME ZONE 'Asia/Shanghai', 'YYYY-MM-DD HH24:MI:SS'), ''),
			       qa.auth_douyin, qa.auth_xiaohongshu, qa.auth_dianping, qa.auth_ctrip,
			       qa.customer_level, qa.account_level, CASE WHEN qa.account_level_manual THEN 1 ELSE 0 END,
			       qa.source,
			       (EXTRACT(EPOCH FROM qa.created_at)*1000)::bigint,
			       (EXTRACT(EPOCH FROM qa.updated_at)*1000)::bigint
			FROM quark_authorizations qa
			LEFT JOIN organizations o ON o.id = qa.org_id
			WHERE qa.id > $1 ORDER BY qa.id ASC LIMIT 1500`, lastAuthID)
		if err != nil {
			return err
		}
		batch := make([][]any, 0, 1500)
		for rows.Next() {
			var id, orgID, manual, createdAt, updatedAt int64
			var supName, nature, rep, qNick, qID, dom, plat, eNick, eID, hp, uk, sLvl, subAt, lnkAt, aDy, aXhs, aDp, aCt, cLvl, aLvl, srcKind string
			if err := rows.Scan(&id, &orgID, &supName, &nature, &rep, &qNick, &qID, &dom, &plat, &eNick, &eID, &hp, &uk,
				&sLvl, &subAt, &lnkAt, &aDy, &aXhs, &aDp, &aCt, &cLvl, &aLvl, &manual, &srcKind, &createdAt, &updatedAt); err != nil {
				rows.Close()
				return err
			}
			batch = append(batch, []any{
				id, orgID, supName, nature, rep, qNick, qID, dom, plat, eNick, eID, hp, uk,
				sLvl, subAt, lnkAt, aDy, aXhs, aDp, aCt, cLvl, aLvl, manual, "approved", "", srcKind, createdAt, updatedAt,
			})
			lastAuthID = id
		}
		if err := rows.Err(); err != nil {
			rows.Close()
			return err
		}
		rows.Close()
		if len(batch) == 0 {
			break
		}
		if err := dst.batch(ctx, "quark_authorizations",
			`id, org_id, supplier_name, nature, reporter, quark_nickname, quark_id, domain, platform, external_nickname, external_id, homepage, url_key, supplier_level, submit_auth_at, linked_at, auth_douyin, auth_xiaohongshu, auth_dianping, auth_ctrip, customer_level, account_level, account_level_manual, audit_status, audit_note, source, created_at, updated_at`, batch); err != nil {
			return err
		}
	}

	// quark_auth_library
	var lastLibID int64
	for {
		rows, err := src.QueryContext(ctx, `
			SELECT id, platform, url_key, homepage, external_id, account_name, author_name, domain, customer_level,
			       COALESCE(to_char(submit_auth_at AT TIME ZONE 'Asia/Shanghai', 'YYYY-MM-DD HH24:MI:SS'), ''),
			       COALESCE(to_char(linked_at AT TIME ZONE 'Asia/Shanghai', 'YYYY-MM-DD HH24:MI:SS'), ''),
			       auth_douyin, auth_xiaohongshu, auth_dianping, auth_ctrip,
			       COALESCE(batch_id, 0), filename, (EXTRACT(EPOCH FROM updated_at)*1000)::bigint
			FROM quark_auth_library WHERE id > $1 ORDER BY id ASC LIMIT 2000`, lastLibID)
		if err != nil {
			return err
		}
		batch := make([][]any, 0, 2000)
		for rows.Next() {
			var id, batchID, updatedAt int64
			var plat, uk, hp, eid, accName, autName, dom, cLvl, subAt, lnkAt, aDy, aXhs, aDp, aCt, fname string
			if err := rows.Scan(&id, &plat, &uk, &hp, &eid, &accName, &autName, &dom, &cLvl,
				&subAt, &lnkAt, &aDy, &aXhs, &aDp, &aCt, &batchID, &fname, &updatedAt); err != nil {
				rows.Close()
				return err
			}
			batch = append(batch, []any{id, plat, uk, hp, eid, accName, autName, dom, cLvl, subAt, lnkAt, aDy, aXhs, aDp, aCt, batchID, fname, updatedAt})
			lastLibID = id
		}
		if err := rows.Err(); err != nil {
			rows.Close()
			return err
		}
		rows.Close()
		if len(batch) == 0 {
			break
		}
		if err := dst.batch(ctx, "quark_auth_library",
			`id, platform, url_key, homepage, external_id, account_name, author_name, domain, customer_level, submit_auth_at, linked_at, auth_douyin, auth_xiaohongshu, auth_dianping, auth_ctrip, batch_id, filename, updated_at`, batch); err != nil {
			return err
		}
	}

	// quark_auth_events
	var lastEvtID int64
	for {
		rows, err := src.QueryContext(ctx, `
			SELECT qae.id, qae.authorization_id, COALESCE(u.nickname,''), qae.action, COALESCE(qae.after::text, ''),
			       (EXTRACT(EPOCH FROM qae.created_at)*1000)::bigint
			FROM quark_auth_events qae LEFT JOIN users u ON u.id = qae.actor_id
			WHERE qae.id > $1 ORDER BY qae.id ASC LIMIT 2000`, lastEvtID)
		if err != nil {
			return err
		}
		batch := make([][]any, 0, 2000)
		for rows.Next() {
			var id, authID, createdAt int64
			var actorName, action, detail string
			if err := rows.Scan(&id, &authID, &actorName, &action, &detail, &createdAt); err != nil {
				rows.Close()
				return err
			}
			batch = append(batch, []any{id, authID, actorName, action, detail, createdAt})
			lastEvtID = id
		}
		if err := rows.Err(); err != nil {
			rows.Close()
			return err
		}
		rows.Close()
		if len(batch) == 0 {
			break
		}
		if err := dst.batch(ctx, "quark_auth_events",
			`id, authorization_id, actor_name, action, detail, created_at`, batch); err != nil {
			return err
		}
	}

	// high_value_accounts -> quark_high_value
	hvRows, err := src.QueryContext(ctx, `
		SELECT hv.id, hv.platform, hv.nickname, hv.homepage, hv.url_key, hv.external_id,
		       COALESCE(hv.assigned_org_id, 0), COALESCE(o.name, ''),
		       COALESCE((EXTRACT(EPOCH FROM hv.assigned_at)*1000)::bigint, 0),
		       hv.note, (EXTRACT(EPOCH FROM hv.updated_at)*1000)::bigint
		FROM high_value_accounts hv LEFT JOIN organizations o ON o.id = hv.assigned_org_id
		ORDER BY hv.id ASC`)
	if err != nil {
		return err
	}
	for hvRows.Next() {
		var id, assOrgID, assAt, updAt int64
		var plat, nick, hp, uk, eid, assSup, note string
		if err := hvRows.Scan(&id, &plat, &nick, &hp, &uk, &eid, &assOrgID, &assSup, &assAt, &note, &updAt); err != nil {
			hvRows.Close()
			return err
		}
		if err := dst.row(ctx, "quark_high_value",
			`id, platform, nickname, homepage, url_key, external_id, assigned_org_id, assigned_supplier, assigned_at, note, updated_at`,
			id, plat, nick, hp, uk, eid, assOrgID, assSup, assAt, note, updAt,
		); err != nil {
			hvRows.Close()
			return err
		}
	}
	if err := hvRows.Err(); err != nil {
		hvRows.Close()
		return err
	}
	hvRows.Close()

	// high_value_events -> quark_hv_events
	hveRows, err := src.QueryContext(ctx, `
		SELECT hve.id, hve.account_id, COALESCE(u.nickname,''), hve.action,
		       COALESCE(fo.name,''), COALESCE(to_o.name,''), hve.note,
		       (EXTRACT(EPOCH FROM hve.created_at)*1000)::bigint
		FROM high_value_events hve
		LEFT JOIN users u ON u.id = hve.actor_id
		LEFT JOIN organizations fo ON fo.id = hve.from_org_id
		LEFT JOIN organizations to_o ON to_o.id = hve.to_org_id
		ORDER BY hve.id ASC`)
	if err != nil {
		return err
	}
	for hveRows.Next() {
		var id, accID, createdAt int64
		var actorName, action, fromOrg, toOrg, note string
		if err := hveRows.Scan(&id, &accID, &actorName, &action, &fromOrg, &toOrg, &note, &createdAt); err != nil {
			hveRows.Close()
			return err
		}
		if err := dst.row(ctx, "quark_hv_events",
			`id, account_id, actor_name, action, from_org, to_org, note, created_at`,
			id, accID, actorName, action, fromOrg, toOrg, note, createdAt,
		); err != nil {
			hveRows.Close()
			return err
		}
	}
	hveRows.Close()
	return hveRows.Err()
}

func verifyAccountStatusBreakdown(ctx context.Context, src *sql.Tx, dst *sql.Tx) (bool, []statusBreakdownRow, error) {
	srcMap := map[string]int64{}
	sRows, err := src.QueryContext(ctx, `SELECT status, review_state, customer_audit_status, COUNT(*) FROM accounts GROUP BY 1,2,3`)
	if err != nil {
		return false, nil, err
	}
	for sRows.Next() {
		var st, rev, cust string
		var cnt int64
		if err := sRows.Scan(&st, &rev, &cust, &cnt); err != nil {
			sRows.Close()
			return false, nil, err
		}
		srcMap[st+"|"+rev+"|"+cust] = cnt
	}
	if err := sRows.Err(); err != nil {
		sRows.Close()
		return false, nil, err
	}
	sRows.Close()

	dstMap := map[string]int64{}
	dRows, err := dst.QueryContext(ctx, `SELECT status, review_state, customer_audit_status, COUNT(*) FROM quark_accounts GROUP BY 1,2,3`)
	if err != nil {
		return false, nil, err
	}
	for dRows.Next() {
		var st, rev, cust string
		var cnt int64
		if err := dRows.Scan(&st, &rev, &cust, &cnt); err != nil {
			dRows.Close()
			return false, nil, err
		}
		dstMap[st+"|"+rev+"|"+cust] = cnt
	}
	if err := dRows.Err(); err != nil {
		dRows.Close()
		return false, nil, err
	}
	dRows.Close()

	seen := map[string]bool{}
	var out []statusBreakdownRow
	allOK := true
	for k, sc := range srcMap {
		seen[k] = true
		dc := dstMap[k]
		ok := sc == dc
		if !ok {
			allOK = false
		}
		out = append(out, statusBreakdownRow{Key: k, SourceCount: sc, TargetCount: dc, Match: ok})
	}
	for k, dc := range dstMap {
		if seen[k] {
			continue
		}
		allOK = false
		out = append(out, statusBreakdownRow{Key: k, SourceCount: 0, TargetCount: dc, Match: false})
	}
	return allOK, out, nil
}

func printAndSaveReport(rep migrationReport, reportOut string) {
	fmt.Printf("=== 夸克历史库无损迁移与对账报告 [%s] ===\n", rep.Mode)
	fmt.Printf("只读保护: %v | 耗时: %.2fs | 附件数: %d (%.2f MB) | 缺失Import文件: %d\n",
		rep.SourceReadOnly, rep.ElapsedSeconds, rep.UploadFilesTotal, float64(rep.UploadBytesTotal)/(1024*1024), rep.MissingImportFile)
	for _, u := range rep.UsersMapped {
		fmt.Println("  USER:", u)
	}
	fmt.Println("--- 表级行数对账 ---")
	for _, t := range rep.Tables {
		if rep.Mode == "dry-run" {
			fmt.Printf("  %-26s -> %-26s : source=%d\n", t.SourceTable, t.TargetTable, t.SourceCount)
		} else {
			status := "MATCH"
			if !t.Match {
				status = "MISMATCH"
			}
			fmt.Printf("  %-26s -> %-26s : source=%d target=%d [%s]\n", t.SourceTable, t.TargetTable, t.SourceCount, t.TargetCount, status)
		}
	}
	if len(rep.StatusBreakdown) > 0 {
		fmt.Printf("--- 账号状态分布校验 (matched=%v, 组合数=%d) ---\n", rep.StatusDistMatched, len(rep.StatusBreakdown))
	}
	if reportOut != "" {
		raw, err := json.MarshalIndent(rep, "", "  ")
		if err != nil {
			log.Fatalf("生成 JSON 报告失败: %v", err)
		}
		if err := os.WriteFile(reportOut, raw, 0o600); err != nil {
			log.Fatalf("保存 JSON 报告失败: %v", err)
		}
		fmt.Printf("JSON 报告已写入: %s\n", reportOut)
	}
}
