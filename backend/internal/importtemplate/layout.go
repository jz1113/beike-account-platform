// Package importtemplate owns published Excel layouts and the mapping to stable import fields.
package importtemplate

import (
	"context"
	"errors"
	"slices"
	"strings"
	"unicode"
	"unicode/utf8"

	"beike/internal/platform"

	"github.com/jackc/pgx/v5"
)

const (
	Supplier      = "SUPPLIER"
	History       = "HISTORY"
	Distribution  = "DISTRIBUTION"
	QuarkSupplier = "QUARK_SUPPLIER"
	QuarkCustomer = "QUARK_CUSTOMER"
	HighValue     = "HIGH_VALUE"
)

type spec struct {
	kind, title, filename string
	fields                []string
	required              []string
	textFields            []int
	widths                []float64
	highlight             []int
}

var catalog = []spec{
	{kind: Supplier, title: "供应商账号提报", filename: "supplier-template.xlsx",
		fields:     []string{"提报日期", "账号昵称", "账号id", "主页链接", "粉丝量", "作品数", "类目", "提报人"},
		required:   []string{"账号昵称", "账号id", "主页链接"},
		textFields: []int{2}, widths: []float64{19, 24, 28, 48, 16, 16, 20, 20}},
	{kind: History, title: "历史账号库", filename: "history-template.xlsx",
		fields:     []string{"平台", "账号昵称", "主页链接", "id"},
		required:   []string{"平台", "主页链接", "id"},
		textFields: []int{0, 1, 2, 3}, widths: []float64{22, 22, 65, 30}},
	{kind: Distribution, title: "客户评级表", filename: "distribution-template.xlsx",
		fields: []string{"序号", "平台", "是否失效数据", "账号昵称", "主页链接", "跨平台昵称重复", "小红书号/抖音号", "账号等级",
			"粉丝总数", "作品总数", "审核状态", "重复状态", "提交时间", "上传状态", "机审不通过原因", "备注"},
		required:   []string{"主页链接"},
		textFields: []int{6}, widths: []float64{10, 12, 14, 22, 36, 16, 20, 12, 14, 14, 16, 14, 22, 14, 32, 30},
		highlight: []int{3, 4, 6, 7, 10, 11, 14, 15}},
	{kind: QuarkSupplier, title: "夸克供应商授权", filename: "quark-supplier-template.xlsx",
		fields:     []string{"建联人", "提交授权时间", "夸克昵称", "夸克ID", "领域选择", "平台", "外站昵称", "外站id", "外站主页链接", "账号等级", "私信截图"},
		required:   []string{"建联人", "夸克昵称", "夸克ID", "外站昵称", "外站id", "外站主页链接", "私信截图"},
		textFields: []int{3, 7}, widths: []float64{20, 22, 22, 24, 20, 16, 22, 24, 48, 16, 28}},
	{kind: QuarkCustomer, title: "夸克客户授权", filename: "quark-customer-template.xlsx",
		fields: []string{"平台", "账号名称", "作者名称", "领域", "主页链接", "操作时间", "关联时间", "作者等级",
			"抖音授权状态", "小红书授权状态", "大众点评授权状态", "携程授权状态"},
		required: []string{"主页链接", "操作时间"},
		widths:   []float64{16, 24, 24, 20, 48, 22, 22, 16, 21, 21, 21, 21}},
	{kind: HighValue, title: "高价值账号", filename: "high-value-template.xlsx",
		fields: []string{"昵称", "链接"}, required: []string{"链接"}, widths: []float64{24, 55}},
}

func lookup(kind string) (spec, error) {
	for _, s := range catalog {
		if s.kind == kind {
			return s, nil
		}
	}
	return spec{}, pgx.ErrNoRows
}

// Fields returns field identities in the canonical order used by existing parsers and exports.
func Fields(kind string) []string {
	s, _ := lookup(kind)
	return slices.Clone(s.fields)
}

type Column struct {
	Field  string `json:"field"`
	Header string `json:"header"`
}

func (s spec) defaults() []Column {
	columns := make([]Column, len(s.fields))
	for i, field := range s.fields {
		columns[i] = Column{Field: field, Header: field}
	}
	return columns
}

type Layouts struct {
	spec     spec
	versions [][]Column
}

func Defaults(kind string) Layouts {
	s, _ := lookup(kind)
	return Layouts{spec: s, versions: [][]Column{s.defaults()}}
}

type querier interface {
	Query(context.Context, string, ...any) (pgx.Rows, error)
}

func Load(ctx context.Context, q querier, kind string) (Layouts, error) {
	s, err := lookup(kind)
	if err != nil {
		return Layouts{}, err
	}
	ls := Defaults(kind)
	rows, err := q.Query(ctx, `SELECT DISTINCT columns FROM import_template_revisions WHERE kind=$1`, s.kind)
	if err != nil {
		return Layouts{}, err
	}
	defer rows.Close()
	for rows.Next() {
		var columns []Column
		if err := rows.Scan(&columns); err != nil {
			return Layouts{}, err
		}
		ls.versions = append(ls.versions, columns)
	}
	return ls, rows.Err()
}

