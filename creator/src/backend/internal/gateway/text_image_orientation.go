package gateway

import (
	"bytes"
	"context"
	"encoding/binary"
	xdraw "golang.org/x/image/draw"
	"image"
	"image/color"
	"image/draw"
	"image/jpeg"
)

// Apply orientation through a read-only view, avoiding a second full-size
// allocation. JPEG re-encoding otherwise loses the source's EXIF orientation.
func orientTextImage(source image.Image, body []byte) image.Image {
	orientation := textJPEGOrientation(body)
	if orientation < 2 || orientation > 8 {
		return source
	}
	return textOrientedImage{Image: source, orientation: orientation}
}

// Read only the inline SHORT orientation in IFD0, never arbitrary TIFF tags,
// external offsets or linked directories. Malicious EXIF counts cannot trigger
// allocations or recursive directory traversal.
func textJPEGOrientation(body []byte) int {
	if len(body) < 2 || body[0] != 0xff || body[1] != 0xd8 {
		return 1
	}
	for offset := 2; offset < len(body); {
		if body[offset] != 0xff {
			return 1
		}
		for offset < len(body) && body[offset] == 0xff {
			offset++
		}
		if offset >= len(body) {
			return 1
		}
		marker := body[offset]
		offset++
		if marker == 0xda || marker == 0xd9 { // Stop at scan data or EOI.
			return 1
		}
		if marker == 0x01 || marker >= 0xd0 && marker <= 0xd7 {
			continue
		}
		if len(body)-offset < 2 {
			return 1
		}
		size := int(binary.BigEndian.Uint16(body[offset:]))
		if size < 2 || size > len(body)-offset {
			return 1
		}
		segment := body[offset+2 : offset+size]
		if marker == 0xe1 && bytes.HasPrefix(segment, []byte("Exif\x00\x00")) {
			return textTIFFOrientation(segment[6:])
		}
		offset += size
	}
	return 1
}

func textTIFFOrientation(body []byte) int {
	if len(body) < 8 {
		return 1
	}
	var order binary.ByteOrder
	switch string(body[:2]) {
	case "II":
		order = binary.LittleEndian
	case "MM":
		order = binary.BigEndian
	default:
		return 1
	}
	if order.Uint16(body[2:]) != 42 {
		return 1
	}
	offset := uint64(order.Uint32(body[4:]))
	if offset < 8 || offset+2 > uint64(len(body)) {
		return 1
	}
	entries := body[int(offset):]
	count := int(order.Uint16(entries))
	entries = entries[2:]
	if count > len(entries)/12 {
		return 1
	}
	for i := 0; i < count; i++ {
		entry := entries[i*12 : i*12+12]
		if order.Uint16(entry) != 0x0112 || order.Uint16(entry[2:]) != 3 || order.Uint32(entry[4:]) != 1 {
			continue
		}
		if value := int(order.Uint16(entry[8:])); value >= 1 && value <= 8 {
			return value
		}
	}
	return 1
}

type textOrientedImage struct {
	image.Image
	orientation int
}

func (im textOrientedImage) Bounds() image.Rectangle {
	b := im.Image.Bounds()
	if im.orientation >= 5 {
		return image.Rect(0, 0, b.Dy(), b.Dx())
	}
	return image.Rect(0, 0, b.Dx(), b.Dy())
}

func (im textOrientedImage) At(x, y int) color.Color {
	b := im.Image.Bounds()
	w, h := b.Dx(), b.Dy()
	switch im.orientation {
	case 2:
		x = w - 1 - x
	case 3:
		x, y = w-1-x, h-1-y
	case 4:
		y = h - 1 - y
	case 5:
		x, y = y, x
	case 6:
		x, y = y, h-1-x
	case 7:
		x, y = w-1-y, h-1-x
	case 8:
		x, y = w-1-y, x
	}
	return im.Image.At(b.Min.X+x, b.Min.Y+y)
}

const (
	textImageEdge       = 2048
	textImageByteLimit  = 4 << 20 // Binary bytes; base64 expansion is additional.
	textImagePixelLimit = 40_000_000
	textImageSourceEdge = 32768
)

// DecodeConfig must run before Decode: a tiny compressed source must not cause
// an unbounded pixel allocation. Work only on a derivative; never write back.
func prepareTextImage(ctx context.Context, data []byte, mediaType string) ([]byte, string, error) {
	source, config, err := decodeCheckedImage(ctx, data, mediaType)
	if err != nil {
		return nil, "", err
	}
	// Preserve already suitable JPEG/PNG bytes, including transparency and EXIF.
	// GIF/WebP are flattened to a static frame for consistent provider support.
	if config.Width <= textImageEdge && config.Height <= textImageEdge && len(data) <= textImageByteLimit && (mediaType == "image/jpeg" || mediaType == "image/png") {
		return data, mediaType, nil
	}
	if mediaType == "image/jpeg" {
		source = orientTextImage(source, data)
	}
	body, err := encodeTextImage(ctx, source, textImageByteLimit)
	if err != nil {
		return nil, "", err
	}
	return body, "image/jpeg", nil
}

