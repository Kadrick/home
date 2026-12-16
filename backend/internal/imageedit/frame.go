package imageedit

import (
	"embed"
	"fmt"
	"image"
	"image/color"
	"image/draw"
	"math"
	"strings"
	"sync"
	"unicode/utf8"

	"golang.org/x/image/font"
	"golang.org/x/image/font/opentype"
	"golang.org/x/image/math/fixed"
)

// Frame 은 사진 둘레에 여백(테두리)을 두고 촬영 정보(EXIF)를 적는 프레임이다.
// 글자는 웹이 EXIF 에서 채워 보내고, 사용자가 고칠 수 있다.
// 배치 계산은 웹(web/src/lib/edit/frame.ts)과 같아야 미리보기와 결과가 같다.
type Frame struct {
	// Background 는 프레임 종류: "white", "black", 또는 "none"(테두리 없이 사진 위에 글자를 얹음)
	Background string `json:"background"`
	// Position 은 촬영 정보를 적을 곳: "bottom"(기본), "top", "none"(글자 없이 테두리만)
	Position string `json:"position,omitempty"`
	// Align 은 글자 정렬: "center"(기본), "left", "right", "split"(왼쪽 카메라·렌즈, 오른쪽 촬영 값)
	Align string `json:"align,omitempty"`
	// Style 은 예전 값(classic=center, split=split)이다. Align 이 비었을 때만 쓴다.
	Style    string `json:"style,omitempty"`
	Camera   string `json:"camera"`   // 예: "Sony ILCE-7M4"
	Lens     string `json:"lens"`     // 예: "FE 24-70mm F2.8 GM II" (없어도 됨)
	Settings string `json:"settings"` // 예: "35mm  f/2.8  1/250s  ISO 200"
	// Font 는 글꼴: "barlow"(기본), "go", "serif"(Crimson Text), "mono"(IBM Plex Mono). 비우면 barlow.
	Font string `json:"font,omitempty"`
	// TextScale 은 글자 크기 배율(0.5~2). 0 이면 1. 글자 띠도 글자에 맞춰 늘고 준다.
	TextScale float64 `json:"textScale,omitempty"`
	// Padding 은 테두리 두께 배율(0~3). 없으면 1(사진 긴 변의 3%). 0 이면 테두리 없이 글자 띠만.
	Padding *float64 `json:"padding,omitempty"`
}

// 프레임 글꼴. 글꼴 파일은 fonts/ 에 있고, 웹(web/src/assets/fonts)에도 같은 파일이 있다.
var frameFontFiles = map[string][2]string{
	"barlow": {"Barlow-Regular.ttf", "Barlow-Medium.ttf"},
	"go":     {"Go-Regular.ttf", "Go-Medium.ttf"},
	"serif":  {"CrimsonText-Regular.ttf", "CrimsonText-SemiBold.ttf"},
	"mono":   {"IBMPlexMono-Regular.ttf", "IBMPlexMono-Medium.ttf"},
}

const defaultFrameFont = "barlow"

func (f Frame) font() string {
	if f.Font == "" {
		return defaultFrameFont
	}
	return f.Font
}

func (f Frame) scale() float64 {
	if f.TextScale == 0 {
		return 1
	}
	return f.TextScale
}

func (f Frame) position() string {
	if f.Position == "" {
		return FramePosBottom
	}
	return f.Position
}

func (f Frame) align() string {
	if f.Align != "" {
		return f.Align
	}
	if f.Style == FrameSplit {
		return FrameAlignSplit
	}
	return FrameAlignCenter
}

func (f Frame) padding() float64 {
	if f.Padding == nil {
		return 1
	}
	return *f.Padding
}

func (f Frame) bordered() bool { return f.Background != FrameNone }

// 프레임 값
const (
	FrameClassic = "classic" // 예전 style 값
	FrameSplit   = "split"   // 예전 style 값

	FrameNone = "none" // 테두리 없음(background) 또는 글자 없음(position)

	FramePosBottom = "bottom"
	FramePosTop    = "top"

	FrameAlignCenter = "center"
	FrameAlignLeft   = "left"
	FrameAlignRight  = "right"
	FrameAlignSplit  = "split"

	maxFrameText    = 80 // 글자 수
	maxFramePadding = 3
)

