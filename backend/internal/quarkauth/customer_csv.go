package quarkauth

import (
	"bytes"
	"context"
	"encoding/csv"
	"errors"
	"io"
	"strconv"
	"unicode/utf8"

	"beike/internal/importtemplate"
	"beike/internal/normalize"
	"beike/internal/platform"
	"golang.org/x/text/encoding/simplifiedchinese"
)

// ParseCustomerCSV uses the same published templates and row validation as Excel.
func ParseCustomerCSV(ctx context.Context, body []byte, layouts importtemplate.Layouts) ([]CustomerRow, []Exception, error) {
	const sheet = "CSV"
	body = bytes.TrimPrefix(body, []byte{0xef, 0xbb, 0xbf})
	if !utf8.Valid(body) {
		decoded, err := simplifiedchinese.GB18030.NewDecoder().Bytes(body)
		if err != nil || bytes.ContainsRune(decoded, utf8.RuneError) {
			return nil, nil, platform.Invalid("CSV 编码无法识别，请另存为 UTF-8 CSV 后上传")
		}
		body = decoded
	}
	reader := csv.NewReader(bytes.NewReader(body))
	// As for Excel, a data row may omit trailing empty fields.
	reader.FieldsPerRecord = -1
	header, err := reader.Read()
	if err != nil {
		return nil, nil, platform.Invalid("无法读取 CSV 表头，请核对文件格式")
	}
	order, matched := layouts.Match(header)
	if !matched {
		return nil, nil, platform.Invalid("CSV 表头与客户授权模板不一致，请核对列名和顺序")
	}
	var out []CustomerRow
	var issues []Exception
	for n := 0; ; n++ {
		if err := ctx.Err(); err != nil {
			return nil, nil, err
		}
		raw, err := reader.Read()
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			var parseErr *csv.ParseError
			if errors.As(err, &parseErr) {
				return nil, nil, platform.Invalid("CSV 第 " + strconv.Itoa(parseErr.Line) + " 行格式不正确")
			}
			return nil, nil, err
		}
		if n >= maxRows {
			return nil, nil, platform.Invalid("单批最多扫描 30 万个数据行（含空行和异常行）")
		}
		if normalize.RowEmpty(raw) {
			continue
		}
		line, _ := reader.FieldPos(0)
		item, issue := parseCustomerRow(sheet, line, order.Canonical(raw))
		if issue != nil {
			issues = append(issues, *issue)
		} else {
			out = append(out, item)
		}
	}
	if len(out) == 0 && len(issues) == 0 {
		issues = append(issues, Exception{Sheet: sheet, Reason: "授权信息表没有可入库的数据行"})
	}
	return out, issues, nil
}
