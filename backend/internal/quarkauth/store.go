package quarkauth

import (
	"bytes"
	"context"
	"crypto/hmac"
	"crypto/sha1"
	"encoding/base64"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"time"
)

// ObjectStore 保存私信截图。未配置 OSS 时落在 DATA_DIR。
type ObjectStore interface {
	Put(ctx context.Context, key string, body []byte, contentType string) error
	Get(ctx context.Context, key string) ([]byte, string, error)
}

var dataDir string

// SetDataDir 设置本地对象根目录，与导入原文件共用 DATA_DIR。
func SetDataDir(dir string) { dataDir = dir }

// OpenStore 在四项 OSS 环境变量齐全时使用阿里云 OSS，否则使用本地目录。
func OpenStore() ObjectStore {
	endpoint := strings.TrimSpace(os.Getenv("OSS_ENDPOINT"))
	bucket := strings.TrimSpace(os.Getenv("OSS_BUCKET"))
	keyID := strings.TrimSpace(os.Getenv("OSS_ACCESS_KEY_ID"))
	secret := strings.TrimSpace(os.Getenv("OSS_ACCESS_KEY_SECRET"))
	if endpoint != "" && bucket != "" && keyID != "" && secret != "" {
		return &ossStore{endpoint: endpoint, bucket: bucket, keyID: keyID, secret: secret, client: http.DefaultClient}
	}
	return localStore{root: dataDir}
}

type localStore struct{ root string }

func (s localStore) Put(_ context.Context, key string, body []byte, _ string) error {
	path, err := s.path(key)
	if err != nil {
		return err
	}
	if err = os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}
	file, err := os.CreateTemp(filepath.Dir(path), ".pending-*")
	if err != nil {
		return err
	}
	defer os.Remove(file.Name())
	if _, err = file.Write(body); err != nil {
		file.Close()
		return err
	}
	if err = file.Close(); err != nil {
		return err
	}
	return os.Rename(file.Name(), path)
}

func (s localStore) Get(_ context.Context, key string) ([]byte, string, error) {
	path, err := s.path(key)
	if err != nil {
		return nil, "", err
	}
	body, err := os.ReadFile(path)
	if err != nil {
		return nil, "", err
	}
	return body, contentTypeOf(body, key), nil
}

func (s localStore) path(key string) (string, error) {
	if s.root == "" {
		return "", fmt.Errorf("未配置截图存储目录")
	}
	clean := filepath.Clean("/" + key)
	if strings.Contains(clean, "..") {
		return "", fmt.Errorf("截图路径无效")
	}
	return filepath.Join(s.root, clean), nil
}

type ossStore struct {
	endpoint, bucket, keyID, secret string
	client                          *http.Client
}

func (s *ossStore) Put(ctx context.Context, key string, body []byte, contentType string) error {
	req, err := http.NewRequestWithContext(ctx, http.MethodPut, s.objectURL(key), bytes.NewReader(body))
	if err != nil {
		return err
	}
	if contentType == "" {
		contentType = "application/octet-stream"
	}
	req.Header.Set("Content-Type", contentType)
	req.Header.Set("Date", time.Now().UTC().Format(http.TimeFormat))
	if err = s.sign(req, key); err != nil {
		return err
	}
	res, err := s.client.Do(req)
	if err != nil {
		return err
	}
	defer res.Body.Close()
	if res.StatusCode/100 != 2 {
		return fmt.Errorf("截图上传失败：%s，OSS 请求 ID %s", res.Status, res.Header.Get("x-oss-request-id"))
	}
	return nil
}

func (s *ossStore) Get(ctx context.Context, key string) ([]byte, string, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, s.objectURL(key), nil)
	if err != nil {
		return nil, "", err
	}
	date := time.Now().UTC().Format(http.TimeFormat)
	req.Header.Set("Date", date)
	if err = s.sign(req, key); err != nil {
		return nil, "", err
	}
	res, err := s.client.Do(req)
	if err != nil {
		return nil, "", err
	}
	defer res.Body.Close()
	if res.StatusCode/100 != 2 {
		return nil, "", fmt.Errorf("截图读取失败：%s", res.Status)
	}
	body, err := io.ReadAll(io.LimitReader(res.Body, 12<<20))
	if err != nil {
		return nil, "", err
	}
	kind := res.Header.Get("Content-Type")
	if kind == "" {
		kind = contentTypeOf(body, key)
	}
	return body, kind, nil
}

func (s *ossStore) objectURL(key string) string {
	endpoint := strings.TrimPrefix(strings.TrimPrefix(s.endpoint, "https://"), "http://")
	return "https://" + s.bucket + "." + endpoint + "/" + escapeKey(key)
}

func (s *ossStore) sign(req *http.Request, key string) error {
	if os.Getenv("OSS_REGION") != "" || os.Getenv("OSS_SECURITY_TOKEN") != "" {
		return signV4(req, s.bucket, key)
	}
	req.Header.Set("Authorization", s.authorization(req.Method, req.Header.Get("Content-Type"), req.Header.Get("Date"), key))
	return nil
}

func (s *ossStore) authorization(method, contentType, date, key string) string {
	return "OSS " + s.keyID + ":" + signOSS(method, contentType, date, "/"+s.bucket+"/"+key, s.secret)
}

// signOSS 生成阿里云 OSS V1 签名。CanonicalizedResource 使用未转义的对象键。
func signOSS(method, contentType, date, resource, secret string) string {
	plain := method + "\n\n" + contentType + "\n" + date + "\n" + resource
	mac := hmac.New(sha1.New, []byte(secret))
	_, _ = mac.Write([]byte(plain))
	return base64.StdEncoding.EncodeToString(mac.Sum(nil))
}

func escapeKey(key string) string {
	parts := strings.Split(key, "/")
	for i, part := range parts {
		parts[i] = url.PathEscape(part)
	}
	return strings.Join(parts, "/")
}

func contentTypeOf(body []byte, key string) string {
	switch {
	case len(body) >= 3 && body[0] == 0xff && body[1] == 0xd8:
		return "image/jpeg"
	case len(body) >= 8 && bytes.Equal(body[:8], []byte{0x89, 'P', 'N', 'G', '\r', '\n', 0x1a, '\n'}):
		return "image/png"
	case len(body) >= 6 && (bytes.HasPrefix(body, []byte("GIF87a")) || bytes.HasPrefix(body, []byte("GIF89a"))):
		return "image/gif"
	case len(body) >= 12 && bytes.Equal(body[:4], []byte("RIFF")) && bytes.Equal(body[8:12], []byte("WEBP")):
		return "image/webp"
	}
	return "application/octet-stream"
}
