package storage

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"net"
	"net/netip"
	"net/url"
	"strings"
	"time"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/credentials"
	"github.com/aws/aws-sdk-go-v2/service/s3"
)

type s3APIError interface {
	ErrorCode() string
	ErrorMessage() string
}

// ResolveTOSEndpoints 归一化火山引擎 TOS 的 S3 兼容接入点、公网虚拟托管域名后缀与地域。
// 火山引擎 TOS S3 兼容协议仅支持 Virtual-Hosted Style，且 S3 网关域名为 tos-s3-<region>.volces.com。
func ResolveTOSEndpoints(rawEndpoint, bucketName, rawRegion string) (s3Endpoint string, publicHost string, region string, err error) {
	region = strings.TrimSpace(rawRegion)
	ep := strings.TrimRight(strings.TrimSpace(rawEndpoint), "/")
	if ep == "" {
		if region == "" || strings.EqualFold(region, "auto") {
			return "", "", "", fmt.Errorf("请填写火山引擎 TOS 地域或 S3 兼容 Endpoint，例如 tos-s3-cn-beijing.volces.com")
		}
		lowerRegion := strings.ToLower(region)
		return "https://tos-s3-" + lowerRegion + ".volces.com", "tos-" + lowerRegion + ".volces.com", lowerRegion, nil
	}
	if !strings.Contains(ep, "://") {
		ep = "https://" + ep
	}
	parsed, parseErr := url.Parse(ep)
	if parseErr != nil || parsed.Hostname() == "" || (parsed.Scheme != "https" && parsed.Scheme != "http") ||
		parsed.User != nil || parsed.RawQuery != "" || parsed.Fragment != "" {
		return "", "", "", fmt.Errorf("请填写有效的火山引擎 TOS Endpoint")
	}

	scheme := strings.ToLower(parsed.Scheme)
	host := strings.ToLower(parsed.Hostname())
	bucketLower := strings.ToLower(strings.TrimSpace(bucketName))
	if bucketLower != "" && strings.HasPrefix(host, bucketLower+".") {
		host = strings.TrimPrefix(host, bucketLower+".")
	}

	for _, rootSuffix := range []string{".volces.com", ".ivolces.com", ".bytepluses.com"} {
		if !strings.HasSuffix(host, rootSuffix) {
			continue
		}
		prefix := strings.TrimSuffix(host, rootSuffix)
		var parsedRegion string
		switch {
		case strings.HasPrefix(prefix, "tos-s3-"):
			parsedRegion = strings.TrimPrefix(prefix, "tos-s3-")
		case strings.HasPrefix(prefix, "tos-"):
			parsedRegion = strings.TrimPrefix(prefix, "tos-")
		}
		if parsedRegion != "" {
			if region == "" || strings.EqualFold(region, "auto") {
				region = parsedRegion
			}
			s3Host := "tos-s3-" + parsedRegion + rootSuffix
			if parsed.Port() != "" {
				s3Host = net.JoinHostPort(s3Host, parsed.Port())
			}
			// 外网公开读取域名始终指向标准 tos-<region>.<publicSuffix>
			pubSuffix := ".volces.com"
			if rootSuffix == ".bytepluses.com" {
				pubSuffix = ".bytepluses.com"
			}
			return scheme + "://" + s3Host, "tos-" + parsedRegion + pubSuffix, region, nil
		}
	}

	if region == "" || strings.EqualFold(region, "auto") {
		region = "cn-beijing"
	}
	return scheme + "://" + parsed.Host, parsed.Host, region, nil
}

func isHostPortIPLiteral(hostPort string) bool {
	host := hostPort
	if h, _, err := net.SplitHostPort(hostPort); err == nil {
		host = h
	}
	host = strings.Trim(host, "[]")
	_, err := netip.ParseAddr(host)
	return err == nil
}

