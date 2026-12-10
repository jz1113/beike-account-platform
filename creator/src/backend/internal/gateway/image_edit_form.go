package gateway

import (
	"bytes"
	"context"
	"encoding/base64"
	"errors"
	"fmt"
	"io"
	"mime/multipart"
	"net"
	"net/http"
	"net/textproto"
	"net/url"
	"os"
	"strings"
	"time"

	"beike.local/cloud/src/backend/internal/platform/storage"
)

const (
	editImageMaxBytes    = 8 << 20
	editImageSourceLimit = 25 << 20 // Same ceiling as the vision input copy.
)

type MediaPrepareError struct{ Message string }

func (e MediaPrepareError) Error() string { return e.Message }

type editImageFile struct {
	Filename string
	MIME     string
	Data     []byte
}

func isImageEditEndpoint(endpoint string) bool {
	path := strings.SplitN(endpoint, "?", 2)[0]
	return strings.HasSuffix(path, "/v1/images/edits")
}

func postImageEdit(ctx context.Context, endpoint, apiKey string, payload map[string]any, workspace string, production bool, timeout time.Duration) (int, []byte, error) {
	requestCtx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	body, contentType, err := buildImageEditBody(requestCtx, payload, workspace, production)
	if err != nil {
		return 0, nil, err
	}
	request, err := http.NewRequestWithContext(requestCtx, http.MethodPost, endpoint, body)
	if err != nil {
		return 0, nil, err
	}
	request.Header.Set("Content-Type", contentType)
	if apiKey != "" {
		request.Header.Set("Authorization", "Bearer "+apiKey)
	}
	const imageEditResponseLimit = 32 << 20
	response, err := AuthenticatedModelClient(ModelHTTP(ctx)).Do(request)
	if err != nil {
		return 0, nil, err
	}
	defer response.Body.Close()
	raw, err := io.ReadAll(io.LimitReader(response.Body, imageEditResponseLimit+1))
	if err != nil {
		return response.StatusCode, nil, err
	}
	if len(raw) > imageEditResponseLimit {
		return response.StatusCode, nil, errors.New("model response exceeds size limit")
	}
	return response.StatusCode, raw, nil
}

func buildImageEditBody(ctx context.Context, payload map[string]any, workspace string, production bool) (*bytes.Reader, string, error) {
	var body bytes.Buffer
	writer := multipart.NewWriter(&body)
	for _, key := range []string{"model", "prompt", "size", "quality", "background", "output_format"} {
		if text := payloadText(payload[key]); text != "" {
			if err := writer.WriteField(key, text); err != nil {
				return nil, "", MediaPrepareError{"图像编辑请求组装失败"}
			}
		}
	}
	refs := PayloadImageRefs(payload["image"])
	if len(refs) == 0 {
		return nil, "", MediaPrepareError{"图像编辑缺少参考图"}
	}
	for index, ref := range refs {
		file, err := LoadEditImage(ctx, ref, index, workspace, production)
		if err != nil {
			var prepare MediaPrepareError
			if errors.As(err, &prepare) {
				return nil, "", err
			}
			return nil, "", MediaPrepareError{fmt.Sprintf("第 %d 张参考图无法读取：%s", index+1, err.Error())}
		}
		header := make(textproto.MIMEHeader)
		header.Set("Content-Disposition", fmt.Sprintf(`form-data; name="%s"; filename="%s"`, editImageField(payload, len(refs)), file.Filename))
		header.Set("Content-Type", file.MIME)
		part, err := writer.CreatePart(header)
		if err != nil {
			return nil, "", MediaPrepareError{"图像编辑请求组装失败"}
		}
		if _, err := part.Write(file.Data); err != nil {
			return nil, "", MediaPrepareError{"图像编辑请求组装失败"}
		}
	}
	if err := writer.Close(); err != nil {
		return nil, "", MediaPrepareError{"图像编辑请求组装失败"}
	}
	return bytes.NewReader(body.Bytes()), writer.FormDataContentType(), nil
}

func NormalizeImageRef(ref string) string {
	ref = strings.TrimSpace(ref)
	if strings.HasPrefix(ref, "//") {
		return "https:" + ref
	}
	return ref
}

func LoadEditImage(ctx context.Context, ref string, index int, workspace string, production bool) (editImageFile, error) {
	ref = LocalEditStorageReference(NormalizeImageRef(ref))
	var file editImageFile
	var err error
	switch {
	case strings.HasPrefix(strings.ToLower(ref), "data:image/"):
		file, err = DecodeDataImage(ctx, ref)
	case strings.HasPrefix(ref, "https://") || strings.HasPrefix(ref, "http://"):
		file, err = downloadEditImage(ctx, ref)
	case strings.HasPrefix(ref, "/storage/"):
		file, err = ReadStorageImage(ctx, ref, workspace, production)
	default:
		err = errors.New("不支持的参考图地址")
	}
	if err != nil {
		return editImageFile{}, MediaPrepareError{fmt.Sprintf("第 %d 张参考图无法读取：%s", index+1, err.Error())}
	}
	if index > 0 {
		file.Filename = fmt.Sprintf("image-%d%s", index+1, fileExt(file.Filename))
	}
	return file, nil
}

func DecodeDataImage(ctx context.Context, ref string) (editImageFile, error) {
	comma := strings.Index(ref, ",")
	if comma < 0 || !strings.Contains(strings.ToLower(ref[:comma]), ";base64") {
		return editImageFile{}, errors.New("不是有效的图片数据")
	}
	raw, err := base64.StdEncoding.DecodeString(ref[comma+1:])
	if err != nil {
		raw, err = base64.RawStdEncoding.DecodeString(strings.TrimRight(ref[comma+1:], "="))
	}
	if err != nil || len(raw) == 0 {
		return editImageFile{}, errors.New("不是有效的图片数据")
	}
	meta := ref[len("data:"):comma]
	if semi := strings.Index(meta, ";"); semi >= 0 {
		meta = meta[:semi]
	}
	return bytesToEditImage(ctx, meta, raw)
}

