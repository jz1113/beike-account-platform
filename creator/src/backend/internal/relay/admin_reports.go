package relay

import (
	"context"
	"strings"
	"time"

	apperrors "beike.local/cloud/src/backend/internal/common/errors"
	relaydomain "beike.local/cloud/src/backend/internal/relay/domain"
)

func (s adminService) users(ctx context.Context) adminResult {
	db, err := s.open()
	if err != nil {
		return adminResult{code: apperrors.Internal, body: map[string]any{"success": false, "error": "读取数据库失败"}}
	}
	defer db.Close()

	now := time.Now().UTC()
	nowISO := now.Format("2006-01-02T15:04:05.000Z")
	cutoffToday := now.Add(-24 * time.Hour).Format("2006-01-02T15:04:05.000Z")
	cutoff7d := now.Add(-7 * 24 * time.Hour).Format("2006-01-02T15:04:05.000Z")

	type lockInfo struct {
		failures    int
		lockedUntil string
	}
	locksByEmail := map[string]lockInfo{}
	if lockRows, lockErr := db.QueryContext(ctx, `SELECT "email", "failures", "lockedUntil" FROM "PasswordLoginAttempt"`); lockErr == nil {
		defer lockRows.Close()
		for lockRows.Next() {
			var email, until string
			var failures int
			if lockRows.Scan(&email, &failures, &until) != nil {
				continue
			}
			key := strings.ToLower(strings.TrimSpace(email))
			prev := locksByEmail[key]
			if failures > prev.failures {
				prev.failures = failures
			}
			if until > nowISO && until > prev.lockedUntil {
				prev.lockedUntil = until
			}
			locksByEmail[key] = prev
		}
	}

	rows, err := db.QueryContext(ctx, `
		SELECT u."id", u."email", u."nickname", u."status", u."activeKeyId", u."lastActiveAt", u."createdAt",
		       COALESCE(k."keyPrefix", ''), COALESCE(k."microsTotal" - k."microsUsed" - k."microsReserved", 0),
		       COALESCE(k."microsUsed", 0)
		FROM "User" u
		LEFT JOIN "PlatformKey" k ON k."id" = u."activeKeyId"
		ORDER BY u."createdAt" DESC
	`)
	if err != nil {
		return adminResult{code: apperrors.Internal, body: map[string]any{"success": false, "error": "查询用户列表失败"}}
	}
	defer rows.Close()

	type adminUserRow struct {
		ID               string  `json:"id"`
		Email            string  `json:"email"`
		Nickname         string  `json:"nickname"`
		Role             string  `json:"role"`
		Status           string  `json:"status"`
		ActiveKeyID      string  `json:"activeKeyId"`
		KeyPrefix        string  `json:"keyPrefix"`
		PointsAvailable  float64 `json:"pointsAvailable"`
		PointsUsed       float64 `json:"pointsUsed"`
		ActivityTier     string  `json:"activityTier"` // active | recent | dormant
		LoginLockedUntil string  `json:"loginLockedUntil,omitempty"`
		LoginFailures    int     `json:"loginFailures,omitempty"`
		LastActiveAt     string  `json:"lastActiveAt"`
		CreatedAt        string  `json:"createdAt"`
	}

	users := []adminUserRow{}
	totalUsers, activeToday, active7d, boundKeys := 0, 0, 0, 0
	for rows.Next() {
		var u adminUserRow
		var availMicros, usedMicros int64
		if rows.Scan(&u.ID, &u.Email, &u.Nickname, &u.Status, &u.ActiveKeyID, &u.LastActiveAt, &u.CreatedAt, &u.KeyPrefix, &availMicros, &usedMicros) != nil {
			continue
		}
		u.Role = "creator"
		if lock, ok := locksByEmail[strings.ToLower(strings.TrimSpace(u.Email))]; ok {
			if lock.lockedUntil != "" {
				u.LoginLockedUntil = lock.lockedUntil
			}
			if lock.failures > 0 {
				u.LoginFailures = lock.failures
			}
		}
		totalUsers++
		if u.ActiveKeyID != "" {
			boundKeys++
		}
		if availMicros < 0 {
			availMicros = 0
		}
		u.PointsAvailable = float64(availMicros) / float64(relaydomain.MicrosPerPoint)
		u.PointsUsed = float64(usedMicros) / float64(relaydomain.MicrosPerPoint)
		u.ActivityTier = "dormant"
		if u.LastActiveAt >= cutoffToday {
			u.ActivityTier = "active"
			activeToday++
			active7d++
		} else if u.LastActiveAt >= cutoff7d {
			u.ActivityTier = "recent"
			active7d++
		}
		users = append(users, u)
	}

	return adminResult{body: map[string]any{
		"success": true,
		"stats": map[string]int{
			"totalUsers":  totalUsers,
			"activeToday": activeToday,
			"active7d":    active7d,
			"boundKeys":   boundKeys,
		},
		"users": users,
	}}
}
