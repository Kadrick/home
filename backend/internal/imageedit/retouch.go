package imageedit

import (
	"fmt"
	"image"
	"math"
)

// RetouchStroke 는 리터치 브러시로 한 번 그은 획이다. 획은 목록 순서대로 적용한다.
//
// 좌표는 EXIF 방향만 바로 세운 원본 기준의 비율(0~1)이다. 회전·반전·자르기보다 먼저 적용하므로
// 나중에 사진을 돌리거나 잘라도 획이 어긋나지 않는다.
//
// 계산식은 웹(web/src/lib/edit/retouch.ts)과 똑같아야 미리보기와 저장본이 같다.
// 두 쪽 테스트가 testdata/retouch.json 의 같은 정답을 확인한다.
type RetouchStroke struct {
	// Tool 은 heal(잡티 지우기), clone(복제 도장), smooth(피부 부드럽게) 중 하나다.
	Tool string `json:"tool"`
	// Points 는 획이 지나는 점 [x, y] 이다. 한 점이면 동그란 한 번 찍기다.
	Points [][2]float64 `json:"points"`
	// Radius 는 브러시 반지름을 사진의 긴 변으로 나눈 값이다.
	Radius float64 `json:"radius"`
	// Strength 는 섞는 정도(0 초과 1 이하)다.
	Strength float64 `json:"strength"`
	// Offset 은 heal·clone 이 픽셀을 가져올 자리다 (칠한 자리에서 얼마나 떨어졌는지, 가로·세로 비율).
	Offset *[2]float64 `json:"offset,omitempty"`
}

// 리터치 도구
const (
	ToolHeal   = "heal"
	ToolClone  = "clone"
	ToolSmooth = "smooth"
)

const (
	maxRetouchStrokes = 1000
	maxStrokePoints   = 500
	maxRetouchPoints  = 20000
	maxBrushRadius    = 0.15

	// 브러시 가운데에서 이 비율까지는 완전히 칠하고, 바깥은 부드럽게 옅어진다.
	healCore   = 0.7
	cloneCore  = 0.5
	smoothCore = 0.3

	// heal: 색을 맞출 때 보는 테두리(브러시 반지름 배수), 한 자리에서 평균 낼 크기, 보정 값을 계산할 격자 간격.
	healRing  = 1.15
	healPatch = 0.12
	healCell  = 1.0 / 6

	// smooth: 반지름 대비 결(모공·솜털)을 남길 크기와 얼룩을 고를 크기.
	smoothFine = 0.03
	smoothWide = 0.5
	// 이보다 큰 밝기 변화(분산)는 눈·입술·머리카락 같은 경계로 보고 지킨다.
	smoothEdge = 0.004
)

func validateRetouch(strokes []RetouchStroke) error {
	bad := func(i int, format string, args ...any) error {
		return fmt.Errorf("%w: retouch[%d] %s", ErrInvalidRecipe, i, fmt.Sprintf(format, args...))
	}
	if len(strokes) > maxRetouchStrokes {
		return fmt.Errorf("%w: retouch 는 %d개까지입니다", ErrInvalidRecipe, maxRetouchStrokes)
	}
	total := 0
	for i, s := range strokes {
		switch s.Tool {
		case ToolHeal, ToolClone:
			if s.Offset == nil {
				return bad(i, "offset 이 필요합니다")
			}
			for _, v := range s.Offset {
				if !(v >= -1 && v <= 1) {
					return bad(i, "offset 은 -1 ~ 1 이어야 합니다")
				}
			}
		case ToolSmooth:
		default:
			return bad(i, "tool 은 heal, clone, smooth 중 하나여야 합니다")
		}
		if !(s.Radius > 0 && s.Radius <= maxBrushRadius) {
			return bad(i, "radius 는 0 보다 크고 %v 이하여야 합니다", maxBrushRadius)
		}
		if !(s.Strength > 0 && s.Strength <= 1) {
			return bad(i, "strength 는 0 보다 크고 1 이하여야 합니다")
		}
		if len(s.Points) == 0 || len(s.Points) > maxStrokePoints {
			return bad(i, "points 는 1 ~ %d개여야 합니다", maxStrokePoints)
		}
		for _, p := range s.Points {
			if !(p[0] >= 0 && p[0] <= 1 && p[1] >= 0 && p[1] <= 1) {
				return bad(i, "points 는 0 ~ 1 이어야 합니다")
			}
		}
		if total += len(s.Points); total > maxRetouchPoints {
			return bad(i, "획이 너무 많습니다")
		}
	}
	return nil
}

