package storage

import (
	"bytes"
	"context"
	"crypto/hmac"
	"crypto/sha1"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"io"
	"mime/multipart"
	"net/http"
	"net/textproto"
	"path/filepath"
	"strings"
	"time"
)

type qiniuZoneEndpoints struct {
	zone       string
	s3Region   string
	upHost     string
	rsHost     string
	s3Endpoint string
}

var qiniuZoneTable = []qiniuZoneEndpoints{
	{zone: "z2", s3Region: "cn-south-1", upHost: "https://up-z2.qiniup.com", rsHost: "https://rs-z2.qiniuapi.com", s3Endpoint: "https://s3.cn-south-1.qiniucs.com"},
	{zone: "z0", s3Region: "cn-east-1", upHost: "https://up-z0.qiniup.com", rsHost: "https://rs-z0.qiniuapi.com", s3Endpoint: "https://s3.cn-east-1.qiniucs.com"},
	{zone: "cn-east-2", s3Region: "cn-east-2", upHost: "https://up-cn-east-2.qiniup.com", rsHost: "https://rs-cn-east-2.qiniuapi.com", s3Endpoint: "https://s3.cn-east-2.qiniucs.com"},
	{zone: "z1", s3Region: "cn-north-1", upHost: "https://up-z1.qiniup.com", rsHost: "https://rs-z1.qiniuapi.com", s3Endpoint: "https://s3.cn-north-1.qiniucs.com"},
	{zone: "na0", s3Region: "us-north-1", upHost: "https://up-na0.qiniup.com", rsHost: "https://rs-na0.qiniuapi.com", s3Endpoint: "https://s3.us-north-1.qiniucs.com"},
	{zone: "as0", s3Region: "ap-southeast-1", upHost: "https://up-as0.qiniup.com", rsHost: "https://rs-as0.qiniuapi.com", s3Endpoint: "https://s3.ap-southeast-1.qiniucs.com"},
	{zone: "ap-southeast-2", s3Region: "ap-southeast-2", upHost: "https://up-ap-southeast-2.qiniup.com", rsHost: "https://rs-ap-southeast-2.qiniuapi.com", s3Endpoint: "https://s3.ap-southeast-2.qiniucs.com"},
	{zone: "ap-southeast-3", s3Region: "ap-southeast-3", upHost: "https://up-ap-southeast-3.qiniup.com", rsHost: "https://rs-ap-southeast-3.qiniuapi.com", s3Endpoint: "https://s3.ap-southeast-3.qiniucs.com"},
	{zone: "ap-northeast-1", s3Region: "ap-northeast-1", upHost: "https://up-ap-northeast-1.qiniup.com", rsHost: "https://rs-ap-northeast-1.qiniuapi.com", s3Endpoint: "https://s3.ap-northeast-1.qiniucs.com"},
}

func resolveQiniuZone(zone string) qiniuZoneEndpoints {
	trimmed := strings.ToLower(strings.TrimSpace(zone))
	for _, entry := range qiniuZoneTable {
		if entry.zone == trimmed || entry.s3Region == trimmed {
			return entry
		}
	}
	return qiniuZoneTable[0]
}

// QiniuZoneEndpoint 返回对应存储区域的七牛官方 S3 兼容 Endpoint。
func QiniuZoneEndpoint(zone string) string {
	return resolveQiniuZone(zone).s3Endpoint
}

// QiniuZoneRegion 返回对应存储区域的 S3 Region ID。
func QiniuZoneRegion(zone string) string {
	return resolveQiniuZone(zone).s3Region
}

func isQiniuEndpointURL(endpoint string) bool {
	lower := strings.ToLower(strings.TrimSpace(endpoint))
	return strings.Contains(lower, ".qiniucs.com") || strings.Contains(lower, ".qiniup.com") || strings.Contains(lower, ".qiniuapi.com")
}

func qiniuUploadToken(accessKey, secretKey, bucket, key string, now time.Time) (string, error) {
	scope := strings.TrimSpace(bucket)
	cleanKey := strings.TrimPrefix(strings.TrimSpace(key), "/")
	if cleanKey != "" {
		scope = scope + ":" + cleanKey
	}
	policy := struct {
		Scope    string `json:"scope"`
		Deadline int64  `json:"deadline"`
	}{
		Scope:    scope,
		Deadline: now.Add(time.Hour).Unix(),
	}
	rawPolicy, err := json.Marshal(policy)
	if err != nil {
		return "", err
	}
	encodedPolicy := base64.URLEncoding.EncodeToString(rawPolicy)
	mac := hmac.New(sha1.New, []byte(secretKey))
	mac.Write([]byte(encodedPolicy))
	encodedSign := base64.URLEncoding.EncodeToString(mac.Sum(nil))
	return accessKey + ":" + encodedSign + ":" + encodedPolicy, nil
}

func qiniuManageToken(accessKey, secretKey, pathWithQuery, body string) string {
	signingStr := pathWithQuery + "\n"
	if body != "" {
		signingStr += body
	}
	mac := hmac.New(sha1.New, []byte(secretKey))
	mac.Write([]byte(signingStr))
	encodedSign := base64.URLEncoding.EncodeToString(mac.Sum(nil))
	return accessKey + ":" + encodedSign
}

