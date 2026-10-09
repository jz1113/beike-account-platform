package platform

import "time"

// Beijing 业务统一使用北京时间。
var Beijing = time.FixedZone("Asia/Shanghai", 8*3600)

// DateLayout 是接口日期参数格式。
const DateLayout = "2006-01-02"

// CurrentDay 返回北京时间今天的 YYYY-MM-DD。
func CurrentDay() string { return time.Now().In(Beijing).Format(DateLayout) }

// ParseDay 解析北京时间的 YYYY-MM-DD；空串返回 nil。
func ParseDay(raw string) (*time.Time, error) {
	if raw == "" {
		return nil, nil
	}
	t, err := time.ParseInLocation(DateLayout, raw, Beijing)
	if err != nil {
		return nil, err
	}
	return &t, nil
}

// ParseDayRange 解析起止日期，结束日期按含当天处理（返回次日零点的开区间上界）。
func ParseDayRange(startRaw, endRaw string) (start, end *time.Time, err error) {
	if start, err = ParseDay(startRaw); err != nil {
		return nil, nil, Invalid("开始日期格式应为 YYYY-MM-DD")
	}
	endDay, err := ParseDay(endRaw)
	if err != nil {
		return nil, nil, Invalid("结束日期格式应为 YYYY-MM-DD")
	}
	if start != nil && endDay != nil && endDay.Before(*start) {
		return nil, nil, Invalid("结束日期不能早于开始日期")
	}
	if endDay != nil {
		exclusive := endDay.AddDate(0, 0, 1)
		end = &exclusive
	}
	return start, end, nil
}
