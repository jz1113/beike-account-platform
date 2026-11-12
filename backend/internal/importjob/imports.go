package importjob

import (
	"archive/zip"
	"beike/internal/platform"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"encoding/xml"
	"errors"
	"fmt"
	"github.com/jackc/pgx/v5"
	"github.com/xuri/excelize/v2"
	"io"
	"math/big"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"
)

// dataDir 保存上传原文件；wake 用于唤醒后台任务循环。
var (
	dataDir string
	wake    = make(chan struct{}, 1)
)

// SetDataDir 设置上传文件的存放根目录。
func SetDataDir(dir string) { dataDir = dir }

type admissionRules struct {
	MinFollowersDouyin      int64
	MinFollowersXiaohongshu int64
	MinWorks                int64
}

func (a admissionRules) minFollowers(plat string) int64 {
	switch plat {
	case "抖音":
		return a.MinFollowersDouyin
	case "小红书":
		return a.MinFollowersXiaohongshu
	default:
		return 0
	}
}

type parsedRow struct {
	No                                                int
	Raw                                               []string
	Platform, Nickname, ID, URL, Key, Outcome, Reason string
	Category, Reporter                                string
	Followers                                         *int64
}

type parsedImportRows struct {
	rows  []parsedRow
	batch int64
	org   int64
	index int
}

func (s *parsedImportRows) Next() bool {
	s.index++
	return s.index < len(s.rows)
}

func (s *parsedImportRows) Values() ([]any, error) {
	p := s.rows[s.index]
	raw, err := json.Marshal(p.Raw)
	if err != nil {
		return nil, err
	}
	return []any{s.batch, s.org, p.No, raw, p.Platform, p.Nickname, p.ID, p.URL, p.Key, p.Followers, p.Outcome, p.Reason, p.Category, p.Reporter}, nil
}

func (s *parsedImportRows) Err() error { return nil }

var followerPattern = regexp.MustCompile(`^[0-9]+(?:\.[0-9]+)?$`)
var workCountPattern = regexp.MustCompile(`^[0-9]+$`)

func NormalizePlatform(raw string) string {
	switch strings.ToLower(strings.TrimSpace(raw)) {
	case "b站", "bilibili", "哔哩哔哩":
		return "B站"
	default:
		return strings.TrimSpace(raw)
	}
}

func NormalizeURL(raw string) (string, string, error) {
	u, e := url.Parse(strings.TrimSpace(raw))
	if e != nil || u.Scheme != "https" || u.User != nil || u.Port() != "" {
		return "", "", errors.New("需要完整 HTTPS 主页链接")
	}
	host := strings.TrimPrefix(strings.ToLower(u.Hostname()), "www.")
	prefix, site := "", ""
	switch host {
	case "douyin.com":
		prefix = "/user/"
		site = "抖音"
	case "xiaohongshu.com":
		prefix = "/user/profile/"
		site = "小红书"
	case "space.bilibili.com":
		prefix, site = "/", "B站"
	default:
		return "", "", errors.New("仅支持抖音、小红书、B站的完整主页链接")
	}
	path := strings.TrimSuffix(u.Path, "/")
	id := strings.TrimPrefix(path, prefix)
	if !strings.HasPrefix(path, prefix) || id == "" || strings.Contains(id, "/") || strings.IndexFunc(id, unicode.IsSpace) >= 0 || len(raw) > 2048 {
		return "", "", errors.New("链接不是有效用户主页")
	}
	if site == "B站" {
		if !workCountPattern.MatchString(id) || strings.ToLower(u.Hostname()) != host {
			return "", "", errors.New("B站主页须使用 space.bilibili.com/数字UID")
		}
		u.Host = host
	} else {
		u.Host = "www." + host
	}
	u.Path = path
	u.RawPath = ""
	u.RawQuery = ""
	u.Fragment = ""
	return site, u.String(), nil
}
func followers(raw string) (*int64, error) {
	s := strings.TrimSpace(raw)
	if s == "" {
		return nil, nil
	}
	mult := int64(1)
	for _, suffix := range []string{"万", "W", "w"} {
		if strings.HasSuffix(s, suffix) {
			s = strings.TrimSuffix(s, suffix)
			mult = 10000
			break
		}
	}
	if mult == 1 && strings.Contains(s, ".") {
		return nil, errors.New("粉丝量为无单位小数，请补全人数或万/W单位")
	}
	if !followerPattern.MatchString(s) {
		return nil, errors.New("粉丝量格式无效")
	}
	n, ok := new(big.Rat).SetString(s)
	if !ok || n.Sign() < 0 {
		return nil, errors.New("粉丝量格式无效")
	}
	n.Mul(n, new(big.Rat).SetInt64(mult))
	if !n.IsInt() || !n.Num().IsInt64() {
		return nil, errors.New("粉丝量必须能转换为整数人数")
	}
	v := n.Num().Int64()
	return &v, nil
}

