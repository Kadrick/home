package imageedit

import (
	"encoding/json"
	"errors"
	"flag"
	"image"
	"image/color"
	"math"
	"os"
	"testing"
)

var updateGrade = flag.Bool("update-grade", false, "testdata/grade.json 의 정답을 지금 계산식으로 다시 쓴다")

// gradeFixture 는 서버와 웹(web/src/lib/edit/grade.test.ts)이 함께 확인하는 정답이다.
// 계산식을 바꾸면 go test ./internal/imageedit -run Shared -update-grade 로 다시 만들고 웹도 맞춘다.
type gradeFixture struct {
	Inputs [][3]uint8 `json:"inputs"`
	Points []struct {
		Name  string       `json:"name"`
		Grade Grade        `json:"grade"`
		Out   [][3]float64 `json:"out"` // Inputs 순서, 디테일을 뺀 0~1 결과
	} `json:"points"`
	// Image 는 gradePattern 그림에 디테일·가장자리까지 적용한 결과다.
	Image struct {
		Width  int        `json:"width"`
		Height int        `json:"height"`
		Grade  Grade      `json:"grade"`
		At     [][2]int   `json:"at"`
		Out    [][3]uint8 `json:"out"`
	} `json:"image"`
}

// gradePattern 은 웹 테스트와 같은 식으로 만드는 무늬다 (경계, 잔무늬, 색 변화).
func gradePattern(w, h int) *image.NRGBA {
	img := image.NewNRGBA(image.Rect(0, 0, w, h))
	for y := range h {
		for x := range w {
			v := 60 + (x*120)/w + (x*7+y*13)%17
			if (x/20+y/20)%2 == 1 {
				v += 50
			}
			img.SetNRGBA(x, y, color.NRGBA{uint8(v), uint8(v * 4 / 5), uint8((v*3 + y) / 5), 255})
		}
	}
	return img
}

func TestGradeSharedVectors(t *testing.T) {
	const path = "testdata/grade.json"
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	var f gradeFixture
	if err := json.Unmarshal(raw, &f); err != nil {
		t.Fatal(err)
	}
	for i := range f.Points {
		p := &f.Points[i]
		if err := p.Grade.validate(); err != nil {
			t.Fatalf("%s: %v", p.Name, err)
		}
		gr := newGrader(&p.Grade)
		got := make([][3]float64, len(f.Inputs))
		for j, in := range f.Inputs {
			r, g, b := gr.point(in[0], in[1], in[2])
			got[j] = [3]float64{round6(r), round6(g), round6(b)}
		}
		if *updateGrade {
			p.Out = got
			continue
		}
		if len(p.Out) != len(got) {
			t.Fatalf("%s: 정답이 %d개", p.Name, len(p.Out))
		}
		for j := range got {
			for c := range 3 {
				if math.Abs(got[j][c]-p.Out[j][c]) > 1e-5 {
					t.Errorf("%s %v: got %v want %v", p.Name, f.Inputs[j], got[j], p.Out[j])
					break
				}
			}
		}
	}

	img := gradePattern(f.Image.Width, f.Image.Height)
	applyGrade(img, &f.Image.Grade, Adjust{}.Matrix())
	var got [][3]uint8
	for _, at := range f.Image.At {
		c := img.NRGBAAt(at[0], at[1])
		got = append(got, [3]uint8{c.R, c.G, c.B})
	}
	if *updateGrade {
		f.Image.Out = got
		out, _ := json.MarshalIndent(f, "", " ")
		if err := os.WriteFile(path, append(out, '\n'), 0o644); err != nil {
			t.Fatal(err)
		}
		return
	}
	for i, want := range f.Image.Out {
		for c := range 3 {
			if d := int(got[i][c]) - int(want[c]); d < -1 || d > 1 {
				t.Errorf("image %v: got %v want %v", f.Image.At[i], got[i], want)
				break
			}
		}
	}
}

func round6(v float64) float64 { return math.Round(v*1e6) / 1e6 }

