package delivery

import "testing"

func TestDeliveryRemoteURLAllowedPermitsSignedHTTPSAndBlocksUnsafeTargets(t *testing.T) {
	allowed := []string{
		"https://bucket.oss-cn-beijing.aliyuncs.com/seedance/refs/202612/a.png?x-oss-signature=abc&x-oss-expires=86400",
		"https://beike-media.tos-cn-beijing.volces.com/out/video.mp4?X-Amz-Signature=deadbeef&X-Amz-Expires=3600",
		"https://cdn.example.com/image.webp",
	}
	for _, raw := range allowed {
		if !deliveryRemoteURLAllowed(raw) {
			t.Fatalf("expected signed/public HTTPS URL to be allowed: %s", raw)
		}
	}
	blocked := []string{
		"http://cdn.example.com/a.png",
		"https://127.0.0.1/a.png",
		"https://localhost/a.png",
		"https://192.168.1.10/a.png",
		"https://169.254.169.254/latest/meta-data",
		"https://user:pass@cdn.example.com/a.png",
		"https://cdn.example.com/a.png#frag",
		"ftp://cdn.example.com/a.png",
	}
	for _, raw := range blocked {
		if deliveryRemoteURLAllowed(raw) {
			t.Fatalf("expected unsafe URL to be blocked: %s", raw)
		}
	}
}