func (store defaultObjectStore) putQiniu(ctx context.Context, config ObjectConfig, key, contentType string, body []byte) error {
	cleanKey := strings.TrimPrefix(strings.TrimSpace(key), "/")
	if config.BucketName == "" || config.AccessKeyID == "" || config.SecretAccessKey == "" {
		return &ProbeError{Code: "storage_incomplete", Message: "七牛云配置不完整，请填写 Bucket、Access Key 与 Secret Key"}
	}
	token, err := qiniuUploadToken(config.AccessKeyID, config.SecretAccessKey, config.BucketName, cleanKey, time.Now())
	if err != nil {
		return err
	}

	var reqBody bytes.Buffer
	writer := multipart.NewWriter(&reqBody)
	if err := writer.WriteField("token", token); err != nil {
		return err
	}
	if cleanKey != "" {
		if err := writer.WriteField("key", cleanKey); err != nil {
			return err
		}
	}
	filename := filepath.Base(cleanKey)
	if filename == "" || filename == "." {
		filename = "upload.bin"
	}
	mimeHeader := make(textproto.MIMEHeader)
	safeFilename := strings.NewReplacer(`\`, "_", `"`, "_", "\r", "", "\n", "").Replace(filename)
	mimeHeader.Set("Content-Disposition", fmt.Sprintf(`form-data; name="file"; filename="%s"`, safeFilename))
	if strings.TrimSpace(contentType) != "" {
		mimeHeader.Set("Content-Type", contentType)
	} else {
		mimeHeader.Set("Content-Type", "application/octet-stream")
	}
	part, err := writer.CreatePart(mimeHeader)
	if err != nil {
		return err
	}
	if _, err := part.Write(body); err != nil {
		return err
	}
	if err := writer.Close(); err != nil {
		return err
	}

	upBase := strings.TrimRight(store.qiniuUpBase, "/")
	if upBase == "" {
		upBase = resolveQiniuZone(config.Zone).upHost
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, upBase, &reqBody)
	if err != nil {
		return err
	}
	req.Header.Set("Content-Type", writer.FormDataContentType())

	resp, err := store.httpClient().Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()

	respBody, err := io.ReadAll(io.LimitReader(resp.Body, 4096))
	if err != nil {
		return err
	}
	if resp.StatusCode >= 200 && resp.StatusCode < 300 {
		return nil
	}
	return explainQiniuError(resp.StatusCode, respBody)
}

func (store defaultObjectStore) deleteQiniu(ctx context.Context, config ObjectConfig, key string) error {
	cleanKey := strings.TrimPrefix(strings.TrimSpace(key), "/")
	if config.BucketName == "" || config.AccessKeyID == "" || config.SecretAccessKey == "" || cleanKey == "" {
		return nil
	}
	encodedEntry := base64.URLEncoding.EncodeToString([]byte(config.BucketName + ":" + cleanKey))
	reqPath := "/delete/" + encodedEntry
	rsBase := strings.TrimRight(store.qiniuRsBase, "/")
	if rsBase == "" {
		rsBase = resolveQiniuZone(config.Zone).rsHost
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, rsBase+reqPath, nil)
	if err != nil {
		return err
	}
	req.Header.Set("Authorization", "Qiniu "+qiniuManageToken(config.AccessKeyID, config.SecretAccessKey, reqPath, ""))
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")

	resp, err := store.httpClient().Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	respBody, _ := io.ReadAll(io.LimitReader(resp.Body, 4096))
	// 612 表示对象已不存在，删除保持幂等成功。
	if (resp.StatusCode >= 200 && resp.StatusCode < 300) || resp.StatusCode == 612 {
		return nil
	}
	return explainQiniuError(resp.StatusCode, respBody)
}

func explainQiniuError(statusCode int, body []byte) error {
	var payload struct {
		Error string `json:"error"`
	}
	msg := strings.TrimSpace(string(body))
	if len(body) > 0 && json.Unmarshal(body, &payload) == nil && strings.TrimSpace(payload.Error) != "" {
		msg = strings.TrimSpace(payload.Error)
	}
	lower := strings.ToLower(msg)
	switch {
	case strings.Contains(lower, "incorrect region") || strings.Contains(lower, "incorrect zone"):
		return &ProbeError{
			Code:    "storage_zone_mismatch",
			Message: fmt.Sprintf("七牛云存储区域与该 Bucket 实际所属区域不匹配（%s）", msg),
		}
	case statusCode == 631 || strings.Contains(lower, "no such bucket"):
		return &ProbeError{
			Code:    "storage_bucket_missing",
			Message: "找不到指定的七牛云存储空间（Bucket），请核对空间名称与所选区域",
		}
	case statusCode == http.StatusUnauthorized || strings.Contains(lower, "bad token") || strings.Contains(lower, "bad auth") || strings.Contains(lower, "invalid authorization") || strings.Contains(lower, "app/accesskey is not found"):
		return &ProbeError{
			Code:    "storage_invalid_credentials",
			Message: "七牛云 Access Key 或 Secret Key 无效，请核对个人中心密钥管理中的凭证",
		}
	default:
		return fmt.Errorf("七牛云请求失败 (HTTP %d): %s", statusCode, msg)
	}
}
