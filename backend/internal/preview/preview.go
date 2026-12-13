// Package preview 는 사진 원본에서 화면에 보여줄 작은 사본(파생본)을 만든다.
//
// 파생본은 두 가지다.
//   - Thumb: 갤러리 격자용 (긴 변 ThumbEdge px)
//   - Display: 크게 보기용 (긴 변 DisplayEdge px)
//
// 파생본에는 EXIF 를 넣지 않는다. 그래서 촬영 위치(GPS), 기기 일련번호 같은 정보가
// 밖으로 나가지 않는다. 대신 EXIF 방향 값은 픽셀에 미리 적용해 두고(바로 선 사진),
// 색이 달라지지 않도록 ICC 색 프로필만 옮긴다.
//
// 외부 프로그램이나 cgo 없이 Go 만으로 동작한다 (Windows 단일 바이너리 배포를 위해).
package preview

import (
	"bytes"
	"errors"
	"fmt"
	"image"
	"image/color"
	"image/draw"
	"image/gif"
	"image/jpeg"
	"image/png"

	xdraw "golang.org/x/image/draw"
	"golang.org/x/image/webp"
)

// Version 은 파생본 생성 방식의 버전이다. 크기·품질·알고리즘을 바꾸면 올려서
// 예전 파일 대신 새로 만들게 한다 (파일 이름에 들어간다).
const Version = 1

// 파생본 크기 (긴 변, px). 원본이 더 작으면 키우지 않는다.
const (
	ThumbEdge   = 640
	DisplayEdge = 2048
)

// JPEG 품질.
const (
	thumbQuality   = 80
	displayQuality = 86
)

// MaxPixels 는 처리할 수 있는 원본의 최대 픽셀 수다. 61MP 카메라(Sony A7R V 등)는 들어간다.
// 이보다 크면 메모리를 지키려고 거절한다 (가로·세로를 헤더에서 먼저 확인하므로
// 일부러 크게 만든 파일도 디코딩 전에 막힌다).
const MaxPixels = 120_000_000

// ErrUnsupported 는 파생본을 만들 수 없는 형식일 때 돌려준다 (RAW, HEIC, 영상 등).
var ErrUnsupported = errors.New("preview: unsupported format")

// ErrTooLarge 는 원본 픽셀 수가 MaxPixels 를 넘을 때 돌려준다.
var ErrTooLarge = errors.New("preview: image too large")

// Supported 는 mimeType 의 파일로 파생본을 만들 수 있는지 알려준다.
func Supported(mimeType string) bool {
	_, ok := decoders[mimeType]
	return ok
}

type decoder struct {
	config func([]byte) (image.Config, error)
	decode func([]byte) (image.Image, error)
}

func stdDecoder(cfg func(r *bytes.Reader) (image.Config, error), dec func(r *bytes.Reader) (image.Image, error)) decoder {
	return decoder{
		config: func(b []byte) (image.Config, error) { return cfg(bytes.NewReader(b)) },
		decode: func(b []byte) (image.Image, error) { return dec(bytes.NewReader(b)) },
	}
}

var decoders = map[string]decoder{
	"image/jpeg": stdDecoder(
		func(r *bytes.Reader) (image.Config, error) { return jpeg.DecodeConfig(r) },
		func(r *bytes.Reader) (image.Image, error) { return jpeg.Decode(r) }),
	"image/png": stdDecoder(
		func(r *bytes.Reader) (image.Config, error) { return png.DecodeConfig(r) },
		func(r *bytes.Reader) (image.Image, error) { return png.Decode(r) }),
	"image/gif": stdDecoder( // 움직이는 GIF 는 첫 장면만 쓴다
		func(r *bytes.Reader) (image.Config, error) { return gif.DecodeConfig(r) },
		func(r *bytes.Reader) (image.Image, error) { return gif.Decode(r) }),
	"image/webp": stdDecoder(
		func(r *bytes.Reader) (image.Config, error) { return webp.DecodeConfig(r) },
		func(r *bytes.Reader) (image.Image, error) { return webp.Decode(r) }),
}

