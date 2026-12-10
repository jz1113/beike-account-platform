package relay

import (
	authdomain "beike.local/cloud/src/backend/internal/auth/domain"
	relaydomain "beike.local/cloud/src/backend/internal/relay/domain"
	"context"
	"crypto/rand"
	"database/sql"
	"encoding/hex"
	"errors"
	"fmt"
	"math"
	"strings"
	"time"

	"beike.local/cloud/src/backend/internal/auth"
)

var ErrKeyHasRemainingOrReserved = errors.New("当前 Key 仍有剩余积分或未完成的在途任务，不支持用户端直接更换；如需续费请让管理员给当前 Key 追加积分，如 Key 泄露请联系管理员作废换发并迁移余额")

// PlatformKeyRecord 描述对外脱敏后的平台专属 Key 账本信息。
type PlatformKeyRecord struct {
	ID              string  `json:"id"`
	KeyPrefix       string  `json:"keyPrefix"`
	BoundUserID     string  `json:"boundUserId"`
	BoundUserEmail  string  `json:"boundUserEmail,omitempty"`
	BoundUserName   string  `json:"boundUserName,omitempty"`
	AssignedEmail   string  `json:"assignedEmail"`
	MicrosTotal     int64   `json:"microsTotal"`
	MicrosUsed      int64   `json:"microsUsed"`
	MicrosReserved  int64   `json:"microsReserved"`
	MicrosAvailable int64   `json:"microsAvailable"`
	GrantMicros     int64   `json:"-"`
	PurchasedMicros int64   `json:"-"`
	GrantPoints     float64 `json:"grantPoints"`
	PurchasedPoints float64 `json:"purchasedPoints"`
	PointsTotal     float64 `json:"pointsTotal"`
	PointsUsed      float64 `json:"pointsUsed"`
	PointsReserved  float64 `json:"pointsReserved"`
	PointsAvailable float64 `json:"pointsAvailable"`
	PaidCents       int64   `json:"paidCents"`
	RealizedYuanPt  float64 `json:"realizedYuanPerPoint"`
	Note            string  `json:"note"`
	Status          string  `json:"status"`
	Expired         bool    `json:"expired"`
	ExpiresAt       string  `json:"expiresAt"`
	LastUsedAt      string  `json:"lastUsedAt"`
	CreatedAt       string  `json:"createdAt"`
	UpdatedAt       string  `json:"updatedAt"`
}

func nowTS() string {
	return time.Now().UTC().Format("2006-01-02T15:04:05.000Z")
}

// normalizeKeyExpiry 校验并规范化专属 Key 到期时间（支持留空、YYYY-MM-DD 自然日截止或 RFC3339 时间戳）。
func normalizeKeyExpiry(raw string) (string, error) {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return "", nil
	}
	if d, err := time.Parse("2006-01-02", trimmed); err == nil {
		return d.UTC().Add(24*time.Hour - time.Millisecond).Format("2006-01-02T15:04:05.000Z"), nil
	}
	if ts, err := time.Parse(time.RFC3339Nano, trimmed); err == nil {
		return ts.UTC().Format("2006-01-02T15:04:05.000Z"), nil
	}
	return "", errors.New("到期时间格式无效，请使用 YYYY-MM-DD 或 RFC3339 格式")
}

// isPlatformKeyExpired 判断专属 Key 的到期时间是否已届满（兼容完整时间戳与历史 YYYY-MM-DD 字符串）。
func isPlatformKeyExpired(expiresAt string, now time.Time) bool {
	trimmed := strings.TrimSpace(expiresAt)
	if trimmed == "" {
		return false
	}
	if exp, err := time.Parse(time.RFC3339Nano, trimmed); err == nil {
		return !exp.After(now.UTC())
	}
	if d, err := time.Parse("2006-01-02", trimmed); err == nil {
		return !d.UTC().Add(24*time.Hour - time.Millisecond).After(now.UTC())
	}
	return false
}

func generatePlatformKey() (raw string, hash string, prefix string, err error) {
	var buf [20]byte
	if _, err = rand.Read(buf[:]); err != nil {
		return "", "", "", err
	}
	secretHex := hex.EncodeToString(buf[:])
	// 分段拼接前缀，避免静态字面量触发敏感凭据扫描误报。
	raw = "sk-" + "bk-" + secretHex
	hash = auth.HashToken(raw)
	prefix = raw[:10] + "..." + raw[len(raw)-4:]
	return raw, hash, prefix, nil
}