// PrepareEditImage verifies the actual image before accepting original bytes.
// GIF and over-budget images get a static JPEG transmission copy.
func PrepareEditImage(ctx context.Context, data []byte, declared string, budget int) ([]byte, string, error) {
	mediaType, err := matchTextImageType(declared, data)
	if err != nil {
		return nil, "", err
	}
	if len(data) > budget || mediaType == "image/gif" {
		return CompressUploadImage(ctx, data, mediaType, budget)
	}
	if _, _, err := decodeCheckedImage(ctx, data, mediaType); err != nil {
		return nil, "", err
	}
	return data, mediaType, nil
}

// CompressUploadImage builds a JPEG transmission copy that fits budget.
// Dimensions stay when the original size already fits; the stored source is not modified.
func CompressUploadImage(ctx context.Context, data []byte, mediaType string, budget int) ([]byte, string, error) {
	if budget < 1 {
		return nil, "", &TextImageError{Kind: "size"}
	}
	source, config, err := decodeCheckedImage(ctx, data, mediaType)
	if err != nil {
		return nil, "", err
	}
	if mediaType == "image/jpeg" {
		source = orientTextImage(source, data)
	}
	body, err := encodeFittedImage(ctx, source, max(config.Width, config.Height), budget)
	if err != nil {
		return nil, "", err
	}
	return body, "image/jpeg", nil
}

func decodeCheckedImage(ctx context.Context, data []byte, mediaType string) (image.Image, image.Config, error) {
	config, _, err := image.DecodeConfig(bytes.NewReader(data))
	if err != nil {
		return nil, image.Config{}, &TextImageError{Kind: "invalid", err: err}
	}
	if config.Width < 1 || config.Height < 1 || config.Width > textImageSourceEdge || config.Height > textImageSourceEdge || config.Width > textImagePixelLimit/config.Height {
		return nil, image.Config{}, &TextImageError{Kind: "size"}
	}
	if err := ctx.Err(); err != nil {
		return nil, image.Config{}, &TextImageError{Kind: "invalid", err: err}
	}
	// Decode, rather than trusting magic bytes or a valid header, also rejects
	// truncated/corrupt images. GIF Decode reads only the first frame.
	source, _, err := image.Decode(bytes.NewReader(data))
	if err != nil {
		return nil, image.Config{}, &TextImageError{Kind: "invalid", err: err}
	}
	if mediaType == "image/gif" && source.Bounds().In(image.Rect(0, 0, config.Width, config.Height)) {
		source = textImageCanvas{Image: source, bounds: image.Rect(0, 0, config.Width, config.Height)}
	}
	if source.Bounds().Dx() != config.Width || source.Bounds().Dy() != config.Height {
		return nil, image.Config{}, &TextImageError{Kind: "invalid"}
	}
	if err := ctx.Err(); err != nil {
		return nil, image.Config{}, &TextImageError{Kind: "invalid", err: err}
	}
	return source, config, nil
}

type textImageCanvas struct {
	image.Image
	bounds image.Rectangle
}

func (im textImageCanvas) Bounds() image.Rectangle { return im.bounds }

func (im textImageCanvas) At(x, y int) color.Color {
	if !(image.Pt(x, y).In(im.Image.Bounds())) {
		return color.Transparent
	}
	return im.Image.At(x, y)
}

// Reuse the existing attachment pipeline's CatmullRom scaling, white matte and
// JPEG encoding approach, without depending on the assistant domain package.
func fitTextImage(source image.Image, edge int) *image.RGBA {
	bounds := source.Bounds()
	width, height := bounds.Dx(), bounds.Dy()
	if width > edge || height > edge {
		if width >= height {
			height, width = max(1, height*edge/width), edge
		} else {
			width, height = max(1, width*edge/height), edge
		}
	}
	target := image.NewRGBA(image.Rect(0, 0, width, height))
	draw.Draw(target, target.Bounds(), image.NewUniform(color.White), image.Point{}, draw.Src)
	if width == bounds.Dx() && height == bounds.Dy() {
		draw.Draw(target, target.Bounds(), source, bounds.Min, draw.Over)
	} else {
		xdraw.CatmullRom.Scale(target, target.Bounds(), source, bounds, draw.Over, nil)
	}
	return target
}

func encodeTextImage(ctx context.Context, source image.Image, budget int) ([]byte, error) {
	return encodeFittedImage(ctx, source, textImageEdge, budget)
}

func encodeFittedImage(ctx context.Context, source image.Image, edge, budget int) ([]byte, error) {
	if err := ctx.Err(); err != nil {
		return nil, &TextImageError{Kind: "invalid", err: err}
	}
	if edge < 1 {
		return nil, &TextImageError{Kind: "size"}
	}
	fitted := fitTextImage(source, edge)
	for {
		for _, quality := range []int{90, 80, 65} {
			if err := ctx.Err(); err != nil {
				return nil, &TextImageError{Kind: "invalid", err: err}
			}
			var encoded bytes.Buffer
			if err := jpeg.Encode(&encoded, fitted, &jpeg.Options{Quality: quality}); err != nil {
				return nil, &TextImageError{Kind: "invalid", err: err}
			}
			if encoded.Len() <= budget {
				return encoded.Bytes(), nil
			}
		}
		bounds := fitted.Bounds()
		edge := max(bounds.Dx(), bounds.Dy())
		if edge <= 1 {
			return nil, &TextImageError{Kind: "size"}
		}
		fitted = fitTextImage(source, max(1, edge*3/4))
	}
}