// Image 는 만들어진 파생본 하나다 (JPEG).
type Image struct {
	Data          []byte
	Width, Height int
}

// Set 은 원본 한 장에서 만든 파생본 묶음이다.
type Set struct {
	Thumb   Image
	Display Image
}

// Generate 는 원본 파일 내용(data)으로 파생본을 만든다.
// 원본은 한 번만 디코딩하고, Thumb 는 Display 에서 다시 줄여 만든다.
func Generate(data []byte, mimeType string) (Set, error) {
	dec, ok := decoders[mimeType]
	if !ok {
		return Set{}, ErrUnsupported
	}
	cfg, err := dec.config(data)
	if err != nil {
		return Set{}, fmt.Errorf("%w: %v", ErrUnsupported, err)
	}
	if cfg.Width <= 0 || cfg.Height <= 0 {
		return Set{}, fmt.Errorf("%w: empty image", ErrUnsupported)
	}
	if int64(cfg.Width)*int64(cfg.Height) > MaxPixels {
		return Set{}, ErrTooLarge
	}
	src, err := dec.decode(data)
	if err != nil {
		return Set{}, fmt.Errorf("%w: %v", ErrUnsupported, err)
	}

	var meta jpegMeta
	if mimeType == "image/jpeg" {
		meta = readJPEGMeta(data)
	}
	orient := meta.orientation

	// 큰 원본을 먼저 줄인 다음 작은 결과에 방향을 적용한다 (회전은 픽셀을 전부 옮기므로).
	display := orient.apply(resize(src, DisplayEdge))
	thumb := resize(display, ThumbEdge)

	var set Set
	if set.Display, err = encode(display, displayQuality, meta.icc); err != nil {
		return Set{}, err
	}
	if set.Thumb, err = encode(thumb, thumbQuality, meta.icc); err != nil {
		return Set{}, err
	}
	return set, nil
}

// resize 는 긴 변이 maxEdge 를 넘지 않게 비율을 지켜 줄인 RGBA 이미지를 돌려준다.
// 이미 작으면 크기는 그대로 두고 RGBA 로만 바꾼다. 투명한 부분은 흰 바탕에 합친다 (JPEG 은 투명도가 없다).
func resize(src image.Image, maxEdge int) *image.RGBA {
	b := src.Bounds()
	w, h := fitWithin(b.Dx(), b.Dy(), maxEdge)
	dst := image.NewRGBA(image.Rect(0, 0, w, h))
	op := xdraw.Src
	if !opaque(src) {
		draw.Draw(dst, dst.Rect, image.NewUniform(color.White), image.Point{}, draw.Src)
		op = xdraw.Over
	}
	if w == b.Dx() && h == b.Dy() {
		xdraw.Draw(dst, dst.Rect, src, b.Min, op)
		return dst
	}
	// CatmullRom 은 크게 줄일 때도 계단 현상 없이 선명하다 (Lanczos 와 비슷한 품질, 더 빠름).
	xdraw.CatmullRom.Scale(dst, dst.Rect, src, b, op, nil)
	return dst
}

// fitWithin 은 w×h 를 긴 변 maxEdge 안에 들어가게 비율대로 줄인 크기다 (최소 1px).
func fitWithin(w, h, maxEdge int) (int, int) {
	if w <= maxEdge && h <= maxEdge {
		return w, h
	}
	if w >= h {
		return maxEdge, max(1, (h*maxEdge+w/2)/w)
	}
	return max(1, (w*maxEdge+h/2)/h), maxEdge
}

func opaque(img image.Image) bool {
	if o, ok := img.(interface{ Opaque() bool }); ok {
		return o.Opaque()
	}
	return false
}

func encode(img *image.RGBA, quality int, icc [][]byte) (Image, error) {
	var buf bytes.Buffer
	if err := jpeg.Encode(&buf, img, &jpeg.Options{Quality: quality}); err != nil {
		return Image{}, fmt.Errorf("encode jpeg: %w", err)
	}
	return Image{Data: insertSegments(buf.Bytes(), icc), Width: img.Rect.Dx(), Height: img.Rect.Dy()}, nil
}
