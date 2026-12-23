package imageedit

import (
	"fmt"
	"image"
	"math"
	"runtime"
	"sync"
)

// Grade 는 전문 보정 값이다 (노출·톤 영역·곡선·색상별 조정·디테일). 모든 슬라이더는 -1~1 이고 0 이면 바꾸지 않는다.
//
// 기본 보정(Adjust)과 따로 둔 이유: 예전 편집본과 자동 레벨은 Adjust 의 네 값을 쓰므로 그 뜻이 바뀌면 안 된다.
// 자동 보정 학습기는 이 값도 이름 붙은 숫자로 펴서(gradevector.go) 함께 배운다.
// 적용 순서는 Grade → Adjust 다. 밝기로 날아가기 전의 원본에서 하이라이트를 되살리기 위해서다.
//
// 계산식은 웹(web/src/lib/edit/grade.ts)과 똑같아야 미리보기와 저장본이 같다.
// 두 쪽 테스트가 testdata/grade.json 의 같은 정답을 확인한다.
type Grade struct {
	// Exposure 는 노출이다. 1 이면 +2 EV (빛의 양 4배).
	Exposure   float64 `json:"exposure,omitempty"`
	Highlights float64 `json:"highlights,omitempty"`
	Shadows    float64 `json:"shadows,omitempty"`
	Whites     float64 `json:"whites,omitempty"`
	Blacks     float64 `json:"blacks,omitempty"`
	// Tint 는 + 면 자홍, - 면 초록 쪽이다.
	Tint float64 `json:"tint,omitempty"`
	// Vibrance 는 흐린 색을 더 많이, 피부색은 덜 진하게 한다.
	Vibrance float64 `json:"vibrance,omitempty"`
	// Texture 는 잔무늬(피부결), Clarity 는 넓은 부분 대비다.
	Texture float64 `json:"texture,omitempty"`
	Clarity float64 `json:"clarity,omitempty"`
	// Sharpness 는 0~1 이다.
	Sharpness float64 `json:"sharpness,omitempty"`
	// Vignette 는 - 면 가장자리를 어둡게, + 면 밝게 한다. 자른 사진 기준이다.
	Vignette float64 `json:"vignette,omitempty"`
	// Curves 는 톤 곡선이다.
	Curves *Curves `json:"curves,omitempty"`
	// Mixer 는 색상별 조정이다. 키는 MixerColors 의 이름이다.
	Mixer map[string]MixerShift `json:"mixer,omitempty"`
}

// Curves 는 톤 곡선의 점들이다. RGB 를 먼저, 그다음 채널별 곡선을 적용한다. 비어 있으면 그대로다.
type Curves struct {
	RGB []CurvePoint `json:"rgb,omitempty"`
	R   []CurvePoint `json:"r,omitempty"`
	G   []CurvePoint `json:"g,omitempty"`
	B   []CurvePoint `json:"b,omitempty"`
}

// CurvePoint 는 곡선이 지나는 점(입력 X → 출력 Y, 0~1)이다.
type CurvePoint struct {
	X float64 `json:"x"`
	Y float64 `json:"y"`
}

// MixerShift 는 한 색상 범위의 색상·채도·밝기 이동이다 (-1~1).
type MixerShift struct {
	Hue        float64 `json:"hue,omitempty"`
	Saturation float64 `json:"saturation,omitempty"`
	Luminance  float64 `json:"luminance,omitempty"`
}

// MixerColors 는 색상별 조정의 색 이름과 중심 색상 각도다. 각도가 커지는 순서다.
var MixerColors = []struct {
	Name string
	Hue  float64
}{
	{"red", 0}, {"orange", 30}, {"yellow", 60}, {"green", 120},
	{"aqua", 180}, {"blue", 240}, {"purple", 280}, {"magenta", 320},
}