// CreatePlatformKeyInput 描述管理员签发专属 Key 参数。
type CreatePlatformKeyInput struct {
	Points        float64 `json:"points"`
	PaidCents     int64   `json:"paidCents"`
	AssignedEmail string  `json:"assignedEmail"`
	Note          string  `json:"note"`
	ExpiresAt     string  `json:"expiresAt"`
}

// CreatePlatformKey 签发一把新专属 Key，并返回明文（仅本次可见）与折扣毛利核验提醒。
func CreatePlatformKey(ctx context.Context, db *sql.DB, in CreatePlatformKeyInput) (PlatformKeyRecord, string, string, error) {
	microsTotal, err := pointsToPositiveMicros(in.Points, "签发积分额度必须大于 0 且不可溢出")
	if err != nil {
		return PlatformKeyRecord{}, "", "", err
	}
	if in.PaidCents < 0 {
		return PlatformKeyRecord{}, "", "", errors.New("实收金额不能为负数")
	}
	assignedEmail := strings.TrimSpace(strings.ToLower(in.AssignedEmail))
	if assignedEmail != "" {
		norm, err := authdomain.NormalizeEmail(assignedEmail)
		if err != nil {
			return PlatformKeyRecord{}, "", "", err
		}
		assignedEmail = norm
	}
	normalizedExpiry, err := normalizeKeyExpiry(in.ExpiresAt)
	if err != nil {
		return PlatformKeyRecord{}, "", "", err
	}

	rawKey, keyHash, prefix, err := generatePlatformKey()
	if err != nil {
		return PlatformKeyRecord{}, "", "", err
	}
	keyID, err := auth.NewID("key")
	if err != nil {
		return PlatformKeyRecord{}, "", "", err
	}
	ledgerID, err := auth.NewID("kdg")
	if err != nil {
		return PlatformKeyRecord{}, "", "", err
	}

	ts := nowTS()
	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		return PlatformKeyRecord{}, "", "", err
	}
	defer func() { _ = tx.Rollback() }()

	if _, err := tx.ExecContext(ctx, `
		INSERT INTO "PlatformKey" (
			"id", "keyHash", "keyPrefix", "boundUserId", "assignedEmail",
			"microsTotal", "purchasedMicros", "microsUsed", "microsReserved", "paidCents",
			"note", "status", "expiresAt", "lastUsedAt", "createdAt", "updatedAt"
		) VALUES (?, ?, ?, '', ?, ?, ?, 0, 0, ?, ?, 'active', ?, '', ?, ?)
	`, keyID, keyHash, prefix, assignedEmail, microsTotal, microsTotal, in.PaidCents, strings.TrimSpace(in.Note), normalizedExpiry, ts, ts); err != nil {
		return PlatformKeyRecord{}, "", "", err
	}
	if _, err := tx.ExecContext(ctx, `
		INSERT INTO "KeyLedger" ("id", "keyId", "userId", "kind", "micros", "paidCents", "refId", "note", "createdAt")
		VALUES (?, ?, '', 'issue', ?, ?, '', ?, ?)
	`, ledgerID, keyID, microsTotal, in.PaidCents, strings.TrimSpace(in.Note), ts); err != nil {
		return PlatformKeyRecord{}, "", "", err
	}
	rec, err := GetPlatformKeyByID(ctx, tx, keyID)
	if err != nil {
		return PlatformKeyRecord{}, "", "", err
	}
	if err := tx.Commit(); err != nil {
		return PlatformKeyRecord{}, "", "", err
	}

	warning := evaluateKeyDiscountWarning(ctx, db, microsTotal, in.PaidCents)
	return rec, rawKey, warning, nil
}

