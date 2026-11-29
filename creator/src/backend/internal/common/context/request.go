// Package requestcontext carries correlation and identity without HTTP dependencies.
package requestcontext

import "context"

type (
	requestIDKey   struct{}
	clientIPKey    struct{}
	requestPathKey struct{}
)

func WithRequestID(ctx context.Context, id string) context.Context {
	return context.WithValue(ctx, requestIDKey{}, id)
}

func RequestID(ctx context.Context) string {
	id, _ := ctx.Value(requestIDKey{}).(string)
	return id
}

// WithClientIP 将规范化后的客户端 IP 写入请求上下文。
func WithClientIP(ctx context.Context, ip string) context.Context {
	return context.WithValue(ctx, clientIPKey{}, ip)
}

// ClientIP 从请求上下文读取客户端 IP。
func ClientIP(ctx context.Context) string {
	ip, _ := ctx.Value(clientIPKey{}).(string)
	return ip
}

// WithRequestPath 将请求接口路径（不含查询参数）写入上下文。
func WithRequestPath(ctx context.Context, path string) context.Context {
	return context.WithValue(ctx, requestPathKey{}, path)
}

// RequestPath 从上下文读取请求接口路径。
func RequestPath(ctx context.Context) string {
	p, _ := ctx.Value(requestPathKey{}).(string)
	return p
}