type cellXML struct {
	Ref     string  `xml:"r,attr"`
	Type    string  `xml:"t,attr"`
	Formula *string `xml:"f"`
	Value   string  `xml:"v"`
}
type rowXML struct {
	No    int       `xml:"r,attr"`
	Cells []cellXML `xml:"c"`
}
type rowFlags struct{ NumericID, Formula bool }

func metadata(path string, idColumn string) (map[int]rowFlags, error) {
	z, e := zip.OpenReader(path)
	if e != nil {
		return nil, e
	}
	defer z.Close()
	var expanded uint64
	for _, f := range z.File {
		expanded += f.UncompressedSize64
		if expanded > 512<<20 || strings.Contains(strings.ToLower(f.Name), "vbaproject") {
			return nil, errors.New("文件解压后过大或包含宏")
		}
	}
	if len(z.File) > 5000 {
		return nil, errors.New("工作簿结构过大")
	}
	flags := map[int]rowFlags{}
	found := false
	for _, f := range z.File {
		if f.Name != "xl/worksheets/sheet1.xml" {
			continue
		}
		found = true
		r, e := f.Open()
		if e != nil {
			return nil, e
		}
		d := xml.NewDecoder(r)
		for {
			t, e := d.Token()
			if e == io.EOF {
				break
			}
			if e != nil {
				r.Close()
				return nil, e
			}
			if v, ok := t.(xml.StartElement); ok && v.Name.Local == "row" {
				var row rowXML
				if e = d.DecodeElement(&row, &v); e != nil {
					r.Close()
					return nil, e
				}
				flag := rowFlags{}
				for _, c := range row.Cells {
					if c.Formula != nil {
						flag.Formula = true
					}
					if c.Ref == idColumn+strconv.Itoa(row.No) {
						flag.NumericID = c.Type == "" || c.Type == "n"
					}
				}
				if flag.NumericID || flag.Formula {
					flags[row.No] = flag
				}
			}
		}
		r.Close()
	}
	if !found {
		return nil, errors.New("请使用模板的首个工作表，不支持重建工作表结构")
	}
	return flags, nil
}

