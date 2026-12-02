package store

import (
	"time"

	"meituan-novel-backend/internal/model"
)

func (s *Store) getJdGraphicSkuPoolCounts(scopedOrg int64) (imported, succeeded, failed, pending int) {
	if scopedOrg > 0 {
		_ = s.db.QueryRow(`SELECT
			COUNT(*),
			COALESCE(SUM(CASE WHEN collect_status IN ('success', 'manual') THEN 1 ELSE 0 END), 0),
			COALESCE(SUM(CASE WHEN collect_status = 'failed' OR (collect_status NOT IN ('success', 'manual') AND collect_attempts >= 10) THEN 1 ELSE 0 END), 0),
			COALESCE(SUM(CASE WHEN collect_status NOT IN ('success', 'manual', 'failed') AND collect_attempts < 10 THEN 1 ELSE 0 END), 0)
			FROM jd_sku_pool WHERE org_id = ?`, scopedOrg).
			Scan(&imported, &succeeded, &failed, &pending)
		return imported, succeeded, failed, pending
	}
	_ = s.db.QueryRow(`SELECT
		COUNT(*),
		COALESCE(SUM(CASE WHEN collect_status IN ('success', 'manual') THEN 1 ELSE 0 END), 0),
		COALESCE(SUM(CASE WHEN collect_status = 'failed' OR (collect_status NOT IN ('success', 'manual') AND collect_attempts >= 10) THEN 1 ELSE 0 END), 0),
		COALESCE(SUM(CASE WHEN collect_status NOT IN ('success', 'manual', 'failed') AND collect_attempts < 10 THEN 1 ELSE 0 END), 0)
		FROM jd_sku_pool`).
		Scan(&imported, &succeeded, &failed, &pending)
	return imported, succeeded, failed, pending
}

// GetWorkplaceBusinessStats 仅统计工作台上的四组指标，避免加载全量书籍、最近提报与审计明细。
func (s *Store) GetWorkplaceBusinessStats() (model.WorkplaceBusinessStats, error) {
	return cacheLoadData(s, "admin:workplace_business", 30*time.Second, func() (model.WorkplaceBusinessStats, error) {
		var out model.WorkplaceBusinessStats
		err := s.db.QueryRow(`SELECT
			(SELECT COUNT(*) FROM quark_accounts),
			(SELECT COUNT(*) FROM quark_accounts WHERE status='READY' AND review_state='PENDING'),
			(SELECT COUNT(*) FROM quark_accounts WHERE status='EXPORTED'),
			(SELECT COUNT(*) FROM quark_authorizations WHERE
				(platform='抖音' AND auth_douyin='授权成功') OR
				(platform='小红书' AND auth_xiaohongshu='授权成功'))`).
			Scan(&out.QuarkAccountTotal, &out.QuarkAccountPending, &out.QuarkAccountExported, &out.QuarkAuthSuccess)
		if err != nil {
			return out, err
		}
		err = s.db.QueryRow(`SELECT COUNT(*), COUNT(CASE WHEN published_to_meituan = 1 THEN 1 END),
			COUNT(CASE WHEN audit_status = 'pending' THEN 1 END) FROM books`).
			Scan(&out.TotalBooks, &out.PublishedBooks, &out.MeituanPendingAudit)
		if err != nil {
			return out, err
		}
		graphic, err := s.GetJdSummaryScoped("graphic", 0)
		if err != nil {
			return out, err
		}
		video, err := s.GetJdSummaryScoped("video", 0)
		if err != nil {
			return out, err
		}
		out.JdGraphicTotal, out.JdGraphicOnline, out.JdGraphicPendingAudit = graphic.Total, graphic.Online, graphic.Pending
		out.JdVideoTotal, out.JdVideoOnline, out.JdVideoPendingAudit = video.Total, video.Online, video.Pending
		out.JdGraphicSkuImported, out.JdGraphicSkuSucceeded, out.JdGraphicSkuFailed, out.JdGraphicSkuPending = s.getJdGraphicSkuPoolCounts(0)
		return out, nil
	})
}