// applyRetouch 는 획을 순서대로 제자리에서 적용한다. img 는 방향을 바로 세운 원본이다.
func applyRetouch(img *image.NRGBA, strokes []RetouchStroke) {
	w, h := img.Rect.Dx(), img.Rect.Dy()
	for _, s := range strokes {
		b := newBrush(s, w, h)
		if b.w <= 0 || b.h <= 0 {
			continue
		}
		if s.Tool == ToolSmooth {
			smoothStroke(img, b, s.Strength)
			continue
		}
		ox := int(math.Floor(s.Offset[0]*float64(w) + 0.5))
		oy := int(math.Floor(s.Offset[1]*float64(h) + 0.5))
		copyStroke(img, b, ox, oy, s.Strength, s.Tool == ToolHeal)
	}
}

// brush 는 획이 닿는 사각형(x0, y0, w, h)과 그 안 픽셀마다 획 중심선까지의 거리다.
type brush struct {
	r            float64
	pts          [][2]float64 // 픽셀 좌표
	x0, y0, w, h int
	dist         []float32 // 반지름보다 멀면 r 이상
}

func newBrush(s RetouchStroke, w, h int) *brush {
	// 아주 작은 사진에서도 가운데 픽셀은 칠해지게 한다.
	b := &brush{r: max(0.75, s.Radius*float64(max(w, h)))}
	minX, minY, maxX, maxY := math.Inf(1), math.Inf(1), math.Inf(-1), math.Inf(-1)
	for _, p := range s.Points {
		x, y := p[0]*float64(w), p[1]*float64(h)
		b.pts = append(b.pts, [2]float64{x, y})
		minX, maxX = min(minX, x), max(maxX, x)
		minY, maxY = min(minY, y), max(maxY, y)
	}
	b.x0, b.y0 = max(0, int(math.Floor(minX-b.r))), max(0, int(math.Floor(minY-b.r)))
	b.w = min(w, int(math.Ceil(maxX+b.r))) - b.x0
	b.h = min(h, int(math.Ceil(maxY+b.r))) - b.y0
	if b.w <= 0 || b.h <= 0 {
		return b
	}
	b.dist = make([]float32, b.w*b.h)
	for i := range b.dist {
		b.dist[i] = float32(b.r)
	}
	for i := range b.segments() {
		p, q := b.segment(i)
		xa := max(b.x0, int(math.Floor(min(p[0], q[0])-b.r)))
		xb := min(b.x0+b.w, int(math.Ceil(max(p[0], q[0])+b.r)))
		ya := max(b.y0, int(math.Floor(min(p[1], q[1])-b.r)))
		yb := min(b.y0+b.h, int(math.Ceil(max(p[1], q[1])+b.r)))
		for y := ya; y < yb; y++ {
			row := b.dist[(y-b.y0)*b.w:]
			for x := xa; x < xb; x++ {
				if d := float32(segmentDistance(float64(x)+0.5, float64(y)+0.5, p, q)); d < row[x-b.x0] {
					row[x-b.x0] = d
				}
			}
		}
	}
	return b
}

func (b *brush) segments() int { return max(1, len(b.pts)-1) }

func (b *brush) segment(i int) (p, q [2]float64) {
	return b.pts[i], b.pts[min(i+1, len(b.pts)-1)]
}

func segmentDistance(x, y float64, p, q [2]float64) float64 {
	dx, dy := q[0]-p[0], q[1]-p[1]
	t := 0.0
	if l := dx*dx + dy*dy; l > 0 {
		t = clamp01(((x-p[0])*dx + (y-p[1])*dy) / l)
	}
	ex, ey := x-p[0]-t*dx, y-p[1]-t*dy
	return math.Sqrt(ex*ex + ey*ey)
}

// distance 는 한 점에서 획 중심선까지의 거리다.
func (b *brush) distance(x, y float64) float64 {
	d := math.Inf(1)
	for i := range b.segments() {
		p, q := b.segment(i)
		d = min(d, segmentDistance(x, y, p, q))
	}
	return d
}

// alpha 는 중심선에서 d 만큼 떨어진 픽셀을 칠하는 정도(0~1)다.
func (b *brush) alpha(d float32, core float64) float64 {
	return 1 - smooth((float64(d)/b.r-core)/(1-core))
}

// walk 은 획을 따라 반지름 절반 간격으로 놓은 점들이다.
func (b *brush) walk() [][2]float64 {
	out := [][2]float64{b.pts[0]}
	for i := range len(b.pts) - 1 {
		p, q := b.segment(i)
		n := int(math.Ceil(math.Hypot(q[0]-p[0], q[1]-p[1]) / (b.r / 2)))
		for k := 1; k <= n; k++ {
			t := float64(k) / float64(n)
			out = append(out, [2]float64{p[0] + (q[0]-p[0])*t, p[1] + (q[1]-p[1])*t})
		}
	}
	return out
}