// visibleDataSheet 只接受唯一的可见工作表，且它必须是工作簿第一张。
// 数字和公式检查固定读取 sheet1.xml，隐藏表不参与计数。
func visibleDataSheet(f *excelize.File) (string, error) {
	sheets := f.GetSheetList()
	if len(sheets) == 0 {
		return "", errors.New("请仅保留一张数据工作表")
	}
	visible := []string{}
	for _, name := range sheets {
		ok, e := f.GetSheetVisible(name)
		if e != nil {
			return "", e
		}
		if ok {
			visible = append(visible, name)
		}
	}
	if len(visible) != 1 {
		return "", errors.New("请仅保留一张数据工作表")
	}
	if visible[0] != sheets[0] {
		return "", errors.New("请使用模板的首个工作表，不支持重建工作表结构")
	}
	return visible[0], nil
}
func parseWorkbook(ctx context.Context, path, kind string, rules admissionRules) ([]parsedRow, error) {
	// 单批最多 30 万行，工作表和共享字符串会超过 excelize 默认的 16MB。
	f, e := excelize.OpenFile(path, excelize.Options{RawCellValue: true, UnzipSizeLimit: 512 << 20, UnzipXMLSizeLimit: 256 << 20})
	if e != nil {
		return nil, e
	}
	defer f.Close()
	sheet, e := visibleDataSheet(f)
	if e != nil {
		return nil, e
	}
	rows, e := f.Rows(sheet)
	if e != nil {
		return nil, e
	}
	defer rows.Close()
	if !rows.Next() {
		return nil, errors.New("工作簿为空")
	}
	headers, e := rows.Columns()
	if e != nil {
		return nil, e
	}
	expected := []string{"提报日期", "账号昵称", "账号id", "主页链接", "粉丝量", "作品数", "类目", "提报人"}
	idCol, idIdx, urlIdx, nickIdx := "C", 2, 3, 1
	if kind == "HISTORY" {
		expected = []string{"平台", "账号昵称", "主页链接", "id"}
		idCol, idIdx, urlIdx = "D", 3, 2
	}
	if len(headers) != len(expected) {
		return nil, fmt.Errorf("表头须为 %d 列且与模板一致，请下载模板后填写", len(expected))
	}
	for i, h := range headers {
		if h != expected[i] {
			return nil, fmt.Errorf("第 %d 列应为 %s", i+1, expected[i])
		}
	}
	flags, e := metadata(path, idCol)
	if e != nil {
		return nil, e
	}
	result := []parsedRow{}
	rowNo := 1
	limit := 300000
	for rows.Next() {
		rowNo++
		if e = ctx.Err(); e != nil {
			return nil, e
		}
		v, e := rows.Columns(excelize.Options{RawCellValue: true})
		if e != nil {
			return nil, e
		}
		empty := true
		for _, c := range v {
			if strings.TrimSpace(c) != "" {
				empty = false
			}

		}
		if empty && !flags[rowNo].Formula {
			continue
		}
		if len(result) >= limit {
			return nil, fmt.Errorf("超过单批 %d 行限制，请分批导入", limit)
		}
		for len(v) < len(expected) {
			v = append(v, "")
		}
		p := parsedRow{No: rowNo, Raw: v, Nickname: strings.TrimSpace(v[nickIdx]), ID: strings.TrimSpace(v[idIdx]), URL: strings.TrimSpace(v[urlIdx]), Outcome: "ACCEPTED"}
		reasons := []string{}
		for _, cell := range v {
			if len(cell) > 8000 {
				reasons = append(reasons, "单元格超过 8000 字节限制")
				break
			}
		}
		if flags[rowNo].Formula {
			reasons = append(reasons, "包含公式，请粘贴为原始值后再导入")
		}
		if len(v) > len(expected) {
			for _, extra := range v[len(expected):] {
				if strings.TrimSpace(extra) != "" {
					reasons = append(reasons, "存在模板外数据列")
					break
				}
			}
		}
		if len(p.ID) > 128 || strings.IndexFunc(p.ID, unicode.IsSpace) >= 0 {
			reasons = append(reasons, "账号 ID 过长或包含空白")
		}
		if flags[rowNo].NumericID && p.ID != "" {
			if len(p.ID) > 15 || strings.ContainsAny(p.ID, ".eE") {
				reasons = append(reasons, "数字 ID 存在精度风险，请填写准确的文本 ID")
			}
		}
		pl, key, linkErr := NormalizeURL(p.URL)
		p.Platform, p.Key = pl, key
		if kind == "HISTORY" {
			source := NormalizePlatform(v[0])
			if source != "抖音" && source != "小红书" && source != "B站" {
				reasons = append(reasons, "平台必须是抖音、小红书或B站")
			}
			if pl != "" && pl != source {
				reasons = append(reasons, "平台与主页链接不一致")
			}
			p.Platform = source
			if linkErr != nil && p.URL != "" {
				reasons = append(reasons, linkErr.Error())
			}
			if p.ID == "" && p.Key == "" {
				reasons = append(reasons, "ID 与主页不能同时为空")
			}
		} else {
			if p.ID == "" {
				reasons = append(reasons, "账号 ID 不能为空")
			}
			if p.Nickname == "" {
				reasons = append(reasons, "账号昵称不能为空")
			}
			if linkErr != nil {
				reasons = append(reasons, linkErr.Error())
			}
			works := strings.TrimSpace(v[5])
			if rules.MinWorks > 0 {
				if works == "" {
					reasons = append(reasons, fmt.Sprintf("作品数不能低于 %d", rules.MinWorks))
				} else if !workCountPattern.MatchString(works) {
					reasons = append(reasons, "作品数须为非负整数")
				} else if n, err := strconv.ParseUint(works, 10, 63); err != nil {
					reasons = append(reasons, "作品数须为非负整数")
				} else if n < uint64(rules.MinWorks) {
					reasons = append(reasons, fmt.Sprintf("作品数不能低于 %d", rules.MinWorks))
				}
			} else if works != "" {
				if _, err := strconv.ParseUint(works, 10, 63); err != nil || !workCountPattern.MatchString(works) {
					reasons = append(reasons, "作品数须为非负整数，可留空")
				}
			}
			p.Followers, e = followers(v[4])
			if e != nil {
				reasons = append(reasons, e.Error())
			}
			minFans := rules.minFollowers(p.Platform)
			if minFans > 0 && (p.Followers == nil || *p.Followers < minFans) {
				reasons = append(reasons, fmt.Sprintf("粉丝量低于%s门槛 %d", p.Platform, minFans))
			}
			if len(v) > 6 {
				p.Category = strings.TrimSpace(v[6])
			}
			if len(v) > 7 {
				p.Reporter = strings.TrimSpace(v[7])
			}
			if len(expected) >= 8 {
				if p.Category == "" {
					reasons = append(reasons, "类目不能为空")
				} else if utf8.RuneCountInString(p.Category) > 50 {
					reasons = append(reasons, "类目不能超过 50 字")
				}
				if p.Reporter == "" {
					reasons = append(reasons, "提报人不能为空")
				} else if utf8.RuneCountInString(p.Reporter) > 50 {
					reasons = append(reasons, "提报人不能超过 50 字")
				}
			}
		}
		if len(reasons) > 0 {
			p.Outcome = "REJECTED"
			p.Reason = strings.Join(reasons, "；")
		}
		result = append(result, p)
	}
	if e = rows.Error(); e != nil {
		return nil, e
	}
	if len(result) == 0 {
		return nil, errors.New("模板中没有可导入的数据行")
	}
	return result, nil
}
func Upload(w http.ResponseWriter, r *http.Request, u platform.User) error {
	if !u.CanImport {
		return platform.ErrForbidden
	}
	if e := r.ParseMultipartForm(8 << 20); e != nil {
		return platform.Invalid("文件上传失败，文件不得超过 50MB")
	}
	defer r.MultipartForm.RemoveAll()
	kind := r.FormValue("kind")
	if kind != "HISTORY" && kind != "SUPPLIER" {
		return platform.Invalid("导入类型错误")
	}
	org := u.OrgID
	if u.Global() {
		if id, _ := strconv.ParseInt(r.FormValue("org_id"), 10, 64); id > 0 {
			org = id
		}
	}
	if kind == "HISTORY" && !u.Global() {
		return platform.ErrForbidden
	}
	var orgKind string
	if e := platform.DB.QueryRow(r.Context(), `SELECT kind FROM organizations WHERE id=$1 AND active`, org).Scan(&orgKind); e != nil {
		return platform.Invalid("机构不存在或已停用")
	}
	if (kind == "HISTORY" && orgKind != "BEIKE") || (kind == "SUPPLIER" && orgKind != "SUPPLIER") {
		return platform.Invalid("历史库请选择贝壳，账号提报请选择供应商机构")
	}
	file, h, e := r.FormFile("file")
	if e != nil {
		return platform.Invalid("请选择 Excel 文件")
	}
	defer file.Close()
	if strings.ToLower(filepath.Ext(h.Filename)) != ".xlsx" || h.Size > 50<<20 {
		return platform.Invalid("仅支持不超过 50MB 的 .xlsx 文件")
	}
	folder := filepath.Join(dataDir, "uploads")
	if e = os.MkdirAll(folder, 0700); e != nil {
		return e
	}
	path := filepath.Join(folder, platform.Token()+".xlsx")
	out, e := os.OpenFile(path, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0600)
	if e != nil {
		return e
	}
	hasher := sha256.New()
	_, e = io.Copy(io.MultiWriter(out, hasher), file)
	syncErr := out.Sync()
	out.Close()
	if e != nil || syncErr != nil {
		os.Remove(path)
		return platform.Invalid("文件保存失败")
	}
	fileHash := hex.EncodeToString(hasher.Sum(nil))
	id, e := storeImport(r.Context(), u, org, kind, filepath.Base(h.Filename), path, fileHash)
	if e != nil {
		return e
	}
	platform.Respond(w, 202, map[string]any{"id": id})
	return nil
}

