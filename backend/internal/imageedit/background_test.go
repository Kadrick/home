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

var updateBackground = flag.Bool("update-background", false, "testdata/background.json 의 정답을 지금 계산식으로 다시 쓴다")

// backgroundFixture 는 서버와 웹(web/src/lib/edit/background.test.ts)이 함께 확인하는 정답이다.
// 계산식을 바꾸면 go test ./internal/imageedit -run Shared -update-background 로 다시 만들고 웹도 맞춘다.
type backgroundFixture struct {
	Cases []struct {
		Name       string     `json:"name"`
		Width      int        `json:"width"`
		Height     int        `json:"height"`
		MaskWidth  int        `json:"maskWidth"`
		MaskHeight int        `json:"maskHeight"`
		Background Background `json:"background"`
		At         [][2]int   `json:"at"`
		Out        [][3]uint8 `json:"out"`
	} `json:"cases"`
}

// crowdPattern 은 웹 테스트와 같은 식으로 만드는 그림이다: 완만한 배경 + 왼쪽의 새빨간 물건 + 가운데의 초록 인물.
func crowdPattern(w, h int) *image.NRGBA {
	img := image.NewNRGBA(image.Rect(0, 0, w, h))
	for y := range h {
		for x := range w {
			c := color.NRGBA{uint8(90 + x*60/w + (x*7+y*13)%9), uint8(110 + y*50/h), uint8(140 + (x*5+y*3)%7), 255}
			if x >= w/10 && x < w/5 && y >= h/3 && y < h*2/3 {
				c = color.NRGBA{220, 30, 40, 255}
			}
			if x >= w*2/5 && x < w*7/10 && y >= h/5 {
				c = color.NRGBA{40, 200, uint8(60 + (x+y)%11), 255}
			}
			img.SetNRGBA(x, y, c)
		}
	}
	return img
}

// crowdMask 는 crowdPattern 의 인물(가장자리는 흐릿하게)과 지울 자리다.
func crowdMask(w, h int) *image.NRGBA {
	img := image.NewNRGBA(image.Rect(0, 0, w, h))
	for y := range h {
		for x := range w {
			var r, g uint8
			if x >= w*2/5 && x < w*7/10 && y >= h/5 {
				r = 255
				if x == w*2/5 {
					r = 128
				}
			}
			if x >= w/10-1 && x < w/5+1 && y >= h/3-1 && y < h*2/3+1 {
				g = 255
			}
			img.SetNRGBA(x, y, color.NRGBA{r, g, 0, 255})
		}
	}
	return img
}

