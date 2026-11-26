package quarkauth

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"path/filepath"
	"strings"
	"time"
	"unicode/utf8"

	"beike/internal/platform"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
)

const (
	sourceSupplier = "SUPPLIER"
	sourceCustomer = "CUSTOMER"
)

type record struct {
	ID                 int64
	OrgID              int64
	Nature             string
	Reporter           string
	QuarkNickname      string
	QuarkID            string
	Domain             string
	Platform           string
	ExternalNickname   string
	ExternalID         string
	Homepage           string
	URLKey             string
	SupplierLevel      string
	SupplierSubmitText string
	SubmitAuthAt       *time.Time
	LinkedAt           *time.Time
	AuthDouyin         string
	AuthXiaohongshu    string
	AuthDianping       string
	AuthCtrip          string
	CustomerLevel      string
	AccountLevel       string
	AccountLevelManual bool
	ScreenshotKey      string
	Source             string
	UpdatedAt          time.Time
}

const recordCols = `id,org_id,nature,reporter,quark_nickname,quark_id,domain,platform,external_nickname,external_id,homepage,url_key,supplier_level,supplier_submit_text,submit_auth_at,linked_at,auth_douyin,auth_xiaohongshu,auth_dianping,auth_ctrip,customer_level,account_level,account_level_manual,screenshot_key,source,updated_at`

func prefixedRecordCols(alias string) string {
	cols := strings.Split(recordCols, ",")
	for i, c := range cols {
		cols[i] = alias + "." + c
	}
	return strings.Join(cols, ",")
}

func scanRecord(row pgx.Row) (record, error) {
	var item record
	err := row.Scan(
		&item.ID, &item.OrgID, &item.Nature, &item.Reporter, &item.QuarkNickname, &item.QuarkID, &item.Domain,
		&item.Platform, &item.ExternalNickname, &item.ExternalID, &item.Homepage, &item.URLKey, &item.SupplierLevel,
		&item.SupplierSubmitText, &item.SubmitAuthAt, &item.LinkedAt, &item.AuthDouyin, &item.AuthXiaohongshu,
		&item.AuthDianping, &item.AuthCtrip, &item.CustomerLevel, &item.AccountLevel, &item.AccountLevelManual, &item.ScreenshotKey, &item.Source, &item.UpdatedAt,
	)
	return item, err
}

func snapshot(item record) map[string]any {
	return map[string]any{
		"org_id": item.OrgID, "nature": item.Nature, "quark_id": item.QuarkID, "quark_nickname": item.QuarkNickname,
		"platform": item.Platform, "external_id": item.ExternalID, "homepage": item.Homepage,
		"submit_auth_at": formatTime(item.SubmitAuthAt), "linked_at": formatTime(item.LinkedAt),
		"auth_douyin": item.AuthDouyin, "auth_xiaohongshu": item.AuthXiaohongshu,
		"auth_dianping": item.AuthDianping, "auth_ctrip": item.AuthCtrip,
		"customer_level": item.CustomerLevel, "account_level": item.AccountLevel, "screenshot_key": item.ScreenshotKey, "source": item.Source,
	}
}

func formatTime(value *time.Time) string {
	if value == nil {
		return ""
	}
	return value.In(shanghai()).Format("2006-01-02 15:04:05")
}

func shanghai() *time.Location {
	loc, err := time.LoadLocation("Asia/Shanghai")
	if err != nil {
		return time.FixedZone("CST", 8*3600)
	}
	return loc
}

type applyResult struct {
	BatchID     int64 `json:"batch_id"`
	Total       int   `json:"total"`
	Matched     int   `json:"matched"`
	Created     int   `json:"created"`
	Rejected    int   `json:"rejected"`
	Pending     int   `json:"pending"`
	SheetIssues int   `json:"sheet_issues"`
}

// Serialize authorization writes upstream of row locks. All readers keep using
// MVCC, and even a full workbook uses only one advisory lock. Single submissions
// and manual confirmations work on the same records and must join this order.
func lockAuthorizationWrites(ctx context.Context, tx pgx.Tx) error {
	_, err := tx.Exec(ctx, `SELECT pg_advisory_xact_lock(9811201)`)
	return err
}

