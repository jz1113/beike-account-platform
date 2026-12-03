package server

import (
	"fmt"
	"io"
	"net/http"
)

const (
	// MaxTabularUploadBytes 单份表格/导入文件最大允许体积（128MB）。
	MaxTabularUploadBytes int64 = 128 << 20
	// MaxGatewayUploadBodyBytes 网关请求体大小上限（136MB），为 multipart 边界头与附加字段预留余量。
	MaxGatewayUploadBodyBytes int64 = 136 << 20
	// MaxMultipartMemoryBytes ParseMultipartForm 内存缓冲阈值（32MB），超出部分自动落临时文件。
	MaxMultipartMemoryBytes int64 = 32 << 20
	// MaxXlsxUnzipBytes Excel 解压后 XML 最大允许总字节数（512MB）。
	MaxXlsxUnzipBytes int64 = 512 << 20
	// MaxVisualAssetBundleUploadBytes 视觉资产包（.zip）最大允许上传体积（200MB）。
	MaxVisualAssetBundleUploadBytes int64 = 200 << 20
	// MaxVisualAssetBundleBodyBytes 视觉资产包 multipart 请求体上限（208MB，含边界头余量）。
	MaxVisualAssetBundleBodyBytes int64 = 208 << 20
)

type uploadStatusError struct {
	code int
	msg  string
}

func (e uploadStatusError) Error() string {
	return e.msg
}

// readUploadedFileBytes 统一读取上传文件字节，并在超限时返回 HTTP 413 友好提示而非静默截断。
func readUploadedFileBytes(file io.Reader, maxBytes int64) ([]byte, int, string) {
	if maxBytes <= 0 {
		maxBytes = MaxTabularUploadBytes
	}
	raw, err := io.ReadAll(io.LimitReader(file, maxBytes+1))
	if err != nil {
		return nil, http.StatusBadRequest, "读取上传文件失败"
	}
	if int64(len(raw)) > maxBytes {
		return nil, http.StatusRequestEntityTooLarge, fmt.Sprintf("上传文件体积超出限制（最大 %dMB）", maxBytes>>20)
	}
	return raw, http.StatusOK, ""
}
