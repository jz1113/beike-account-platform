package storage

import (
	"beike.local/cloud/src/backend/internal/platform/network"
	"bytes"
	"context"
	"fmt"
	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/credentials"
	"github.com/aws/aws-sdk-go-v2/service/s3"
	"io"
	"net/http"
	"regexp"
	"strings"
	"time"
)

type ObjectConfig struct {
	Enabled         bool   `json:"enabled"`
	PersistResults  bool   `json:"persistResults"`
	Provider        string `json:"provider"`
	AccountID       string `json:"accountId"`
	Endpoint        string `json:"endpoint"`
	AccessKeyID     string `json:"accessKeyId"`
	SecretAccessKey string `json:"secretAccessKey"`
	BucketName      string `json:"bucketName"`
	PublicDomain    string `json:"publicDomain"`
	Region          string `json:"region"`
	ApiPrefix       string `json:"apiPrefix"`
	MaterialsPrefix string `json:"materialsPrefix"`
	CloudName       string `json:"cloudName"`
	Zone            string `json:"zone"`
}

type ObjectStore interface {
	Put(ctx context.Context, config ObjectConfig, key, contentType string, body []byte) error
	Delete(ctx context.Context, config ObjectConfig, key string) error
}

var Objects ObjectStore = defaultObjectStore{}

// ProbeError 描述结构化的对象存储诊断错误，便于向前端透传稳定错误码。
type ProbeError struct {
	Code    string
	Message string
	Err     error
}

func (e *ProbeError) Error() string {
	return e.Message
}

func (e *ProbeError) Unwrap() error {
	return e.Err
}

type defaultObjectStore struct {
	client      *http.Client
	qiniuUpBase string
	qiniuRsBase string
}

func newS3Client(config ObjectConfig) *s3.Client {
	region := config.Region
	if config.Provider == "qiniu" && (region == "" || region == "auto") {
		region = QiniuZoneRegion(config.Zone)
	} else if region == "" {
		region = "auto"
	}
	opts := s3.Options{
		Region:                     region,
		Credentials:                credentials.NewStaticCredentialsProvider(config.AccessKeyID, config.SecretAccessKey, ""),
		UsePathStyle:               config.Provider == "minio" || config.Provider == "supabase" || config.Provider == "qiniu",
		HTTPClient:                 network.SafeClient(),
		RequestChecksumCalculation: aws.RequestChecksumCalculationWhenRequired,
		ResponseChecksumValidation: aws.ResponseChecksumValidationWhenRequired,
	}
	endpoint := config.Endpoint
	if config.Provider == "qiniu" && (endpoint == "" || !isQiniuEndpointURL(endpoint)) {
		endpoint = QiniuZoneEndpoint(config.Zone)
	}
	if endpoint != "" {
		if !strings.HasPrefix(endpoint, "http://") && !strings.HasPrefix(endpoint, "https://") {
			endpoint = "https://" + endpoint
		}
		opts.BaseEndpoint = aws.String(endpoint)
	}
	return s3.New(opts)
}

func (store defaultObjectStore) Put(ctx context.Context, config ObjectConfig, key, contentType string, body []byte) error {
	if config.Provider == "tos" {
		return store.putTOS(ctx, config, key, contentType, body)
	}
	if config.Provider == "oss" {
		return store.putOSS(ctx, config, key, contentType, body)
	}
	if config.Provider == "qiniu" {
		return store.putQiniu(ctx, config, key, contentType, body)
	}
	client := newS3Client(config)
	cleanKey := strings.TrimPrefix(key, "/")
	input := &s3.PutObjectInput{
		Bucket:       aws.String(config.BucketName),
		Key:          aws.String(cleanKey),
		Body:         bytes.NewReader(body),
		ContentType:  aws.String(contentType),
		CacheControl: aws.String("public, max-age=31536000, immutable"),
	}
	_, err := client.PutObject(ctx, input)
	return err
}

func (store defaultObjectStore) Delete(ctx context.Context, config ObjectConfig, key string) error {
	if config.Provider == "tos" {
		return store.deleteTOS(ctx, config, key)
	}
	if config.Provider == "oss" {
		return store.deleteOSS(ctx, config, key)
	}
	if config.Provider == "qiniu" {
		return store.deleteQiniu(ctx, config, key)
	}
	client := newS3Client(config)
	cleanKey := strings.TrimPrefix(key, "/")
	input := &s3.DeleteObjectInput{
		Bucket: aws.String(config.BucketName),
		Key:    aws.String(cleanKey),
	}
	_, err := client.DeleteObject(ctx, input)
	return err
}