func loadCandidates(ctx context.Context, tx pgx.Tx, platformName, urlKey, externalID, quarkID string) ([]record, error) {
	rows, err := tx.Query(ctx, `SELECT `+recordCols+` FROM quark_authorizations WHERE (platform=$1 AND url_key=$2) OR (platform=$1 AND $3<>'' AND external_id=$3) OR ($4<>'' AND quark_id=$4) FOR UPDATE`, platformName, urlKey, externalID, quarkID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []record{}
	for rows.Next() {
		item, err := scanRecord(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, item)
	}
	return out, rows.Err()
}

func isUnclaimedRecord(c record) bool {
	return c.Nature == "" || (c.Source == sourceCustomer && c.QuarkID == "")
}

// supplierAction 决定供应商行是更新、自动认领客户表记录，还是新建。
// 供应商不再手动选性质，按平台+主页匹配既有记录：已属本机构（含已自动校准为高价值的）走更新，未认领的客户表记录直接走自动认领。
func supplierAction(cands []record, in SupplierRow, orgID int64) (string, *record, string) {
	for _, cand := range cands {
		sameURL := cand.Platform == in.Platform && cand.URLKey == in.URLKey
		if cand.QuarkID == in.QuarkID && (!sameURL || isUnclaimedRecord(cand)) {
			return "", nil, "夸克ID已存在"
		}
	}
	var owned, unclaimed *record
	otherOwned := false
	for i := range cands {
		cand := &cands[i]
		if cand.Platform != in.Platform {
			continue
		}
		if cand.URLKey == in.URLKey {
			if isUnclaimedRecord(*cand) {
				if unclaimed == nil {
					unclaimed = cand
				}
				continue
			}
			if cand.OrgID != orgID {
				otherOwned = true
				continue
			}
			// 若同一机构同一主页存在多条历史档，优先命中同 QuarkID 或高价值记录。
			if owned == nil ||
				(cand.QuarkID == in.QuarkID && owned.QuarkID != in.QuarkID) ||
				(owned.QuarkID != in.QuarkID && cand.Nature == natureHigh && owned.Nature != natureHigh) {
				owned = cand
			}
			continue
		}
		if cand.Nature == in.Nature && cand.ExternalID == in.ExternalID {
			return "", nil, "相同平台的外站ID已存在"
		}
	}
	if owned != nil {
		for _, cand := range cands {
			if cand.QuarkID == in.QuarkID && cand.ID != owned.ID {
				return "", nil, "夸克ID已存在"
			}
		}
		return "update", owned, ""
	}
	if otherOwned {
		return "", nil, "该账号已由其他机构登记"
	}
	if unclaimed != nil {
		return "claim", unclaimed, ""
	}
	return "insert", nil, ""
}

func ApplySupplier(ctx context.Context, u platform.User, orgID int64, filename string, rows []SupplierRow) (applyResult, error) {
	var result applyResult
	err := platform.Transaction(ctx, u, func(tx pgx.Tx) error {
		var kind string
		if err := tx.QueryRow(ctx, `SELECT kind FROM organizations WHERE id=$1 AND active`, orgID).Scan(&kind); err != nil {
			return platform.Invalid("来源机构不存在或已停用")
		}
		if kind != "SUPPLIER" {
			return platform.Invalid("只能导入到供应商机构")
		}
		hash, err := batchFingerprint(rows, nil)
		if err != nil {
			return err
		}
		found, err := loadReplay(ctx, tx, orgID, sourceSupplier, hash, &result)
		if err != nil || found {
			return err
		}
		if _, err := tx.Exec(ctx, `SELECT set_config('app.quark_supplier_claim_lookup','true',true)`); err != nil {
			return err
		}
		exceptions := supplierExceptions(rows)
		batchID, err := insertBatch(ctx, tx, orgID, u.ID, "SUPPLIER", filename, len(rows), 0, 0, len(exceptions), exceptions, hash)
		if err != nil {
			return err
		}
		result.BatchID = batchID
		result.Total = len(rows)
		matched, created := 0, 0
		rejected := len(exceptions)
		store := OpenStore()
		for i, row := range rows {
			if row.Reason != "" {
				continue
			}
			var rowErr string
			err := withSavepoint(ctx, tx, fmt.Sprintf("sp_%d", i), func() error {
				action, _, reason, err := applySupplierRow(ctx, tx, u, orgID, batchID, row, store)
				if err != nil {
					return err
				}
				rowErr = reason
				if reason != "" {
					return errRow(reason)
				}
				if action == "insert" {
					created++
				} else {
					matched++
				}
				return nil
			})
			if err != nil && rowErr == "" && !errors.Is(err, errBusinessRow) {
				if reason := constraintReason(err); reason != "" {
					rowErr = reason
				} else {
					return err
				}
			}
			if rowErr != "" {
				rejected++
				exceptions = append(exceptions, Exception{RowNo: row.RowNo, Platform: row.Platform, Homepage: row.Homepage, Reason: rowErr})
			}
		}
		result.Matched = matched
		result.Created = created
		result.Rejected = rejected
		payload, truncated := packExceptions(exceptions)
		if _, err = tx.Exec(ctx, `UPDATE quark_batches SET matched=$2, created_count=$3, rejected=$4, exceptions=$5::jsonb, truncated=$6,pending=$7 WHERE id=$1`, batchID, matched, created, rejected, payload, truncated, result.Pending); err != nil {
			return err
		}
		return platform.Audit(ctx, tx, u, "夸克授权供应商导入", map[string]any{"batch_id": batchID, "org_id": orgID, "total": len(rows), "matched": matched, "created": created, "rejected": rejected})
	})
	return result, err
}

var errBusinessRow = errors.New("row")

func errRow(reason string) error { return fmt.Errorf("%w: %s", errBusinessRow, reason) }

func supplierExceptions(rows []SupplierRow) []Exception {
	out := []Exception{}
	for _, row := range rows {
		if row.Reason != "" {
			out = append(out, Exception{RowNo: row.RowNo, Platform: row.Platform, Homepage: row.Homepage, Reason: row.Reason})
		}
	}
	return out
}

type libraryRecord struct {
	ID              int64
	Platform        string
	URLKey          string
	Homepage        string
	ExternalID      string
	AccountName     string
	AuthorName      string
	Domain          string
	CustomerLevel   string
	SubmitAuthAt    *time.Time
	LinkedAt        *time.Time
	AuthDouyin      string
	AuthXiaohongshu string
	AuthDianping    string
	AuthCtrip       string
}

func loadLibraryRow(ctx context.Context, tx pgx.Tx, platformName, urlKey string) (*libraryRecord, error) {
	if platformName == "" || urlKey == "" {
		return nil, nil
	}
	var item libraryRecord
	err := tx.QueryRow(ctx, `SELECT id,platform,url_key,homepage,external_id,account_name,author_name,domain,customer_level,submit_auth_at,linked_at,auth_douyin,auth_xiaohongshu,auth_dianping,auth_ctrip FROM quark_auth_library WHERE platform=$1 AND url_key=$2`, platformName, urlKey).
		Scan(&item.ID, &item.Platform, &item.URLKey, &item.Homepage, &item.ExternalID, &item.AccountName, &item.AuthorName, &item.Domain, &item.CustomerLevel, &item.SubmitAuthAt, &item.LinkedAt, &item.AuthDouyin, &item.AuthXiaohongshu, &item.AuthDianping, &item.AuthCtrip)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return &item, nil
}

func hasNoCustomerResult(r record) bool {
	return r.SubmitAuthAt == nil && r.LinkedAt == nil &&
		r.AuthDouyin == "" && r.AuthXiaohongshu == "" &&
		r.AuthDianping == "" && r.AuthCtrip == "" &&
		r.CustomerLevel == ""
}

func applyLibraryToAuthorization(ctx context.Context, tx pgx.Tx, current record, lib libraryRecord) (record, error) {
	if err := execUpdate(ctx, tx, `UPDATE quark_authorizations SET submit_auth_at=$2,linked_at=$3,auth_douyin=$4,auth_xiaohongshu=$5,auth_dianping=$6,auth_ctrip=$7,customer_level=$8,domain=CASE WHEN domain='' THEN $9 ELSE domain END,updated_at=now() WHERE id=$1`,
		current.ID, lib.SubmitAuthAt, lib.LinkedAt, lib.AuthDouyin, lib.AuthXiaohongshu, lib.AuthDianping, lib.AuthCtrip, lib.CustomerLevel, lib.Domain); err != nil {
		return record{}, err
	}
	return scanRecord(tx.QueryRow(ctx, `SELECT `+recordCols+` FROM quark_authorizations WHERE id=$1`, current.ID))
}

func applySupplierRow(ctx context.Context, tx pgx.Tx, u platform.User, orgID, batchID int64, row SupplierRow, store ObjectStore) (string, *record, string, error) {
	cands, err := loadCandidates(ctx, tx, row.Platform, row.URLKey, row.ExternalID, row.QuarkID)
	if err != nil {
		return "", nil, "", err
	}
	action, target, reason := supplierAction(cands, row, orgID)
	if reason != "" {
		return "", nil, reason, nil
	}
	lib, err := loadLibraryRow(ctx, tx, row.Platform, row.URLKey)
	if err != nil {
		return "", nil, "", err
	}
	return saveSupplier(ctx, tx, u, orgID, batchID, row, store, action, target, lib)
}

func saveSupplier(ctx context.Context, tx pgx.Tx, u platform.User, orgID, batchID int64, row SupplierRow, store ObjectStore, action string, target *record, lib *libraryRecord) (string, *record, string, error) {
	var err error
	shot := row.Screenshot
	if len(row.Image) > 0 {
		shot = ""
	}
	var saved record
	eventAction := "供应商导入"
	switch action {
	case "update":
		saved, err = updateSupplier(ctx, tx, *target, orgID, u.ID, row, shot)
		if err == nil && lib != nil && hasNoCustomerResult(*target) {
			saved, err = applyLibraryToAuthorization(ctx, tx, saved, *lib)
			eventAction = "供应商导入（匹配夸克授权库）"
		}
	case "claim":
		saved, err = claimSupplier(ctx, tx, *target, orgID, u.ID, row, shot)
		if err == nil && lib != nil {
			saved, err = applyLibraryToAuthorization(ctx, tx, saved, *lib)
		}
		eventAction = "供应商自动认领"
		if lib != nil {
			eventAction = "供应商自动认领（匹配夸克授权库）"
		}
	default:
		saved, err = insertSupplier(ctx, tx, orgID, u.ID, row, shot)
		action = "insert"
		if err == nil && lib != nil {
			saved, err = applyLibraryToAuthorization(ctx, tx, saved, *lib)
			action = "matched"
			eventAction = "供应商导入（匹配夸克授权库）"
		}
	}
	if err != nil {
		return "", nil, "", err
	}
	if len(row.Image) > 0 {
		key := objectKey(saved.OrgID, saved.ID, row.Screenshot, row.Image)
		if err = store.Put(ctx, key, row.Image, row.ImageType); err != nil {
			return "", nil, "", err
		}
		if _, err = tx.Exec(ctx, `UPDATE quark_authorizations SET screenshot_key=$2, updated_at=now() WHERE id=$1`, saved.ID, key); err != nil {
			return "", nil, "", err
		}
		saved.ScreenshotKey = key
	}
	before := map[string]any{}
	if target != nil {
		before = snapshot(*target)
	}
	if err = writeEvent(ctx, tx, saved.ID, saved.OrgID, u.ID, eventAction, before, snapshot(saved), batchID); err != nil {
		return "", nil, "", err
	}
	return action, &saved, "", nil
}

func objectKey(orgID, id int64, name string, body []byte) string {
	base := filepath.Base(strings.ReplaceAll(name, "\\", "/"))
	base = strings.Map(func(r rune) rune {
		if r < 32 || strings.ContainsRune(`<>:"|?*`, r) {
			return '_'
		}
		return r
	}, base)
	if base == "." || base == "" || base == string(filepath.Separator) {
		base = "screenshot"
	}
	return fmt.Sprintf("quark/%d/%d/%x/%s", orgID, id, sha256.Sum256(body), base)
}

func updateSupplier(ctx context.Context, tx pgx.Tx, before record, orgID, actor int64, row SupplierRow, shot string) (record, error) {
	key := before.ScreenshotKey
	if shot != "" {
		key = shot
	}
	if err := execUpdate(ctx, tx, `UPDATE quark_authorizations SET reporter=$2,quark_nickname=$3,quark_id=$4,domain=$5,external_nickname=$6,external_id=$7,supplier_level=$8,supplier_submit_text=$9,screenshot_key=$10,source=$11,actor_id=$12,updated_at=now() WHERE id=$1`, before.ID, row.Reporter, row.QuarkNickname, row.QuarkID, row.Domain, row.ExternalNickname, row.ExternalID, row.SupplierLevel, row.SupplierSubmitText, key, sourceSupplier, actor); err != nil {
		return record{}, err
	}
	return scanRecord(tx.QueryRow(ctx, `SELECT `+recordCols+` FROM quark_authorizations WHERE id=$1`, before.ID))
}

func claimSupplier(ctx context.Context, tx pgx.Tx, before record, orgID, actor int64, row SupplierRow, shot string) (record, error) {
	key := before.ScreenshotKey
	if shot != "" {
		key = shot
	}
	if err := execUpdate(ctx, tx, `UPDATE quark_authorizations SET org_id=$2,nature=CASE WHEN nature=$15 THEN $15 ELSE $3 END,reporter=$4,quark_nickname=$5,quark_id=$6,domain=CASE WHEN $7<>'' THEN $7 ELSE domain END,external_nickname=$8,external_id=$9,supplier_level=$10,supplier_submit_text=$11,screenshot_key=$12,source=$13,actor_id=$14,updated_at=now() WHERE id=$1 AND (nature='' OR (source='CUSTOMER' AND quark_id=''))`, before.ID, orgID, row.Nature, row.Reporter, row.QuarkNickname, row.QuarkID, row.Domain, row.ExternalNickname, row.ExternalID, row.SupplierLevel, row.SupplierSubmitText, key, sourceSupplier, actor, natureHigh); err != nil {
		return record{}, err
	}
	return scanRecord(tx.QueryRow(ctx, `SELECT `+recordCols+` FROM quark_authorizations WHERE id=$1`, before.ID))
}

func insertSupplier(ctx context.Context, tx pgx.Tx, orgID, actor int64, row SupplierRow, shot string) (record, error) {
	var id int64
	err := tx.QueryRow(ctx, `INSERT INTO quark_authorizations(org_id,actor_id,nature,reporter,quark_nickname,quark_id,domain,platform,external_nickname,external_id,homepage,url_key,supplier_level,supplier_submit_text,screenshot_key,source) VALUES($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12,$13,$14,$15,$16) RETURNING id`,
		orgID, actor, row.Nature, row.Reporter, row.QuarkNickname, row.QuarkID, row.Domain, row.Platform, row.ExternalNickname, row.ExternalID, row.Homepage, row.URLKey, row.SupplierLevel, row.SupplierSubmitText, shot, sourceSupplier).Scan(&id)
	if err != nil {
		return record{}, err
	}
	return scanRecord(tx.QueryRow(ctx, `SELECT `+recordCols+` FROM quark_authorizations WHERE id=$1`, id))
}

// Apply one durable chunk. The caller commits these mutations together with the
// batch counters and the deletion of this chunk; a crash cannot replay a committed row.
func applyCustomerChunk(ctx context.Context, tx pgx.Tx, u platform.User, batchID int64, filename string, rows []CustomerRow) (applyResult, []Exception, error) {
	var result applyResult
	var exceptions []Exception
	for _, row := range rows {
		var reason string
		err := withSavepoint(ctx, tx, "customer_row", func() error {
			matched, created, why, err := applyCustomerRow(ctx, tx, u, batchID, filename, row)
			if err != nil {
				return err
			}
			if why != "" {
				reason = why
				return errRow(why)
			}
			result.Matched += matched
			if created {
				result.Created++
			}
			return nil
		})
		if err != nil {
			if !errors.Is(err, errBusinessRow) {
				reason = constraintReason(err)
				if reason == "" {
					return result, nil, err
				}
			}
			result.Rejected++
			exceptions = append(exceptions, Exception{Sheet: row.Sheet, RowNo: row.RowNo, Platform: row.Platform, Homepage: row.Homepage, Reason: reason})
		}
	}
	return result, exceptions, nil
}

func upsertLibraryRow(ctx context.Context, tx pgx.Tx, u platform.User, batchID int64, filename string, row CustomerRow) error {
	_, err := tx.Exec(ctx, `INSERT INTO quark_auth_library (
		platform, url_key, homepage, external_id, account_name, author_name, domain,
		customer_level, submit_auth_at, linked_at,
		auth_douyin, auth_xiaohongshu, auth_dianping, auth_ctrip,
		batch_id, filename, actor_id
	) VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12,$13,$14,NULLIF($15::bigint,0),$16,$17)
	ON CONFLICT (platform, url_key) DO UPDATE SET
		homepage = EXCLUDED.homepage,
		external_id = EXCLUDED.external_id,
		account_name = CASE WHEN EXCLUDED.account_name<>'' THEN EXCLUDED.account_name ELSE quark_auth_library.account_name END,
		author_name = CASE WHEN EXCLUDED.author_name<>'' THEN EXCLUDED.author_name ELSE quark_auth_library.author_name END,
		domain = CASE WHEN EXCLUDED.domain<>'' THEN EXCLUDED.domain ELSE quark_auth_library.domain END,
		customer_level = EXCLUDED.customer_level,
		submit_auth_at = EXCLUDED.submit_auth_at,
		linked_at = EXCLUDED.linked_at,
		auth_douyin = EXCLUDED.auth_douyin,
		auth_xiaohongshu = EXCLUDED.auth_xiaohongshu,
		auth_dianping = EXCLUDED.auth_dianping,
		auth_ctrip = EXCLUDED.auth_ctrip,
		batch_id = EXCLUDED.batch_id,
		filename = EXCLUDED.filename,
		actor_id = EXCLUDED.actor_id,
		updated_at = now()`,
		row.Platform, row.URLKey, row.Homepage, row.ExternalID, row.AccountName, row.AuthorName, row.Domain,
		row.Level, row.SubmitAt, row.LinkedAt,
		row.AuthDouyin, row.AuthXiaohongshu, row.AuthDianping, row.AuthCtrip,
		batchID, filename, u.ID)
	return err
}

func applyCustomerRow(ctx context.Context, tx pgx.Tx, u platform.User, batchID int64, filename string, row CustomerRow) (int, bool, string, error) {
	if err := upsertLibraryRow(ctx, tx, u, batchID, filename, row); err != nil {
		return 0, false, "", err
	}
	cands, err := loadCandidates(ctx, tx, row.Platform, row.URLKey, "", "")
	if err != nil {
		return 0, false, "", err
	}
	hits := customerHits(cands, row)
	if len(hits) == 0 {
		saved, err := insertCustomer(ctx, tx, u, row)
		if err != nil {
			return 0, false, "", err
		}
		if err = writeEvent(ctx, tx, saved.ID, saved.OrgID, u.ID, "客户表建档", map[string]any{}, snapshot(saved), batchID); err != nil {
			return 0, false, "", err
		}
		return 0, true, "", nil
	}
	for _, hit := range hits {
		saved, err := updateCustomer(ctx, tx, hit, row)
		if err != nil {
			return 0, false, "", err
		}
		if err = writeEvent(ctx, tx, saved.ID, saved.OrgID, u.ID, "客户表校准", snapshot(hit), snapshot(saved), batchID); err != nil {
			return 0, false, "", err
		}
	}
	return 1, false, "", nil
}

func customerHits(cands []record, row CustomerRow) []record {
	var hits []record
	for _, cand := range cands {
		if cand.Platform == row.Platform && cand.URLKey == row.URLKey {
			hits = append(hits, cand)
		}
	}
	return hits
}

func updateCustomer(ctx context.Context, tx pgx.Tx, before record, row CustomerRow) (record, error) {
	var err error
	if before.Source == sourceCustomer {
		err = execUpdate(ctx, tx, `UPDATE quark_authorizations SET submit_auth_at=$2,linked_at=$3,auth_douyin=$4,auth_xiaohongshu=$5,auth_dianping=$6,auth_ctrip=$7,customer_level=$8,external_nickname=CASE WHEN $9<>'' THEN $9 ELSE external_nickname END,domain=CASE WHEN $10<>'' THEN $10 ELSE domain END,external_id=CASE WHEN $11<>'' THEN $11 ELSE external_id END,updated_at=now() WHERE id=$1`, before.ID, row.SubmitAt, row.LinkedAt, row.AuthDouyin, row.AuthXiaohongshu, row.AuthDianping, row.AuthCtrip, row.Level, row.AuthorName, row.Domain, row.ExternalID)
	} else {
		err = execUpdate(ctx, tx, `UPDATE quark_authorizations SET submit_auth_at=$2,linked_at=$3,auth_douyin=$4,auth_xiaohongshu=$5,auth_dianping=$6,auth_ctrip=$7,customer_level=$8,external_nickname=CASE WHEN external_nickname='' THEN $9 ELSE external_nickname END,domain=CASE WHEN domain='' THEN $10 ELSE domain END,external_id=CASE WHEN external_id='' THEN $11 ELSE external_id END,updated_at=now() WHERE id=$1`, before.ID, row.SubmitAt, row.LinkedAt, row.AuthDouyin, row.AuthXiaohongshu, row.AuthDianping, row.AuthCtrip, row.Level, row.AuthorName, row.Domain, row.ExternalID)
	}
	if err != nil {
		return record{}, err
	}
	return scanRecord(tx.QueryRow(ctx, `SELECT `+recordCols+` FROM quark_authorizations WHERE id=$1`, before.ID))
}

func insertCustomer(ctx context.Context, tx pgx.Tx, u platform.User, row CustomerRow) (record, error) {
	var id int64
	err := tx.QueryRow(ctx, `INSERT INTO quark_authorizations(org_id,actor_id,nature,platform,external_nickname,external_id,homepage,url_key,domain,submit_auth_at,linked_at,auth_douyin,auth_xiaohongshu,auth_dianping,auth_ctrip,customer_level,source) VALUES($1,$2,'',$3,$4,$5,$6,$7,$8,$9,$10,$11,$12,$13,$14,$15,$16) RETURNING id`,
		u.OrgID, u.ID, row.Platform, row.AuthorName, row.ExternalID, row.Homepage, row.URLKey, row.Domain, row.SubmitAt, row.LinkedAt, row.AuthDouyin, row.AuthXiaohongshu, row.AuthDianping, row.AuthCtrip, row.Level, sourceCustomer).Scan(&id)
	if err != nil {
		return record{}, err
	}
	return scanRecord(tx.QueryRow(ctx, `SELECT `+recordCols+` FROM quark_authorizations WHERE id=$1`, id))
}

func execUpdate(ctx context.Context, tx pgx.Tx, sql string, args ...any) error {
	tag, err := tx.Exec(ctx, sql, args...)
	if err != nil {
		return err
	}
	if tag.RowsAffected() != 1 {
		return platform.Invalid("授权记录已变化，请重新导入")
	}
	return nil
}

func writeEvent(ctx context.Context, tx pgx.Tx, authID, orgID, actor int64, action string, before, after map[string]any, batchID int64) error {
	_, err := tx.Exec(ctx, `INSERT INTO quark_auth_events(authorization_id,org_id,actor_id,action,before,after,batch_id) VALUES($1,$2,$3,$4,$5,$6,NULLIF($7::bigint,0))`, authID, orgID, actor, action, before, after, batchID)
	return err
}

// ManualUpdateInput 是管理员人工调整单条授权档案状态、关联与时间的输入。
type ManualUpdateInput struct {
	Linked            bool       `json:"linked"`
	LinkedAt          string     `json:"linked_at"`
	SubmitAuthAt      string     `json:"submit_auth_at"`
	AuthDouyin        string     `json:"auth_douyin"`
	AuthXiaohongshu   string     `json:"auth_xiaohongshu"`
	AuthDianping      string     `json:"auth_dianping"`
	AuthCtrip         string     `json:"auth_ctrip"`
	CustomerLevel     string     `json:"customer_level"`
	AccountLevel      *string    `json:"account_level"`
	Note              string     `json:"note"`
	ExpectedUpdatedAt *time.Time `json:"expected_updated_at"`
}

func validChannelAuth(value string) (string, bool) {
	v := strings.TrimSpace(value)
	switch v {
	case "", "授权成功", "授权失败", "解除授权":
		return v, true
	default:
		return "", false
	}
}

func parseOptionalShanghaiTime(raw string, label string) (*time.Time, error) {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return nil, nil
	}
	parsed, ok := parseShanghaiTime(trimmed)
	if !ok {
		return nil, platform.Invalid(label + "格式不正确")
	}
	return &parsed, nil
}