// Match maps each canonical field to its position in a published header row.
func (ls Layouts) Match(headers []string) (Order, bool) {
	headers = ls.spec.normalized(headers)
	for _, columns := range ls.versions {
		if !sameHeaders(columns, headers) {
			continue
		}
		positions := make([]int, len(ls.spec.fields))
		for i := range positions {
			positions[i] = -1
		}
		identity := len(columns) == len(ls.spec.fields)
		for pos, col := range columns {
			if col.Field == "" {
				identity = false
				continue
			}
			index := slices.Index(ls.spec.fields, col.Field)
			if index < 0 {
				identity = false
				continue
			}
			positions[index] = pos
			identity = identity && index == pos
		}
		return Order{positions: positions, identity: identity}, true
	}
	return Order{}, false
}

func (s spec) normalized(headers []string) []string {
	if s.kind == Supplier || s.kind == History {
		return headers
	}
	headers = slices.Clone(headers)
	for i := range headers {
		headers[i] = strings.TrimSpace(headers[i])
	}
	for len(headers) > 0 && headers[len(headers)-1] == "" {
		headers = headers[:len(headers)-1]
	}
	if s.kind == Distribution && len(headers) == len(s.fields)+1 && headers[len(s.fields)] == "分发时间" {
		headers = headers[:len(s.fields)]
	}
	return headers
}

func sameHeaders(columns []Column, headers []string) bool {
	if len(columns) != len(headers) {
		return false
	}
	for i, c := range columns {
		if c.Header != headers[i] {
			return false
		}
	}
	return true
}

type Order struct {
	positions []int
	identity  bool
}

func (o Order) Position(canonical int) int {
	return o.positions[canonical]
}

// Canonical maps mapped columns into canonical field indices and drops ignored custom columns.
func (o Order) Canonical(raw []string) []string {
	if o.identity {
		return raw
	}
	values := make([]string, len(o.positions))
	for field, pos := range o.positions {
		if pos >= 0 && pos < len(raw) {
			values[field] = raw[pos]
		}
	}
	return values
}

func (s spec) validate(columns []Column) error {
	if len(columns) == 0 || len(columns) > 100 {
		return platform.Invalid("模板须包含 1–100 列")
	}
	fields := map[string]bool{}
	headers := map[string]bool{}
	for _, c := range columns {
		header := c.Header
		if header == "" || header != strings.TrimSpace(header) || utf8.RuneCountInString(header) > 80 || strings.ContainsFunc(header, unicode.IsControl) {
			return platform.Invalid("表头须为 1–80 字，且不能包含首尾空格或控制字符")
		}
		folded := strings.ToLower(header)
		if headers[folded] {
			return platform.Invalid("列名不能重复")
		}
		headers[folded] = true
		if c.Field != "" {
			if fields[c.Field] || !slices.Contains(s.fields, c.Field) {
				return platform.Invalid("请为每列选择不同的系统字段")
			}
			fields[c.Field] = true
			if otherField := s.reservedField(header); otherField != "" && otherField != c.Field {
				return platform.Invalid("「" + header + "」已用于系统字段「" + otherField + "」")
			}
		} else if otherField := s.reservedField(header); otherField != "" {
			return platform.Invalid("「" + header + "」是系统字段「" + otherField + "」的保留名，请绑定到对应系统字段或更换列名")
		}
		if s.kind == HighValue && (strings.HasPrefix(folded, "https://") || strings.HasPrefix(folded, "http://")) {
			return platform.Invalid("高价值账号模板的列名不能是网址")
		}
	}
	var missing []string
	for _, req := range s.required {
		if !fields[req] {
			missing = append(missing, req)
		}
	}
	if len(missing) > 0 {
		return platform.Invalid("缺少必填系统字段：" + strings.Join(missing, "、"))
	}
	return nil
}

func (s spec) reservedField(header string) string {
	for _, field := range s.fields {
		if strings.EqualFold(field, header) {
			return field
		}
	}
	if s.kind == HighValue {
		return HighValueField(header)
	}
	return ""
}

// HighValueField also covers headings accepted by the historical free-form import.
func HighValueField(header string) string {
	switch strings.TrimSpace(header) {
	case "昵称", "账号昵称", "达人昵称", "作者名称":
		return "昵称"
	case "链接", "主页链接", "外站主页链接", "账号主页", "主页":
		return "链接"
	}
	return ""
}

var errMappingConflict = errors.New("相同表头已用于另一种字段顺序，请调整列名后再发布")

func (ls Layouts) checkConflict(columns []Column) error {
	headers := make([]string, len(columns))
	for i, c := range columns {
		headers[i] = c.Header
	}
	for _, previous := range ls.versions {
		if sameHeaders(previous, headers) && !slices.Equal(previous, columns) {
			return errMappingConflict
		}
	}
	return nil
}