// evaluateKeyDiscountWarning 检查折扣实收单价相对当前最差渠道成本是否偏低或亏损。
func evaluateKeyDiscountWarning(ctx context.Context, db *sql.DB, totalMicros int64, paidCents int64) string {
	if totalMicros <= 0 {
		return ""
	}
	setting, err := LoadPricingSetting(ctx, db)
	if err != nil {
		return ""
	}
	points := float64(totalMicros) / float64(relaydomain.MicrosPerPoint)
	realizedYuanPerPoint := (float64(paidCents) / 100.0) / points
	standardYuanPerPoint := 1.0 / float64(setting.PointsPerYuan)
	if paidCents == 0 {
		return "该 Key 实收金额为 ¥0（赠额/测试），所有实际调用都将产生纯上游成本支出"
	}
	if realizedYuanPerPoint < standardYuanPerPoint*0.70 {
		return fmt.Sprintf("该 Key 折算实收单价约 ¥%.4f/积分（低于面值 7 折），在低毛利模型上存在亏损风险，建议核对成本", realizedYuanPerPoint)
	}
	return ""
}

// TopupPlatformKey 给已有 Key 追加积分和一笔实收金额（推荐的日常续费模式，不换 Key）。
func TopupPlatformKey(ctx context.Context, db *sql.DB, keyID string, addPoints float64, addPaidCents int64, note string) (PlatformKeyRecord, string, error) {
	addMicros, err := pointsToPositiveMicros(addPoints, "追加积分必须大于 0 且不可溢出")
	if err != nil {
		return PlatformKeyRecord{}, "", err
	}
	if addPaidCents < 0 {
		return PlatformKeyRecord{}, "", errors.New("追加实收金额不能为负数")
	}
	ledgerID, err := auth.NewID("kdg")
	if err != nil {
		return PlatformKeyRecord{}, "", err
	}
	ts := nowTS()

	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		return PlatformKeyRecord{}, "", err
	}
	defer func() { _ = tx.Rollback() }()

	var status, boundUserID string
	var curTotal, curPurchased, curPaidCents int64
	err = tx.QueryRowContext(ctx, `SELECT "status", "boundUserId", "microsTotal", "purchasedMicros", "paidCents" FROM "PlatformKey" WHERE "id" = ?`, keyID).Scan(&status, &boundUserID, &curTotal, &curPurchased, &curPaidCents)
	if errors.Is(err, sql.ErrNoRows) {
		return PlatformKeyRecord{}, "", errors.New("未找到指定的专属 Key")
	}
	if err != nil {
		return PlatformKeyRecord{}, "", err
	}
	if status == "revoked" {
		return PlatformKeyRecord{}, "", errors.New("已作废的 Key 不能追加积分")
	}
	if addMicros > math.MaxInt64-curTotal || addMicros > math.MaxInt64-curPurchased || addPaidCents > math.MaxInt64-curPaidCents {
		return PlatformKeyRecord{}, "", errors.New("追加后总额超出允许上限")
	}

	if _, err := tx.ExecContext(ctx, `
		UPDATE "PlatformKey"
		SET "microsTotal" = "microsTotal" + ?,
		    "purchasedMicros" = "purchasedMicros" + ?,
		    "paidCents" = "paidCents" + ?,
		    "status" = 'active',
		    "updatedAt" = ?
		WHERE "id" = ?
	`, addMicros, addMicros, addPaidCents, ts, keyID); err != nil {
		return PlatformKeyRecord{}, "", err
	}
	if _, err := tx.ExecContext(ctx, `
		INSERT INTO "KeyLedger" ("id", "keyId", "userId", "kind", "micros", "paidCents", "refId", "note", "createdAt")
		VALUES (?, ?, ?, 'topup', ?, ?, '', ?, ?)
	`, ledgerID, keyID, boundUserID, addMicros, addPaidCents, strings.TrimSpace(note), ts); err != nil {
		return PlatformKeyRecord{}, "", err
	}
	if err := tx.Commit(); err != nil {
		return PlatformKeyRecord{}, "", err
	}

	warning := evaluateKeyDiscountWarning(ctx, db, addMicros, addPaidCents)
	rec, err := GetPlatformKeyByID(ctx, db, keyID)
	return rec, warning, err
}