const (
	maxCurvePoints = 16
	curveSteps     = 4096

	lumaR, lumaG, lumaB = 0.2126, 0.7152, 0.0722

	exposureStops = 2.0
	mixerHueDeg   = 20.0
	highlightKnee = 0.5

	// 디테일을 볼 반경(가우시안 시그마). 긴 변에 대한 비율이라 미리보기와 원본 크기에서 같은 모양이 된다.
	claritySigma = 0.02
	textureSigma = 0.003
	sharpenSigma = 0.0005
	// 넓은 흐림은 이 크기로 줄여서 계산한다 (큰 사진에서도 메모리를 적게 쓴다).
	clarityPlane = 512
	texturePlane = 2048
)

// IsZero 는 아무것도 바꾸지 않는 값인지 알려준다. nil 도 된다.
func (g *Grade) IsZero() bool {
	if g == nil {
		return true
	}
	for _, v := range g.sliders() {
		if v != 0 {
			return false
		}
	}
	for _, m := range g.Mixer {
		if m != (MixerShift{}) {
			return false
		}
	}
	return !g.hasCurves()
}

func (g *Grade) hasCurves() bool {
	c := g.Curves
	return c != nil && !(isIdentity(c.RGB) && isIdentity(c.R) && isIdentity(c.G) && isIdentity(c.B))
}

func isIdentity(p []CurvePoint) bool {
	if len(p) == 0 {
		return true
	}
	if p[0].X != 0 || p[len(p)-1].X != 1 {
		return false
	}
	for _, q := range p {
		if q.X != q.Y {
			return false
		}
	}
	return true
}

func (g *Grade) sliders() map[string]float64 {
	return map[string]float64{
		"exposure": g.Exposure, "highlights": g.Highlights, "shadows": g.Shadows,
		"whites": g.Whites, "blacks": g.Blacks, "tint": g.Tint, "vibrance": g.Vibrance,
		"texture": g.Texture, "clarity": g.Clarity, "sharpness": g.Sharpness, "vignette": g.Vignette,
	}
}

func (g *Grade) validate() error {
	bad := func(format string, args ...any) error {
		return fmt.Errorf("%w: %s", ErrInvalidRecipe, fmt.Sprintf(format, args...))
	}
	inRange := func(v, lo, hi float64) bool { return v >= lo && v <= hi } // NaN 이면 false
	for name, v := range g.sliders() {
		if !inRange(v, -1, 1) {
			return bad("grade.%s 는 -1 ~ 1 이어야 합니다", name)
		}
	}
	if g.Sharpness < 0 {
		return bad("grade.sharpness 는 0 ~ 1 이어야 합니다")
	}
	for name, m := range g.Mixer {
		known := false
		for _, c := range MixerColors {
			known = known || c.Name == name
		}
		if !known {
			return bad("grade.mixer 에 모르는 색 %q 이 있습니다", name)
		}
		if !inRange(m.Hue, -1, 1) || !inRange(m.Saturation, -1, 1) || !inRange(m.Luminance, -1, 1) {
			return bad("grade.mixer.%s 는 -1 ~ 1 이어야 합니다", name)
		}
	}
	if c := g.Curves; c != nil {
		for name, pts := range map[string][]CurvePoint{"rgb": c.RGB, "r": c.R, "g": c.G, "b": c.B} {
			if len(pts) == 0 {
				continue
			}
			if len(pts) < 2 || len(pts) > maxCurvePoints {
				return bad("grade.curves.%s 의 점은 2 ~ %d 개여야 합니다", name, maxCurvePoints)
			}
			for i, p := range pts {
				if !inRange(p.X, 0, 1) || !inRange(p.Y, 0, 1) {
					return bad("grade.curves.%s 의 점은 0 ~ 1 이어야 합니다", name)
				}
				if i > 0 && p.X <= pts[i-1].X {
					return bad("grade.curves.%s 의 점은 x 가 커지는 순서여야 합니다", name)
				}
			}
		}
	}
	return nil
}

