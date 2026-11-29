package auth

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"strings"

	"beike.local/cloud/src/backend/internal/config"
	"beike.local/cloud/src/backend/internal/platform/database"
	dbrelay "beike.local/cloud/src/backend/internal/platform/database/relay"
)

// EnterpriseKeyHash 保持账号算力身份哈希稳定，渠道密钥轮换不影响已有账本。
func EnterpriseKeyHash(cfg config.Config, userID int64) string {
	secret := cfg.EnterpriseIdentitySecret
	if secret == "" {
		secret = SecretMaterial(cfg)
	}
	raw := fmt.Sprintf("sk-bk-ent-%d-%s", userID, secret)
	sum := sha256.Sum256([]byte(raw))
	return hex.EncodeToString(sum[:])
}

func buildEnterpriseKeyIdentity(cfg config.Config, identity *config.EnterpriseIdentity) (userID, wsID, keyID, keyHash, keyPrefix, email, nickname string) {
	userID = strings.TrimSpace(identity.YuntuUserID)
	if userID == "" {
		userID = fmt.Sprintf("ent_u_%d", identity.AIGCUserID)
	}
	wsID = strings.TrimSpace(identity.WorkspaceID)
	if wsID == "" {
		wsID = fmt.Sprintf("ent_ws_%d", identity.AIGCUserID)
	}
	keyID = strings.TrimSpace(identity.YuntuKeyID)
	if keyID == "" {
		keyID = fmt.Sprintf("ent_key_%d", identity.AIGCUserID)
	}
	keyHash = EnterpriseKeyHash(cfg, identity.AIGCUserID)
	keyPrefix = fmt.Sprintf("ent_%d", identity.AIGCUserID)
	email = strings.TrimSpace(identity.Username)
	if email == "" {
		email = fmt.Sprintf("emp_%d@internal.beike", identity.AIGCUserID)
	} else if !strings.Contains(email, "@") {
		email = email + "@internal.beike"
	}
	nickname = strings.TrimSpace(identity.Nickname)
	if nickname == "" {
		nickname = strings.TrimSpace(identity.Username)
	}
	return userID, wsID, keyID, keyHash, keyPrefix, email, nickname
}

func (s *Service) syncEnterpriseUserQuota(ctx context.Context, identity *config.EnterpriseIdentity) KeyQuotaSummary {
	if identity == nil || identity.AIGCUserID <= 0 {
		return KeyQuotaSummary{}
	}
	userID, wsID, keyID, keyHash, keyPrefix, email, nickname := buildEnterpriseKeyIdentity(s.cfg, identity)
	totalMicros := identity.AiQuotaMicros
	if totalMicros < 0 {
		totalMicros = 0
	}
	usedMicros := int64(0)
	reservedMicros := int64(0)
	status := "disabled"
	if identity.YuntuEnabled {
		status = "active"
	}

	if strings.TrimSpace(s.cfg.SQLiteFile()) != "" {
		if db, err := database.OpenRequired(s.cfg.SQLiteFile()); err == nil {
			defer db.Close()
			if snap, err := dbrelay.SyncEnterpriseAccount(
				ctx, db, userID, email, nickname, wsID, keyID, keyHash, keyPrefix,
				identity.YuntuEnabled, totalMicros,
			); err == nil {
				totalMicros = snap.MicrosTotal
				usedMicros = snap.MicrosUsed
				reservedMicros = snap.MicrosReserved
				status = snap.Status
			}
		}
	}

	availMicros := totalMicros - usedMicros - reservedMicros
	if availMicros < 0 {
		availMicros = 0
	}
	return KeyQuotaSummary{
		HasActiveKey:    identity.YuntuEnabled && status == "active",
		KeyID:           keyID,
		KeyPrefix:       keyPrefix,
		Status:          status,
		MicrosTotal:     totalMicros,
		MicrosUsed:      usedMicros,
		MicrosReserved:  reservedMicros,
		MicrosAvailable: availMicros,
		PointsTotal:     float64(totalMicros) / MicrosPerPoint,
		PointsUsed:      float64(usedMicros) / MicrosPerPoint,
		PointsReserved:  float64(reservedMicros) / MicrosPerPoint,
		PointsAvailable: float64(availMicros) / MicrosPerPoint,
	}
}
