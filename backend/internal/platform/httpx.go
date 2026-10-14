package platform

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"log"
	"net/http"
	"strconv"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
)

// ErrForbidden 表示没有执行该操作的权限。
var ErrForbidden = errors.New("forbidden")

type businessError struct {
	code    int
	message string
}

func (b *businessError) Error() string { return b.message }

// Invalid 返回 422 业务校验错误，消息会直接展示给用户。
func Invalid(s string) error { return &businessError{422, s} }

// Token 生成 256 位随机十六进制串。
func Token() string {
	b := make([]byte, 32)
	if _, e := rand.Read(b); e != nil {
		panic(e)
	}
	return hex.EncodeToString(b)
}

// Hash 返回字符串的 SHA-256 十六进制摘要。
func Hash(s string) string { v := sha256.Sum256([]byte(s)); return hex.EncodeToString(v[:]) }

// Respond 以 JSON 写出响应。
func Respond(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	json.NewEncoder(w).Encode(v)
}

// Fail 把错误转换为统一的 JSON 错误响应。
func Fail(w http.ResponseWriter, e error) {
	code := 500
	msg := "操作失败，请重试"
	switch {
	case errors.Is(e, context.Canceled):
		code = 499
		msg = "请求已取消"
	case errors.Is(e, pgx.ErrNoRows):
		code = 404
		msg = "记录不存在或无权访问"
	case errors.Is(e, ErrForbidden):
		code = 403
		msg = "没有执行此操作的权限"
	default:
		var b *businessError
		var pg *pgconn.PgError
		if errors.As(e, &b) {
			code = b.code
			msg = b.message
		} else if errors.As(e, &pg) && pg.Code == "57014" {
			code = 422
			msg = "查询数据量较大超时，请缩小筛选范围或稍后重试"
		} else if errors.As(e, &pg) && pg.Code == "55P03" {
			code = 422
			msg = "操作正在等待其他入库或审核，请稍后重试"
		} else {
			log.Printf("request failed: %v", e)
		}
	}
	Respond(w, code, map[string]any{"error": msg})
}

// Decode 严格解析 JSON 请求体（拒绝未知字段）。
func Decode(r *http.Request, v any) error {
	d := json.NewDecoder(r.Body)
	d.DisallowUnknownFields()
	if d.Decode(v) != nil {
		return Invalid("请求内容格式错误")
	}
	return nil
}

// PathID 读取路径参数 {id}。
func PathID(r *http.Request) int64 {
	v, _ := strconv.ParseInt(r.PathValue("id"), 10, 64)
	return v
}

// QueryID 读取整数查询参数，缺省或非法时为 0。
func QueryID(r *http.Request, key string) int64 {
	v, _ := strconv.ParseInt(r.URL.Query().Get(key), 10, 64)
	return v
}

// Records 把查询结果转换成 map 列表（字段名 -> 值）。
func Records(r pgx.Rows) ([]map[string]any, error) {
	defer r.Close()
	out := []map[string]any{}
	for r.Next() {
		v, e := r.Values()
		if e != nil {
			return nil, e
		}
		m := map[string]any{}
		for i, f := range r.FieldDescriptions() {
			m[f.Name] = v[i]
		}
		out = append(out, m)
	}
	return out, r.Err()
}
