package main

import (
	"time"
)

// 角色常量。数据库 users_role_check 仅允许这三种角色。
const (
	RoleSuperAdmin = "SUPER_ADMIN"
	RoleOrgAdmin   = "ORG_ADMIN"
	RoleOperator   = "OPERATOR"
)

// 客户审核状态（与客户评级表、数据库字段保持一致）。
const (
	CustomerApproved = "审核通过"
	CustomerRejected = "审核不通过"
)

// 客户评级允许的等级。
var customerLevels = map[string]bool{"S": true, "A": true, "B": true, "C": true, "D": true}

// 业务统一使用北京时间。
var beijing = time.FixedZone("Asia/Shanghai", 8*3600)

const dateLayout = "2006-01-02"

// currentDay 返回北京时间今天的 YYYY-MM-DD。
func currentDay() string { return time.Now().In(beijing).Format(dateLayout) }

// requireSuper 仅高级管理员（贝壳端）可通过。
func requireSuper(u User) error {
	if u.Role != RoleSuperAdmin {
		return errForbidden
	}
	return nil
}

// parseDay 解析北京时间的 YYYY-MM-DD；空串返回 nil。
func parseDay(raw string) (*time.Time, error) {
	if raw == "" {
		return nil, nil
	}
	t, err := time.ParseInLocation(dateLayout, raw, beijing)
	if err != nil {
		return nil, err
	}
	return &t, nil
}

// parseDayRange 解析起止日期，结束日期按含当天处理（返回次日零点的开区间上界）。
func parseDayRange(startRaw, endRaw string) (start, end *time.Time, err error) {
	if start, err = parseDay(startRaw); err != nil {
		return nil, nil, invalid("开始日期格式应为 YYYY-MM-DD")
	}
	endDay, err := parseDay(endRaw)
	if err != nil {
		return nil, nil, invalid("结束日期格式应为 YYYY-MM-DD")
	}
	if start != nil && endDay != nil && endDay.Before(*start) {
		return nil, nil, invalid("结束日期不能早于开始日期")
	}
	if endDay != nil {
		exclusive := endDay.AddDate(0, 0, 1)
		end = &exclusive
	}
	return start, end, nil
}
