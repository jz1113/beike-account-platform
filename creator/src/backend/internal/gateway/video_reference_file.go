package gateway

import (
	"context"
	"net/url"
	"strings"

	"beike.local/cloud/src/backend/internal/platform/storage"
)

func WorkspaceReferencePath(ctx context.Context, ref, workspace string, production bool) (string, error) {
	rel := strings.TrimPrefix(ref, "/storage/")
	rel = strings.SplitN(rel, "?", 2)[0]
	rel = strings.SplitN(rel, "#", 2)[0]
	decoded := rel
	for range 2 {
		next, err := url.PathUnescape(decoded)
		if err != nil {
			return "", MediaPrepareError{Message: "无权读取该参考视频"}
		}
		decoded = next
	}
	if workspace == "" || !storage.WorkspaceRel(decoded, workspace, !production) {
		return "", MediaPrepareError{Message: "无权读取该参考视频"}
	}
	path := storage.StoredFileAt(storage.LocalRoot(ctx), decoded)
	if path == "" {
		return "", MediaPrepareError{Message: "本地参考视频不存在"}
	}
	return path, nil
}
