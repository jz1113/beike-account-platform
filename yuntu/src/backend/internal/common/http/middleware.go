// Package httpmiddleware owns transport-only request observability and recovery.
package httpmiddleware

import (
	"crypto/rand"
	"encoding/hex"
	"fmt"
	"net"
	"net/http"
	"os"
	"regexp"
	"strings"
	"time"

	requestcontext "beike.local/cloud/src/backend/internal/common/context"
	"beike.local/cloud/src/backend/internal/common/logging"
)

var requestIDPattern = regexp.MustCompile(`^[a-zA-Z0-9._:-]{1,128}$`)

func isTrustedProxyIP(ip net.IP) bool {
	if ip == nil {
		return false
	}
	if ip.IsLoopback() {
		return true
	}
	raw := strings.TrimSpace(os.Getenv("BEIKE_TRUSTED_PROXIES"))
	if raw == "" {
		return false
	}
	for _, entry := range strings.Split(raw, ",") {
		entry = strings.TrimSpace(entry)
		if entry == "" {
			continue
		}
		if _, cidr, err := net.ParseCIDR(entry); err == nil && cidr.Contains(ip) {
			return true
		}
		if single := net.ParseIP(entry); single != nil && single.Equal(ip) {
			return true
		}
	}
	return false
}

func isPublicClientIP(ip net.IP) bool {
	return ip != nil &&
		!ip.IsLoopback() &&
		!ip.IsPrivate() &&
		!ip.IsLinkLocalUnicast() &&
		!ip.IsLinkLocalMulticast() &&
		!ip.IsMulticast() &&
		!ip.IsUnspecified()
}

func resolvedClientIP(r *http.Request) string {
	if r == nil {
		return ""
	}
	host := strings.TrimSpace(r.RemoteAddr)
	if h, _, err := net.SplitHostPort(host); err == nil {
		host = strings.Trim(h, "[]")
	} else {
		host = strings.Trim(host, "[]")
	}
	ip := net.ParseIP(host)
	if isTrustedProxyIP(ip) {
		forwardedParts := strings.Split(r.Header.Get("X-Forwarded-For"), ",")
		realIP := net.ParseIP(strings.TrimSpace(r.Header.Get("X-Real-IP")))
		for i := len(forwardedParts) - 1; i >= 0; i-- {
			candidate := net.ParseIP(strings.TrimSpace(forwardedParts[i]))
			if candidate != nil && !isTrustedProxyIP(candidate) && isPublicClientIP(candidate) {
				return candidate.String()
			}
		}
		if isPublicClientIP(realIP) {
			return realIP.String()
		}
		if realIP != nil && !isTrustedProxyIP(realIP) {
			return realIP.String()
		}
		for i := len(forwardedParts) - 1; i >= 0; i-- {
			candidate := net.ParseIP(strings.TrimSpace(forwardedParts[i]))
			if candidate != nil && !isTrustedProxyIP(candidate) {
				return candidate.String()
			}
		}
		if realIP != nil {
			return realIP.String()
		}
		for _, part := range forwardedParts {
			if candidate := net.ParseIP(strings.TrimSpace(part)); candidate != nil {
				return candidate.String()
			}
		}
	}
	if ip != nil {
		return ip.String()
	}
	return host
}

func Observe(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		id := strings.TrimSpace(r.Header.Get("x-request-id"))
		if !requestIDPattern.MatchString(id) {
			var bytes [16]byte
			if _, err := rand.Read(bytes[:]); err != nil {
				panic(err)
			}
			id = hex.EncodeToString(bytes[:])
		}
		ctx := requestcontext.WithRequestID(r.Context(), id)
		if clientIP := resolvedClientIP(r); clientIP != "" {
			ctx = requestcontext.WithClientIP(ctx, clientIP)
		}
		if r.URL != nil && r.URL.Path != "" {
			ctx = requestcontext.WithRequestPath(ctx, r.URL.Path)
		}
		r = r.WithContext(ctx)
		r.Header.Set("x-request-id", id)
		writer := &statusWriter{ResponseWriter: w, status: http.StatusOK}
		writer.Header().Set("x-request-id", id)
		started := time.Now()
		defer func() {
			failure := recover()
			if failure != nil && failure != http.ErrAbortHandler {
				logging.From(r.Context()).Error("http.panic", "method", r.Method, "path", r.URL.Path,
					"panic_type", fmt.Sprintf("%T", failure), "response_started", writer.written)
				if !writer.written {
					writer.Header().Set("Content-Type", "application/json")
					writer.WriteHeader(http.StatusInternalServerError)
					_, _ = writer.Write([]byte("{\"success\":false,\"error\":\"服务器内部错误\",\"code\":\"internal_error\"}\n"))
					failure = nil
				} else {
					// Abort a partially sent stream. Appending JSON would corrupt SSE,
					// downloads or a result whose submission outcome is unknown.
					failure = http.ErrAbortHandler
				}
			}
			logging.From(r.Context()).Info("http.request", "method", r.Method, "path", r.URL.Path,
				"status", writer.status, "bytes", writer.bytes, "duration_ms", time.Since(started).Milliseconds())
			if failure != nil {
				panic(failure)
			}
		}()
		next.ServeHTTP(writer, r)
	})
}

type statusWriter struct {
	http.ResponseWriter
	status  int
	bytes   int64
	written bool
}

func (w *statusWriter) WriteHeader(status int) {
	if w.written {
		return
	}
	if status >= 200 {
		w.status, w.written = status, true
	}
	w.ResponseWriter.WriteHeader(status)
}

func (w *statusWriter) Write(data []byte) (int, error) {
	if !w.written {
		w.WriteHeader(http.StatusOK)
	}
	n, err := w.ResponseWriter.Write(data)
	w.bytes += int64(n)
	return n, err
}

func (w *statusWriter) FlushError() error {
	if !w.written {
		w.WriteHeader(http.StatusOK)
	}
	return http.NewResponseController(w.ResponseWriter).Flush()
}

func (w *statusWriter) Flush()                      { _ = w.FlushError() }
func (w *statusWriter) Unwrap() http.ResponseWriter { return w.ResponseWriter }