// ProbeObjectStoreWithAccessCheck 验证存储写入与清理；传入 client 时同步探测公网外链是否可直接读取。
func ProbeObjectStoreWithAccessCheck(ctx context.Context, config ObjectConfig, verifyClient *http.Client) (string, error) {
	prefix := strings.Trim(config.ApiPrefix, "/")
	if prefix == "" {
		prefix = strings.Trim(config.MaterialsPrefix, "/")
	}
	if prefix == "" {
		prefix = "seedance"
	}
	testKey := fmt.Sprintf("%s/health_check_%d.txt", prefix, time.Now().UnixMilli())
	body := []byte(fmt.Sprintf("Cloud Storage Health Check - %s", time.Now().UTC().Format(time.RFC3339)))
	if err := Objects.Put(ctx, config, testKey, "text/plain", body); err != nil {
		return "", err
	}
	defer func() {
		_ = Objects.Delete(ctx, config, testKey)
	}()
	testURL := PermanentObjectURL(config, testKey)
	if verifyClient != nil && testURL != "" {
		if err := verifyPublicObjectURL(ctx, verifyClient, config.Provider, testURL); err != nil {
			return "", err
		}
	}
	return testURL, nil
}

func verifyPublicObjectURL(ctx context.Context, client *http.Client, provider, targetURL string) error {
	probeCtx, cancel := context.WithTimeout(ctx, 8*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(probeCtx, http.MethodGet, targetURL, nil)
	if err != nil {
		return &ProbeError{Code: "storage_domain_unreachable", Message: "生成的外链地址无效，请检查域名配置", Err: err}
	}
	resp, err := client.Do(req)
	if err != nil {
		if provider == "qiniu" {
			return &ProbeError{
				Code:    "storage_domain_unreachable",
				Message: "文件已写入七牛空间，但外链域名无法访问；若测试域名未配置 HTTPS 证书，请将外链域名改为 http:// 开头",
				Err:     err,
			}
		}
		return &ProbeError{
			Code:    "storage_domain_unreachable",
			Message: "文件已写入存储桶，但外链域名无法访问，请检查域名解析与网络配置",
			Err:     err,
		}
	}
	defer resp.Body.Close()
	_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, 1024))
	if resp.StatusCode == http.StatusForbidden {
		msg := "文件已写入存储桶，但公开外链返回 403 拒绝访问，请确认存储桶已设为「公共读 / 公开空间」"
		if provider == "tos" {
			msg = "文件已写入火山引擎 TOS 存储桶，但公开外链返回 403 拒绝访问，请确认存储桶已开启「公共读」权限或配置已授权的 CDN 外链域名"
		}
		return &ProbeError{
			Code:    "storage_public_read_denied",
			Message: msg,
		}
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return &ProbeError{
			Code:    "storage_domain_unreachable",
			Message: fmt.Sprintf("文件已写入存储桶，但公开外链访问失败 (HTTP %d)", resp.StatusCode),
		}
	}
	return nil
}

func PermanentObjectURL(config ObjectConfig, key string) string {
	cleanKey := strings.TrimPrefix(key, "/")

	if domain := strings.TrimRight(config.PublicDomain, "/"); domain != "" {
		if !strings.HasPrefix(domain, "http://") && !strings.HasPrefix(domain, "https://") {
			domain = "https://" + domain
		}
		return domain + "/" + cleanKey
	}

	if config.Provider == "tos" {
		if s3Ep, pubHost, _, err := ResolveTOSEndpoints(config.Endpoint, config.BucketName, config.Region); err == nil && pubHost != "" {
			scheme := "https"
			if strings.HasPrefix(s3Ep, "http://") {
				scheme = "http"
			}
			if isHostPortIPLiteral(pubHost) {
				return fmt.Sprintf("%s://%s/%s/%s", scheme, pubHost, config.BucketName, cleanKey)
			}
			return fmt.Sprintf("%s://%s.%s/%s", scheme, config.BucketName, pubHost, cleanKey)
		}
	}

	if config.Provider == "oss" && config.Endpoint != "" {
		ep := strings.TrimPrefix(strings.TrimPrefix(config.Endpoint, "https://"), "http://")
		ep = strings.TrimRight(ep, "/")
		return fmt.Sprintf("https://%s.%s/%s", config.BucketName, ep, cleanKey)
	}

	endpoint := config.Endpoint
	if config.Provider == "qiniu" && (endpoint == "" || !isQiniuEndpointURL(endpoint)) {
		endpoint = QiniuZoneEndpoint(config.Zone)
	}
	if endpoint != "" {
		ep := strings.TrimRight(endpoint, "/")
		if !strings.HasPrefix(ep, "http://") && !strings.HasPrefix(ep, "https://") {
			ep = "https://" + ep
		}
		return fmt.Sprintf("%s/%s/%s", ep, config.BucketName, cleanKey)
	}
	return fmt.Sprintf("https://%s.s3.amazonaws.com/%s", config.BucketName, cleanKey)
}

var hex64Regex = regexp.MustCompile(`^[a-f0-9]{64}$`)

var permanentSuffixes = []string{"r2.dev", "aliyuncs.com", "myqcloud.com", "amazonaws.com", "amazonaws.com.cn", "clouddn.com", "qiniucs.com", "volces.com", "ivolces.com", "bytepluses.com"}
var tempQueryKeys = map[string]bool{
	"signature": true, "sig": true, "sign": true, "expires": true, "token": true,
	"x-amz-signature": true, "x-oss-signature": true, "q-signature": true,
	"x-tos-signature": true, "x-tos-credential": true, "x-tos-security-token": true,
}