// storeImport 把已落盘的工作簿登记为导入任务，并唤醒后台查重。
func storeImport(ctx context.Context, u platform.User, org int64, kind, filename, path, fileHash string) (int64, error) {
	var id int64
	var group *int64
	if !u.Global() {
		group = u.GroupID
	}
	e := platform.Transaction(ctx, u, func(tx pgx.Tx) error {
		// Serialize receipts so commit order matches id order; must not share the
		// processing lock, or uploads stall while a large batch is being deduplicated.
		if _, err := tx.Exec(ctx, `SELECT pg_advisory_xact_lock(9811101)`); err != nil {
			return err
		}
		e := tx.QueryRow(ctx, `INSERT INTO imports(org_id,group_id,actor_id,kind,filename,file_hash,blob_path,min_followers,min_followers_douyin,min_followers_xiaohongshu,min_works,created_at,batch_day,day_seq) SELECT $1,$2,$3,$4,$5,$6,$7,s.min_followers,s.min_followers_douyin,s.min_followers_xiaohongshu,s.min_works,t.ts,t.day,COALESCE((SELECT MAX(i.day_seq) FROM imports i WHERE i.org_id=$1 AND i.kind=$4 AND i.batch_day=t.day),0)+1 FROM settings s CROSS JOIN LATERAL (SELECT ts,(ts AT TIME ZONE 'Asia/Shanghai')::date AS day FROM (SELECT clock_timestamp() AS ts) x) t WHERE s.id=1 ON CONFLICT(org_id,kind,file_hash) DO NOTHING RETURNING id`, org, group, u.ID, kind, filename, fileHash, path).Scan(&id)
		if errors.Is(e, pgx.ErrNoRows) {
			os.Remove(path)
			var state string
			var originalActor int64
			if err := tx.QueryRow(ctx, `SELECT id,state,actor_id FROM imports WHERE org_id=$1 AND kind=$2 AND file_hash=$3`, org, kind, fileHash).Scan(&id, &state, &originalActor); err != nil {
				return err
			}
			// A failed batch has no committed rows. Re-uploading the same file queues it again.
			// Successful and in-flight batches remain idempotent.
			if state == "FAILED" {
				if originalActor != u.ID && !u.Manage() {
					return platform.ErrForbidden
				}
				if _, err := tx.Exec(ctx, `UPDATE imports SET state='QUEUED',error='',finished_at=NULL WHERE id=$1`, id); err != nil {
					return err
				}
				return platform.Audit(ctx, tx, u, "重试导入", map[string]any{"batch_id": id})
			}
			// Retry an entirely unaccepted supplier workbook against the current baseline.
			var retry bool
			if err := tx.QueryRow(ctx, `SELECT kind='SUPPLIER' AND state='COMPLETED' AND accepted=0 AND duplicates>0 AND NOT EXISTS(SELECT 1 FROM accounts WHERE source_row_id IN(SELECT id FROM source_rows WHERE batch_id=$1)) AND NOT EXISTS(SELECT 1 FROM dedup_keys WHERE source_row_id IN(SELECT id FROM source_rows WHERE batch_id=$1)) FROM imports WHERE id=$1`, id).Scan(&retry); err != nil {
				return err
			}
			if retry {
				var originalActor int64
				if err := tx.QueryRow(ctx, `SELECT actor_id FROM imports WHERE id=$1`, id).Scan(&originalActor); err != nil {
					return err
				}
				if originalActor != u.ID && !u.Manage() {
					return platform.ErrForbidden
				}
				if _, err := tx.Exec(ctx, `DELETE FROM source_rows WHERE batch_id=$1`, id); err != nil {
					return err
				}
				if _, err := tx.Exec(ctx, `UPDATE imports SET state='QUEUED',total=0,accepted=0,rejected=0,duplicates=0,keys_added=0,error='',finished_at=NULL,actor_id=$2,created_at=clock_timestamp(),min_followers=(SELECT min_followers FROM settings WHERE id=1),min_followers_douyin=(SELECT min_followers_douyin FROM settings WHERE id=1),min_followers_xiaohongshu=(SELECT min_followers_xiaohongshu FROM settings WHERE id=1),min_works=(SELECT min_works FROM settings WHERE id=1) WHERE id=$1`, id, u.ID); err != nil {
					return err
				}
				return platform.Audit(ctx, tx, u, "导入重新校验", map[string]any{"batch_id": id})
			}
			return nil
		}
		if e != nil {
			return e
		}
		return platform.Audit(ctx, tx, u, "导入任务创建", map[string]any{"batch_id": id, "source_org": org, "kind": kind})
	})
	if e != nil {
		os.Remove(path)
		return 0, e
	}
	select {
	case wake <- struct{}{}:
	default:
	}
	return id, nil
}
func Worker(ctx context.Context) {
	for {
		if ctx.Err() != nil {
			return
		}
		if runWorker(ctx) {
			return
		}
		logWorker("后台任务暂时无法启动，5 秒后重试")
		select {
		case <-ctx.Done():
			return
		case <-time.After(5 * time.Second):
		}
	}
}