// grader 는 Grade 를 픽셀마다 빠르게 적용할 수 있게 미리 계산한 표다.
type grader struct {
	base   [3][256]float64 // 노출·틴트·흰색·검은색까지. 1 을 넘을 수 있다(하이라이트로 되살릴 몫).
	tone   bool
	hi, sh float64 // 하이라이트·그림자 세기
	knee   float64 // 하이라이트를 내릴 때 1 을 넘는 값을 눌러 담는 정도
	curves *[3][]float64
	mix    bool
	hue    [361]float64 // 색상 각도별 이동(도)
	sat    [361]float64 // 채도 배율
	lum    [361]float64 // 밝기 이동
	vib    [361]float64 // 생동감이 걸리는 정도 (피부는 절반)
	vibr   float64
}

func newGrader(g *Grade) *grader {
	p := &grader{vibr: g.Vibrance}

	// 틴트는 회색의 밝기가 그대로이게 나눠 준다.
	rb, gr := 1+0.1*g.Tint, 1-0.2*g.Tint
	norm := (lumaR+lumaB)*rb + lumaG*gr
	ev := math.Pow(2, exposureStops*g.Exposure)
	lo, hi := -0.1*g.Blacks, 1-0.15*g.Whites
	for c, gain := range [3]float64{rb / norm, gr / norm, rb / norm} {
		for v := range 256 {
			x := float64(v) / 255
			if k := gain * ev; k != 1 {
				x = encodeSRGB(decodeSRGB(x) * k)
			}
			p.base[c][v] = max(0, (x-lo)/(hi-lo))
		}
	}

	if g.Highlights != 0 || g.Shadows != 0 {
		p.tone = true
		p.hi = 2 * g.Highlights
		if g.Highlights > 0 {
			p.hi = 0.9 * g.Highlights
		}
		p.sh = 2 * g.Shadows
		if g.Shadows < 0 {
			p.sh = 0.9 * g.Shadows
		}
		white := lumaR*p.base[0][255] + lumaG*p.base[1][255] + lumaB*p.base[2][255]
		if g.Highlights < 0 && white > 1 {
			p.knee = -g.Highlights * (1/(1-highlightKnee) - 1/(white-highlightKnee))
		}
	}

	if g.hasCurves() {
		master := curveTable(g.Curves.RGB)
		var t [3][]float64
		for c, pts := range [3][]CurvePoint{g.Curves.R, g.Curves.G, g.Curves.B} {
			ch := curveTable(pts)
			t[c] = make([]float64, curveSteps+1)
			for i := range t[c] {
				t[c][i] = lookup(ch, master[i])
			}
		}
		p.curves = &t
	}

	for _, m := range g.Mixer {
		p.mix = p.mix || m != (MixerShift{})
	}
	p.mix = p.mix || g.Vibrance != 0
	if p.mix {
		for d := range 361 {
			i, j, t := mixerWeights(float64(d % 360))
			a, b := g.Mixer[MixerColors[i].Name], g.Mixer[MixerColors[j].Name]
			p.hue[d] = mixerHueDeg * (a.Hue*(1-t) + b.Hue*t)
			p.sat[d] = 1 + a.Saturation*(1-t) + b.Saturation*t
			p.lum[d] = a.Luminance*(1-t) + b.Luminance*t
			skin := 0.0
			if MixerColors[i].Name == "orange" {
				skin = 1 - t
			} else if MixerColors[j].Name == "orange" {
				skin = t
			}
			p.vib[d] = 1 - 0.5*skin
		}
	}
	return p
}

// mixerWeights 는 색상 각도가 걸친 두 색(i, j)과 j 쪽 비중을 돌려준다. 두 비중의 합은 늘 1 이다.
func mixerWeights(h float64) (i, j int, t float64) {
	n := len(MixerColors)
	for i = n - 1; i > 0 && MixerColors[i].Hue > h; i-- {
	}
	j = (i + 1) % n
	end := MixerColors[j].Hue
	if j == 0 {
		end = 360
	}
	t = (h - MixerColors[i].Hue) / (end - MixerColors[i].Hue)
	return i, j, smooth(t)
}