func (f *Frame) validate() error {
	switch f.Background {
	case "white", "black", FrameNone:
	default:
		return fmt.Errorf("%w: frame.background 는 white, black, none 중 하나여야 합니다", ErrInvalidRecipe)
	}
	switch f.Position {
	case "", FramePosBottom, FramePosTop, FrameNone:
	default:
		return fmt.Errorf("%w: frame.position 은 bottom, top, none 중 하나여야 합니다", ErrInvalidRecipe)
	}
	switch f.Align {
	case "", FrameAlignCenter, FrameAlignLeft, FrameAlignRight, FrameAlignSplit:
	default:
		return fmt.Errorf("%w: frame.align 은 center, left, right, split 중 하나여야 합니다", ErrInvalidRecipe)
	}
	switch f.Style {
	case "", FrameClassic, FrameSplit:
	default:
		return fmt.Errorf("%w: frame.style 은 classic, split 중 하나여야 합니다", ErrInvalidRecipe)
	}
	if _, ok := frameFontFiles[f.font()]; !ok {
		return fmt.Errorf("%w: frame.font 는 barlow, go, serif, mono 중 하나여야 합니다", ErrInvalidRecipe)
	}
	if k := f.TextScale; math.IsNaN(k) || (k != 0 && (k < 0.5 || k > 2)) {
		return fmt.Errorf("%w: frame.textScale 은 0.5 ~ 2 여야 합니다", ErrInvalidRecipe)
	}
	if p := f.padding(); math.IsNaN(p) || p < 0 || p > maxFramePadding {
		return fmt.Errorf("%w: frame.padding 은 0 ~ %d 이어야 합니다", ErrInvalidRecipe, maxFramePadding)
	}
	if f.position() == FrameNone && (!f.bordered() || f.padding() == 0) {
		return fmt.Errorf("%w: 테두리도 글자도 없는 프레임입니다", ErrInvalidRecipe)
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
	// 테두리 없는 프레임은 글자가 잘 보이게 사진 가장자리를 어둡게 한다.
	// ScrimFrom(투명) 에서 ScrimTo(가장 어두움) 까지 세로로 번진다. HasScrim 이 false 면 없다.
	HasScrim           bool
	ScrimFrom, ScrimTo float64
}

// 테두리 없는 프레임의 어둡게 하는 정도(가장자리 알파)와 번지는 길이(글자 띠의 배수)
const (
	scrimAlpha  = 0.5
	scrimExtent = 1.6
)

// measureFunc 는 글자 크기 size 일 때 text 의 너비다.
type measureFunc func(text string, bold bool, size float64) float64

// layoutFrame 은 w x h 사진에 프레임을 둘렀을 때의 크기와 글자 위치를 계산한다.
// 글자 크기는 사진 긴 변에 비례하고(기본 1.6%·1.25%), 글자 띠 높이는 글자 크기에 맞춘다.
// 테두리(pad)는 긴 변의 3% x padding. 글자 띠는 position 에 따라 사진 아래나 위에 붙고,
// 테두리 없는 프레임(background none)은 띠를 사진 안쪽 가장자리에 얹는다.
func layoutFrame(w, h int, f Frame, measure measureFunc) frameLayout {
	s := float64(max(w, h))
	k := f.scale()
	base := math.Round(s * 0.03)
	pad := 0.0
	if f.bordered() {
		pad = math.Round(s * 0.03 * f.padding())
	}
	pos, align := f.position(), f.align()
	camera, lens, settings := FrameText(f.Camera), FrameText(f.Lens), FrameText(f.Settings)

	big, small, lead := s*0.016*k, s*0.0125*k, 2.6
	if align == FrameAlignSplit {
		small, lead = s*0.012*k, 2.4
	}
	band := 0.0
	if pos != FrameNone {
		band = math.Round(max(s*0.05, (big+small)*lead))
	}

	var l frameLayout
	ip, ib := int(pad), int(band)
	var top float64 // 글자 띠 위쪽 Y
	switch {
	case !f.bordered():
		l.OutW, l.OutH = w, h
		top = float64(h) - band
		if pos == FramePosTop {
			top = 0
		}
		l.HasScrim = true
		if pos == FramePosTop {
			l.ScrimFrom, l.ScrimTo = band*scrimExtent, 0
		} else {
			l.ScrimFrom, l.ScrimTo = float64(h)-band*scrimExtent, float64(h)
		}
	case pos == FramePosTop:
		l.OutW, l.OutH = w+2*ip, ib+h+ip
		l.PhotoX, l.PhotoY = ip, ib
	case pos == FrameNone:
		l.OutW, l.OutH = w+2*ip, h+2*ip
		l.PhotoX, l.PhotoY = ip, ip
	default:
		l.OutW, l.OutH = w+2*ip, h+ip+ib
		l.PhotoX, l.PhotoY = ip, ip
		top = pad + float64(h)
	}
	if pos == FrameNone {
		return l
	}

	// 글자는 테두리 안쪽 선(사진 가장자리)에 맞춘다. 테두리가 얇으면 긴 변의 3% 만큼은 띄운다.
	inset := max(pad, base)
	x0, x1 := inset, float64(l.OutW)-inset
	avail := x1 - x0
	fit := func(text string, bold bool, size, maxW float64) float64 {
		if text == "" {
			return size
		}
		if tw := measure(text, bold, size); tw > maxW {
			return size * maxW / tw
		}
		return size
	}
	// twoLines 는 크기 a, b 두 줄을 띠 가운데에 놓을 때의 기준선 두 개다.
	twoLines := func(a, b float64) (float64, float64) {
		gap := b * 0.7
		blockTop := top + (band-(a+gap+b))/2
		return blockTop + a*0.8, blockTop + a + gap + b*0.8
	}
	oneLine := func(a float64) float64 { return top + band/2 + a*0.35 }

	if align == FrameAlignSplit {
		// 왼쪽과 오른쪽 글자가 겹치지 않게, 합이 쓸 수 있는 너비의 90% 를 넘으면 같이 줄인다.
		left := max(measure(camera, true, big), measure(lens, false, small)*big/small)
		right := measure(settings, true, big)
		if total := left + right; total > avail*0.9 && total > 0 {
			r := avail * 0.9 / total
			big, small = big*r, small*r
		}
		if lens != "" && camera != "" {
			y1, y2 := twoLines(big, small)
			l.add(camera, true, big, x0, y1, "left", false)
			l.add(lens, false, small, x0, y2, "left", true)
		} else {
			l.add(camera, true, big, x0, oneLine(big), "left", false)
			l.add(lens, false, small, x0, oneLine(small), "left", true)
		}
		l.add(settings, true, big, x1, oneLine(big), "right", false)
		return l
	}

	line1 := camera
	if lens != "" {
		line1 = strings.TrimSpace(camera + "  ·  " + lens)
		if camera == "" {
			line1 = lens
		}
	}
	x := float64(l.OutW) / 2
	switch align {
	case FrameAlignLeft:
		x = x0
	case FrameAlignRight:
		x = x1
	}
	maxW := avail * 0.92
	switch {
	case line1 != "" && settings != "":
		y1, y2 := twoLines(big, small)
		l.add(line1, true, fit(line1, true, big, maxW), x, y1, align, false)
		l.add(settings, false, fit(settings, false, small, maxW), x, y2, align, true)
	case line1 != "":
		l.add(line1, true, fit(line1, true, big, maxW), x, oneLine(big), align, false)
	default:
		l.add(settings, false, fit(settings, false, small, maxW), x, oneLine(small), align, true)
	}
	return l
}

func (l *frameLayout) add(text string, bold bool, size, x, y float64, align string, secondary bool) {
	if text == "" {
		return
	}
	l.Texts = append(l.Texts, frameText{text, bold, size, x, y, align, secondary})
}

//go:embed fonts/*.ttf
var fontFS embed.FS

var (
	parsedFontsMu sync.Mutex
	parsedFonts   = map[string]*opentype.Font{}
)

func loadFont(file string) (*opentype.Font, error) {
	parsedFontsMu.Lock()
	defer parsedFontsMu.Unlock()
	if f, ok := parsedFonts[file]; ok {
		return f, nil
	}
	data, err := fontFS.ReadFile("fonts/" + file)
	if err != nil {
		return nil, err
	}
	f, err := opentype.Parse(data)
	if err != nil {
		return nil, fmt.Errorf("parse %s: %w", file, err)
	}
	parsedFonts[file] = f
	return f, nil
}

func frameFace(family string, bold bool, size float64) (font.Face, error) {
	files, ok := frameFontFiles[family]
	if !ok {
		files = frameFontFiles[defaultFrameFont]
	}
	file := files[0]
	if bold {
		file = files[1]
	}
	f, err := loadFont(file)
	if err != nil {
		return nil, err
	}
	return opentype.NewFace(f, &opentype.FaceOptions{Size: size, DPI: 72, Hinting: font.HintingNone})
}

// measurerFor 는 글꼴별로 100px 로 잰 너비를 크기에 비례해 늘린다 (힌팅 없음이라 선형).
func measurerFor(family string) measureFunc {
	return func(text string, bold bool, size float64) float64 {
		if text == "" {
			return 0
		}
		face, err := frameFace(family, bold, 100)
		if err != nil {
			return 0
		}
		defer face.Close()
		return float64(font.MeasureString(face, text)) / 64 * size / 100
	}
}

var frameColors = map[string][3]color.NRGBA{
	// 배경, 글자, 흐린 글자
	"white": {{255, 255, 255, 255}, {26, 26, 26, 255}, {128, 128, 128, 255}},
	"black": {{14, 14, 14, 255}, {242, 242, 242, 255}, {156, 156, 156, 255}},
	// 테두리 없음: 배경은 쓰지 않고, 어둡게 한 사진 위에 밝은 글자
	FrameNone: {{0, 0, 0, 0}, {255, 255, 255, 255}, {214, 214, 214, 255}},
}

// applyScrim 은 사진 가장자리를 세로 그라데이션으로 어둡게 한다(웹 canvas 의 linear gradient 와 같은 식).
func applyScrim(img *image.NRGBA, from, to float64) {
	lo, hi := int(math.Floor(min(from, to))), int(math.Ceil(max(from, to)))
	lo, hi = max(lo, img.Rect.Min.Y), min(hi, img.Rect.Max.Y)
	for y := lo; y < hi; y++ {
		t := (float64(y) + 0.5 - from) / (to - from)
		t = min(max(t, 0), 1)
		keep := 1 - scrimAlpha*t
		row := img.Pix[(y-img.Rect.Min.Y)*img.Stride:]
		for x := 0; x < img.Rect.Dx(); x++ {
			p := row[x*4 : x*4+3]
			for i := range p {
				p[i] = uint8(math.Round(float64(p[i]) * keep))
			}
		}
	}
}

// applyFrame 은 사진에 프레임을 두른 새 이미지를 만든다.
func applyFrame(photo *image.NRGBA, f Frame) (*image.NRGBA, error) {
	l := layoutFrame(photo.Rect.Dx(), photo.Rect.Dy(), f, measurerFor(f.font()))
	colors := frameColors[f.Background]
	out := image.NewNRGBA(image.Rect(0, 0, l.OutW, l.OutH))
	draw.Draw(out, out.Rect, image.NewUniform(colors[0]), image.Point{}, draw.Src)
	draw.Draw(out, photo.Rect.Add(image.Pt(l.PhotoX, l.PhotoY)), photo, photo.Rect.Min, draw.Over)
	if l.HasScrim {
		applyScrim(out, l.ScrimFrom, l.ScrimTo)
	}

	for _, t := range l.Texts {
		face, err := frameFace(f.font(), t.Bold, t.Size)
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