const WorkerLockID = 9811198
const WorkerName = "beike-import-ready"

func runWorker(ctx context.Context) bool {
	conn, e := platform.ConnectDedicated(ctx)
	if e != nil {
		logWorker("获取数据库连接失败: " + e.Error())
		return false
	}
	defer conn.Close(context.Background())
	var locked bool
	if e = conn.QueryRow(ctx, `SELECT pg_try_advisory_lock($1)`, WorkerLockID).Scan(&locked); e != nil || !locked {
		if e != nil {
			logWorker("获取后台任务锁失败: " + e.Error())
		} else {
			logWorker("已有后台任务进程在运行")
		}
		return false
	}
	// Keep claims, business writes and failure handling on the lock-owning session.
	// A disconnect then releases the lock and rolls back any uncommitted writes.
	if _, e = conn.Exec(ctx, `SELECT set_config('app.global','true',false), set_config('app.org','0',false)`); e != nil {
		return false
	}
	if _, e = conn.Exec(ctx, `UPDATE imports SET state='QUEUED',error='' WHERE state='RUNNING'`); e != nil {
		logWorker("恢复运行中任务失败: " + e.Error())
		return false
	}
	if _, e = conn.Exec(ctx, `SELECT set_config('application_name',$1,false)`, WorkerName); e != nil {
		return false
	}
	for {
		var id int64
		e = conn.QueryRow(ctx, `UPDATE imports SET state='RUNNING' WHERE id=(SELECT id FROM imports WHERE state='QUEUED' ORDER BY id LIMIT 1 FOR UPDATE SKIP LOCKED) RETURNING id`).Scan(&id)
		if e == nil {
			if err := processImport(ctx, conn, id); err != nil {
				if ctx.Err() != nil {
					return true
				}
				message := []rune(err.Error())
				if len(message) > 500 {
					message = message[:500]
				}
				if _, e = conn.Exec(ctx, `UPDATE imports SET state='FAILED',error=$2,finished_at=now() WHERE id=$1 AND state='RUNNING'`, id, string(message)); e != nil {
					logWorker("写入失败状态失败，将重新获取任务锁: " + e.Error())
					return false
				}
			}
			continue
		}
		if !errors.Is(e, pgx.ErrNoRows) {
			logWorker("领取任务失败，将重新连接: " + e.Error())
			return false
		}
		select {
		case <-ctx.Done():
			return true
		case <-wake:
		case <-time.After(2 * time.Second):
		}
	}
}
func logWorker(s string) { fmt.Println(s) }
func processImport(ctx context.Context, conn *pgx.Conn, id int64) error {
	system := platform.User{Role: "SUPER_ADMIN"}
	var org, actor int64
	var rules admissionRules
	var group *int64
	var path, kind, expectedHash string
	var submittedAt time.Time
	e := pgx.BeginFunc(ctx, conn, func(tx pgx.Tx) error {
		return tx.QueryRow(ctx, `SELECT org_id,group_id,actor_id,blob_path,kind,min_followers_douyin,min_followers_xiaohongshu,min_works,file_hash,created_at FROM imports WHERE id=$1`, id).Scan(&org, &group, &actor, &path, &kind, &rules.MinFollowersDouyin, &rules.MinFollowersXiaohongshu, &rules.MinWorks, &expectedHash, &submittedAt)
	})
	if e != nil {
		return e
	}
	sourceFile, e := os.Open(path)
	if e != nil {
		return e
	}
	digest := sha256.New()
	_, e = io.Copy(digest, sourceFile)
	sourceFile.Close()
	if e != nil {
		return e
	}
	if hex.EncodeToString(digest.Sum(nil)) != expectedHash {
		return errors.New("原文件校验不一致，拒绝入库")
	}
	parsed, e := parseWorkbook(ctx, path, kind, rules)
	if e != nil {
		return e
	}
	e = pgx.BeginFunc(ctx, conn, func(tx pgx.Tx) error {
		if _, e := tx.Exec(ctx, `CREATE TEMP TABLE staged_rows(batch_id bigint, org_id bigint, row_no integer, raw jsonb, platform text, nickname text, account_id text, homepage text, url_key text, followers bigint, outcome text, reason text, category text, reporter text) ON COMMIT DROP`); e != nil {
			return e
		}
		source := &parsedImportRows{rows: parsed, batch: id, org: org, index: -1}
		if _, e := tx.CopyFrom(ctx, pgx.Identifier{"staged_rows"}, []string{"batch_id", "org_id", "row_no", "raw", "platform", "nickname", "account_id", "homepage", "url_key", "followers", "outcome", "reason", "category", "reporter"}, source); e != nil {
			return e
		}
		if _, e := tx.Exec(ctx, `INSERT INTO source_rows(batch_id,org_id,row_no,raw,platform,nickname,account_id,homepage,url_key,followers,outcome,reason,category,reporter) SELECT batch_id,org_id,row_no,raw,platform,nickname,account_id,homepage,url_key,followers,outcome,reason,category,reporter FROM staged_rows`); e != nil {
			return e
		}
		if _, e := tx.Exec(ctx, `SELECT pg_advisory_xact_lock(9811100)`); e != nil {
			return e
		}
		var permitted bool
		if e := tx.QueryRow(ctx, `SELECT u.active AND u.can_import AND o.active AND (u.org_id=$2 OR u.role='SUPER_ADMIN') AND ($3<>'HISTORY' OR u.role='SUPER_ADMIN') FROM users u JOIN organizations o ON o.id=$2 WHERE u.id=$1 FOR SHARE OF u,o`, actor, org, kind).Scan(&permitted); e != nil || !permitted {
			return errors.New("导入权限已撤销或机构已停用")
		}
		var accepted, rejected, duplicate, keys int64
		if kind == "HISTORY" {
			// Preserve all source rows; unique keys are inserted in one indexed operation.
			tag, e := tx.Exec(ctx, `INSERT INTO dedup_keys(platform,kind,key,source_row_id) SELECT DISTINCT ON(platform,kind,key) platform,kind,key,source_row_id FROM (SELECT platform,'ID' kind,account_id key,id source_row_id FROM source_rows WHERE batch_id=$1 AND outcome='ACCEPTED' AND account_id<>'' UNION ALL SELECT platform,'URL',url_key,id FROM source_rows WHERE batch_id=$1 AND outcome='ACCEPTED' AND url_key<>'') q ORDER BY platform,kind,key,source_row_id ON CONFLICT DO NOTHING`, id)
			if e != nil {
				return e
			}
			keys = tag.RowsAffected()
			// Exact repeated pairs within the file are classified without discarding evidence.
			if _, e = tx.Exec(ctx, `UPDATE source_rows SET outcome='DUPLICATE',reason='本文件重复的 ID 与主页组合；查重键已保留' WHERE id IN(SELECT id FROM(SELECT id,row_number() OVER(PARTITION BY platform,account_id,url_key ORDER BY row_no) n FROM source_rows WHERE batch_id=$1 AND outcome='ACCEPTED') q WHERE n>1)`, id); e != nil {
				return e
			}
		} else {
			// First mark rows already present in the shared account or dedupe library.
			// Keeping this separate from within-file ranking preserves the rule that
			// a row rejected by the baseline does not reserve its otherwise-new key.
			if _, e = tx.Exec(ctx, `UPDATE source_rows s SET outcome='DUPLICATE',reason='相同账号 ID 或主页已有效提报，或已存在于历史查重库；以首次有效提报为准' WHERE s.batch_id=$1 AND s.outcome='ACCEPTED' AND (EXISTS(SELECT 1 FROM accounts a WHERE a.platform=s.platform AND a.status<>'REJECTED' AND a.account_id=s.account_id) OR EXISTS(SELECT 1 FROM accounts a WHERE a.platform=s.platform AND a.status<>'REJECTED' AND a.url_key=s.url_key) OR EXISTS(SELECT 1 FROM dedup_keys d WHERE d.platform=s.platform AND d.kind='ID' AND d.key=s.account_id) OR EXISTS(SELECT 1 FROM dedup_keys d WHERE d.platform=s.platform AND d.kind='URL' AND d.key=s.url_key))`, id); e != nil {
				return e
			}
			if e = markFileDuplicates(ctx, tx, id); e != nil {
				return e
			}
			if _, e = tx.Exec(ctx, `INSERT INTO accounts(org_id,group_id,actor_id,source_row_id,platform,nickname,account_id,homepage,url_key,followers,category,reporter,status,reason,created_at) SELECT $1,$2,$3,id,platform,nickname,account_id,homepage,url_key,followers,category,reporter,'READY','',$4 FROM source_rows WHERE batch_id=$5 AND outcome='ACCEPTED' ORDER BY row_no`, org, group, actor, submittedAt, id); e != nil {
				return e
			}
			// Register all newly accepted IDs and URLs in one indexed operation.
			tag, e := tx.Exec(ctx, `INSERT INTO dedup_keys(platform,kind,key,source_row_id) SELECT platform,'ID',account_id,id FROM source_rows WHERE batch_id=$1 AND outcome='ACCEPTED' UNION ALL SELECT platform,'URL',url_key,id FROM source_rows WHERE batch_id=$1 AND outcome='ACCEPTED' ON CONFLICT DO NOTHING`, id)
			if e != nil {
				return e
			}
			keys = tag.RowsAffected()
		}
		if e = tx.QueryRow(ctx, `SELECT count(*) FILTER(WHERE outcome='ACCEPTED'),count(*) FILTER(WHERE outcome='REJECTED'),count(*) FILTER(WHERE outcome='DUPLICATE') FROM source_rows WHERE batch_id=$1`, id).Scan(&accepted, &rejected, &duplicate); e != nil {
			return e
		}
		if accepted+rejected+duplicate != int64(len(parsed)) {
			return errors.New("导入行数对账不一致，已回滚")
		}
		if _, e = tx.Exec(ctx, `UPDATE imports SET state='COMPLETED',total=$2,accepted=$3,rejected=$4,duplicates=$5,keys_added=$6,finished_at=now() WHERE id=$1`, id, len(parsed), accepted, rejected, duplicate, keys); e != nil {
			return e
		}
		system.ID = actor
		system.OrgID = org
		return platform.Audit(ctx, tx, system, "导入完成", map[string]any{"batch_id": id, "total": len(parsed), "accepted": accepted, "rejected": rejected, "duplicates": duplicate, "keys_added": keys})
	})
	if e == nil {
		platform.InvalidateReadCache()
	}
	return e
}

