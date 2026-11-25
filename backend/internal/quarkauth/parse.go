package quarkauth

import (
	"archive/zip"
	"bytes"
	"context"
	"errors"
	_ "golang.org/x/image/webp"
	"image"
	_ "image/gif"
	_ "image/jpeg"
	_ "image/png"
	"io"
	"path"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"beike/internal/importtemplate"
	"beike/internal/normalize"
	"beike/internal/platform"

	"github.com/xuri/excelize/v2"
)

const (
	natureNormal = "普通账号"
	natureHigh   = "高价值账号"
	maxRows      = 300000
	maxImage     = 8 << 20
	maxZipBytes  = 200 << 20
)

var supplierHeaders = importtemplate.Fields(importtemplate.QuarkSupplier)
var customerHeaders = importtemplate.Fields(importtemplate.QuarkCustomer)

// SupplierRow 是供应商模板的一行。
type SupplierRow struct {
	RowNo              int
	Nature             string
	Reporter           string
	SupplierSubmitText string
	QuarkNickname      string
	QuarkID            string
	Domain             string
	Platform           string
	ExternalNickname   string
	ExternalID         string
	Homepage           string
	URLKey             string
	SupplierLevel      string
	Screenshot         string
	Image              []byte
	ImageType          string
	Reason             string
}

// CustomerRow 是客户授权表的一行。
type CustomerRow struct {
	Sheet           string
	RowNo           int
	Platform        string
	AccountName     string
	AuthorName      string
	Domain          string
	Homepage        string
	URLKey          string
	ExternalID      string
	SubmitAt        *time.Time
	LinkedAt        *time.Time
	Level           string
	AuthDouyin      string
	AuthXiaohongshu string
	AuthDianping    string
	AuthCtrip       string
}

// Exception 是导入时未能入库的行。
type Exception struct {
	Sheet    string `json:"sheet"`
	RowNo    int    `json:"row_no"`
	Platform string `json:"platform"`
	Homepage string `json:"homepage"`
	Reason   string `json:"reason"`
}

func workbookOptions() excelize.Options {
	return excelize.Options{RawCellValue: true, UnzipSizeLimit: 512 << 20, UnzipXMLSizeLimit: 16 << 20}
}

func openWorkbook(path string) (*excelize.File, error) {
	f, err := excelize.OpenFile(path, workbookOptions())
	if err != nil {
		return nil, platform.Invalid("无法读取 Excel，请上传 .xlsx 工作簿")
	}
	return f, nil
}

var errSheetHeader = errors.New("表头与模板不一致")

// The budget spans all worksheets. Sparse gaps and invalid rows also cost a row.
func scanSheet(ctx context.Context, f *excelize.File, name string, remaining *int, visit func(int, []string), layouts importtemplate.Layouts) error {
	rows, err := f.Rows(name)
	if err != nil {
		return platform.Invalid("读取工作表失败")
	}
	defer rows.Close()
	var order importtemplate.Order
	for n := 1; rows.Next(); n++ {
		if err := ctx.Err(); err != nil {
			return err
		}
		if n > 1 {
			if *remaining == 0 {
				return platform.Invalid("单批最多扫描 30 万个数据行（含空行和异常行）")
			}
			*remaining = *remaining - 1
		}
		raw, err := rows.Columns(excelize.Options{RawCellValue: true})
		if err != nil {
			return platform.Invalid("读取工作表失败")
		}
		if n == 1 {
			var matched bool
			order, matched = layouts.Match(raw)
			if !matched {
				return errSheetHeader
			}
			continue
		}
		if !normalize.RowEmpty(raw) {
			visit(n, order.Canonical(raw))
		}
	}
	if rows.Error() != nil {
		return platform.Invalid("读取工作表失败")
	}
	return nil
}