func smooth(t float64) float64 {
	t = min(1, max(0, t))
	return t * t * (3 - 2*t)
}

func decodeSRGB(v float64) float64 {
	if v <= 0.04045 {
		return v / 12.92
	}
	return math.Pow((v+0.055)/1.055, 2.4)
}

func encodeSRGB(v float64) float64 {
	if v <= 0.0031308 {
		return v * 12.92
	}
	return 1.055*math.Pow(v, 1/2.4) - 0.055
}

// curveTable 은 점들을 지나는 단조 3차 곡선(Fritsch–Carlson)을 표로 만든다.
// 점 사이에서 위아래로 출렁이지 않아서 색이 뒤집히지 않는다. 양 끝 바깥은 평평하다.
func curveTable(pts []CurvePoint) []float64 {
	out := make([]float64, curveSteps+1)
	if len(pts) < 2 {
		for i := range out {
			out[i] = float64(i) / curveSteps
		}
		return out
	}
	n := len(pts)
	d := make([]float64, n-1)
	for i := range d {
		d[i] = (pts[i+1].Y - pts[i].Y) / (pts[i+1].X - pts[i].X)
	}
	m := make([]float64, n)
	m[0], m[n-1] = d[0], d[n-2]
	for i := 1; i < n-1; i++ {
		if d[i-1]*d[i] > 0 {
			m[i] = (d[i-1] + d[i]) / 2
		}
	}
	for i := range d {
		if d[i] == 0 {
			m[i], m[i+1] = 0, 0
			continue
		}
		a, b := m[i]/d[i], m[i+1]/d[i]
		if s := a*a + b*b; s > 9 {
			k := 3 / math.Sqrt(s)
			m[i], m[i+1] = k*a*d[i], k*b*d[i]
		}
	}
	seg := 0
	for i := range out {
		x := float64(i) / curveSteps
		switch {
		case x <= pts[0].X:
			out[i] = pts[0].Y
		case x >= pts[n-1].X:
			out[i] = pts[n-1].Y
		default:
			for x > pts[seg+1].X {
				seg++
			}
			h := pts[seg+1].X - pts[seg].X
			t := (x - pts[seg].X) / h
			t2, t3 := t*t, t*t*t
			v := (2*t3-3*t2+1)*pts[seg].Y + (t3-2*t2+t)*h*m[seg] +
				(3*t2-2*t3)*pts[seg+1].Y + (t3-t2)*h*m[seg+1]
			out[i] = min(1, max(0, v))
		}
	}
	return out
}

// lookup 은 표에서 x(0~1) 값을 직선으로 이어 읽는다.
func lookup(t []float64, x float64) float64 {
	p := x * float64(len(t)-1)
	i := int(p)
	if i >= len(t)-1 {
		return t[len(t)-1]
	}
	return t[i] + (t[i+1]-t[i])*(p-float64(i))
}

func clamp01(v float64) float64 { return min(1, max(0, v)) }

// point 는 한 픽셀에 디테일을 뺀 모든 보정을 적용한다. 결과는 0~1 이다.
func (p *grader) point(r8, g8, b8 uint8) (r, g, b float64) {
	r, g, b = p.base[0][r8], p.base[1][g8], p.base[2][b8]

	if p.tone {
		if l := lumaR*r + lumaG*g + lumaB*b; l > 1e-5 {
			// 색조가 틀어지지 않게 밝기의 비율만큼 세 채널을 같이 곱한다.
			k := p.toneMap(l) / l
			r, g, b = r*k, g*k, b*k
		}
	}
	r, g, b = clamp01(r), clamp01(g), clamp01(b)

	if p.curves != nil {
		r, g, b = lookup(p.curves[0], r), lookup(p.curves[1], g), lookup(p.curves[2], b)
	}
	if p.mix {
		r, g, b = p.mixColor(r, g, b)
	}
	return r, g, b
}

