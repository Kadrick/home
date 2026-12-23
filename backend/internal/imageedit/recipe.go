// Package imageedit 는 사진 편집(회전·반전·자르기·색 보정)과 자동 보정 값 계산을 맡는다.
//
// 편집은 항상 원본을 읽어 새 파일을 만들고, 원본 파일은 건드리지 않는다.
// 색 보정 계산식은 웹(web/src/lib/edit/colorMatrix.ts)과 똑같이 맞춰서
// 브라우저 미리보기와 서버에서 만든 결과가 같은 색이 되게 한다.
package imageedit

import (
	"errors"
	"fmt"
	"math"
)

// Recipe 는 편집 내용이다. 적용 순서는 EXIF 방향 바로잡기 → 리터치 → 배경 정리 → 회전 → 좌우 반전 → 자르기 → 크기 바꾸기 → 전문 보정 → 색 보정 → 프레임이다.
type Recipe struct {
	// Retouch 는 리터치 획(잡티 지우기·복제 도장·피부 부드럽게)이다. 회전하기 전의 원본에 순서대로 적용한다.
	Retouch []RetouchStroke `json:"retouch,omitempty"`
	// Background 는 인물을 뺀 배경 정리(흐리게·색 누르기·지우기)다. nil 이면 쓰지 않는다.
	Background *Background `json:"background,omitempty"`
	// Rotate 는 시계 방향 회전 각도(0, 90, 180, 270)다.
	Rotate int `json:"rotate"`
	// FlipH 는 회전한 뒤 좌우를 뒤집을지다.
	FlipH bool `json:"flipH"`
	// Crop 은 회전·반전까지 적용한 이미지 기준의 비율 좌표(0~1)다. nil 이면 자르지 않는다.
	Crop *Crop `json:"crop,omitempty"`
	// Adjust 는 색 보정 값이다.
	Adjust Adjust `json:"adjust"`
	// Grade 는 전문 보정(톤 영역·곡선·색상별·디테일) 값이다. nil 이면 쓰지 않는다.
	Grade *Grade `json:"grade,omitempty"`
	// Frame 은 맨 마지막에 두르는 EXIF 프레임이다. nil 이면 두르지 않는다.
	Frame *Frame `json:"frame,omitempty"`
	// Resize 는 자른 사진을 이 픽셀 크기로 바꾼다 (프레임은 그 바깥에 둘러진다). nil 이면 그대로다.
	// 가로세로 비율이 자른 영역과 다르면 그대로 늘리거나 줄이므로, 웹은 비율을 맞춰서 보낸다.
	Resize *Size `json:"resize,omitempty"`
	// Output 은 저장할 파일 형식이다. nil 이면 PNG 는 PNG, 나머지는 JPEG(품질 92)다.
	Output *OutputFormat `json:"output,omitempty"`
}

// Size 는 픽셀 크기다.
type Size struct {
	Width  int `json:"width"`
	Height int `json:"height"`
}

// OutputFormat 은 저장 형식과 품질이다.
type OutputFormat struct {
	// Format 은 jpeg, png, webp 중 하나다.
	Format string `json:"format"`
	// Quality 는 JPEG·WebP 품질(1~100)이다. 0 이면 기본값(JPEG 92, WebP 90). PNG 는 무시한다.
	Quality int `json:"quality,omitempty"`
}

// 저장 형식
const (
	FormatJPEG = "jpeg"
	FormatPNG  = "png"
	FormatWebP = "webp"
)

// MaxSide 는 Resize 로 만들 수 있는 한 변의 최대 픽셀 수다 (WebP 한계 16383 보다 작게).
const MaxSide = 16000

// Crop 은 0~1 비율로 나타낸 자를 영역이다.
type Crop struct {
	X      float64 `json:"x"`
	Y      float64 `json:"y"`
	Width  float64 `json:"width"`
	Height float64 `json:"height"`
}

// Adjust 는 색 보정 값이다. 모두 -1~1 이고 0 이면 바꾸지 않는다.
type Adjust struct {
	Brightness float64 `json:"brightness"`
	Contrast   float64 `json:"contrast"`
	Saturation float64 `json:"saturation"`
	// Warmth 는 색온도다. + 면 따뜻하게(노랗게), - 면 차갑게(푸르게).
	Warmth float64 `json:"warmth"`
}

// IsZero 는 색을 바꾸지 않는 값인지 알려준다.
func (a Adjust) IsZero() bool { return a == Adjust{} }

// ErrInvalidRecipe 는 편집 값이 허용 범위를 벗어났을 때 돌려준다.
var ErrInvalidRecipe = errors.New("invalid edit recipe")

const cropEpsilon = 1e-6

