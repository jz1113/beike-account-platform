package importjob

import (
	"beike/internal/importtemplate"
	"beike/internal/platform"
	"crypto/sha256"
	"encoding/hex"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"unicode/utf8"

	"github.com/xuri/excelize/v2"
)

var supplierHeaders = importtemplate.Fields(importtemplate.Supplier)

type singleSubmission struct {
	OrgID      int64  `json:"org_id"`
	ReportedOn string `json:"reported_on"`
	Nickname   string `json:"nickname"`
	AccountID  string `json:"account_id"`
	Homepage   string `json:"homepage"`
	Followers  string `json:"followers"`
	Works      string `json:"works"`
	Category   string `json:"category"`
	Reporter   string `json:"reporter"`
}

func (s *singleSubmission) trim() {
	s.Nickname = strings.TrimSpace(s.Nickname)
	s.AccountID = strings.TrimSpace(s.AccountID)
	s.Homepage = strings.TrimSpace(s.Homepage)
	s.Followers = strings.TrimSpace(s.Followers)
	s.Works = strings.TrimSpace(s.Works)
	s.Category = strings.TrimSpace(s.Category)
	s.Reporter = strings.TrimSpace(s.Reporter)
}

func (s singleSubmission) missing() string {
	switch {
	case s.Nickname == "":
		return "账号昵称不能为空"
	case s.AccountID == "":
		return "账号 ID 不能为空"
	case s.Homepage == "":
		return "主页链接不能为空"
	case s.Followers == "":
		return "粉丝量不能为空"
	case s.Works == "":
		return "作品数不能为空"
	default:
		return ""
	}
}

func (s *singleSubmission) applyDefaults(orgName string) string {
	if s.Category == "" {
		s.Category = "无"
	}
	if s.Reporter == "" {
		s.Reporter = orgName
		if utf8.RuneCountInString(s.Reporter) > 50 {
			return "机构名称超过 50 字，请手动填写提报人"
		}
	}
	return ""
}

func (s singleSubmission) cells() []string {
	return []string{s.ReportedOn, s.Nickname, s.AccountID, s.Homepage, s.Followers, s.Works, s.Category, s.Reporter}
}

func writeSupplierWorkbook(path string, cells []string) error {
	f := excelize.NewFile()
	defer f.Close()
	header := make([]any, len(supplierHeaders))
	for i, name := range supplierHeaders {
		header[i] = name
	}
	if e := f.SetSheetRow("Sheet1", "A1", &header); e != nil {
		return e
	}
	row := make([]any, len(cells))
	for i, value := range cells {
		row[i] = value
	}
	if e := f.SetSheetRow("Sheet1", "A2", &row); e != nil {
		return e
	}
	if len(cells) > 2 {
		if e := f.SetCellStr("Sheet1", "C2", cells[2]); e != nil {
			return e
		}
	}
	return f.SaveAs(path)
}

func SupplierTemplate(w http.ResponseWriter, r *http.Request, u platform.User) error {
	if !u.CanImport {
		return platform.ErrForbidden
	}
	return importtemplate.Download(w, r, importtemplate.Supplier)
}

func currentRules(r *http.Request) (admissionRules, error) {
	var rules admissionRules
	e := platform.DB.QueryRow(r.Context(), `SELECT min_followers_douyin,min_followers_xiaohongshu,min_followers_bilibili,min_works FROM settings WHERE id=1`).Scan(&rules.MinFollowersDouyin, &rules.MinFollowersXiaohongshu, &rules.MinFollowersBilibili, &rules.MinWorks)
	return rules, e
}

// Single 把一条供应商提报写成模板工作簿，校验通过后进入现有导入与查重。
func Single(w http.ResponseWriter, r *http.Request, u platform.User) error {
	if !u.CanImport {
		return platform.ErrForbidden
	}
	var in singleSubmission
	if e := platform.Decode(r, &in); e != nil {
		return e
	}
	in.trim()
	in.ReportedOn = platform.CurrentDay()
	if message := in.missing(); message != "" {
		return platform.Invalid(message)
	}
	org := u.OrgID
	if u.Global() && in.OrgID > 0 {
		org = in.OrgID
	}
	var orgKind, orgName string
	if e := platform.DB.QueryRow(r.Context(), `SELECT kind,name FROM organizations WHERE id=$1 AND active`, org).Scan(&orgKind, &orgName); e != nil {
		return platform.Invalid("机构不存在或已停用")
	}
	if orgKind != "SUPPLIER" {
		return platform.Invalid("账号提报请选择供应商机构")
	}
	orgName = strings.TrimSpace(orgName)
	if message := in.applyDefaults(orgName); message != "" {
		return platform.Invalid(message)
	}
	rules, e := currentRules(r)
	if e != nil {
		return e
	}
	folder := filepath.Join(dataDir, "uploads")
	if e = os.MkdirAll(folder, 0700); e != nil {
		return e
	}
	path := filepath.Join(folder, platform.Token()+".xlsx")
	if e = writeSupplierWorkbook(path, in.cells()); e != nil {
		os.Remove(path)
		return platform.Invalid("提报保存失败")
	}
	rows, e := parseWorkbook(r.Context(), path, "SUPPLIER", rules)
	if e != nil {
		os.Remove(path)
		return platform.Invalid(e.Error())
	}
	if len(rows) != 1 || rows[0].Outcome == "REJECTED" {
		os.Remove(path)
		reason := "提报未通过校验"
		if len(rows) == 1 && rows[0].Reason != "" {
			reason = rows[0].Reason
		}
		return platform.Invalid(reason)
	}
	file, e := os.Open(path)
	if e != nil {
		os.Remove(path)
		return platform.Invalid("提报保存失败")
	}
	hasher := sha256.New()
	_, e = io.Copy(hasher, file)
	file.Close()
	if e != nil {
		os.Remove(path)
		return platform.Invalid("提报保存失败")
	}
	id, e := storeImport(r.Context(), u, org, "SUPPLIER", "单条提报.xlsx", path, hex.EncodeToString(hasher.Sum(nil)))
	if e != nil {
		return e
	}
	platform.Respond(w, 202, map[string]any{"id": id})
	return nil
}