func lumaAt(g Grade, v uint8) float64 {
	r, gg, b := newGrader(&g).point(v, v, v)
	return lumaR*r + lumaG*gg + lumaB*b
}

func TestGradeToneRegions(t *testing.T) {
	const dark, bright = 50, 200
	base := func(v uint8) float64 { return float64(v) / 255 }
	// 그림자는 어두운 곳을, 하이라이트는 밝은 곳을 더 많이 옮긴다.
	if d, b := lumaAt(Grade{Shadows: 1}, dark)-base(dark), lumaAt(Grade{Shadows: 1}, bright)-base(bright); d < 0.1 || b > d/4 {
		t.Errorf("shadows: dark %+.3f bright %+.3f", d, b)
	}
	if d, b := lumaAt(Grade{Highlights: -1}, dark)-base(dark), lumaAt(Grade{Highlights: -1}, bright)-base(bright); b > -0.1 || d < b/4 {
		t.Errorf("highlights: dark %+.3f bright %+.3f", d, b)
	}
	// +1/2 이면 정확히 1 EV
	want := encodeSRGB(2 * decodeSRGB(base(100)))
	if got := lumaAt(Grade{Exposure: 0.5}, 100); math.Abs(got-want) > 1e-9 {
		t.Errorf("exposure: got %v want %v", got, want)
	}
	// 노출로 날아간 밝은 단계가 하이라이트를 내리면 다시 갈라진다.
	if lumaAt(Grade{Exposure: 0.5}, 220) != lumaAt(Grade{Exposure: 0.5}, 250) {
		t.Error("노출만 올리면 둘 다 흰색이어야 한다")
	}
	rec := Grade{Exposure: 0.5, Highlights: -1}
	if a, b := lumaAt(rec, 220), lumaAt(rec, 250); b-a < 0.03 {
		t.Errorf("하이라이트 복구: %v %v", a, b)
	}
}

// 어떤 조합에서도 회색 계단의 밝기 순서가 뒤집히지 않아야 한다 (뒤집히면 사진에 얼룩이 생긴다).
func TestGradeKeepsToneOrder(t *testing.T) {
	ends := []float64{-1, 0, 1}
	for _, e := range ends {
		for _, h := range ends {
			for _, s := range ends {
				for _, w := range ends {
					for _, b := range ends {
						g := Grade{Exposure: e, Highlights: h, Shadows: s, Whites: w, Blacks: b}
						p := newGrader(&g)
						prev := -1.0
						for v := range 256 {
							_, y, _ := p.point(uint8(v), uint8(v), uint8(v))
							if y < prev-1e-9 {
								t.Fatalf("%+v: %d 에서 뒤집힘 (%v → %v)", g, v, prev, y)
							}
							prev = y
						}
					}
				}
			}
		}
	}
}

func TestGradeMixerOnlyTouchesItsColor(t *testing.T) {
	p := newGrader(&Grade{Mixer: map[string]MixerShift{"orange": {Saturation: -0.5, Luminance: 0.6}}})
	r, g, b := p.point(210, 160, 135) // 피부
	if l := lumaR*r + lumaG*g + lumaB*b; l < float64(168)/255+0.04 {
		t.Errorf("피부가 밝아져야 한다: %v", l)
	}
	for _, c := range [][3]uint8{{40, 80, 200}, {60, 160, 60}, {128, 128, 128}} {
		r, g, b := p.point(c[0], c[1], c[2])
		for i, v := range [3]float64{r, g, b} {
			if math.Abs(v*255-float64(c[i])) > 1e-6 {
				t.Errorf("%v 는 그대로여야 한다: %v", c, [3]float64{r, g, b})
				break
			}
		}
	}
}