// toneMap 은 하이라이트·그림자를 옮긴 밝기다. 0 과 1 은 제자리이고 늘 밝은 순서를 지킨다.
func (p *grader) toneMap(l float64) float64 {
	if p.knee > 0 && l > highlightKnee {
		l = highlightKnee + (l-highlightKnee)/(1+p.knee*(l-highlightKnee))
	}
	if l >= 1 {
		return l
	}
	u := 1 - l
	return l + p.sh*l*u*u*u + p.hi*l*l*l*u
}

func (p *grader) mixColor(r, g, b float64) (float64, float64, float64) {
	mx, mn := max(r, g, b), min(r, g, b)
	c := mx - mn
	if c < 1e-6 {
		return r, g, b
	}
	var h float64
	switch mx {
	case r:
		h = (g - b) / c
		if h < 0 {
			h += 6
		}
	case g:
		h = (b-r)/c + 2
	default:
		h = (r-g)/c + 4
	}
	h *= 60
	l := lumaR*r + lumaG*g + lumaB*b

	if shift := lookupDeg(&p.hue, h); shift != 0 {
		r, g, b = fromHue(h+shift, mn, c)
		// 색상만 바꾸고 밝기는 그대로 둔다.
		d := l - (lumaR*r + lumaG*g + lumaB*b)
		r, g, b = r+d, g+d, b+d
	}
	s := lookupDeg(&p.sat, h)
	if p.vibr != 0 {
		pale := 1 - c/mx
		if p.vibr > 0 {
			s *= 1 + p.vibr*pale*lookupDeg(&p.vib, h)
		} else {
			s *= 1 + p.vibr*(0.4+0.6*pale)
		}
	}
	// 거의 회색인 픽셀은 색상이 잡음이라 밝기를 건드리지 않는다.
	d := l + lookupDeg(&p.lum, h)*smooth(c/0.1)*l*(1-l)
	return clamp01(d + (r-l)*s), clamp01(d + (g-l)*s), clamp01(d + (b-l)*s)
}

func lookupDeg(t *[361]float64, h float64) float64 {
	i := min(359, int(h))
	return t[i] + (t[i+1]-t[i])*(h-float64(i))
}

// fromHue 는 색상 각도와 가장 어두운 채널 값, 채널 사이 차이로 RGB 를 만든다.
func fromHue(h, mn, c float64) (r, g, b float64) {
	if h < 0 {
		h += 360
	} else if h >= 360 {
		h -= 360
	}
	h /= 60
	x := mn + c*(1-math.Abs(math.Mod(h, 2)-1))
	hi := mn + c
	switch int(h) {
	case 0:
		return hi, x, mn
	case 1:
		return x, hi, mn
	case 2:
		return mn, hi, x
	case 3:
		return mn, x, hi
	case 4:
		return x, mn, hi
	default:
		return hi, mn, x
	}
}

