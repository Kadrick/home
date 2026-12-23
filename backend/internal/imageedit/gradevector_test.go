package imageedit

import (
	"math"
	"reflect"
	"testing"
)

func TestGradeVectorRoundTrip(t *testing.T) {
	g := &Grade{
		Exposure: 0.25, Shadows: -0.3, Sharpness: 0.4,
		Mixer: map[string]MixerShift{"orange": {Saturation: -0.1, Luminance: 0.15}},
		Curves: &Curves{
			RGB: []CurvePoint{{0, 0}, {0.25, 0.2}, {0.75, 0.82}, {1, 1}},
			R:   []CurvePoint{{0, 0}, {1, 1}}, // 직선이면 배울 것이 없다
		},
	}
	v := g.Vector()
	if v["exposure"] != 0.25 || v["mixer.orange.luminance"] != 0.15 || v["curve.rgb.2"] != -0.05 || v["curve.rgb.6"] != 0.07 {
		t.Fatalf("vector = %v", v)
	}
	for _, name := range []string{"highlights", "mixer.orange.hue", "curve.rgb.0", "curve.r.4"} {
		if _, ok := v[name]; ok {
			t.Errorf("%s 는 0 이라 없어야 합니다", name)
		}
	}
	back := GradeFromVector(v)
	if err := (Recipe{Grade: back}).Validate(); err != nil {
		t.Fatal(err)
	}
	if back.Exposure != g.Exposure || back.Shadows != g.Shadows || back.Sharpness != g.Sharpness || !reflect.DeepEqual(back.Mixer, g.Mixer) {
		t.Fatalf("back = %+v", back)
	}
	a, b := curveTable(g.Curves.RGB), curveTable(back.Curves.RGB)
	for i := range a {
		if math.Abs(a[i]-b[i]) > 0.01 {
			t.Fatalf("곡선이 %v 에서 %v → %v", float64(i)/curveSteps, a[i], b[i])
		}
	}
	if back.Curves.R != nil {
		t.Errorf("r = %v", back.Curves.R)
	}
}

func TestGradeFromVectorIsAlwaysValid(t *testing.T) {
	g := GradeFromVector(map[string]float64{
		"exposure": 3, "sharpness": -0.5, "tint": 0.004, "clarity": math.NaN(), "unknown": 1,
		"curve.g.3": 0.5, "curve.g.4": -0.9, // 뒤집히는 곡선
	})
	if err := (Recipe{Grade: g}).Validate(); err != nil {
		t.Fatal(err)
	}
	if g.Exposure != 1 || g.Sharpness != 0 || g.Tint != 0 || g.Clarity != 0 {
		t.Fatalf("g = %+v", g)
	}
	for i := 1; i < len(g.Curves.G); i++ {
		if g.Curves.G[i].Y < g.Curves.G[i-1].Y {
			t.Fatalf("curve goes down: %v", g.Curves.G)
		}
	}
	if GradeFromVector(map[string]float64{"exposure": 0.001}) != nil || GradeFromVector(nil) != nil || len((*Grade)(nil).Vector()) != 0 {
		t.Error("바꿀 것이 없으면 nil 이어야 합니다")
	}
	// 새 슬라이더를 Grade 에 넣고 여기에 빠뜨리면 학습되지 않는다
	if n := len(new(Grade).sliderFields()); n != len(new(Grade).sliders()) || n != reflect.TypeFor[Grade]().NumField()-2 {
		t.Errorf("sliderFields = %d", n)
	}
}
