// Package schema 定义跨业务模块共享的持久化数据结构与数据交换模型，避免同级业务包相互耦合。
package schema

import "time"

// DistributionRow 客户评级表单行数据及库内对准结果，用于接口传输与 distribution_items.snapshot 持久化。
type DistributionRow struct {
	RowNo             int    `json:"row_no"`
	Platform          string `json:"platform"`
	InvalidStatus     string `json:"invalid_status"`
	Nickname          string `json:"nickname"`
	Homepage          string `json:"homepage"`
	DupAcrossPlatform string `json:"dup_across_platform"`
	AccountId         string `json:"account_id"`
	Level             string `json:"level"`
	Followers         string `json:"followers"`
	Works             string `json:"works"`
	AuditStatus       string `json:"audit_status"`
	DupStatus         string `json:"dup_status"`
	SubmitTime        string `json:"submit_time"`
	UploadStatus      string `json:"upload_status"`
	RejectReason      string `json:"reject_reason"`
	Note              string `json:"note"`
	DistributeTime    string `json:"distribute_time"`

	// 库内匹配结果。以下字段只由服务端计算，客户端回传的值一律忽略。
	Matched             bool   `json:"matched"`
	MatchedOrgId        int64  `json:"matched_org_id"`
	MatchedOrgName      string `json:"matched_org_name"`
	MatchedReporter     string `json:"matched_reporter"`
	MatchedCategory     string `json:"matched_category"`
	MatchedInternalId   int64  `json:"matched_internal_id"`
	MatchedFromAccounts bool   `json:"matched_from_accounts"`
	MatchedExported     bool   `json:"matched_exported"`

	// 该账号曾被高级管理员人工修正，且评级表数值与库内不同。
	Conflict      bool           `json:"conflict"`
	CurrentRating *CustomerState `json:"current_rating,omitempty"`
	// 版本随预览返回，用于核对管理员确认覆盖的是哪一次人工修订。
	ManualRatingAt *time.Time `json:"manual_rating_at,omitempty"`
}

// CustomerState 账号当前的客户评级字段。
type CustomerState struct {
	Level        string `json:"level"`
	AuditStatus  string `json:"audit_status"`
	RejectReason string `json:"reject_reason"`
	Note         string `json:"note"`
}