// Only rows with at least one repeated candidate key can affect another row.
// Process those in file order; a skipped row must never reserve its other key.
func markFileDuplicates(ctx context.Context, tx pgx.Tx, batchID int64) error {
	rows, err := tx.Query(ctx, `SELECT id,platform,account_id,url_key FROM (
		SELECT id,row_no,platform,account_id,url_key,
			count(*) OVER(PARTITION BY platform,account_id) AS id_count,
			count(*) OVER(PARTITION BY platform,url_key) AS url_count
		FROM source_rows WHERE batch_id=$1 AND outcome='ACCEPTED'
	) candidates WHERE id_count>1 OR url_count>1 ORDER BY row_no`, batchID)
	if err != nil {
		return err
	}
	defer rows.Close()
	type key struct{ platform, value string }
	ids, urls := map[key]bool{}, map[key]bool{}
	var duplicates []int64
	for rows.Next() {
		var id int64
		var platformName, accountID, url string
		if err := rows.Scan(&id, &platformName, &accountID, &url); err != nil {
			return err
		}
		a, b := key{platformName, accountID}, key{platformName, url}
		if ids[a] || urls[b] {
			duplicates = append(duplicates, id)
			continue
		}
		ids[a], urls[b] = true, true
	}
	if err := rows.Err(); err != nil {
		return err
	}
	if len(duplicates) > 0 {
		_, err = tx.Exec(ctx, `UPDATE source_rows SET outcome='DUPLICATE',reason='本文件已有有效提报占用相同 ID 或主页' WHERE id=ANY($1::bigint[])`, duplicates)
	}
	return err
}

