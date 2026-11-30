package quarknorm

import (
	"encoding/json"
	"strings"
	"time"
)

var legacyDateSeparators = strings.NewReplacer("年", ".", "月", ".", "日", "", "/", ".", "-", ".", ",", ".", "，", ".")

func isLegacySupplierDate(value string) bool {
	if IsNonNegativeInt(value) {
		if len(value) == 5 {
			// 与导入日期解析器支持的 Excel 序号范围一致。
			return value >= "20000" && value <= "80000"
		}
		_, err := time.Parse("20060102", value)
		return err == nil
	}
	date := strings.TrimSuffix(legacyDateSeparators.Replace(value), ".")
	layout := "1.2"
	if strings.Count(date, ".") == 2 {
		layout = "2006.1.2"
	}
	_, err := time.Parse(layout, date)
	return err == nil
}

// LegacySupplierWorks 只用于提报时必填作品数的旧批次。原始行保留上传顺序，
// 因此要先核对八列规范布局；允许省略作品数的模板可能把该列留给其他数字。
func LegacySupplierWorks(rawJSON, nickname, accountID, homepage string, followers *int64, category, reporter string) string {
	if rawJSON == "" || rawJSON == "[]" || accountID == "" || homepage == "" {
		return ""
	}
	var row []string
	if json.Unmarshal([]byte(rawJSON), &row) != nil || len(row) != 8 {
		return ""
	}
	date, works := strings.TrimSpace(row[0]), strings.TrimSpace(row[5])
	if !IsNonNegativeInt(works) || !isLegacySupplierDate(date) {
		return ""
	}
	// 两列都可能是数值型日期时，无表头无法辨明列序。
	if IsNonNegativeInt(date) && isLegacySupplierDate(works) {
		return ""
	}
	if strings.TrimSpace(row[1]) != nickname || strings.TrimSpace(row[2]) != accountID ||
		strings.TrimSpace(row[6]) != category || strings.TrimSpace(row[7]) != reporter {
		return ""
	}
	_, canonical, _, err := NormalizeHomepage(row[3], true)
	if err != nil || canonical != homepage {
		return ""
	}
	rawFollowers, err := ParseFollowers(row[4])
	if err != nil || (rawFollowers == nil) != (followers == nil) ||
		(followers != nil && *followers != *rawFollowers) {
		return ""
	}
	return works
}
