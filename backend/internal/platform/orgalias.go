package platform

import (
	"context"
	"strconv"

	"github.com/jackc/pgx/v5"
)

// MaskSupplierOrgs 为真时，高级管理员下载和界面里的供应商名称显示成一组、二组。
// 与前端 frontend/src/utils/orgAlias.ts 的编号规则保持一致。
const MaskSupplierOrgs = false

// SupplierGroupNo 把从 0 开始的序号写成中文组号。
func SupplierGroupNo(index int) string {
	n := index + 1
	digits := []string{"一", "二", "三", "四", "五", "六", "七", "八", "九"}
	switch {
	case n >= 1 && n <= 9:
		return digits[n-1] + "组"
	case n == 10:
		return "十组"
	case n > 10 && n < 20:
		return "十" + digits[n-11] + "组"
	default:
		return strconv.Itoa(n) + "组"
	}
}

// SupplierNameAliases 按机构编号给出供应商原名到组号的对照。非高级管理员或开关关闭时为空。
func SupplierNameAliases(ctx context.Context, tx pgx.Tx, super bool) (map[string]string, error) {
	out := map[string]string{}
	if !super || !MaskSupplierOrgs {
		return out, nil
	}
	rows, err := tx.Query(ctx, `SELECT name FROM organizations WHERE kind='SUPPLIER' ORDER BY id`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	i := 0
	for rows.Next() {
		var name string
		if err = rows.Scan(&name); err != nil {
			return nil, err
		}
		out[name] = SupplierGroupNo(i)
		i++
	}
	return out, rows.Err()
}
