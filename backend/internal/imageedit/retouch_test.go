package imageedit

import (
	"bytes"
	"encoding/json"
	"errors"
	"flag"
	"image"
	"image/color"
	"image/png"
	"math"
	"os"
	"testing"
)

var updateRetouch = flag.Bool("update-retouch", false, "testdata/retouch.json 의 정답을 지금 계산식으로 다시 쓴다")

// retouchFixture 는 서버와 웹(web/src/lib/edit/retouch.test.ts)이 함께 확인하는 정답이다.
// 계산식을 바꾸면 go test ./internal/imageedit -run Shared -update-retouch 로 다시 만들고 웹도 맞춘다.
type retouchFixture struct {
	Width  int      `json:"width"`
	Height int      `json:"height"`
	At     [][2]int `json:"at"`
	Cases  []struct {
		Name    string          `json:"name"`
		Strokes []RetouchStroke `json:"strokes"`
		Out     [][3]uint8      `json:"out"` // At 순서
	} `json:"cases"`
}

// skinPattern 은 웹 테스트와 같은 식으로 만드는 피부 비슷한 그림이다:
// 완만한 밝기 변화 + 잔무늬 + 넓은 얼룩 + (60, 50) 의 반지름 5 잡티 + 오른쪽의 어두운 머리카락.
func skinPattern(w, h int) *image.NRGBA {
	img := image.NewNRGBA(image.Rect(0, 0, w, h))
	for y := range h {
		for x := range w {
			v := 170 + x*30/w + (x*7+y*13)%9
			if (x/12+y/12)%2 == 1 {
				v += 8
			}
			if dx, dy := x-60, y-50; dx*dx+dy*dy <= 25 {
				v -= 70
			}
			if x >= 150 {
				v = 40 + (x*5+y*3)%7
			}
			img.SetNRGBA(x, y, color.NRGBA{uint8(v), uint8(v * 4 / 5), uint8(v * 7 / 10), 255})
		}
	}
	return img
}

func TestRetouchSharedVectors(t *testing.T) {
	const path = "testdata/retouch.json"
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	var f retouchFixture
	if err := json.Unmarshal(raw, &f); err != nil {
		t.Fatal(err)
	}
	for i := range f.Cases {
		c := &f.Cases[i]
		if err := validateRetouch(c.Strokes); err != nil {
			t.Fatalf("%s: %v", c.Name, err)
		}
		img := skinPattern(f.Width, f.Height)
		applyRetouch(img, c.Strokes)
		got := make([][3]uint8, len(f.At))
		for j, at := range f.At {
			p := img.NRGBAAt(at[0], at[1])
			got[j] = [3]uint8{p.R, p.G, p.B}
		}
		if *updateRetouch {
			c.Out = got
			continue
		}
		if len(c.Out) != len(got) {
			t.Fatalf("%s: 정답이 %d개", c.Name, len(c.Out))
		}
		for j := range got {
			for k := range 3 {
				if d := int(got[j][k]) - int(c.Out[j][k]); d < -1 || d > 1 {
					t.Errorf("%s %v: got %v want %v", c.Name, f.At[j], got[j], c.Out[j])
					break
				}
			}
		}
	}
	if *updateRetouch {
		out, _ := json.MarshalIndent(f, "", " ")
		if err := os.WriteFile(path, append(out, '\n'), 0o644); err != nil {
			t.Fatal(err)
		}
	}
}

func dab(tool string, x, y, radius float64, offset *[2]float64) RetouchStroke {
	return RetouchStroke{Tool: tool, Points: [][2]float64{{x, y}}, Radius: radius, Strength: 1, Offset: offset}
}

func TestHealRemovesSpotAndKeepsRest(t *testing.T) {
	before, img := skinPattern(200, 120), skinPattern(200, 120)
	applyRetouch(img, []RetouchStroke{dab(ToolHeal, 60.5/200, 50.5/120, 9.0/200, &[2]float64{-24.0 / 200, 0})})
	if v := img.NRGBAAt(60, 50).R; v < 165 {
		t.Errorf("잡티가 남았다: %d", v)
	}
	for y := range 120 {
		for x := range 200 {
			if math.Hypot(float64(x-60), float64(y-50)) > 10 && img.NRGBAAt(x, y) != before.NRGBAAt(x, y) {
				t.Fatalf("브러시 바깥 (%d, %d) 이 바뀌었다", x, y)
			}
		}
	}
}

// 밝기가 다른 곳에서 가져와도 둘레 색에 맞춘다.
func TestHealMatchesSurroundingTone(t *testing.T) {
	img := image.NewNRGBA(image.Rect(0, 0, 100, 60))
	for y := range 60 {
		for x := range 100 {
			v := uint8(180)
			if x >= 50 {
				v = 90
			}
			img.SetNRGBA(x, y, color.NRGBA{v, v, v, 255})
		}
	}
	applyRetouch(img, []RetouchStroke{dab(ToolHeal, 0.25, 0.5, 0.08, &[2]float64{0.5, 0})})
	if v := img.NRGBAAt(25, 30).R; v < 178 || v > 182 {
		t.Errorf("heal = %d, want 180", v)
	}
	applyRetouch(img, []RetouchStroke{dab(ToolClone, 0.25, 0.5, 0.08, &[2]float64{0.5, 0})})
	if v := img.NRGBAAt(25, 30).R; v != 90 {
		t.Errorf("clone = %d, want 90", v)
	}
}