// copyStroke 는 (ox, oy) 만큼 떨어진 곳의 픽셀을 옮겨 칠한다.
// heal 이면 가져온 결에 칠할 자리 둘레의 색을 입혀서 경계가 보이지 않게 한다.
func copyStroke(img *image.NRGBA, b *brush, ox, oy int, strength float64, heal bool) {
	w, h := img.Rect.Dx(), img.Rect.Dy()
	core := cloneCore
	var tone *healTone
	if heal {
		core = healCore
		tone = newHealTone(img, b, ox, oy)
	}
	// 가져올 자리와 칠할 자리가 겹쳐도 칠하기 전의 픽셀을 읽도록 먼저 옮겨 둔다.
	src := make([]uint8, b.w*b.h*4)
	for y := range b.h {
		sy := clampInt(b.y0+y+oy, 0, h-1)
		for x := range b.w {
			sx := clampInt(b.x0+x+ox, 0, w-1)
			copy(src[(y*b.w+x)*4:(y*b.w+x)*4+4], img.Pix[sy*img.Stride+sx*4:])
		}
	}
	for y := range b.h {
		for x := range b.w {
			i := y*b.w + x
			a := b.alpha(b.dist[i], core) * strength
			if a <= 0 {
				continue
			}
			var add [3]float64
			if tone != nil {
				add = tone.at(float64(b.x0+x)+0.5, float64(b.y0+y)+0.5)
			}
			px := img.Pix[(b.y0+y)*img.Stride+(b.x0+x)*4:]
			for c := range 3 {
				v := min(255, max(0, float64(src[i*4+c])+add[c]))
				px[c] = to8(float64(px[c]) + (v-float64(px[c]))*a)
			}
		}
	}
}

// healTone 은 가져온 픽셀에 더할 색이다. 획 테두리에서 (칠할 곳 - 가져온 곳) 색 차이를 재고,
// 안쪽은 거리 제곱에 반비례하게 섞는다. 동그란 획에서는 라플라스 방정식의 해(포아송 복제)와 같다.
type healTone struct {
	cell   float64
	x0, y0 float64
	gw, gh int
	nodes  []([3]float64)
	done   []bool
	ring   [][2]float64
	diff   [][3]float64
	soft   float64
}

func newHealTone(img *image.NRGBA, b *brush, ox, oy int) *healTone {
	w, h := img.Rect.Dx(), img.Rect.Dy()
	t := &healTone{cell: b.r * healCell, x0: float64(b.x0), y0: float64(b.y0), soft: b.r * b.r * 0.0025}
	t.gw = int(math.Ceil(float64(b.w)/t.cell)) + 1
	t.gh = int(math.Ceil(float64(b.h)/t.cell)) + 1
	t.nodes = make([][3]float64, t.gw*t.gh)
	t.done = make([]bool, t.gw*t.gh)
	half := int(math.Floor(b.r*healPatch + 0.5))
	ringR := b.r * healRing
	for _, p := range b.walk() {
		for k := range 16 {
			sin, cos := math.Sincos(float64(k) * math.Pi / 8)
			x, y := p[0]+cos*ringR, p[1]+sin*ringR
			if x < 0 || y < 0 || x >= float64(w) || y >= float64(h) || b.distance(x, y) < ringR*0.99 {
				continue
			}
			ix, iy := int(math.Floor(x)), int(math.Floor(y))
			d, s := patchMean(img, ix, iy, half), patchMean(img, ix+ox, iy+oy, half)
			t.ring = append(t.ring, [2]float64{x, y})
			t.diff = append(t.diff, [3]float64{d[0] - s[0], d[1] - s[1], d[2] - s[2]})
		}
	}
	return t
}

// patchMean 은 (x, y) 둘레 정사각형의 평균 색(0~255)이다. 사진 밖은 가장자리 픽셀로 본다.
func patchMean(img *image.NRGBA, x, y, half int) [3]float64 {
	w, h := img.Rect.Dx(), img.Rect.Dy()
	var sum [3]float64
	for j := -half; j <= half; j++ {
		row := clampInt(y+j, 0, h-1) * img.Stride
		for i := -half; i <= half; i++ {
			px := img.Pix[row+clampInt(x+i, 0, w-1)*4:]
			for c := range 3 {
				sum[c] += float64(px[c])
			}
		}
	}
	n := float64((2*half + 1) * (2*half + 1))
	return [3]float64{sum[0] / n, sum[1] / n, sum[2] / n}
}

func (t *healTone) node(gx, gy int) [3]float64 {
	i := gy*t.gw + gx
	if t.done[i] {
		return t.nodes[i]
	}
	x, y := t.x0+float64(gx)*t.cell, t.y0+float64(gy)*t.cell
	var sum [3]float64
	total := 0.0
	for j, p := range t.ring {
		dx, dy := x-p[0], y-p[1]
		k := 1 / (dx*dx + dy*dy + t.soft)
		total += k
		for c := range 3 {
			sum[c] += k * t.diff[j][c]
		}
	}
	if total > 0 {
		for c := range 3 {
			sum[c] /= total
		}
	}
	t.nodes[i], t.done[i] = sum, true
	return sum
}