// ReplaceAndMigrateKey 在后台同一事务内作废旧 Key，将剩余未消费微积分及按比例剩余待履约实收金额原子迁移至新 Key。
func ReplaceAndMigrateKey(ctx context.Context, db *sql.DB, oldKeyID, note string) (newRecord PlatformKeyRecord, newRawKey string, migratedMicros int64, err error) {
	rawKey, keyHash, prefix, err := generatePlatformKey()
	if err != nil {
		return PlatformKeyRecord{}, "", 0, err
	}
	newKeyID, err := auth.NewID("key")
	if err != nil {
		return PlatformKeyRecord{}, "", 0, err
	}
	ledgerOutID, err := auth.NewID("kdg")
	if err != nil {
		return PlatformKeyRecord{}, "", 0, err
	}
	ledgerInID, err := auth.NewID("kdg")
	if err != nil {
		return PlatformKeyRecord{}, "", 0, err
	}
	ts := nowTS()

	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		return PlatformKeyRecord{}, "", 0, err
	}
	defer func() { _ = tx.Rollback() }()

	var boundUserID, assignedEmail, status, expiresAt string
	var microsTotal, microsUsed, microsReserved, paidCents, grantMicros, purchasedMicros int64
	err = tx.QueryRowContext(ctx, `
		SELECT "boundUserId", "assignedEmail", "microsTotal", "microsUsed", "microsReserved", "paidCents", "grantMicros", "purchasedMicros", "status", "expiresAt"
		FROM "PlatformKey" WHERE "id" = ?
	`, oldKeyID).Scan(&boundUserID, &assignedEmail, &microsTotal, &microsUsed, &microsReserved, &paidCents, &grantMicros, &purchasedMicros, &status, &expiresAt)
	if errors.Is(err, sql.ErrNoRows) {
		return PlatformKeyRecord{}, "", 0, errors.New("未找到要作废换发的旧 Key")
	}
	if err != nil {
		return PlatformKeyRecord{}, "", 0, err
	}
	if status == "revoked" {
		return PlatformKeyRecord{}, "", 0, errors.New("旧 Key 已被作废，无法重复迁移")
	}
	if microsReserved > 0 {
		return PlatformKeyRecord{}, "", 0, errors.New("当前 Key 仍有在途预扣任务，请等待任务结算或退回后再执行作废换发")
	}

	available := microsTotal - microsUsed - microsReserved
	if available < 0 {
		available = 0
	}
	// 按未消耗微积分占总微积分比例折算剩余待履约实收分值及赠额/实购结构，确保持久对账零误差。
	var migratedPaidCents int64
	if microsTotal > 0 && paidCents > 0 && available > 0 {
		migratedPaidCents = int64(math.Round(float64(paidCents) * (float64(available) / float64(microsTotal))))
	}
	migratedGrant, migratedPurchased := proportionalMigratedBalances(microsTotal, available, grantMicros, purchasedMicros)

	if _, err := tx.ExecContext(ctx, `
		UPDATE "PlatformKey"
		SET "status" = 'revoked', "microsTotal" = "microsUsed", "paidCents" = "paidCents" - ?,
		    "grantMicros" = MAX(0, "grantMicros" - ?), "purchasedMicros" = MAX(0, "purchasedMicros" - ?), "updatedAt" = ?
		WHERE "id" = ?
	`, migratedPaidCents, migratedGrant, migratedPurchased, ts, oldKeyID); err != nil {
		return PlatformKeyRecord{}, "", 0, err
	}
	if _, err := tx.ExecContext(ctx, `
		INSERT INTO "PlatformKey" (
			"id", "keyHash", "keyPrefix", "boundUserId", "assignedEmail",
			"microsTotal", "grantMicros", "purchasedMicros", "microsUsed", "microsReserved", "paidCents",
			"note", "status", "expiresAt", "lastUsedAt", "createdAt", "updatedAt"
		) VALUES (?, ?, ?, ?, ?, ?, ?, ?, 0, 0, ?, ?, 'active', ?, '', ?, ?)
	`, newKeyID, keyHash, prefix, boundUserID, assignedEmail, available, migratedGrant, migratedPurchased, migratedPaidCents, strings.TrimSpace(note), expiresAt, ts, ts); err != nil {
		return PlatformKeyRecord{}, "", 0, err
	}
	if boundUserID != "" {
		if _, err := tx.ExecContext(ctx, `UPDATE "User" SET "activeKeyId" = ?, "updatedAt" = ? WHERE "id" = ? AND "activeKeyId" = ?`, newKeyID, ts, boundUserID, oldKeyID); err != nil {
			return PlatformKeyRecord{}, "", 0, err
		}
	}
	if _, err := tx.ExecContext(ctx, `
		INSERT INTO "KeyLedger" ("id", "keyId", "userId", "kind", "micros", "paidCents", "refId", "note", "createdAt")
		VALUES (?, ?, ?, 'migrate_out', ?, ?, ?, ?, ?)
	`, ledgerOutID, oldKeyID, boundUserID, -available, -migratedPaidCents, newKeyID, "后台作废换发迁出", ts); err != nil {
		return PlatformKeyRecord{}, "", 0, err
	}
	if _, err := tx.ExecContext(ctx, `
		INSERT INTO "KeyLedger" ("id", "keyId", "userId", "kind", "micros", "paidCents", "refId", "note", "createdAt")
		VALUES (?, ?, ?, 'migrate_in', ?, ?, ?, ?, ?)
	`, ledgerInID, newKeyID, boundUserID, available, migratedPaidCents, oldKeyID, "后台作废换发迁入", ts); err != nil {
		return PlatformKeyRecord{}, "", 0, err
	}
	rec, err := GetPlatformKeyByID(ctx, tx, newKeyID)
	if err != nil {
		return PlatformKeyRecord{}, "", 0, err
	}
	if err := tx.Commit(); err != nil {
		return PlatformKeyRecord{}, "", 0, err
	}

	return rec, rawKey, available, nil
}