// importBlockExpr 把导入批次分成供应商、系统（台账回填）和历史三块。kind 保持不变，避免影响看板和查重统计。
// table 非空时给列加表别名，避免和 organizations.kind 冲突。
func importBlockExpr(table string) string {
	kind, file := "kind", "filename"
	if table != "" {
		kind, file = table+".kind", table+".filename"
	}
	return "CASE WHEN " + kind + "='HISTORY' THEN 'HISTORY' WHEN " + file + " LIKE '台账回填 %' THEN 'SYSTEM' ELSE 'SUPPLIER' END"
}

func List(w http.ResponseWriter, r *http.Request, u platform.User) error {
	var out []map[string]any
	e := platform.Transaction(r.Context(), u, func(tx pgx.Tx) error {
		block := importBlockExpr("i")
		rows, e := tx.Query(r.Context(), `SELECT id,org_id,org_name,kind,filename,state,total,accepted,rejected,duplicates,keys_added,error,created_at,batch_day,day_seq,batch_label,block FROM (SELECT i.id,i.org_id,o.name org_name,i.kind,i.filename,i.state,i.total,i.accepted,i.rejected,i.duplicates,i.keys_added,i.error,i.created_at,to_char(i.batch_day,'YYYY-MM-DD') batch_day,i.day_seq,to_char(i.batch_day,'YYYY-MM-DD') || ' 第' || i.day_seq::text || '批' batch_label,`+block+` block,row_number() OVER (PARTITION BY `+block+` ORDER BY i.id DESC) rn FROM imports i JOIN organizations o ON o.id=i.org_id) ranked WHERE rn<=100 ORDER BY id DESC`)
		if e != nil {
			return e
		}
		out, e = platform.Records(rows)
		return e
	})
	if e != nil {
		return e
	}
	platform.Respond(w, 200, out)
	return nil
}

