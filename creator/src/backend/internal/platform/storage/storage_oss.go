package storage

import (
	"bytes"
	"context"
	"encoding/xml"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/aliyun/alibabacloud-oss-go-sdk-v2/oss"
	"github.com/aliyun/alibabacloud-oss-go-sdk-v2/oss/credentials"
	"github.com/aliyun/alibabacloud-oss-go-sdk-v2/oss/signer"

	"beike.local/cloud/src/backend/internal/platform/network"
)

func (store defaultObjectStore) httpClient() *http.Client {
	if store.client != nil {
		return store.client
	}
	return network.SafeClient()
}

func (store defaultObjectStore) newOSSClient(config ObjectConfig, options ...func(*oss.Options)) (*oss.Client, error) {
	endpoint := strings.TrimRight(strings.TrimSpace(config.Endpoint), "/")
	if !strings.Contains(endpoint, "://") {
		endpoint = "https://" + endpoint
	}
	parsed, err := url.Parse(endpoint)
	if err != nil || parsed.Hostname() == "" || (parsed.Scheme != "https" && parsed.Scheme != "http") {
		return nil, fmt.Errorf("请填写有效的 OSS 外网 Endpoint")
	}
	region := strings.TrimSpace(config.Region)
	if region == "" || region == "auto" {
		host := strings.ToLower(parsed.Hostname())
		if strings.HasPrefix(host, "oss-") && strings.HasSuffix(host, ".aliyuncs.com") {
			region = strings.TrimSuffix(strings.TrimPrefix(host, "oss-"), ".aliyuncs.com")
			region = strings.TrimSuffix(region, "-internal")
		}
		if region == "" || region == "auto" || region == "accelerate" || region == "accelerate-overseas" {
			return nil, fmt.Errorf("无法识别 OSS 地域，请填写地域 Endpoint，例如 oss-cn-beijing.aliyuncs.com")
		}
	}
	cfg := oss.LoadDefaultConfig().
		WithRegion(region).
		WithEndpoint(endpoint).
		WithHttpClient(store.httpClient()).
		WithSignatureVersion(oss.SignatureVersionV4).
		WithCredentialsProvider(credentials.NewStaticCredentialsProvider(config.AccessKeyID, config.SecretAccessKey))
	return oss.NewClient(cfg, options...), nil
}

func (store defaultObjectStore) putOSS(ctx context.Context, config ObjectConfig, key, contentType string, body []byte) error {
	signing := &ossSigningTrace{Signer: &signer.SignerV4{}}
	client, err := store.newOSSClient(config, func(options *oss.Options) { options.Signer = signing })
	if err != nil {
		return err
	}
	_, err = client.PutObject(ctx, &oss.PutObjectRequest{
		Bucket:        oss.Ptr(config.BucketName),
		Key:           oss.Ptr(strings.TrimPrefix(key, "/")),
		Body:          bytes.NewReader(body),
		ContentLength: oss.Ptr(int64(len(body))),
		ContentType:   oss.Ptr(contentType),
		CacheControl:  oss.Ptr("public, max-age=31536000, immutable"),
	})
	return explainOSSServiceError(signing.explain(err))
}

func (store defaultObjectStore) deleteOSS(ctx context.Context, config ObjectConfig, key string) error {
	client, err := store.newOSSClient(config)
	if err != nil {
		return err
	}
	_, err = client.DeleteObject(ctx, &oss.DeleteObjectRequest{
		Bucket: oss.Ptr(config.BucketName),
		Key:    oss.Ptr(strings.TrimPrefix(key, "/")),
	})
	return err
}

func (store defaultObjectStore) getOSS(ctx context.Context, config ObjectConfig, key string) ([]byte, error) {
	client, err := store.newOSSClient(config)
	if err != nil {
		return nil, err
	}
	out, err := client.GetObject(ctx, &oss.GetObjectRequest{
		Bucket: oss.Ptr(config.BucketName),
		Key:    oss.Ptr(strings.TrimPrefix(key, "/")),
	})
	if err != nil {
		return nil, explainOSSServiceError(err)
	}
	defer out.Body.Close()
	return readLimitedObjectBody(out.Body)
}

// ReferenceObjectURL grants the model temporary read access to private OSS/TOS objects.
func ReferenceObjectURL(ctx context.Context, config ObjectConfig, key string) (string, error) {
	if config.Provider == "tos" {
		if strings.TrimSpace(config.PublicDomain) != "" {
			return PermanentObjectURL(config, key), nil
		}
		return presignTOSGetURL(ctx, config, key)
	}
	if config.Provider != "oss" {
		return PermanentObjectURL(config, key), nil
	}
	client, err := (defaultObjectStore{}).newOSSClient(config)
	if err != nil {
		return "", err
	}
	result, err := client.Presign(ctx, &oss.GetObjectRequest{
		Bucket: oss.Ptr(config.BucketName),
		Key:    oss.Ptr(strings.TrimPrefix(key, "/")),
	}, oss.PresignExpires(24*time.Hour))
	if err != nil {
		return "", err
	}
	return result.URL, nil
}

// A trace belongs to one upload, including its sequential retries. Keep only the
// string to sign, never credentials, authorization headers, or uploaded content.
type ossSigningTrace struct {
	signer.Signer
	stringToSign string
}

func (trace *ossSigningTrace) Sign(ctx context.Context, signing *signer.SigningContext) error {
	err := trace.Signer.Sign(ctx, signing)
	trace.stringToSign = signing.StringToSign
	return err
}

func (trace *ossSigningTrace) explain(err error) error {
	var service *oss.ServiceError
	if !errors.As(err, &service) || service.Code != "SignatureDoesNotMatch" {
		return err
	}
	var detail struct {
		StringToSign string `xml:"StringToSign"`
	}
	if xml.Unmarshal(service.Snapshot, &detail) != nil || detail.StringToSign == "" || trace.stringToSign == "" {
		return err
	}
	server := strings.ReplaceAll(detail.StringToSign, "\r\n", "\n")
	if server == trace.stringToSign {
		return fmt.Errorf("签名核对：客户端与 OSS 的签名原文一致，请核对当前 AccessKey ID 对应的 Secret；%w", err)
	}
	return fmt.Errorf("签名核对：客户端与 OSS 的签名原文不一致，需检查签名配置及网络代理是否改写请求；%w", err)
}

func explainOSSServiceError(err error) error {
	var service *oss.ServiceError
	if !errors.As(err, &service) {
		return err
	}
	switch service.Code {
	case "NoSuchBucket":
		return &ProbeError{Code: "storage_bucket_missing", Message: "找不到指定的阿里云 OSS Bucket，请核对 Bucket 名称与 Endpoint 所属地域", Err: err}
	case "SignatureDoesNotMatch":
		return &ProbeError{Code: "storage_invalid_credentials", Message: err.Error(), Err: err}
	case "InvalidAccessKeyId", "AccessDenied":
		return &ProbeError{Code: "storage_invalid_credentials", Message: "阿里云 OSS 鉴权或写入权限校验失败，请核对 AK ID / AK Secret 与读写权限", Err: err}
	default:
		return err
	}
}