func TestCurveTableIsMonotoneAndHitsPoints(t *testing.T) {
	pts := []CurvePoint{{0, 0.1}, {0.25, 0.12}, {0.5, 0.8}, {1, 0.95}}
	tab := curveTable(pts)
	for _, p := range pts {
		if got := lookup(tab, p.X); math.Abs(got-p.Y) > 1e-6 {
			t.Errorf("%v: got %v", p, got)
		}
	}
	for i := 1; i < len(tab); i++ {
		if tab[i] < tab[i-1]-1e-12 {
			t.Fatalf("%d 에서 내려감", i)
		}
	}
}

func TestGradeDetailAndVignette(t *testing.T) {
	contrast := func(g Grade) float64 { // 이웃 픽셀 차이의 합 = 잔무늬의 세기
		img := gradePattern(2000, 200)
		applyGrade(img, &g, Adjust{}.Matrix())
		sum := 0.0
		for y := 90; y < 110; y++ {
			for x := 100; x < 200; x++ {
				sum += math.Abs(float64(img.NRGBAAt(x, y).G) - float64(img.NRGBAAt(x+1, y).G))
			}
		}
		return sum
	}
	flat := contrast(Grade{Vibrance: 1e-9})
	if s := contrast(Grade{Texture: -1}); s > flat*0.95 {
		t.Errorf("텍스처를 내리면 부드러워져야 한다: %v → %v", flat, s)
	}
	if s := contrast(Grade{Sharpness: 1}); s < flat*1.05 {
		t.Errorf("선명도: %v → %v", flat, s)
	}

	img := image.NewNRGBA(image.Rect(0, 0, 101, 61))
	for i := range img.Pix {
		img.Pix[i] = 200
	}
	applyGrade(img, &Grade{Vignette: -1}, Adjust{}.Matrix())
	if c, e := img.NRGBAAt(50, 30), img.NRGBAAt(0, 0); c.R != 200 || e.R > 80 || e.A != 200 {
		t.Errorf("비네트: 가운데 %v 모서리 %v", c, e)
	}
}

func TestGradeTinyImages(t *testing.T) {
	g := Grade{Clarity: 1, Texture: 1, Sharpness: 1, Vignette: -1}
	for _, sz := range [][2]int{{1, 1}, {1, 200}, {3, 1}} {
		applyGrade(gradePattern(sz[0], sz[1]), &g, Adjust{}.Matrix())
	}
}

func TestGradeValidateAndNoop(t *testing.T) {
	bad := []Grade{
		{Exposure: 1.1}, {Tint: math.NaN()}, {Sharpness: -0.1},
		{Mixer: map[string]MixerShift{"teal": {Hue: 0.1}}},
		{Mixer: map[string]MixerShift{"red": {Hue: 2}}},
		{Curves: &Curves{RGB: []CurvePoint{{0, 0}}}},
		{Curves: &Curves{G: []CurvePoint{{0, 0}, {0, 1}}}},
		{Curves: &Curves{B: []CurvePoint{{0, 0}, {1, 1.5}}}},
	}
	for i := range bad {
		if err := (Recipe{Grade: &bad[i]}).Validate(); !errors.Is(err, ErrInvalidRecipe) {
			t.Errorf("bad[%d]: %v", i, err)
		}
	}
	same := &Grade{Curves: &Curves{RGB: []CurvePoint{{0, 0}, {1, 1}}}, Mixer: map[string]MixerShift{"red": {}}}
	if !(Recipe{Grade: same}).IsNoop() || (Recipe{Grade: &Grade{Tint: 0.1}}).IsNoop() {
		t.Error("IsNoop")
	}
}

func BenchmarkGrade24MP(b *testing.B) {
	img := gradePattern(6000, 4000)
	g := Grade{Exposure: 0.2, Highlights: -0.3, Shadows: 0.3, Vibrance: 0.2, Clarity: 0.2, Texture: -0.2, Sharpness: 0.3,
		Curves: &Curves{RGB: []CurvePoint{{0, 0}, {0.5, 0.55}, {1, 1}}}}
	for b.Loop() {
		applyGrade(img, &g, Adjust{Brightness: 0.1}.Matrix())
	}
}
