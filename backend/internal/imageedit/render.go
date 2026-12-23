package imageedit

import (
	"bytes"
	"errors"
	"fmt"
	"image"
	"image/draw"
	"image/jpeg"
	"image/png"
	"math"

	"github.com/gen2brain/webp"
	xdraw "golang.org/x/image/draw"
	_ "golang.org/x/image/webp" // WebP 읽기
)

// ErrUnsupported 는 편집할 수 없는 이미지 형식일 때 돌려준다 (RAW, HEIC, GIF 등).
var ErrUnsupported = errors.New("unsupported image format")

// ErrTooLarge 는 픽셀 수가 MaxPixels 를 넘을 때 돌려준다.
var ErrTooLarge = errors.New("image too large")

// MaxPixels 는 편집할 수 있는 최대 픽셀 수다. 61MP 카메라(Sony A7R V 등)도 들어가게 잡았다.
// 이 크기의 NRGBA 한 장이 약 480MB 이므로 서버 메모리를 지키는 상한이기도 하다.
const MaxPixels = 120_000_000

// JPEGQuality 는 편집본 JPEG 의 기본 품질이다.
const JPEGQuality = 92

// WebPQuality 는 WebP 의 기본 품질이다.
const WebPQuality = 90

// Supported 는 편집할 수 있는 MIME 형식인지 알려준다.
func Supported(mimeType string) bool {
	switch mimeType {
	case "image/jpeg", "image/png", "image/webp":
		return true
	}
	return false
}

// Output 은 편집 결과 파일이다.
type Output struct {
	Data     []byte
	MimeType string
	Ext      string
	Width    int
	Height   int
}

// Render 는 원본 파일 내용에 편집을 적용해 새 파일을 만든다.
// PNG 는 PNG 로(투명도 유지), 나머지는 JPEG 로 저장한다.
// 원본이 JPEG 면 EXIF(촬영일·기기)와 색 프로필을 편집본에 옮기고 방향 값만 1 로 바꾼다.
func Render(data []byte, mimeType string, r Recipe) (Output, error) {
	if err := r.Validate(); err != nil {
		return Output{}, err
	}
	img, meta, err := decode(data, mimeType)
	if err != nil {
		return Output{}, err
	}

	upright, turn := exifOrient(meta.Orientation), userOrient(r.Rotate, r.FlipH)
	if len(r.Retouch) > 0 || r.Background != nil {
		img = upright.apply(img)
		applyRetouch(img, r.Retouch)
		if r.Background != nil {
			if err := r.Background.apply(img); err != nil {
				return Output{}, err
			}
		}
		img = turn.apply(img)
	} else {
		img = upright.then(turn).apply(img)
	}
	if r.Crop != nil {
		img = crop(img, *r.Crop)
	}
	if r.Resize != nil {
		img = resize(img, r.Resize.Width, r.Resize.Height)
	}
	if !r.Grade.IsZero() {
		applyGrade(img, r.Grade, r.Adjust.Matrix())
	} else if !r.Adjust.IsZero() {
		applyColor(img, r.Adjust.Matrix())
	}
	if r.Frame != nil {
		if img, err = applyFrame(img, *r.Frame); err != nil {
			return Output{}, err
		}
	}
	return encode(img, mimeType, meta, r.Output)
}

// OutputFor 는 원본 형식과 고른 형식으로 실제 저장 형식·품질을 정한다.
// 고르지 않으면 PNG 는 PNG(투명도 유지), 나머지는 JPEG 다.
func OutputFor(mimeType string, o *OutputFormat) OutputFormat {
	out := OutputFormat{Format: FormatJPEG}
	if o != nil {
		out = *o
	} else if mimeType == "image/png" {
		out.Format = FormatPNG
	}
	switch out.Format {
	case FormatPNG:
		out.Quality = 0
	case FormatWebP:
		if out.Quality == 0 {
			out.Quality = WebPQuality
		}
	default:
		if out.Quality == 0 {
			out.Quality = JPEGQuality
		}
	}
	return out
}

// encode 는 고른 형식으로 저장한다. JPEG 는 원본 JPEG 의 EXIF·색 프로필을 옮긴다.
// PNG·WebP 에는 메타데이터를 넣지 않는다 (촬영 정보가 빠진다).
func encode(img *image.NRGBA, mimeType string, meta jpegMeta, o *OutputFormat) (Output, error) {
	var buf bytes.Buffer
	out := Output{Width: img.Rect.Dx(), Height: img.Rect.Dy()}
	f := OutputFor(mimeType, o)
	switch f.Format {
	case FormatPNG:
		enc := png.Encoder{CompressionLevel: png.DefaultCompression}
		if err := enc.Encode(&buf, img); err != nil {
			return Output{}, fmt.Errorf("encode png: %w", err)
		}
		out.Data, out.MimeType, out.Ext = buf.Bytes(), "image/png", ".png"
	case FormatWebP:
		if err := webp.Encode(&buf, img, webp.Options{Quality: f.Quality, Method: webp.DefaultMethod}); err != nil {
			return Output{}, fmt.Errorf("encode webp: %w", err)
		}
		out.Data, out.MimeType, out.Ext = buf.Bytes(), "image/webp", ".webp"
	default:
		img = flattenOnWhite(img)
		if err := jpeg.Encode(&buf, img, &jpeg.Options{Quality: f.Quality}); err != nil {
			return Output{}, fmt.Errorf("encode jpeg: %w", err)
		}
		out.Data = insertSegments(buf.Bytes(), meta.segments)
		out.MimeType, out.Ext = "image/jpeg", ".jpg"
	}
	return out, nil
}