func TestSmoothEvensBlotchesKeepsTextureAndEdges(t *testing.T) {
	const w, h = 400, 300
	img := image.NewNRGBA(image.Rect(0, 0, w, h))
	for y := range h {
		for x := range w {
			// 폭 24 의 얼룩 ±8, 한 칸짜리 결 ±4, x 300 부터 어두운 머리카락
			v := 180 + 8*math.Sin(float64(x)*math.Pi/12)
			if (x+y)%2 == 0 {
				v += 4
			} else {
				v -= 4
			}
			if x >= 300 {
				v = 40
			}
			c := uint8(v)
			img.SetNRGBA(x, y, color.NRGBA{c, c, c, 255})
		}
	}
	at := func(x, y int) float64 { return float64(img.NRGBAAt(x, y).R) }
	blotch := func() float64 { // 결을 평균으로 없앤 얼룩의 세기
		return math.Abs((at(198, 150)+at(198, 151))/2 - (at(210, 150)+at(210, 151))/2)
	}
	grain := func() float64 { return math.Abs(at(200, 150) - at(201, 150)) }
	blotch0, grain0 := blotch(), grain()
	s := RetouchStroke{Tool: ToolSmooth, Points: [][2]float64{{0.4, 0.5}, {0.8, 0.5}}, Radius: 0.15, Strength: 1}
	applyRetouch(img, []RetouchStroke{s})
	if got := blotch(); got > blotch0*0.4 {
		t.Errorf("얼룩 %v → %v", blotch0, got)
	}
	if got := grain(); got < grain0*0.7 {
		t.Errorf("결 %v → %v", grain0, got)
	}
	if v := at(303, 150); v > 60 {
		t.Errorf("머리카락 경계가 번졌다: %v", v)
	}
}

// 획 좌표는 회전하기 전 기준이라 회전·자르기와 함께 써도 같은 자리를 고친다.
func TestRetouchBeforeTransform(t *testing.T) {
	var buf bytes.Buffer
	if err := png.Encode(&buf, skinPattern(200, 120)); err != nil {
		t.Fatal(err)
	}
	heal := []RetouchStroke{dab(ToolHeal, 60.5/200, 50.5/120, 9.0/200, &[2]float64{-24.0 / 200, 0})}
	plain, err := Render(buf.Bytes(), "image/png", Recipe{Retouch: heal})
	if err != nil {
		t.Fatal(err)
	}
	turned, err := Render(buf.Bytes(), "image/png", Recipe{Retouch: heal, Rotate: 90, FlipH: true})
	if err != nil {
		t.Fatal(err)
	}
	a, _, _ := decode(plain.Data, "image/png")
	b, _, _ := decode(turned.Data, "image/png")
	o := userOrient(90, true)
	for y := range 120 {
		for x := range 200 {
			if tx, ty := o.mapPoint(x, y, 200, 120); a.NRGBAAt(x, y) != b.NRGBAAt(tx, ty) {
				t.Fatalf("(%d, %d) 이 다르다", x, y)
			}
		}
	}
}

func TestRetouchValidate(t *testing.T) {
	ok := dab(ToolHeal, 0.5, 0.5, 0.01, &[2]float64{0.1, 0})
	if err := (Recipe{Retouch: []RetouchStroke{ok}}).Validate(); err != nil {
		t.Fatal(err)
	}
	if (Recipe{Retouch: []RetouchStroke{ok}}).IsNoop() {
		t.Error("리터치만 해도 바뀐 편집이다")
	}
	change := func(f func(*RetouchStroke)) RetouchStroke {
		s := ok
		f(&s)
		return s
	}
	for name, s := range map[string]RetouchStroke{
		"tool":     change(func(s *RetouchStroke) { s.Tool = "paint" }),
		"offset":   change(func(s *RetouchStroke) { s.Offset = nil }),
		"far":      change(func(s *RetouchStroke) { s.Offset = &[2]float64{2, 0} }),
		"radius":   change(func(s *RetouchStroke) { s.Radius = 0.5 }),
		"nan":      change(func(s *RetouchStroke) { s.Radius = math.NaN() }),
		"strength": change(func(s *RetouchStroke) { s.Strength = 0 }),
		"empty":    change(func(s *RetouchStroke) { s.Points = nil }),
		"many":     change(func(s *RetouchStroke) { s.Points = make([][2]float64, maxStrokePoints+1) }),
		"outside":  change(func(s *RetouchStroke) { s.Points = [][2]float64{{1.2, 0}} }),
	} {
		if err := (Recipe{Retouch: []RetouchStroke{s}}).Validate(); !errors.Is(err, ErrInvalidRecipe) {
			t.Errorf("%s: err = %v", name, err)
		}
	}
}

// 사진 가장자리·아주 작은 사진·큰 브러시에서도 죽지 않는다.
func TestRetouchEdges(t *testing.T) {
	for _, size := range [][2]int{{1, 1}, {3, 200}, {64, 48}} {
		img := skinPattern(size[0], size[1])
		for _, tool := range []string{ToolHeal, ToolClone, ToolSmooth} {
			for _, p := range [][2]float64{{0, 0}, {1, 1}, {0.5, 0.5}} {
				for _, r := range []float64{0.0001, 0.02, maxBrushRadius} {
					applyRetouch(img, []RetouchStroke{dab(tool, p[0], p[1], r, &[2]float64{1, -1})})
				}
			}
		}
	}
}
