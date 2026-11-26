package importtemplate

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"beike/internal/platform"

	"github.com/jackc/pgx/v5"
)

type templateInfo struct {
	Kind           string     `json:"kind"`
	Title          string     `json:"title"`
	Fields         []string   `json:"fields"`
	RequiredFields []string   `json:"required_fields"`
	Columns        []Column   `json:"columns"`
	Version        int        `json:"version"`
	Uploaded       bool       `json:"uploaded"`
	UpdatedAt      *time.Time `json:"updated_at"`
}

func (s spec) info() templateInfo {
	return templateInfo{Kind: s.kind, Title: s.title, Fields: s.fields, RequiredFields: s.required, Columns: s.defaults()}
}

func requireManager(u platform.User) error {
	if !u.Global() || u.OrgKind != "BEIKE" {
		return platform.ErrForbidden
	}
	return nil
}

func List(w http.ResponseWriter, r *http.Request, u platform.User) error {
	if err := requireManager(u); err != nil {
		return err
	}
	rows, err := platform.DB.Query(r.Context(), `SELECT DISTINCT ON (kind) kind, version, columns, workbook IS NOT NULL, updated_at
		FROM import_template_revisions ORDER BY kind, version DESC`)
	if err != nil {
		return err
	}
	defer rows.Close()
	active := make(map[string]templateInfo)
	for rows.Next() {
		var kind string
		var version int
		var columns []Column
		var uploaded bool
		var updatedAt time.Time
		if err := rows.Scan(&kind, &version, &columns, &uploaded, &updatedAt); err != nil {
			return err
		}
		s, err := lookup(kind)
		if err != nil {
			return err
		}
		info := s.info()
		info.Version, info.Columns, info.Uploaded, info.UpdatedAt = version, columns, uploaded, &updatedAt
		active[kind] = info
	}
	if err := rows.Err(); err != nil {
		return err
	}
	out := make([]templateInfo, 0, len(catalog))
	for _, s := range catalog {
		info, found := active[s.kind]
		if !found {
			info = s.info()
		}
		out = append(out, info)
	}
	platform.Respond(w, http.StatusOK, out)
	return nil
}

type publishRequest struct {
	ExpectedVersion *int     `json:"expected_version"`
	Columns         []Column `json:"columns"`
	Restore         bool     `json:"restore"`
}

func Publish(w http.ResponseWriter, r *http.Request, u platform.User) error {
	if err := requireManager(u); err != nil {
		return err
	}
	s, err := lookup(r.PathValue("kind"))
	if err != nil {
		return err
	}
	var req publishRequest
	var workbook []byte
	if strings.HasPrefix(r.Header.Get("Content-Type"), "multipart/form-data") {
		workbook, err = formWorkbook(w, r)
		if err != nil {
			return err
		}
		d := json.NewDecoder(strings.NewReader(r.FormValue("mapping")))
		d.DisallowUnknownFields()
		if err := d.Decode(&req); err != nil || req.Restore {
			return platform.Invalid("请提交上传文件的完整字段对应关系")
		}
	} else if err := platform.Decode(r, &req); err != nil {
		return err
	}
	if req.ExpectedVersion == nil || *req.ExpectedVersion < 0 {
		return platform.Invalid("请刷新并重新打开模板后再发布")
	}
	if req.Restore {
		req.Columns = s.defaults()
	}
	if err := s.validate(req.Columns); err != nil {
		return err
	}
	if workbook != nil {
		clean, headers, err := sanitizeWorkbook(workbook, s.kind)
		if err != nil {
			return err
		}
		if !sameHeaders(req.Columns, headers) {
			return platform.Invalid("Excel 第一行的列名和顺序必须与提交的字段对应关系一致")
		}
		workbook = clean
	}
	info, err := publish(r.Context(), u, s, req, workbook)
	if err != nil {
		return err
	}
	platform.Respond(w, http.StatusOK, info)
	return nil
}