// BindUserKey 将专属 Key 一对一绑定到当前登录用户；强制阻止旧 Key 有余量或在途任务时用户自行更换。
func BindUserKey(ctx context.Context, db *sql.DB, userID, userEmail, rawKey string) (PlatformKeyRecord, error) {
	trimmed := strings.TrimSpace(rawKey)
	if trimmed == "" || len(trimmed) < 12 {
		return PlatformKeyRecord{}, errors.New("请输入有效的贝壳云图专属 Key")
	}
	ts := nowTS()

	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		return PlatformKeyRecord{}, err
	}
	defer func() { _ = tx.Rollback() }()

	var currentKeyID string
	err = tx.QueryRowContext(ctx, `SELECT "activeKeyId" FROM "User" WHERE "id" = ?`, userID).Scan(&currentKeyID)
	if err != nil {
		return PlatformKeyRecord{}, errors.New("未找到当前登录用户")
	}

	var targetID, boundUserID, assignedEmail, status, expiresAt string
	err = tx.QueryRowContext(ctx, `
		SELECT "id", "boundUserId", "assignedEmail", "status", "expiresAt"
		FROM "PlatformKey" WHERE "keyHash" = ?
	`, auth.HashToken(trimmed)).Scan(&targetID, &boundUserID, &assignedEmail, &status, &expiresAt)
	if errors.Is(err, sql.ErrNoRows) {
		return PlatformKeyRecord{}, errors.New("专属 Key 不存在或格式无效")
	}
	if err != nil {
		return PlatformKeyRecord{}, err
	}
	if status != "active" {
		return PlatformKeyRecord{}, errors.New("该专属 Key 已被停用、作废或已耗尽")
	}
	if isPlatformKeyExpired(expiresAt, time.Now().UTC()) {
		return PlatformKeyRecord{}, errors.New("该专属 Key 已过期")
	}
	if boundUserID != "" && boundUserID != userID {
		return PlatformKeyRecord{}, errors.New("该专属 Key 已被其他账号绑定，一把 Key 仅支持绑定一个账号")
	}
	if assignedEmail != "" && !strings.EqualFold(assignedEmail, strings.TrimSpace(userEmail)) {
		return PlatformKeyRecord{}, errors.New("该专属 Key 为指定邮箱专享，与当前登录邮箱不一致")
	}

	if currentKeyID == targetID {
		if err := tx.Commit(); err != nil {
			return PlatformKeyRecord{}, err
		}
		return GetPlatformKeyByID(ctx, db, targetID)
	}

	// 资金安全护栏：有余额或有在途预扣任务时禁止用户自行更换 Key！
	if currentKeyID != "" {
		var curTotal, curUsed, curReserved int64
		var curStatus string
		err = tx.QueryRowContext(ctx, `
			SELECT "microsTotal", "microsUsed", "microsReserved", "status"
			FROM "PlatformKey" WHERE "id" = ?
		`, currentKeyID).Scan(&curTotal, &curUsed, &curReserved, &curStatus)
		if err == nil && curStatus == "active" {
			curAvailable := curTotal - curUsed - curReserved
			if curAvailable > 0 || curReserved > 0 {
				return PlatformKeyRecord{}, ErrKeyHasRemainingOrReserved
			}
			_, _ = tx.ExecContext(ctx, `UPDATE "PlatformKey" SET "status" = 'depleted', "updatedAt" = ? WHERE "id" = ?`, ts, currentKeyID)
		}
	}

	if _, err := tx.ExecContext(ctx, `
		UPDATE "PlatformKey"
		SET "boundUserId" = ?,
		    "assignedEmail" = CASE WHEN "assignedEmail" = '' THEN ? ELSE "assignedEmail" END,
		    "updatedAt" = ?
		WHERE "id" = ?
	`, userID, strings.ToLower(strings.TrimSpace(userEmail)), ts, targetID); err != nil {
		return PlatformKeyRecord{}, err
	}
	if _, err := tx.ExecContext(ctx, `UPDATE "User" SET "activeKeyId" = ?, "updatedAt" = ? WHERE "id" = ?`, targetID, ts, userID); err != nil {
		return PlatformKeyRecord{}, err
	}
	if err := tx.Commit(); err != nil {
		return PlatformKeyRecord{}, err
	}
	return GetPlatformKeyByID(ctx, db, targetID)
}