// flattenOnWhite 는 투명한 부분을 흰 바탕에 얹는다 (JPEG 는 투명도가 없어서 검게 나오는 것을 막는다).
func flattenOnWhite(img *image.NRGBA) *image.NRGBA {
	if img.Opaque() {
		return img
	}
	dst := image.NewNRGBA(img.Rect)
	draw.Draw(dst, dst.Rect, image.White, image.Point{}, draw.Src)
	draw.Draw(dst, dst.Rect, img, img.Rect.Min, draw.Over)
	return dst
}

// resize 는 w x h 로 크기를 바꾼다. 줄일 때와 키울 때 모두 Catmull-Rom 으로 부드럽게 옮긴다.
func resize(img *image.NRGBA, w, h int) *image.NRGBA {
	if img.Rect.Dx() == w && img.Rect.Dy() == h {
		return img
	}
	dst := image.NewNRGBA(image.Rect(0, 0, w, h))
	xdraw.CatmullRom.Scale(dst, dst.Rect, img, img.Rect, xdraw.Src, nil)
	return dst
}

func decode(data []byte, mimeType string) (*image.NRGBA, jpegMeta, error) {
	meta := jpegMeta{Orientation: 1}
	if !Supported(mimeType) {
		return nil, meta, ErrUnsupported
	}
	cfg, _, err := image.DecodeConfig(bytes.NewReader(data))
	if err != nil {
		return nil, meta, fmt.Errorf("%w: %v", ErrUnsupported, err)
	}
	if cfg.Width <= 0 || cfg.Height <= 0 || int64(cfg.Width)*int64(cfg.Height) > MaxPixels {
		return nil, meta, ErrTooLarge
	}
	src, _, err := image.Decode(bytes.NewReader(data))
	if err != nil {
		return nil, meta, fmt.Errorf("%w: %v", ErrUnsupported, err)
	}
	if mimeType == "image/jpeg" {
		meta = readJPEGMeta(data)
	}
	return toNRGBA(src), meta, nil
}

func toNRGBA(src image.Image) *image.NRGBA {
	b := src.Bounds()
	dst := image.NewNRGBA(image.Rect(0, 0, b.Dx(), b.Dy()))
	draw.Draw(dst, dst.Rect, src, b.Min, draw.Src)
	return dst
}

// crop 은 비율 좌표를 픽셀로 바꿔 자른다. 결과는 최소 1x1 이다.
func crop(img *image.NRGBA, c Crop) *image.NRGBA {
	w, h := float64(img.Rect.Dx()), float64(img.Rect.Dy())
	x0 := clampInt(int(math.Round(c.X*w)), 0, img.Rect.Dx()-1)
	y0 := clampInt(int(math.Round(c.Y*h)), 0, img.Rect.Dy()-1)
	x1 := clampInt(int(math.Round((c.X+c.Width)*w)), x0+1, img.Rect.Dx())
	y1 := clampInt(int(math.Round((c.Y+c.Height)*h)), y0+1, img.Rect.Dy())
	if x0 == 0 && y0 == 0 && x1 == img.Rect.Dx() && y1 == img.Rect.Dy() {
		return img
	}
	sub := img.SubImage(image.Rect(x0, y0, x1, y1)).(*image.NRGBA)
	// 잘라낸 부분만 새 버퍼로 옮겨서 나머지 메모리를 놓아준다.
	return toNRGBA(sub)
}

func clampInt(v, lo, hi int) int { return min(hi, max(lo, v)) }

// applyColor 는 색 행렬을 제자리에서 적용한다. 0~255 값마다 곱을 미리 계산해 둔다.
func applyColor(img *image.NRGBA, cm ColorMatrix) {
	var table [3][3][256]float64
	for i := range 3 {
		for j := range 3 {
			for v := range 256 {
				table[i][j][v] = cm.M[i][j] * float64(v)
			}
		}
	}
	off := [3]float64{cm.Offset[0] * 255, cm.Offset[1] * 255, cm.Offset[2] * 255}
	w, h := img.Rect.Dx(), img.Rect.Dy()
	for y := range h {
		row := img.Pix[y*img.Stride : y*img.Stride+w*4]
		for x := 0; x < len(row); x += 4 {
			r, g, b := row[x], row[x+1], row[x+2]
			for i := range 3 {
				v := off[i] + table[i][0][r] + table[i][1][g] + table[i][2][b]
				row[x+i] = to8(v)
			}
		}
	}
}

func to8(v float64) uint8 {
	if v <= 0 {
		return 0
	}
	if v >= 255 {
		return 255
	}
	return uint8(v + 0.5)
}
