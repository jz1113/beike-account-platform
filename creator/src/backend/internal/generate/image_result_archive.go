package generate

import (
	"beike.local/cloud/src/backend/internal/common/str"

	"bytes"
	"context"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"fmt"
	"image"
	_ "image/gif"
	_ "image/jpeg"
	_ "image/png"
	"io"
	"net/http"
	"net/url"
	"os"
	"path"
	"regexp"
	"strings"
	"time"

	"beike.local/cloud/src/backend/internal/common/logging"
	"beike.local/cloud/src/backend/internal/config"
	"beike.local/cloud/src/backend/internal/gateway"
	"beike.local/cloud/src/backend/internal/platform/network"
	"beike.local/cloud/src/backend/internal/system"
	_ "golang.org/x/image/webp"
)

const maxArchivedImageBytes = 32 << 20

var archiveWorkspaceName = regexp.MustCompile(`^[a-zA-Z0-9_-]{1,128}$`)

// Promote only a settled receipt. A dead source or a failed copy leaves the
// original result available to callers and never changes the task outcome.
func archiveSettledImage(ctx context.Context, cfg config.Config, scope taskScope, taskID, result string) string {
	if scope.recordID == "" || !archiveWorkspaceName.MatchString(scope.workspace) {
		return result
	}
	inline := strings.HasPrefix(result, "data:image/")
	if !inline {
		source, err := url.Parse(result)
		if err != nil || source.Scheme != "https" || source.User != nil || !system.RemoteHostAllowed(cfg, source.Hostname()) {
			return result
		}
	}
	archiveCtx, cancel := context.WithTimeout(ctx, 8*time.Second)
	defer cancel()
	stage := "read"
	body, err := readImageForArchive(archiveCtx, result, inline)
	var localURL string
	if err == nil {
		stage = "write"
		localURL, err = writeImageArchive(archiveCtx, cfg.StorageRoot(), scope.workspace, scope.recordID, body)
	}
	if err == nil {
		stage = "receipt"
		var saved bool
		saved, err = promoteArchivedImage(archiveCtx, cfg, scope, taskID, result, localURL)
		if saved {
			return localURL
		}
	}
	if err != nil {
		// Transport errors may contain a signed URL. Log only the error type.
		logging.From(ctx).WarnContext(ctx, "generate.image_result_archive_failed", "record_id", scope.recordID, "stage", stage, "error_type", fmt.Sprintf("%T", err))
	}
	return result
}

func readImageForArchive(ctx context.Context, source string, inline bool) ([]byte, error) {
	var reader io.Reader
	if inline {
		header, payload, ok := strings.Cut(source, ",")
		if !ok || !strings.HasSuffix(header, ";base64") || len(payload) > base64.StdEncoding.EncodedLen(maxArchivedImageBytes) {
			return nil, errors.New("unsupported inline image")
		}
		reader = base64.NewDecoder(base64.StdEncoding, strings.NewReader(payload))
	} else {
		request, err := http.NewRequestWithContext(ctx, http.MethodGet, source, nil)
		if err != nil {
			return nil, err
		}
		if referer := gateway.ProviderMediaReferer(request.URL.Hostname()); referer != "" {
			request.Header.Set("Referer", referer)
		}
		response, err := network.MediaClient(ctx).Do(request)
		if err != nil {
			return nil, err
		}
		defer response.Body.Close()
		if response.StatusCode != http.StatusOK || response.ContentLength > maxArchivedImageBytes {
			return nil, errors.New("image archive source unavailable")
		}
		reader = response.Body
	}
	body, err := io.ReadAll(io.LimitReader(reader, maxArchivedImageBytes+1))
	if err != nil {
		return nil, err
	}
	if len(body) == 0 || len(body) > maxArchivedImageBytes {
		return nil, errors.New("invalid image archive size")
	}
	return body, nil
}

func writeImageArchive(ctx context.Context, rootPath, workspace, recordID string, body []byte) (string, error) {
	dimensions, format, err := image.DecodeConfig(bytes.NewReader(body))
	if err != nil || dimensions.Width < 1 || dimensions.Height < 1 {
		return "", errors.New("image archive does not contain a supported image")
	}
	switch format {
	case "jpeg":
		format = "jpg"
	case "png", "webp", "gif":
	default:
		return "", errors.New("unsupported image archive format")
	}
	if err := ctx.Err(); err != nil {
		return "", err
	}
	if err := os.MkdirAll(rootPath, 0o700); err != nil {
		return "", err
	}
	root, err := os.OpenRoot(rootPath)
	if err != nil {
		return "", err
	}
	defer root.Close()
	hash := sha256.New()
	_, _ = io.WriteString(hash, recordID+"\x00")
	_, _ = hash.Write(body)
	dir := path.Join(workspace, "azhuo", "generated", "images")
	rel := path.Join(dir, hex.EncodeToString(hash.Sum(nil))+"."+format)
	if info, err := root.Stat(rel); err == nil && info.Mode().IsRegular() && info.Size() == int64(len(body)) {
		return "/storage/" + rel, nil
	}
	if err := root.MkdirAll(dir, 0o700); err != nil {
		return "", err
	}
	nonce, err := str.RandomHexID()
	if err != nil {
		return "", err
	}
	temp := path.Join(dir, ".image-"+nonce)
	file, err := root.OpenFile(temp, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600)
	if err != nil {
		return "", err
	}
	defer root.Remove(temp)
	if _, err = file.Write(body); err == nil {
		err = file.Sync()
	}
	if closeErr := file.Close(); err == nil {
		err = closeErr
	}
	if err != nil {
		return "", err
	}
	if err := ctx.Err(); err != nil {
		return "", err
	}
	if err := root.Rename(temp, rel); err != nil {
		return "", err
	}
	return "/storage/" + rel, nil
}