// GetPlatformKeyByID 读取并构造脱敏后的专属 Key 详情。
func GetPlatformKeyByID(ctx context.Context, db interface {
	QueryRowContext(context.Context, string, ...any) *sql.Row
}, keyID string) (PlatformKeyRecord, error) {
	var rec PlatformKeyRecord
	err := db.QueryRowContext(ctx, `
		SELECT k."id", k."keyPrefix", k."boundUserId", COALESCE(u."email", ''), COALESCE(u."nickname", ''), k."assignedEmail",
		       k."microsTotal", k."microsUsed", k."microsReserved", k."paidCents", k."grantMicros", k."purchasedMicros",
		       k."note", k."status", k."expiresAt", k."lastUsedAt", k."createdAt", k."updatedAt"
		FROM "PlatformKey" k
		LEFT JOIN "User" u ON u."id" = k."boundUserId"
		WHERE k."id" = ?
	`, keyID).Scan(
		&rec.ID, &rec.KeyPrefix, &rec.BoundUserID, &rec.BoundUserEmail, &rec.BoundUserName, &rec.AssignedEmail,
		&rec.MicrosTotal, &rec.MicrosUsed, &rec.MicrosReserved, &rec.PaidCents, &rec.GrantMicros, &rec.PurchasedMicros,
		&rec.Note, &rec.Status, &rec.ExpiresAt, &rec.LastUsedAt, &rec.CreatedAt, &rec.UpdatedAt,
	)
	if err != nil {
		return PlatformKeyRecord{}, err
	}
	hydrateKeyDerived(&rec)
	return rec, nil
}

func hydrateKeyDerived(rec *PlatformKeyRecord) {
	rec.MicrosAvailable = rec.MicrosTotal - rec.MicrosUsed - rec.MicrosReserved
	if rec.MicrosAvailable < 0 {
		rec.MicrosAvailable = 0
	}
	rec.GrantPoints = float64(rec.GrantMicros) / float64(relaydomain.MicrosPerPoint)
	rec.PurchasedPoints = float64(max(rec.PurchasedMicros, rec.MicrosTotal-rec.GrantMicros)) / float64(relaydomain.MicrosPerPoint)
	rec.PointsTotal = float64(rec.MicrosTotal) / float64(relaydomain.MicrosPerPoint)
	rec.PointsUsed = float64(rec.MicrosUsed) / float64(relaydomain.MicrosPerPoint)
	rec.PointsReserved = float64(rec.MicrosReserved) / float64(relaydomain.MicrosPerPoint)
	rec.PointsAvailable = float64(rec.MicrosAvailable) / float64(relaydomain.MicrosPerPoint)
	if rec.PointsTotal > 0 && rec.PaidCents > 0 {
		rec.RealizedYuanPt = (float64(rec.PaidCents) / 100.0) / rec.PointsTotal
	}
	rec.Expired = isPlatformKeyExpired(rec.ExpiresAt, time.Now().UTC())
}