func downloadEditImage(ctx context.Context, ref string) (editImageFile, error) {
	dlCtx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()
	request, err := http.NewRequestWithContext(dlCtx, http.MethodGet, ref, nil)
	if err != nil {
		return editImageFile{}, errors.New("参考图下载失败")
	}
	response, err := ModelHTTP(dlCtx).Do(request)
	if err != nil {
		return editImageFile{}, fmt.Errorf("参考图下载失败：%s", PresentUpstreamError(err.Error()))
	}
	defer response.Body.Close()
	if response.StatusCode < 200 || response.StatusCode >= 300 {
		return editImageFile{}, fmt.Errorf("参考图下载失败（HTTP %d）", response.StatusCode)
	}
	raw, err := io.ReadAll(io.LimitReader(response.Body, editImageSourceLimit+1))
	if err != nil {
		return editImageFile{}, errors.New("参考图下载失败")
	}
	return bytesToEditImage(dlCtx, response.Header.Get("Content-Type"), raw)
}

func ReadStorageImage(ctx context.Context, ref, workspace string, production bool) (editImageFile, error) {
	rel := strings.TrimPrefix(ref, "/storage/")
	rel = strings.SplitN(rel, "?", 2)[0]
	rel = strings.SplitN(rel, "#", 2)[0]
	decoded := rel
	for range 2 {
		next, err := url.PathUnescape(decoded)
		if err != nil {
			return editImageFile{}, errors.New("无权读取该参考图")
		}
		decoded = next
	}
	if workspace == "" || !storage.WorkspaceRel(decoded, workspace, !production) {
		return editImageFile{}, errors.New("无权读取该参考图")
	}
	path := storage.StoredFileAt(storage.LocalRoot(ctx), decoded)
	if path == "" {
		return editImageFile{}, errors.New("本地参考图不存在")
	}
	file, err := os.Open(path)
	if err != nil {
		return editImageFile{}, errors.New("本地参考图不存在")
	}
	defer file.Close()
	raw, err := io.ReadAll(io.LimitReader(file, editImageSourceLimit+1))
	if err != nil {
		return editImageFile{}, errors.New("本地参考图不存在")
	}
	return bytesToEditImage(ctx, storageMIME(path), raw)
}

func bytesToEditImage(ctx context.Context, header string, raw []byte) (editImageFile, error) {
	if len(raw) == 0 {
		return editImageFile{}, errors.New("不是有效的图片数据")
	}
	if len(raw) > editImageSourceLimit {
		return editImageFile{}, errors.New("参考图超过 25MB")
	}
	data, mediaType, err := PrepareEditImage(ctx, raw, header, editImageMaxBytes)
	if err != nil {
		var imageErr *TextImageError
		if errors.As(err, &imageErr) && imageErr.Kind == "size" {
			return editImageFile{}, errors.New("参考图尺寸过大或无法压缩至 8MB")
		}
		return editImageFile{}, errors.New("不是有效的图片数据，请使用 PNG、JPEG、WebP 或 GIF")
	}
	ext := strings.TrimPrefix(mediaType, "image/")
	if mediaType == "image/jpeg" {
		ext = "jpg"
	}
	return editImageFile{Filename: "image." + ext, MIME: mediaType, Data: data}, nil
}

func storageMIME(path string) string {
	lower := strings.ToLower(path)
	switch {
	case strings.HasSuffix(lower, ".png"):
		return "image/png"
	case strings.HasSuffix(lower, ".jpg"), strings.HasSuffix(lower, ".jpeg"):
		return "image/jpeg"
	case strings.HasSuffix(lower, ".webp"):
		return "image/webp"
	default:
		return ""
	}
}

// OpenAI documents multiple edit inputs as image[]. Repeating a single image field drops every file after the first.
func editImageField(payload map[string]any, count int) string {
	model := payloadText(payload["model"])
	if count > 1 && isGptImageModel(model) {
		return "image[]"
	}
	return "image"
}

func payloadText(value any) string {
	text, _ := value.(string)
	return strings.TrimSpace(text)
}

func PayloadImageRefs(value any) []string {
	switch typed := value.(type) {
	case []string:
		var out []string
		for _, item := range typed {
			if text := strings.TrimSpace(item); text != "" {
				out = append(out, text)
			}
		}
		return out
	case []any:
		var out []string
		for _, item := range typed {
			if rawText, ok := item.(string); ok {
				if text := strings.TrimSpace(rawText); text != "" {
					out = append(out, text)
				}
			}
		}
		return out
	case string:
		if text := strings.TrimSpace(typed); text != "" {
			return []string{text}
		}
	}
	return nil
}

func fileExt(name string) string {
	if dot := strings.LastIndex(name, "."); dot >= 0 {
		return name[dot:]
	}
	return ""
}

// A browser expands local /storage paths to its loopback origin. Resolve these
// through the existing workspace-scoped file reader, never through outbound HTTP.
func LocalEditStorageReference(ref string) string {
	parsed, err := url.Parse(ref)
	if err != nil || parsed.User != nil || (parsed.Scheme != "http" && parsed.Scheme != "https") {
		return ref
	}
	host := strings.ToLower(parsed.Hostname())
	ip := net.ParseIP(host)
	if host != "localhost" && (ip == nil || !ip.IsLoopback()) {
		return ref
	}
	path := parsed.EscapedPath()
	if !strings.HasPrefix(path, "/storage/") {
		return ref
	}
	return path
}