// ManualUpdate 由高级管理员人工修订授权结果、关联状态及业务时间，并保留前后快照留痕。
func ManualUpdate(ctx context.Context, u platform.User, id int64, in ManualUpdateInput) (record, error) {
	douyin, ok1 := validChannelAuth(in.AuthDouyin)
	xhs, ok2 := validChannelAuth(in.AuthXiaohongshu)
	dianping, ok3 := validChannelAuth(in.AuthDianping)
	ctrip, ok4 := validChannelAuth(in.AuthCtrip)
	if !ok1 || !ok2 || !ok3 || !ok4 {
		return record{}, platform.Invalid("授权状态只能为授权中、授权成功、授权失败或解除授权")
	}
	level := strings.TrimSpace(in.CustomerLevel)
	if utf8.RuneCountInString(level) > 64 {
		return record{}, platform.Invalid("标签或客户等级不能超过 64 个字符")
	}
	var acctLevelInput *string
	if in.AccountLevel != nil {
		v := strings.TrimSpace(*in.AccountLevel)
		if utf8.RuneCountInString(v) > 32 {
			return record{}, platform.Invalid("账号等级不能超过 32 个字符")
		}
		acctLevelInput = &v
	}
	note := strings.TrimSpace(in.Note)
	if utf8.RuneCountInString(note) > 200 {
		return record{}, platform.Invalid("修改备注不能超过 200 个字符")
	}
	submitAt, err := parseOptionalShanghaiTime(in.SubmitAuthAt, "提交授权时间")
	if err != nil {
		return record{}, err
	}
	var linkedAt *time.Time
	if in.Linked {
		linkedAt, err = parseOptionalShanghaiTime(in.LinkedAt, "后台关联时间")
		if err != nil {
			return record{}, err
		}
		if linkedAt == nil {
			now := time.Now().In(shanghai()).Truncate(time.Second)
			linkedAt = &now
		}
	}

	var saved record
	err = platform.Transaction(ctx, u, func(tx pgx.Tx) error {
		if err := lockAuthorizationWrites(ctx, tx); err != nil {
			return err
		}
		before, err := scanRecord(tx.QueryRow(ctx, `SELECT `+recordCols+` FROM quark_authorizations WHERE id=$1 FOR UPDATE`, id))
		if err != nil {
			return err
		}
		if in.ExpectedUpdatedAt != nil && !before.UpdatedAt.Equal(*in.ExpectedUpdatedAt) {
			return platform.Invalid("授权档案已被修改，请刷新后重新编辑")
		}
		acctLevel := before.AccountLevel
		acctLevelManual := before.AccountLevelManual
		if acctLevelInput != nil && *acctLevelInput != before.AccountLevel {
			acctLevel = *acctLevelInput
			acctLevelManual = acctLevel != ""
		}
		if err := execUpdate(ctx, tx, `UPDATE quark_authorizations SET submit_auth_at=$2,linked_at=$3,auth_douyin=$4,auth_xiaohongshu=$5,auth_dianping=$6,auth_ctrip=$7,customer_level=$8,account_level=$9,account_level_manual=$10,updated_at=clock_timestamp() WHERE id=$1`, id, submitAt, linkedAt, douyin, xhs, dianping, ctrip, level, acctLevel, acctLevelManual); err != nil {
			return err
		}
		saved, err = scanRecord(tx.QueryRow(ctx, `SELECT `+recordCols+` FROM quark_authorizations WHERE id=$1`, id))
		if err != nil {
			return err
		}
		changed := formatTime(before.SubmitAuthAt) != formatTime(saved.SubmitAuthAt) ||
			formatTime(before.LinkedAt) != formatTime(saved.LinkedAt) ||
			before.AuthDouyin != saved.AuthDouyin ||
			before.AuthXiaohongshu != saved.AuthXiaohongshu ||
			before.AuthDianping != saved.AuthDianping ||
			before.AuthCtrip != saved.AuthCtrip ||
			before.CustomerLevel != saved.CustomerLevel ||
			before.AccountLevel != saved.AccountLevel ||
			note != ""
		if !changed {
			return nil
		}
		beforeSnap := snapshot(before)
		afterSnap := snapshot(saved)
		if note != "" {
			afterSnap["note"] = note
		}
		if err := writeEvent(ctx, tx, saved.ID, saved.OrgID, u.ID, "人工修改", beforeSnap, afterSnap, 0); err != nil {
			return err
		}
		return platform.Audit(ctx, tx, u, "夸克授权人工修改", map[string]any{"authorization_id": saved.ID, "note": note, "before": beforeSnap, "after": afterSnap})
	})
	return saved, err
}