func publish(ctx context.Context, u platform.User, s spec, req publishRequest, workbook []byte) (templateInfo, error) {
	info := s.info()
	err := platform.Transaction(ctx, u, func(tx pgx.Tx) error {
		if _, err := tx.Exec(ctx, `SELECT pg_advisory_xact_lock(9811125, hashtext($1))`, s.kind); err != nil {
			return err
		}
		err := tx.QueryRow(ctx, `SELECT version, columns, workbook IS NOT NULL, updated_at
			FROM import_template_revisions WHERE kind=$1 ORDER BY version DESC LIMIT 1`, s.kind).
			Scan(&info.Version, &info.Columns, &info.Uploaded, &info.UpdatedAt)
		if err != nil && !errors.Is(err, pgx.ErrNoRows) {
			return err
		}
		if *req.ExpectedVersion != info.Version {
			return platform.Invalid("模板已被其他管理员更新，请刷新后重试")
		}
		layouts, err := Load(ctx, tx, s.kind)
		if err != nil {
			return err
		}
		if err := layouts.checkConflict(req.Columns); err != nil {
			return platform.Invalid(err.Error())
		}
		if workbook == nil && !info.Uploaded && slices.Equal(info.Columns, req.Columns) {
			return nil
		}
		info.Version++
		info.Columns, info.Uploaded = req.Columns, workbook != nil
		if err := tx.QueryRow(ctx, `INSERT INTO import_template_revisions(kind,version,columns,workbook)
			VALUES($1,$2,$3,$4) RETURNING updated_at`, s.kind, info.Version, info.Columns, workbook).
			Scan(&info.UpdatedAt); err != nil {
			return err
		}
		return platform.Audit(ctx, tx, u, "PUBLISH_IMPORT_TEMPLATE", map[string]any{
			"kind": s.kind, "template": s.title, "version": info.Version,
			"uploaded": info.Uploaded, "restored": req.Restore,
		})
	})
	return info, err
}

func Inspect(w http.ResponseWriter, r *http.Request, u platform.User) error {
	if err := requireManager(u); err != nil {
		return err
	}
	s, err := lookup(r.PathValue("kind"))
	if err != nil {
		return err
	}
	body, err := formWorkbook(w, r)
	if err != nil {
		return err
	}
	headers, err := readUploadHeaders(body, s.kind)
	if err != nil {
		return err
	}
	if len(headers) == 0 || len(headers) > 100 {
		return platform.Invalid("模板表头须包含 1–100 列，请核对 Excel 第一行")
	}
	platform.Respond(w, http.StatusOK, headers)
	return nil
}

func formWorkbook(w http.ResponseWriter, r *http.Request) ([]byte, error) {
	r.Body = http.MaxBytesReader(w, r.Body, maxWorkbookBytes+(64<<10))
	err := r.ParseMultipartForm(maxWorkbookBytes)
	if r.MultipartForm != nil {
		defer r.MultipartForm.RemoveAll()
	}
	if err != nil {
		return nil, platform.Invalid("请选择不超过 2 MB 的 .xlsx 文件")
	}
	file, header, err := r.FormFile("file")
	if err != nil {
		return nil, platform.Invalid("请选择 Excel 模板文件")
	}
	defer file.Close()
	if !strings.EqualFold(filepath.Ext(header.Filename), ".xlsx") || header.Size > maxWorkbookBytes {
		return nil, platform.Invalid("请选择不超过 2 MB 的 .xlsx 文件")
	}
	return io.ReadAll(io.LimitReader(file, maxWorkbookBytes+1))
}

func AdminDownload(w http.ResponseWriter, r *http.Request, u platform.User) error {
	if err := requireManager(u); err != nil {
		return err
	}
	return Download(w, r, r.PathValue("kind"))
}

func Download(w http.ResponseWriter, r *http.Request, kind string) error {
	s, err := lookup(kind)
	if err != nil {
		return err
	}
	var workbook []byte
	columns := s.defaults()
	err = platform.DB.QueryRow(r.Context(), `SELECT columns, workbook FROM import_template_revisions
		WHERE kind=$1 ORDER BY version DESC LIMIT 1`, kind).Scan(&columns, &workbook)
	if err != nil && !errors.Is(err, pgx.ErrNoRows) {
		return err
	}
	if workbook == nil {
		workbook, err = buildWorkbook(s, columns)
		if err != nil {
			return err
		}
	}
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("Content-Type", "application/vnd.openxmlformats-officedocument.spreadsheetml.sheet")
	w.Header().Set("Content-Disposition", fmt.Sprintf("attachment; filename=%q", s.filename))
	_, err = w.Write(workbook)
	return err
}
