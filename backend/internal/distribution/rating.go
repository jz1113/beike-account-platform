package distribution

// 客户审核状态（与客户评级表、数据库字段保持一致）。
const (
	CustomerApproved = "审核通过"
	CustomerRejected = "审核不通过"
	CustomerPending  = "待审核"
)

// 客户评级允许的等级。
var customerLevels = map[string]bool{"S": true, "A": true, "B": true, "C": true, "D": true}