func insertBatch(ctx context.Context, tx pgx.Tx, orgID, actor int64, kind, filename string, total, matched, created, rejected int, exceptions []Exception, hash string) (int64, error) {
	payload, truncated := packExceptions(exceptions)
	var id int64
	err := tx.QueryRow(ctx, `INSERT INTO quark_batches(org_id,actor_id,kind,filename,total,matched,created_count,rejected,exceptions,truncated,request_hash) VALUES($1,$2,$3,$4,$5,$6,$7,$8,$9::jsonb,$10,NULLIF($11,'')) RETURNING id`, orgID, actor, kind, filename, total, matched, created, rejected, payload, truncated, hash).Scan(&id)
	return id, err
}

func batchFingerprint(rows any, prior []Exception) (string, error) {
	h := sha256.New()
	enc := json.NewEncoder(h)
	switch values := rows.(type) {
	case []CustomerRow:
		for _, row := range values {
			if err := enc.Encode(row); err != nil {
				return "", err
			}
		}
	case []SupplierRow:
		for _, row := range values {
			if len(row.Image) > 0 {
				digest := sha256.Sum256(row.Image)
				row.Image = digest[:]
			}
			if err := enc.Encode(row); err != nil {
				return "", err
			}
		}
	default:
		return "", errors.New("unknown batch kind")
	}
	if err := enc.Encode(prior); err != nil {
		return "", err
	}
	return hex.EncodeToString(h.Sum(nil)), nil
}

