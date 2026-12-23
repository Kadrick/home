package imageedit

import (
	"fmt"
	"math"
	"strings"
)

// 보정 학습기는 숫자 묶음만 배우므로 Grade 를 "이름 → 값"으로 펴고 다시 모은다.
// 이름은 exposure, mixer.orange.luminance, curve.rgb.4 같은 모양이고 0 은 뺀다.
// 곡선은 점 개수가 제각각이라, 정해진 자리에서 직선과 얼마나 다른지로 바꾼다.
// 슬라이더를 새로 넣을 때는 sliderFields 에만 더하면 학습기가 그대로 배운다.

// curveSlots 는 곡선을 읽을 자리의 간격 수다 (0, 1/8, ..., 1 의 아홉 자리).
const curveSlots = 8

// gradeNoise 보다 작은 추천 값은 눈에 안 보이므로 버린다 (슬라이더 1칸).
const gradeNoise = 0.01

func (g *Grade) sliderFields() map[string]*float64 {
	return map[string]*float64{
		"exposure": &g.Exposure, "highlights": &g.Highlights, "shadows": &g.Shadows,
		"whites": &g.Whites, "blacks": &g.Blacks, "tint": &g.Tint, "vibrance": &g.Vibrance,
		"texture": &g.Texture, "clarity": &g.Clarity, "sharpness": &g.Sharpness, "vignette": &g.Vignette,
	}
}

func (c *Curves) channels() map[string]*[]CurvePoint {
	return map[string]*[]CurvePoint{"rgb": &c.RGB, "r": &c.R, "g": &c.G, "b": &c.B}
}

func (m *MixerShift) fields() map[string]*float64 {
	return map[string]*float64{"hue": &m.Hue, "saturation": &m.Saturation, "luminance": &m.Luminance}
}

// Vector 는 Grade 를 이름 붙은 숫자로 편다. 바꾸지 않은 값은 없다. nil 이면 빈 map 이다.
func (g *Grade) Vector() map[string]float64 {
	out := map[string]float64{}
	if g == nil {
		return out
	}
	put := func(name string, v float64) {
		if v != 0 {
			out[name] = v
		}
	}
	for name, v := range g.sliderFields() {
		put(name, *v)
	}
	for color, m := range g.Mixer {
		for part, v := range m.fields() {
			put("mixer."+color+"."+part, *v)
		}
	}
	if g.hasCurves() {
		for ch, pts := range g.Curves.channels() {
			if isIdentity(*pts) {
				continue
			}
			t := curveTable(*pts)
			for i := range curveSlots + 1 {
				x := float64(i) / curveSlots
				put(fmt.Sprintf("curve.%s.%d", ch, i), round3(lookup(t, x)-x))
			}
		}
	}
	return out
}

// GradeFromVector 는 Vector 의 반대다. 범위를 넘는 값은 자르고, 티가 안 나는 값과 모르는 이름은 버린다.
// 남는 것이 없으면 nil 이다. 결과는 늘 올바른 Grade 다.
func GradeFromVector(v map[string]float64) *Grade {
	get := func(name string, lo float64) float64 {
		x := v[name]
		if math.IsNaN(x) || math.Abs(x) < gradeNoise {
			return 0
		}
		return round3(clamp(x, lo, 1))
	}
	g := &Grade{}
	for name, field := range g.sliderFields() {
		lo := -1.0
		if name == "sharpness" {
			lo = 0
		}
		*field = get(name, lo)
	}
	for _, c := range MixerColors {
		var m MixerShift
		for part, field := range m.fields() {
			*field = get(strings.Join([]string{"mixer", c.Name, part}, "."), -1)
		}
		if m != (MixerShift{}) {
			if g.Mixer == nil {
				g.Mixer = map[string]MixerShift{}
			}
			g.Mixer[c.Name] = m
		}
	}
	var curves Curves
	for ch, field := range curves.channels() {
		pts := make([]CurvePoint, 0, curveSlots+1)
		visible, low := false, 0.0
		for i := range curveSlots + 1 {
			x := float64(i) / curveSlots
			d := v[fmt.Sprintf("curve.%s.%d", ch, i)]
			if math.IsNaN(d) {
				d = 0
			}
			visible = visible || math.Abs(d) >= gradeNoise
			low = max(low, round3(clamp01(x+d))) // 밝은 순서가 뒤집히지 않게 한다
			pts = append(pts, CurvePoint{X: x, Y: low})
		}
		if visible {
			*field = pts
			g.Curves = &curves
		}
	}
	if g.IsZero() {
		return nil
	}
	return g
}