// applyGrade 는 전문 보정(과 이어서 기본 색 행렬)을 제자리에서 적용한다.
// 둘을 한 번에 계산해서 중간에 8비트로 줄이며 생기는 계단을 막는다.
func applyGrade(img *image.NRGBA, g *Grade, cm ColorMatrix) {
	p := newGrader(g)
	w, h := img.Rect.Dx(), img.Rect.Dy()
	long := float64(max(w, h))

	var clarity, texture *plane
	if g.Clarity != 0 {
		clarity = blurredLuma(img, clarityPlane, claritySigma)
	}
	if g.Texture != 0 {
		texture = blurredLuma(img, texturePlane, textureSigma)
	}
	var luma []uint16
	var kernel []float64
	if g.Sharpness > 0 {
		luma = lumaPlane(img)
		kernel = gaussKernel(sharpenSigma * long)
	}
	halfW, halfH := float64(w)/2, float64(h)/2
	corner := halfW*halfW + halfH*halfH

	parallelRows(h, func(y0, y1 int) {
		var soft []float64
		if luma != nil {
			soft = blurRows(luma, w, h, y0, y1, kernel)
		}
		for y := y0; y < y1; y++ {
			row := img.Pix[y*img.Stride : y*img.Stride+w*4]
			for x := range w {
				px := row[x*4 : x*4+4 : x*4+4]
				r, gg, b := p.point(px[0], px[1], px[2])

				if clarity != nil || texture != nil || soft != nil {
					l0 := lumaOf(px)
					d := 0.0
					if clarity != nil {
						// 아주 어둡거나 밝은 곳과 큰 경계(후광)에는 덜 건다.
						l := lumaR*r + lumaG*gg + lumaB*b
						v := l0 - clarity.at(x, y, w, h)
						d += 1.2 * g.Clarity * v / (1 + 4*math.Abs(v)) * 4 * l * (1 - l)
					}
					if texture != nil {
						// 피부결 같은 작은 차이만 다루고 눈·머리카락 같은 뚜렷한 경계는 지킨다.
						v := l0 - texture.at(x, y, w, h)
						d += g.Texture * v / (1 + 400*v*v)
					}
					if soft != nil {
						v := l0 - soft[(y-y0)*w+x]
						d += 1.8 * g.Sharpness * v / (1 + 4*math.Abs(v))
					}
					r, gg, b = clamp01(r+d), clamp01(gg+d), clamp01(b+d)
				}
				if g.Vignette != 0 {
					dx, dy := float64(x)+0.5-halfW, float64(y)+0.5-halfH
					k := 1 + 0.7*g.Vignette*smooth((math.Sqrt((dx*dx+dy*dy)/corner)-0.25)/0.75)
					r, gg, b = clamp01(r*k), clamp01(gg*k), clamp01(b*k)
				}
				for i := range 3 {
					px[i] = to8(255 * (cm.Offset[i] + cm.M[i][0]*r + cm.M[i][1]*gg + cm.M[i][2]*b))
				}
			}
		}
	})
}

func lumaOf(px []uint8) float64 {
	return (lumaR*float64(px[0]) + lumaG*float64(px[1]) + lumaB*float64(px[2])) / 255
}

// parallelRows 는 줄을 작은 묶음으로 나눠 여러 코어에서 처리한다.
func parallelRows(h int, fn func(y0, y1 int)) {
	const band = 64
	next := make(chan int)
	var wg sync.WaitGroup
	for range min(runtime.GOMAXPROCS(0), (h+band-1)/band) {
		wg.Go(func() {
			for y := range next {
				fn(y, min(h, y+band))
			}
		})
	}
	for y := 0; y < h; y += band {
		next <- y
	}
	close(next)
	wg.Wait()
}

// plane 은 줄여서 흐린 밝기 그림이다.
type plane struct {
	w, h int
	v    []float32
}

// at 은 w x h 사진의 픽셀 (x, y) 자리 값을 이웃 네 점에서 이어 읽는다.
func (p *plane) at(x, y, w, h int) float64 {
	fx := max(0, (float64(x)+0.5)*float64(p.w)/float64(w)-0.5)
	fy := max(0, (float64(y)+0.5)*float64(p.h)/float64(h)-0.5)
	x0, y0 := int(fx), int(fy)
	x1, y1 := min(p.w-1, x0+1), min(p.h-1, y0+1)
	tx, ty := fx-float64(x0), fy-float64(y0)
	a := float64(p.v[y0*p.w+x0])*(1-tx) + float64(p.v[y0*p.w+x1])*tx
	b := float64(p.v[y1*p.w+x0])*(1-tx) + float64(p.v[y1*p.w+x1])*tx
	return a*(1-ty) + b*ty
}