func loadReplay(ctx context.Context, tx pgx.Tx, orgID int64, kind, hash string, result *applyResult) (bool, error) {
	if err := lockAuthorizationWrites(ctx, tx); err != nil {
		return false, err
	}
	err := tx.QueryRow(ctx, `SELECT id,total,matched,created_count,rejected,pending,COALESCE(sheet_issues,0) FROM quark_batches WHERE org_id=$1 AND kind=$2 AND request_hash=$3`, orgID, kind, hash).Scan(&result.BatchID, &result.Total, &result.Matched, &result.Created, &result.Rejected, &result.Pending, &result.SheetIssues)
	if errors.Is(err, pgx.ErrNoRows) {
		return false, nil
	}
	return err == nil, err
}

func packExceptions(items []Exception) (string, bool) {
	raw, err := json.Marshal(items)
	if err != nil {
		return "[]", false
	}
	return string(raw), false
}

func withSavepoint(ctx context.Context, tx pgx.Tx, name string, fn func() error) error {
	if _, err := tx.Exec(ctx, "SAVEPOINT "+name); err != nil {
		return err
	}
	if err := fn(); err != nil {
		if _, rollbackErr := tx.Exec(ctx, "ROLLBACK TO SAVEPOINT "+name); rollbackErr != nil {
			return rollbackErr
		}
		if _, releaseErr := tx.Exec(ctx, "RELEASE SAVEPOINT "+name); releaseErr != nil {
			return releaseErr
		}
		return err
	}
	_, err := tx.Exec(ctx, "RELEASE SAVEPOINT "+name)
	return err
}

func constraintReason(err error) string {
	var pg *pgconn.PgError
	if errors.As(err, &pg) && pg.Code == "23505" {
		switch pg.ConstraintName {
		case "quark_id_unique":
			return "夸克ID已存在"
		case "quark_nature_external":
			return "相同平台的外站ID已存在"
		case "quark_nature_url":
			return "相同性质的主页已存在"
		default:
			return "与已有授权记录重复"
		}
	}
	return ""
}
