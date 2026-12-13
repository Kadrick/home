package imageedit

import (
	"fmt"
	"image"
	"image/color"
	"image/draw"
	"math"
	"strings"
	"sync"
	"unicode/utf8"

	"golang.org/x/image/font"
	"golang.org/x/image/font/gofont/gomedium"
	"golang.org/x/image/font/gofont/goregular"
	"golang.org/x/image/font/opentype"
	"golang.org/x/image/math/fixed"
)

// Frame 은 사진 둘레에 여백을 두고 촬영 정보(EXIF)를 적는 프레임이다.
// 글자는 웹이 EXIF 에서 채워 보내고, 사용자가 고칠 수 있다.
// 배치 계산은 웹(web/src/lib/edit/frame.ts)과 같아야 미리보기와 결과가 같다.
type Frame struct {
	// Style: "classic"(사진 아래 가운데 두 줄) 또는 "split"(아래 띠 왼쪽 카메라·렌즈, 오른쪽 촬영 값)
	Style string `json:"style"`
	// Background: "white" 또는 "black"
	Background string `json:"background"`
	Camera     string `json:"camera"`   // 예: "Sony ILCE-7M4"
	Lens       string `json:"lens"`     // 예: "FE 24-70mm F2.8 GM II" (없어도 됨)
	Settings   string `json:"settings"` // 예: "35mm  f/2.8  1/250s  ISO 200"
}

// 프레임 모양
const (
	FrameClassic = "classic"
	FrameSplit   = "split"

	maxFrameText = 80 // 글자 수
)

func (f *Frame) validate() error {
	switch f.Style {
	case FrameClassic, FrameSplit:
	default:
		return fmt.Errorf("%w: frame.style 은 classic, split 중 하나여야 합니다", ErrInvalidRecipe)
	}
	switch f.Background {
	case "white", "black":
	default:
		return fmt.Errorf("%w: frame.background 는 white, black 중 하나여야 합니다", ErrInvalidRecipe)
	}
	for _, s := range []string{f.Camera, f.Lens, f.Settings} {
		if utf8.RuneCountInString(s) > maxFrameText {
			return fmt.Errorf("%w: 프레임 글자는 %d자까지입니다", ErrInvalidRecipe, maxFrameText)
		}
	}
	return nil
}

// FrameText 는 프레임 글꼴(Go 글꼴)에 있는 글자만 남긴다: 영문·숫자·기본 기호와 라틴 확장, · × 등.
// 한글처럼 글꼴에 없는 글자는 빈 네모로 찍히므로 뺀다. 웹의 frameText 와 같은 규칙이다.
func FrameText(s string) string {
	var b strings.Builder
	spaces := 0
	for _, r := range s {
		if r == 0xA0 || r == '\t' {
			r = ' '
		}
		ok := (r >= 0x20 && r <= 0x7E) || (r >= 0xA1 && r <= 0x17F) || strings.ContainsRune("·×–—′″", r)
		if !ok {
			continue
		}
		if r == ' ' {
			// 연속 공백은 두 칸까지만 (촬영 값 사이를 넓게 띄우는 데 씀)
			if spaces++; spaces > 2 {
				continue
			}
		} else {
			spaces = 0
		}
		b.WriteRune(r)
	}
	return strings.TrimSpace(b.String())
}

// frameText 는 글자 하나의 배치. 좌표는 결과 이미지 픽셀, Y 는 글자 기준선이다.
type frameText struct {
	Text      string
	Bold      bool
	Size      float64
	X, Y      float64
	Align     string // left, center, right
	Secondary bool   // 흐린 색
}

type frameLayout struct {
	OutW, OutH     int
	PhotoX, PhotoY int
	Texts          []frameText
}

// measureFunc 는 글자 크기 size 일 때 text 의 너비다.
type measureFunc func(text string, bold bool, size float64) float64