// Validate 는 값의 범위를 확인한다.
func (r Recipe) Validate() error {
	bad := func(format string, args ...any) error {
		return fmt.Errorf("%w: %s", ErrInvalidRecipe, fmt.Sprintf(format, args...))
	}
	switch r.Rotate {
	case 0, 90, 180, 270:
	default:
		return bad("rotate 는 0, 90, 180, 270 중 하나여야 합니다")
	}
	for name, v := range map[string]float64{
		"brightness": r.Adjust.Brightness,
		"contrast":   r.Adjust.Contrast,
		"saturation": r.Adjust.Saturation,
		"warmth":     r.Adjust.Warmth,
	} {
		if math.IsNaN(v) || v < -1 || v > 1 {
			return bad("adjust.%s 는 -1 ~ 1 이어야 합니다", name)
		}
	}
	if err := validateRetouch(r.Retouch); err != nil {
		return err
	}
	if r.Background != nil {
		if err := r.Background.validate(); err != nil {
			return err
		}
	}
	if r.Grade != nil {
		if err := r.Grade.validate(); err != nil {
			return err
		}
	}
	if z := r.Resize; z != nil {
		if z.Width < 1 || z.Height < 1 || z.Width > MaxSide || z.Height > MaxSide {
			return bad("resize 는 1 ~ %d 픽셀이어야 합니다", MaxSide)
		}
		if int64(z.Width)*int64(z.Height) > MaxPixels {
			return bad("resize 크기가 너무 큽니다")
		}
	}
	if o := r.Output; o != nil {
		switch o.Format {
		case FormatJPEG, FormatPNG, FormatWebP:
		default:
			return bad("output.format 은 jpeg, png, webp 중 하나여야 합니다")
		}
		if o.Quality < 0 || o.Quality > 100 {
			return bad("output.quality 는 1 ~ 100 이어야 합니다")
		}
	}
	if r.Frame != nil {
		if err := r.Frame.validate(); err != nil {
			return err
		}
	}
	if c := r.Crop; c != nil {
		for _, v := range []float64{c.X, c.Y, c.Width, c.Height} {
			if math.IsNaN(v) || math.IsInf(v, 0) {
				return bad("crop 값이 숫자가 아닙니다")
			}
		}
		if c.X < 0 || c.Y < 0 || c.Width <= 0 || c.Height <= 0 ||
			c.X+c.Width > 1+cropEpsilon || c.Y+c.Height > 1+cropEpsilon {
			return bad("crop 은 0~1 범위 안의 영역이어야 합니다")
		}
	}
	return nil
}

// IsNoop 은 아무것도 바꾸지 않는 편집인지 알려준다.
// 형식·품질이나 크기를 고른 편집(변환)은 픽셀이 같아도 새 파일을 만드는 것이므로 바뀐 것으로 본다.
func (r Recipe) IsNoop() bool {
	if r.Resize != nil || r.Output != nil {
		return false
	}
	full := r.Crop == nil || (r.Crop.X <= cropEpsilon && r.Crop.Y <= cropEpsilon &&
		r.Crop.Width >= 1-cropEpsilon && r.Crop.Height >= 1-cropEpsilon)
	return len(r.Retouch) == 0 && r.Rotate == 0 && !r.FlipH && full && r.Adjust.IsZero() && r.Grade.IsZero() && r.Frame == nil && r.Background.IsZero()
}

// ColorMatrix 는 sRGB 값(0~1)에 곱할 3x3 행렬과 더할 값이다.
// out = clamp(M · in + Offset)
type ColorMatrix struct {
	M      [3][3]float64
	Offset [3]float64
}

// 색 보정 강도. 웹의 colorMatrix.ts 와 같은 값이어야 한다.
const (
	warmthGain     = 0.2 // warmth 1 이면 R x1.2, B x0.8
	brightnessGain = 0.5 // brightness 1 이면 x1.5
)

// Matrix 는 Adjust 를 하나의 색 행렬로 합친다.
// 순서: 색온도(채널별 배율) → 밝기(곱) → 대비(0.5 기준) → 채도(CSS saturate 와 같은 식).
// 채도 행렬의 각 행 합이 1 이라서 대비의 더하기 항은 그대로 남는다.
func (a Adjust) Matrix() ColorMatrix {
	gain := [3]float64{1 + warmthGain*a.Warmth, 1, 1 - warmthGain*a.Warmth}
	m := 1 + brightnessGain*a.Brightness
	k := 1 + a.Contrast
	s := 1 + a.Saturation
	sat := [3][3]float64{
		{0.213 + 0.787*s, 0.715 - 0.715*s, 0.072 - 0.072*s},
		{0.213 - 0.213*s, 0.715 + 0.285*s, 0.072 - 0.072*s},
		{0.213 - 0.213*s, 0.715 - 0.715*s, 0.072 + 0.928*s},
	}
	var cm ColorMatrix
	for i := range 3 {
		for j := range 3 {
			cm.M[i][j] = k * m * sat[i][j] * gain[j]
		}
		cm.Offset[i] = 0.5 * (1 - k)
	}
	return cm
}

// Apply 는 0~1 범위의 RGB 한 점에 행렬을 적용한다.
func (cm ColorMatrix) Apply(rgb [3]float64) [3]float64 {
	var out [3]float64
	for i := range 3 {
		v := cm.Offset[i]
		for j := range 3 {
			v += cm.M[i][j] * rgb[j]
		}
		out[i] = min(1, max(0, v))
	}
	return out
}