func (t *healTone) at(x, y float64) [3]float64 {
	fx, fy := (x-t.x0)/t.cell, (y-t.y0)/t.cell
	gx, gy := min(t.gw-2, int(fx)), min(t.gh-2, int(fy))
	tx, ty := fx-float64(gx), fy-float64(gy)
	a, b := t.node(gx, gy), t.node(gx+1, gy)
	c, d := t.node(gx, gy+1), t.node(gx+1, gy+1)
	var out [3]float64
	for i := range 3 {
		out[i] = (a[i]*(1-tx)+b[i]*tx)*(1-ty) + (c[i]*(1-tx)+d[i]*tx)*ty
	}
	return out
}

// smoothStroke 는 피부 얼룩을 고르게 한다. 모공 같은 가는 결은 그대로 두고,
// 결을 뺀 그림에 경계를 지키는 흐림(가이디드 필터)을 걸어 얼룩만 덜어 낸다.
func smoothStroke(img *image.NRGBA, b *brush, strength float64) {
	w, h := img.Rect.Dx(), img.Rect.Dy()
	fine, wide := b.r*smoothFine, b.r*smoothWide
	pad := int(math.Ceil(wide * 4))
	x0, y0 := max(0, b.x0-pad), max(0, b.y0-pad)
	rw, rh := min(w, b.x0+b.w+pad)-x0, min(h, b.y0+b.h+pad)-y0

	// 결을 지운 그림만 다루므로 큰 브러시에서는 줄여서 계산해도 같다.
	k := max(1, int(fine/1.5))
	pw, ph := (rw+k-1)/k, (rh+k-1)/k
	small := func() *plane { return &plane{w: pw, h: ph, v: make([]float32, pw*ph)} }
	ch := [3]*plane{small(), small(), small()}
	for py := range ph {
		for px := range pw {
			var sum [3]float64
			n := 0.0
			for y := y0 + py*k; y < min(y0+rh, y0+(py+1)*k); y++ {
				for x := x0 + px*k; x < min(x0+rw, x0+(px+1)*k); x++ {
					p := img.Pix[y*img.Stride+x*4:]
					for c := range 3 {
						sum[c] += float64(p[c])
					}
					n++
				}
			}
			for c := range 3 {
				ch[c].v[py*pw+px] = float32(sum[c] / n / 255)
			}
		}
	}
	guide := small()
	for c := range 3 {
		boxBlur(ch[c], fine/float64(k))
	}
	for i := range guide.v {
		guide.v[i] = float32(lumaR*float64(ch[0].v[i]) + lumaG*float64(ch[1].v[i]) + lumaB*float64(ch[2].v[i]))
	}
	sigma := wide / float64(k)
	mean, sq := small(), small()
	for i, v := range guide.v {
		mean.v[i] = v
		sq.v[i] = v * v
	}
	boxBlur(mean, sigma)
	boxBlur(sq, sigma)

	for c := range 3 {
		avg, cross := small(), small()
		for i, v := range ch[c].v {
			avg.v[i] = v
			cross.v[i] = v * guide.v[i]
		}
		boxBlur(avg, sigma)
		boxBlur(cross, sigma)
		// 밝기를 기준으로 한 직선 맞춤: 결과 = slope · 밝기 + base
		slope, base := cross, avg
		for i := range slope.v {
			m := float64(mean.v[i])
			s := (float64(cross.v[i]) - m*float64(avg.v[i])) / (max(0, float64(sq.v[i])-m*m) + smoothEdge)
			slope.v[i] = float32(s)
			base.v[i] = float32(float64(avg.v[i]) - s*m)
		}
		boxBlur(slope, sigma)
		boxBlur(base, sigma)
		// ch[c] 에는 더할 값(고르게 한 색 - 지금 색)을 넣는다.
		for i, v := range ch[c].v {
			ch[c].v[i] = float32(float64(slope.v[i])*float64(guide.v[i]) + float64(base.v[i]) - float64(v))
		}
	}

	parallelRows(b.h, func(ya, yb int) {
		for y := ya; y < yb; y++ {
			for x := range b.w {
				a := b.alpha(b.dist[y*b.w+x], smoothCore) * strength
				if a <= 0 {
					continue
				}
				px := img.Pix[(b.y0+y)*img.Stride+(b.x0+x)*4:]
				for c := range 3 {
					// 격자 한 칸은 k 픽셀이다 (마지막 칸이 덜 차도 자리가 밀리지 않게 pw*k 를 폭으로 본다).
					d := ch[c].at(b.x0+x-x0, b.y0+y-y0, pw*k, ph*k)
					px[c] = to8(float64(px[c]) + 255*d*a)
				}
			}
		}
	})
}