// blurredLuma 는 긴 변을 limit 이하로 줄인 밝기 그림을 만들고 긴 변 x sigma 만큼 흐린다.
func blurredLuma(img *image.NRGBA, limit int, sigma float64) *plane {
	w, h := img.Rect.Dx(), img.Rect.Dy()
	scale := min(1, float64(limit)/float64(max(w, h)))
	p := &plane{w: max(1, int(math.Round(float64(w)*scale))), h: max(1, int(math.Round(float64(h)*scale)))}
	sum := make([]float64, p.w*p.h)
	count := make([]float64, p.w*p.h)
	for y := range h {
		row := img.Pix[y*img.Stride : y*img.Stride+w*4]
		oy := y * p.h / h * p.w
		for x := range w {
			i := oy + x*p.w/w
			sum[i] += lumaOf(row[x*4 : x*4+4])
			count[i]++
		}
	}
	p.v = make([]float32, len(sum))
	for i := range sum {
		p.v[i] = float32(sum[i] / count[i])
	}
	boxBlur(p, sigma*float64(max(p.w, p.h)))
	return p
}

// boxBlur 는 상자 흐림을 세 번 걸어 가우시안 흐림을 흉내 낸다. 시그마가 커도 걸리는 시간이 같다.
func boxBlur(p *plane, sigma float64) {
	width := math.Sqrt(4*sigma*sigma + 1)
	r := (width - 1) / 2
	ri := int(r)
	frac := r - float64(ri)
	tmp := make([]float64, max(p.w, p.h))
	line := func(start, step, n int) {
		at := func(i int) float64 { return float64(p.v[start+min(n-1, max(0, i))*step]) }
		sum := 0.0
		for i := -ri; i <= ri; i++ {
			sum += at(i)
		}
		for i := range n {
			tmp[i] = (sum + frac*(at(i-ri-1)+at(i+ri+1))) / width
			sum += at(i+ri+1) - at(i-ri)
		}
		for i := range n {
			p.v[start+i*step] = float32(tmp[i])
		}
	}
	for range 3 {
		for y := range p.h {
			line(y*p.w, 1, p.w)
		}
		for x := range p.w {
			line(x, p.w, p.h)
		}
	}
}

func lumaPlane(img *image.NRGBA) []uint16 {
	w, h := img.Rect.Dx(), img.Rect.Dy()
	out := make([]uint16, w*h)
	for y := range h {
		row := img.Pix[y*img.Stride : y*img.Stride+w*4]
		for x := range w {
			out[y*w+x] = uint16(lumaOf(row[x*4:x*4+4])*65535 + 0.5)
		}
	}
	return out
}

func gaussKernel(sigma float64) []float64 {
	r := max(1, int(math.Ceil(3*sigma)))
	k := make([]float64, 2*r+1)
	sum := 0.0
	for i := range k {
		d := float64(i - r)
		k[i] = math.Exp(-d * d / (2 * sigma * sigma))
		sum += k[i]
	}
	for i := range k {
		k[i] /= sum
	}
	return k
}

// blurRows 는 y0~y1 줄만 가우시안으로 흐린 밝기(0~1)를 돌려준다.
func blurRows(luma []uint16, w, h, y0, y1 int, k []float64) []float64 {
	r := len(k) / 2
	top, bottom := max(0, y0-r), min(h, y1+r)
	side := make([]float64, (bottom-top)*w)
	for y := top; y < bottom; y++ {
		src, dst := luma[y*w:(y+1)*w], side[(y-top)*w:(y-top+1)*w]
		for x := range w {
			v := 0.0
			for i, c := range k {
				v += c * float64(src[min(w-1, max(0, x+i-r))])
			}
			dst[x] = v / 65535
		}
	}
	out := make([]float64, (y1-y0)*w)
	for y := y0; y < y1; y++ {
		dst := out[(y-y0)*w : (y-y0+1)*w]
		for i, c := range k {
			src := side[(min(h-1, max(0, y+i-r))-top)*w:]
			for x := range dst {
				dst[x] += c * src[x]
			}
		}
	}
	return out
}