func maskPNG(t testing.TB, img image.Image) []byte {
	t.Helper()
	var buf bytes.Buffer
	if err := png.Encode(&buf, img); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

func TestBackgroundSharedVectors(t *testing.T) {
	const path = "testdata/background.json"
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	var f backgroundFixture
	if err := json.Unmarshal(raw, &f); err != nil {
		t.Fatal(err)
	}
	for i := range f.Cases {
		c := &f.Cases[i]
		img := crowdPattern(c.Width, c.Height)
		b := c.Background
		b.Mask = maskPNG(t, crowdMask(c.MaskWidth, c.MaskHeight))
		if err := b.apply(img); err != nil {
			t.Fatal(err)
		}
		got := make([][3]uint8, len(c.At))
		for j, at := range c.At {
			p := img.NRGBAAt(at[0], at[1])
			got[j] = [3]uint8{p.R, p.G, p.B}
		}
		if *updateBackground {
			c.Out = got
			continue
		}
		if len(c.Out) != len(got) {
			t.Fatalf("%s: 정답이 %d개", c.Name, len(c.Out))
		}
		for j := range got {
			for k := range 3 {
				if d := int(got[j][k]) - int(c.Out[j][k]); d < -1 || d > 1 {
					t.Errorf("%s %v: got %v want %v", c.Name, c.At[j], got[j], c.Out[j])
					break
				}
			}
		}
	}
	if *updateBackground {
		out, _ := json.MarshalIndent(f, "", " ")
		if err := os.WriteFile(path, append(out, '\n'), 0o644); err != nil {
			t.Fatal(err)
		}
	}
}

func TestBackgroundKeepsSubject(t *testing.T) {
	before, img := crowdPattern(200, 120), crowdPattern(200, 120)
	b := Background{Mask: maskPNG(t, crowdMask(200, 120)), Blur: 1, Mute: 1, Brightness: 0.5}
	if err := b.apply(img); err != nil {
		t.Fatal(err)
	}
	for y := 24; y < 120; y++ {
		for x := 81; x < 140; x++ {
			if img.NRGBAAt(x, y) != before.NRGBAAt(x, y) {
				t.Fatalf("인물 (%d, %d) 이 바뀌었다", x, y)
			}
		}
	}
	// 인물 바로 옆 배경에 인물의 초록이 번지지 않는다.
	if p := img.NRGBAAt(142, 80); int(p.G)-int(p.R) > 12 {
		t.Errorf("인물 둘레에 색이 번졌다: %v", p)
	}
}

func TestBackgroundErasesObject(t *testing.T) {
	img := crowdPattern(200, 120)
	b := Background{Mask: maskPNG(t, crowdMask(200, 120))}
	if err := b.apply(img); err != nil {
		t.Fatal(err)
	}
	before := crowdPattern(200, 120)
	if p, near := img.NRGBAAt(30, 60), before.NRGBAAt(50, 60); math.Abs(float64(p.R)-float64(near.R)) > 25 || math.Abs(float64(p.G)-float64(near.G)) > 25 {
		t.Errorf("빨간 물건이 남았다: %v (옆 %v)", p, near)
	}
	if img.NRGBAAt(180, 100) != before.NRGBAAt(180, 100) {
		t.Error("칠하지 않은 배경이 바뀌었다")
	}
}

// 튀는 색은 많이, 옅은 색은 조금 누른다.
func TestBackgroundMutesVividMore(t *testing.T) {
	b := Background{Mute: 0.5}
	left := func(v [3]float64) float64 {
		out := b.tone(v)
		return (max(out[0], out[1], out[2]) - min(out[0], out[1], out[2])) / (max(v[0], v[1], v[2]) - min(v[0], v[1], v[2]))
	}
	if vivid, pale := left([3]float64{0.9, 0.1, 0.1}), left([3]float64{0.5, 0.45, 0.45}); vivid >= pale-0.1 {
		t.Errorf("vivid %v, pale %v", vivid, pale)
	}
}

func TestBackgroundValidateAndNoop(t *testing.T) {
	mask := maskPNG(t, image.NewNRGBA(image.Rect(0, 0, 4, 4)))
	for name, b := range map[string]Background{
		"mask 없음": {Blur: 0.5},
		"blur":    {Mask: mask, Blur: 1.1},
		"mute":    {Mask: mask, Mute: -0.1},
		"밝기":      {Mask: mask, Brightness: math.NaN()},
		"큰 mask":  {Mask: maskPNG(t, image.NewGray(image.Rect(0, 0, MaxMaskSide+1, 1)))},
	} {
		if err := (Recipe{Background: &b}).Validate(); !errors.Is(err, ErrInvalidRecipe) {
			t.Errorf("%s: err = %v", name, err)
		}
	}
	if !(Recipe{Background: &Background{Mask: mask}}).IsNoop() {
		t.Error("값도 지울 자리도 없으면 바뀐 것이 없다")
	}
	if (Recipe{Background: &Background{Mask: mask, Blur: 0.1}}).IsNoop() ||
		(Recipe{Background: &Background{Mask: maskPNG(t, crowdMask(40, 40))}}).IsNoop() {
		t.Error("흐리거나 지우면 바뀐 것이다")
	}
}

// 회전은 배경 정리 뒤에 한다: 마스크는 원본 기준이다.
func TestRenderBackgroundThenRotate(t *testing.T) {
	src := crowdPattern(200, 120)
	out, err := Render(maskPNG(t, src), "image/png", Recipe{Rotate: 90, Background: &Background{
		Mask: maskPNG(t, crowdMask(200, 120)), Brightness: -1,
	}})
	if err != nil {
		t.Fatal(err)
	}
	img, err := png.Decode(bytes.NewReader(out.Data))
	if err != nil {
		t.Fatal(err)
	}
	// 원본 (x, y) → 시계 방향 90° 뒤 (119-y, x)
	if got, want := color.NRGBAModel.Convert(img.At(119-80, 100)), src.NRGBAAt(100, 80); got != want {
		t.Errorf("인물 = %v, want %v", got, want)
	}
	if r, _, _, _ := img.At(119-80, 180).RGBA(); r>>8 > 40 {
		t.Errorf("배경이 어두워지지 않았다: %d", r>>8)
	}
}