func (store defaultObjectStore) newTOSClient(config ObjectConfig) (*s3.Client, error) {
	s3Endpoint, _, region, err := ResolveTOSEndpoints(config.Endpoint, config.BucketName, config.Region)
	if err != nil {
		return nil, err
	}
	opts := s3.Options{
		Region:                     region,
		Credentials:                credentials.NewStaticCredentialsProvider(config.AccessKeyID, config.SecretAccessKey, ""),
		UsePathStyle:               false,
		BaseEndpoint:               aws.String(s3Endpoint),
		HTTPClient:                 store.httpClient(),
		RequestChecksumCalculation: aws.RequestChecksumCalculationWhenRequired,
		ResponseChecksumValidation: aws.ResponseChecksumValidationWhenRequired,
	}
	return s3.New(opts), nil
}

func (store defaultObjectStore) putTOS(ctx context.Context, config ObjectConfig, key, contentType string, body []byte) error {
	client, err := store.newTOSClient(config)
	if err != nil {
		return err
	}
	cleanKey := strings.TrimPrefix(key, "/")
	_, err = client.PutObject(ctx, &s3.PutObjectInput{
		Bucket:       aws.String(config.BucketName),
		Key:          aws.String(cleanKey),
		Body:         bytes.NewReader(body),
		ContentType:  aws.String(contentType),
		CacheControl: aws.String("public, max-age=31536000, immutable"),
	})
	return explainTOSError(err)
}

func (store defaultObjectStore) deleteTOS(ctx context.Context, config ObjectConfig, key string) error {
	client, err := store.newTOSClient(config)
	if err != nil {
		return err
	}
	cleanKey := strings.TrimPrefix(key, "/")
	_, err = client.DeleteObject(ctx, &s3.DeleteObjectInput{
		Bucket: aws.String(config.BucketName),
		Key:    aws.String(cleanKey),
	})
	return explainTOSError(err)
}

func (store defaultObjectStore) getTOS(ctx context.Context, config ObjectConfig, key string) ([]byte, error) {
	client, err := store.newTOSClient(config)
	if err != nil {
		return nil, err
	}
	cleanKey := strings.TrimPrefix(key, "/")
	out, err := client.GetObject(ctx, &s3.GetObjectInput{
		Bucket: aws.String(config.BucketName),
		Key:    aws.String(cleanKey),
	})
	if err != nil {
		return nil, explainTOSError(err)
	}
	defer out.Body.Close()
	return readLimitedObjectBody(out.Body)
}

func presignTOSGetURL(ctx context.Context, config ObjectConfig, key string) (string, error) {
	client, err := (defaultObjectStore{}).newTOSClient(config)
	if err != nil {
		return "", err
	}
	presigner := s3.NewPresignClient(client)
	out, err := presigner.PresignGetObject(ctx, &s3.GetObjectInput{
		Bucket: aws.String(config.BucketName),
		Key:    aws.String(strings.TrimPrefix(key, "/")),
	}, s3.WithPresignExpires(24*time.Hour))
	if err != nil {
		return "", explainTOSError(err)
	}
	return out.URL, nil
}

func explainTOSError(err error) error {
	if err == nil {
		return nil
	}
	var apiErr s3APIError
	if errors.As(err, &apiErr) {
		switch apiErr.ErrorCode() {
		case "NoSuchBucket":
			return &ProbeError{Code: "storage_bucket_missing", Message: "找不到指定的火山引擎 TOS 存储桶，请核对 Bucket 名称与地域 Endpoint", Err: err}
		case "InvalidAccessKeyId", "SignatureDoesNotMatch", "AccessDenied":
			return &ProbeError{Code: "storage_invalid_credentials", Message: "火山引擎 TOS 鉴权或写入权限校验失败，请核对 AccessKey ID / SecretAccessKey 与桶策略", Err: err}
		case "InvalidPathAccess":
			return &ProbeError{Code: "storage_endpoint_style_invalid", Message: "火山引擎 TOS 仅支持虚拟托管（Virtual-Hosted）域名访问，请勿使用路径样式或错误域名", Err: err}
		}
	}
	return err
}