// layoutFrame 은 w x h 사진에 프레임을 둘렀을 때의 크기와 글자 위치를 계산한다.
func layoutFrame(w, h int, f Frame, measure measureFunc) frameLayout {
	s := float64(max(w, h))
	pad := math.Round(s * 0.03)
	camera, lens, settings := FrameText(f.Camera), FrameText(f.Lens), FrameText(f.Settings)

	var l frameLayout
	l.PhotoX, l.PhotoY = int(pad), int(pad)
	fw := float64(w)
	// fit 은 너비 maxW 를 넘으면 글자를 줄인다.
	fit := func(text string, bold bool, size, maxW float64) float64 {
		if text == "" {
			return size
		}
		if tw := measure(text, bold, size); tw > maxW {
			return size * maxW / tw
		}
		return size
	}

	if f.Style == FrameSplit {
		band := math.Round(s * 0.09)
		l.OutW, l.OutH = w+2*int(pad), h+int(pad)+int(band)
		top := float64(h) + pad
		big, small := band*0.24, band*0.17
		// 왼쪽과 오른쪽 글자가 겹치지 않게, 합이 사진 너비의 90% 를 넘으면 같이 줄인다.
		left := max(measure(camera, true, big), measure(lens, false, small)*big/small)
		right := measure(settings, true, big)
		if total := left + right; total > fw*0.9 && total > 0 {
			k := fw * 0.9 / total
			big, small = big*k, small*k
		}
		x0, x1 := pad, pad+fw
		if lens != "" {
			l.add(camera, true, big, x0, top+band*0.46, "left", false)
			l.add(lens, false, small, x0, top+band*0.76, "left", true)
		} else {
			l.add(camera, true, big, x0, top+band*0.6, "left", false)
		}
		l.add(settings, true, big, x1, top+band*0.6, "right", false)
		return l
	}

	band := math.Round(s * 0.12)
	l.OutW, l.OutH = w+2*int(pad), h+int(pad)+int(band)
	top := float64(h) + pad
	line1 := camera
	if lens != "" {
		line1 = strings.TrimSpace(camera + "  ·  " + lens)
		if camera == "" {
			line1 = lens
		}
	}
	cx := float64(l.OutW) / 2
	maxW := fw * 0.92
	l.add(line1, true, fit(line1, true, band*0.2, maxW), cx, top+band*0.45, "center", false)
	l.add(settings, false, fit(settings, false, band*0.16, maxW), cx, top+band*0.74, "center", true)
	return l
}

func (l *frameLayout) add(text string, bold bool, size, x, y float64, align string, secondary bool) {
	if text == "" {
		return
	}
	l.Texts = append(l.Texts, frameText{text, bold, size, x, y, align, secondary})
}

var frameFonts = sync.OnceValues(func() ([2]*opentype.Font, error) {
	reg, err := opentype.Parse(goregular.TTF)
	if err != nil {
		return [2]*opentype.Font{}, err
	}
	med, err := opentype.Parse(gomedium.TTF)
	return [2]*opentype.Font{reg, med}, err
})

func frameFace(bold bool, size float64) (font.Face, error) {
	fonts, err := frameFonts()
	if err != nil {
		return nil, err
	}
	f := fonts[0]
	if bold {
		f = fonts[1]
	}
	return opentype.NewFace(f, &opentype.FaceOptions{Size: size, DPI: 72, Hinting: font.HintingNone})
}

// measureText 는 100px 로 잰 너비를 크기에 비례해 늘린다 (힌팅 없음이라 선형).
func measureText(text string, bold bool, size float64) float64 {
	face, err := frameFace(bold, 100)
	if err != nil {
		return 0
	}
	defer face.Close()
	return float64(font.MeasureString(face, text)) / 64 * size / 100
}

var frameColors = map[string][3]color.NRGBA{
	// 배경, 글자, 흐린 글자
	"white": {{255, 255, 255, 255}, {26, 26, 26, 255}, {128, 128, 128, 255}},
	"black": {{14, 14, 14, 255}, {242, 242, 242, 255}, {156, 156, 156, 255}},
}

// applyFrame 은 사진에 프레임을 두른 새 이미지를 만든다.
func applyFrame(photo *image.NRGBA, f Frame) (*image.NRGBA, error) {
	l := layoutFrame(photo.Rect.Dx(), photo.Rect.Dy(), f, measureText)
	colors := frameColors[f.Background]
	out := image.NewNRGBA(image.Rect(0, 0, l.OutW, l.OutH))
	draw.Draw(out, out.Rect, image.NewUniform(colors[0]), image.Point{}, draw.Src)
	draw.Draw(out, photo.Rect.Add(image.Pt(l.PhotoX, l.PhotoY)), photo, photo.Rect.Min, draw.Over)

	for _, t := range l.Texts {
		face, err := frameFace(t.Bold, t.Size)
		if err != nil {
			return nil, fmt.Errorf("frame font: %w", err)
		}
		c := colors[1]
		if t.Secondary {
			c = colors[2]
		}
		d := font.Drawer{Dst: out, Src: image.NewUniform(c), Face: face}
		x := t.X
		switch t.Align {
		case "center":
			x -= float64(d.MeasureString(t.Text)) / 64 / 2
		case "right":
			x -= float64(d.MeasureString(t.Text)) / 64
		}
		d.Dot = fixed.Point26_6{X: fixed.Int26_6(math.Round(x * 64)), Y: fixed.Int26_6(math.Round(t.Y * 64))}
		d.DrawString(t.Text)
		face.Close()
	}
	return out, nil
}
