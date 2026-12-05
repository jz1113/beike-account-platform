package embed

import (
	"context"
	"net/http"

	"beike.local/cloud/src/backend/internal/platform/network"
	"beike.local/cloud/src/backend/internal/platform/storage"
)

// 对外导出对象存储配置与通用能力，供宿主 AIGC 管理平台统一读写火山引擎 TOS / OSS / 七牛云。
type (
	ObjectStorageConfig = storage.ObjectConfig
	ObjectStorageStore  = storage.ObjectStore
)

// ResolveTOSEndpoints 归一化火山引擎 TOS 的 S3 兼容接入点、公网虚拟托管域名后缀与地域。
func ResolveTOSEndpoints(rawEndpoint, bucketName, rawRegion string) (string, string, string, error) {
	return storage.ResolveTOSEndpoints(rawEndpoint, bucketName, rawRegion)
}

// CustomStorageEndpointAllowed 校验对象存储自定义 Endpoint / 外链域名是否符合 SSRF 安全规范。
func CustomStorageEndpointAllowed(raw string, publicOnly bool) bool {
	return network.CustomEndpointAllowed(raw, publicOnly)
}

// PutObjectBytes 将字节对象上传至指定对象存储。
func PutObjectBytes(ctx context.Context, cfg ObjectStorageConfig, key, contentType string, body []byte) error {
	return storage.Objects.Put(ctx, cfg, key, contentType, body)
}

// GetObjectBytes 从对象存储读取指定 Key 的字节内容。
func GetObjectBytes(ctx context.Context, cfg ObjectStorageConfig, key string) ([]byte, error) {
	return storage.GetObjectBytes(ctx, cfg, key)
}

// DeleteObject 从对象存储删除指定 Key 的对象。
func DeleteObject(ctx context.Context, cfg ObjectStorageConfig, key string) error {
	return storage.DeleteObject(ctx, cfg, key)
}

// PermanentObjectURL 生成对象存储的永久公网访问 URL。
func PermanentObjectURL(cfg ObjectStorageConfig, key string) string {
	return storage.PermanentObjectURL(cfg, key)
}

// ProbeObjectStoreWithAccessCheck 探测存储桶写入与公开外链可读权限（client 为 nil 时使用内置安全客户端）。
func ProbeObjectStoreWithAccessCheck(ctx context.Context, cfg ObjectStorageConfig, verifyClient *http.Client) (string, error) {
	if verifyClient == nil {
		verifyClient = network.SafeClient()
	}
	return storage.ProbeObjectStoreWithAccessCheck(ctx, cfg, verifyClient)
}

// SwapObjectStoreForTest 在测试中替换底层对象存储实现并返回恢复函数。
func SwapObjectStoreForTest(next ObjectStorageStore) func() {
	prev := storage.Objects
	storage.Objects = next
	return func() {
		storage.Objects = prev
	}
}
