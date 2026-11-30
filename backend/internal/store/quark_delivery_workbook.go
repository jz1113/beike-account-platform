package store

import (
	"bytes"
	"strconv"

	"github.com/xuri/excelize/v2"

	"meituan-novel-backend/internal/quarknorm"
)

func quarkDeliveryPlatform(platform string) string {
	if quarknorm.NormalizePlatform(platform) == "B站" {
		return "哔哩哔哩"
	}
	return platform
}

// 历史批次保存的是生成时的文件，仅在下载时更新交付表的平台列。
func formatArchivedQuarkDelivery(data []byte) ([]byte, error) {
	f, err := excelize.OpenReader(bytes.NewReader(data))
	if err != nil {
		return nil, err
	}
	defer f.Close()
	sheet := f.GetSheetName(0)
	rows, err := f.Rows(sheet)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	changed := false
	for n := 1; rows.Next(); n++ {
		row, err := rows.Columns(excelize.Options{RawCellValue: true})
		if err != nil {
			return nil, err
		}
		if n == 1 && (len(row) == 0 || row[0] != "平台") {
			return data, nil
		}
		if len(row) == 0 {
			continue
		}
		if platform := quarkDeliveryPlatform(row[0]); platform != row[0] {
			if err := f.SetCellStr(sheet, "A"+strconv.Itoa(n), platform); err != nil {
				return nil, err
			}
			changed = true
		}
	}
	if err := rows.Error(); err != nil {
		return nil, err
	}
	if !changed {
		return data, nil
	}
	buf, err := f.WriteToBuffer()
	if err != nil {
		return nil, err
	}
	return buf.Bytes(), nil
}