// importStatus resolves a specific batch even when it falls outside the recent list.
func Status(w http.ResponseWriter, r *http.Request, u platform.User) error {
	var out []map[string]any
	err := platform.Transaction(r.Context(), u, func(tx pgx.Tx) error {
		rows, e := tx.Query(r.Context(), `SELECT id,kind,filename,state,total,accepted,rejected,duplicates,keys_added,error,created_at,to_char(batch_day,'YYYY-MM-DD') batch_day,day_seq,to_char(batch_day,'YYYY-MM-DD') || ' 第' || day_seq::text || '批' batch_label,`+importBlockExpr("")+` block FROM imports WHERE id=$1`, platform.PathID(r))
		if e != nil {
			return e
		}
		out, e = platform.Records(rows)
		return e
	})
	if err != nil {
		return err
	}
	if len(out) == 0 {
		return pgx.ErrNoRows
	}
	platform.Respond(w, 200, out[0])
	return nil
}

func Rows(w http.ResponseWriter, r *http.Request, u platform.User) error {
	var out []map[string]any
	e := platform.Transaction(r.Context(), u, func(tx pgx.Tx) error {
		rows, e := tx.Query(r.Context(), `SELECT s.id,s.row_no,s.platform,s.nickname,s.account_id,s.homepage,s.followers,s.outcome,s.reason,i.created_at submitted_at FROM source_rows s JOIN imports i ON i.id=s.batch_id WHERE batch_id=$1 AND s.id>$2 ORDER BY s.id LIMIT 100`, platform.PathID(r), platform.QueryID(r, "after"))
		if e != nil {
			return e
		}
		out, e = platform.Records(rows)
		return e
	})
	if e != nil {
		return e
	}
	platform.Respond(w, 200, out)
	return nil
}

func Retry(w http.ResponseWriter, r *http.Request, u platform.User) error {
	if !u.CanImport {
		return platform.ErrForbidden
	}
	e := platform.Transaction(r.Context(), u, func(tx pgx.Tx) error {
		var kind, state string
		var actor int64
		if e := tx.QueryRow(r.Context(), `SELECT kind,state,actor_id FROM imports WHERE id=$1 FOR UPDATE`, platform.PathID(r)).Scan(&kind, &state, &actor); e != nil {
			return e
		}
		if kind == "HISTORY" && !u.Global() {
			return platform.ErrForbidden
		}
		if state != "FAILED" {
			return platform.Invalid("仅失败任务可重试")
		}
		if actor != u.ID && !u.Manage() {
			return platform.ErrForbidden
		}
		if _, e := tx.Exec(r.Context(), `UPDATE imports SET state='QUEUED',error='',finished_at=NULL WHERE id=$1`, platform.PathID(r)); e != nil {
			return e
		}
		return platform.Audit(r.Context(), tx, u, "重试导入", map[string]any{"batch_id": platform.PathID(r)})
	})
	if e != nil {
		return e
	}
	select {
	case wake <- struct{}{}:
	default:
	}
	platform.Respond(w, 200, map[string]bool{"ok": true})
	return nil
}