// ParseSupplier 读取供应商 11 列模板（无需人工选择账号性质，默认先入普通账号并由高价值校准识别）。
func ParseSupplier(ctx context.Context, path string, images map[string][]byte, custom ...importtemplate.Layouts) ([]SupplierRow, error) {
	f, err := openWorkbook(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	sheets := f.GetSheetList()
	if len(sheets) == 0 {
		return nil, platform.Invalid("Excel 工作簿未包含有效工作表")
	}
	var out []SupplierRow
	remaining := maxRows
	seenQuark := map[string]int{}
	seenURL := map[string]int{}
	seenExt := map[string]int{}
	layouts := importtemplate.Defaults(importtemplate.QuarkSupplier)
	if len(custom) > 0 {
		layouts = custom[0]
	}
	err = scanSheet(ctx, f, sheets[0], &remaining, func(rowNo int, raw []string) {
		item := SupplierRow{
			RowNo:              rowNo,
			Nature:             natureNormal,
			Reporter:           normalize.TrimCell(raw, 0),
			SupplierSubmitText: normalize.TrimCell(raw, 1),
			QuarkNickname:      normalize.TrimCell(raw, 2),
			QuarkID:            normalize.TrimCell(raw, 3),
			Domain:             normalize.TrimCell(raw, 4),
			Platform:           normalize.TrimCell(raw, 5),
			ExternalNickname:   normalize.TrimCell(raw, 6),
			ExternalID:         normalize.TrimCell(raw, 7),
			Homepage:           normalize.TrimCell(raw, 8),
			SupplierLevel:      normalize.TrimCell(raw, 9),
			Screenshot:         normalize.TrimCell(raw, 10),
		}
		item.Reason = validateSupplier(&item, images)
		if item.Reason == "" {
			if prev, ok := seenQuark[item.QuarkID]; ok {
				item.Reason = "本文件夸克ID与第 " + strconv.Itoa(prev) + " 行重复"
			} else {
				seenQuark[item.QuarkID] = item.RowNo
			}
		}
		if item.Reason == "" {
			key := item.Platform + "\x00" + item.URLKey
			if prev, ok := seenURL[key]; ok {
				item.Reason = "本文件主页与第 " + strconv.Itoa(prev) + " 行重复"
			} else {
				seenURL[key] = item.RowNo
			}
		}
		if item.Reason == "" && item.ExternalID != "" {
			key := item.Platform + "\x00" + item.ExternalID
			if prev, ok := seenExt[key]; ok {
				item.Reason = "本文件外站ID与第 " + strconv.Itoa(prev) + " 行重复"
			} else {
				seenExt[key] = item.RowNo
			}
		}
		out = append(out, item)
	}, layouts)
	if errors.Is(err, errSheetHeader) {
		return nil, platform.Invalid("表头须与供应商模板一致，请先下载模板")
	}
	if err != nil {
		return nil, err
	}
	if len(out) == 0 {
		return nil, platform.Invalid("表格没有可导入的数据行")
	}
	return out, nil
}

func validateSupplier(item *SupplierRow, images map[string][]byte) string {
	item.Nature = natureNormal
	if item.Reporter == "" || item.QuarkNickname == "" || item.QuarkID == "" || item.ExternalNickname == "" || item.ExternalID == "" || item.Homepage == "" {
		return "建联人、夸克昵称、夸克ID、外站昵称、外站id、外站主页链接都不能为空"
	}
	if normalize.ContainsEmoji(item.ExternalNickname) {
		return "外站昵称不能包含表情符号，请删除表情后重新导入"
	}
	if normalize.ContainsEmoji(item.QuarkNickname) {
		return "夸克昵称不能包含表情符号，请删除表情后重新导入"
	}
	if utf8.RuneCountInString(item.QuarkID) > 128 || utf8.RuneCountInString(item.ExternalID) > 128 {
		return "夸克ID或外站id过长"
	}
	site, key, err := normalize.HomepageURL(item.Homepage)
	if err != nil {
		return err.Error()
	}
	if site == "B站" {
		return "夸克授权仅支持抖音和小红书主页"
	}
	if item.Platform == "" {
		item.Platform = site
	}
	if item.Platform != site {
		return "平台与主页链接不一致"
	}
	item.Homepage = key
	item.URLKey = key
	item.ExternalID = strings.TrimSpace(item.ExternalID)
	return attachImage(item, images)
}

func attachImage(item *SupplierRow, images map[string][]byte) string {
	ref := strings.TrimSpace(item.Screenshot)
	if ref == "" {
		return "私信截图为必传"
	}
	if strings.HasPrefix(strings.ToLower(ref), "http://") || strings.HasPrefix(strings.ToLower(ref), "https://") {
		if len(ref) > 2048 {
			return "截图链接过长"
		}
		return ""
	}
	name := strings.ToLower(path.Base(strings.ReplaceAll(ref, "\\", "/")))
	body, ok := images[name]
	if !ok {
		return "找不到截图文件 " + path.Base(ref) + "，请在压缩包中提供同名图片，或填写 https 链接"
	}
	kind := contentTypeOf(body, name)
	if !strings.HasPrefix(kind, "image/") {
		return "截图只接受 jpg、png、gif、webp"
	}
	if len(body) > maxImage {
		return "单张截图不能超过 8MB"
	}
	cfg, _, err := image.DecodeConfig(bytes.NewReader(body))
	if err != nil || cfg.Width < 1 || cfg.Height < 1 || cfg.Width > 16_000_000/cfg.Height {
		return "截图损坏或超过 1600 万像素"
	}
	if _, _, err = image.Decode(bytes.NewReader(body)); err != nil {
		return "无法解码截图，请重新上传原图"
	}
	item.Image = body
	item.ImageType = kind
	return ""
}

// ReadImages 读取与表格一起上传的截图压缩包。键为小写文件名。
func ReadImages(body []byte) (map[string][]byte, error) {
	if len(body) == 0 {
		return map[string][]byte{}, nil
	}
	zr, err := zip.NewReader(bytes.NewReader(body), int64(len(body)))
	if err != nil {
		return nil, platform.Invalid("截图压缩包无法读取，请上传 zip")
	}
	out := map[string][]byte{}
	var expanded uint64
	for _, file := range zr.File {
		if file.FileInfo().IsDir() {
			continue
		}
		expanded += file.UncompressedSize64
		if expanded > maxZipBytes || len(out) > maxRows {
			return nil, platform.Invalid("截图压缩包过大")
		}
		name := strings.ToLower(path.Base(file.Name))
		if name == "" || strings.HasPrefix(name, ".") {
			continue
		}
		rc, err := file.Open()
		if err != nil {
			return nil, platform.Invalid("截图压缩包无法读取")
		}
		buf, err := io.ReadAll(io.LimitReader(rc, maxImage+1))
		rc.Close()
		if err != nil {
			return nil, platform.Invalid("截图压缩包无法读取")
		}
		out[name] = buf
	}
	return out, nil
}

// ParseCustomer 合并客户授权表里所有表头一致的工作表。
func ParseCustomer(ctx context.Context, path string, custom ...importtemplate.Layouts) ([]CustomerRow, []Exception, error) {
	f, err := openWorkbook(path)
	if err != nil {
		return nil, nil, err
	}
	defer f.Close()
	sheets := f.GetSheetList()
	if len(sheets) == 0 {
		return nil, nil, platform.Invalid("Excel 工作簿未包含有效工作表")
	}
	out := []CustomerRow{}
	exceptions := []Exception{}
	remaining := maxRows
	layouts := importtemplate.Defaults(importtemplate.QuarkCustomer)
	if len(custom) > 0 {
		layouts = custom[0]
	}
	for _, name := range sheets {
		err := scanSheet(ctx, f, name, &remaining, func(rowNo int, raw []string) {
			item, issue := parseCustomerRow(name, rowNo, raw)
			if issue != nil {
				exceptions = append(exceptions, *issue)
				return
			}
			out = append(out, item)
		}, layouts)
		if errors.Is(err, errSheetHeader) {
			exceptions = append(exceptions, Exception{Sheet: name, RowNo: 1, Reason: "表头与授权信息模板不一致，已跳过该表"})
		} else if err != nil {
			return nil, nil, err
		}
	}
	if len(out) == 0 && len(exceptions) == 0 {
		exceptions = append(exceptions, Exception{Reason: "授权信息表没有可入库的数据行"})
	}
	return out, exceptions, nil
}

func parseCustomerRow(name string, rowNo int, raw []string) (CustomerRow, *Exception) {
	item := CustomerRow{
		Sheet: name, RowNo: rowNo,
		Platform:        normalize.TrimCell(raw, 0),
		AccountName:     normalize.TrimCell(raw, 1),
		AuthorName:      normalize.TrimCell(raw, 2),
		Domain:          normalize.TrimCell(raw, 3),
		Homepage:        normalize.TrimCell(raw, 4),
		Level:           normalize.TrimCell(raw, 7),
		AuthDouyin:      normalize.TrimCell(raw, 8),
		AuthXiaohongshu: normalize.TrimCell(raw, 9),
		AuthDianping:    normalize.TrimCell(raw, 10),
		AuthCtrip:       normalize.TrimCell(raw, 11),
	}
	if reason := fillCustomer(&item, normalize.TrimCell(raw, 5), normalize.TrimCell(raw, 6)); reason != "" {
		return item, &Exception{Sheet: name, RowNo: rowNo, Platform: item.Platform, Homepage: item.Homepage, Reason: reason}
	}
	return item, nil
}

func fillCustomer(item *CustomerRow, submitText, linkText string) string {
	if item.Homepage == "" {
		return "主页链接为空"
	}
	site, key, err := normalize.HomepageURL(item.Homepage)
	if err != nil {
		return err.Error()
	}
	if site == "B站" {
		return "夸克授权仅支持抖音和小红书主页"
	}
	if item.Platform == "" {
		item.Platform = site
	}
	if item.Platform != site {
		return "平台与主页链接不一致"
	}
	item.Homepage = key
	item.URLKey = key
	item.ExternalID = externalID(key)
	if submitText == "" {
		return "操作时间为空"
	}
	submitAt, ok := parseShanghaiTime(submitText)
	if !ok {
		return "操作时间无法识别"
	}
	item.SubmitAt = &submitAt
	if linkText != "" {
		linked, ok := parseShanghaiTime(linkText)
		if !ok {
			return "关联时间无法识别"
		}
		item.LinkedAt = &linked
	}
	if item.AuthorName == "" {
		item.AuthorName = item.AccountName
	}
	return ""
}

func externalID(canonical string) string {
	u := strings.TrimSuffix(canonical, "/")
	if i := strings.LastIndex(u, "/"); i >= 0 {
		return u[i+1:]
	}
	return ""
}

func parseShanghaiTime(raw string) (time.Time, bool) {
	raw = strings.TrimSpace(raw)
	loc, err := time.LoadLocation("Asia/Shanghai")
	if err != nil {
		loc = time.FixedZone("CST", 8*3600)
	}
	for _, layout := range []string{
		"2006-01-02 15:04:05", "2006-01-02 15:04", "2006-01-02",
		"2006-01-02T15:04:05", "2006-01-02T15:04",
		"2006/01/02 15:04:05", "2006/1/2 15:04:05", "2006/01/02",
	} {
		if parsed, err := time.ParseInLocation(layout, raw, loc); err == nil {
			return parsed, true
		}
	}
	serial, err := strconv.ParseFloat(raw, 64)
	if err != nil || serial < 20000 || serial > 80000 {
		return time.Time{}, false
	}
	parsed, err := excelize.ExcelDateToTime(serial, false)
	if err != nil {
		return time.Time{}, false
	}
	return time.Date(parsed.Year(), parsed.Month(), parsed.Day(), parsed.Hour(), parsed.Minute(), parsed.Second(), 0, loc), true
}
