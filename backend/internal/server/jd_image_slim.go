package server

import (
	"bytes"
	"fmt"
	"image"
	"image/color"
	"image/draw"
	"image/jpeg"
	_ "image/png"
	"math"
	"os"
	"path/filepath"
	"strings"

	xdraw "golang.org/x/image/draw"
	_ "golang.org/x/image/webp"
)

const DefaultJdPhotoJPEGQuality = 94

// encodePhotoAsHighQualityJPEG 将任意图像以高画质 JPEG 编码（若含透明通道先铺白底）。
func encodePhotoAsHighQualityJPEG(src image.Image, quality int) ([]byte, error) {
	if src == nil {
		return nil, fmt.Errorf("图像为空")
	}
	if quality <= 0 || quality > 100 {
		quality = DefaultJdPhotoJPEGQuality
	}
	b := src.Bounds()
	var rgbImg image.Image
	switch img := src.(type) {
	case *image.YCbCr, *image.Gray:
		rgbImg = img
	default:
		// 统一合成纯白背景 RGBA，消除 PNG Alpha 通道转 JPEG 变黑问题
		dst := image.NewRGBA(image.Rect(0, 0, b.Dx(), b.Dy()))
		draw.Draw(dst, dst.Bounds(), image.NewUniform(color.White), image.Point{}, draw.Src)
		draw.Draw(dst, dst.Bounds(), src, b.Min, draw.Over)
		rgbImg = dst
	}
	var buf bytes.Buffer
	if err := jpeg.Encode(&buf, rgbImg, &jpeg.Options{Quality: quality}); err != nil {
		return nil, err
	}
	return buf.Bytes(), nil
}

// decodeImageFile 解码本地图片文件（支持 PNG / JPEG / WebP）。
func decodeImageFile(path string) (image.Image, string, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, "", err
	}
	defer f.Close()
	return image.Decode(f)
}

// computeEnvVisualStats 计算空镜的 64-bit dHash 与绿植占比（与 prompt_orchestrator.py 逻辑保持一致）。
func computeEnvVisualStats(src image.Image) (dhashHex string, greenFoliageRatio float64) {
	if src == nil {
		return "", 0
	}
	// 1. 计算 9x8 dHash
	const hashW, hashH = 9, 8
	smallHash := image.NewRGBA(image.Rect(0, 0, hashW, hashH))
	xdraw.BiLinear.Scale(smallHash, smallHash.Bounds(), src, src.Bounds(), xdraw.Over, nil)
	var lum [hashH][hashW]float64
	for y := 0; y < hashH; y++ {
		for x := 0; x < hashW; x++ {
			c := smallHash.RGBAAt(x, y)
			lum[y][x] = 0.299*float64(c.R) + 0.587*float64(c.G) + 0.114*float64(c.B)
		}
	}
	var bits uint64
	for y := 0; y < hashH; y++ {
		for x := 0; x < hashW-1; x++ {
			bits <<= 1
			if lum[y][x+1] > lum[y][x] {
				bits |= 1
			}
		}
	}
	dhashHex = fmt.Sprintf("%016x", bits)

	// 2. 计算 64x64 绿植像素占比
	const greenSize = 64
	smallGreen := image.NewRGBA(image.Rect(0, 0, greenSize, greenSize))
	xdraw.BiLinear.Scale(smallGreen, smallGreen.Bounds(), src, src.Bounds(), xdraw.Over, nil)
	greenCount := 0
	total := greenSize * greenSize
	for y := 0; y < greenSize; y++ {
		for x := 0; x < greenSize; x++ {
			c := smallGreen.RGBAAt(x, y)
			r, g, b := float64(c.R), float64(c.G), float64(c.B)
			if g > r*1.15 && g > b*1.20 && g > 55.0 {
				greenCount++
			}
		}
	}
	greenFoliageRatio = math.Round((float64(greenCount)/float64(total))*10000) / 10000
	return dhashHex, greenFoliageRatio
}

// writeFileAtomicBytes 将字节内容原子写入目标路径。
func writeFileAtomicBytes(dstPath string, data []byte) error {
	if err := os.MkdirAll(filepath.Dir(dstPath), 0o755); err != nil {
		return err
	}
	tmp := dstPath + ".tmp"
	if err := os.WriteFile(tmp, data, 0o644); err != nil {
		return err
	}
	if err := os.Rename(tmp, dstPath); err != nil {
		_ = os.Remove(tmp)
		return err
	}
	return nil
}

// replaceExtWithJPG 将任意文件名后缀替换为 .jpg。
func replaceExtWithJPG(name string) string {
	base := filepath.Base(strings.TrimSpace(name))
	if base == "" || base == "." || base == ".." {
		return "image.jpg"
	}
	ext := filepath.Ext(base)
	stem := strings.TrimSuffix(base, ext)
	if stem == "" {
		stem = "image"
	}
	return stem + ".jpg"
}

// stageCompressedPhotoToManagedDir 将源图片重编码为高质量 JPEG (q=94) 并原子落盘，同时按需提取空镜视觉特征。
func stageCompressedPhotoToManagedDir(dstDir, fileName, srcPath string, withEnvStats bool) (dstPath string, jpgBytes []byte, dhash string, greenRatio float64, err error) {
	img, _, dErr := decodeImageFile(srcPath)
	if dErr != nil {
		return "", nil, "", 0, dErr
	}
	jpgBytes, err = encodePhotoAsHighQualityJPEG(img, DefaultJdPhotoJPEGQuality)
	if err != nil {
		return "", nil, "", 0, err
	}
	if withEnvStats {
		dhash, greenRatio = computeEnvVisualStats(img)
	}
	jpgName := replaceExtWithJPG(fileName)
	dstPath = filepath.Join(dstDir, jpgName)
	if wErr := writeFileAtomicBytes(dstPath, jpgBytes); wErr != nil {
		return "", nil, "", 0, wErr
	}
	return dstPath, jpgBytes, dhash, greenRatio, nil
}
