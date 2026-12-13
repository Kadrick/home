package imageedit

import (
	"bytes"
	"errors"
	"image/color"
	"image/jpeg"
	"math"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestFrameText(t *testing.T) {
	cases := map[string]string{
		"  Sony ILCE-7M4 ":              "Sony ILCE-7M4",
		"35mm  f/2.8   1/250s\tISO 200": "35mm  f/2.8  1/250s ISO 200",
		"소니 A7M4":                       "A7M4",  // 글꼴에 없는 한글은 뺀다
		"Ø · × ƒ":                       "Ø · ×", // ƒ(U+0192)는 범위 밖
	}
	for in, want := range cases {
		if got := FrameText(in); got != want {
			t.Errorf("FrameText(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestFrameValidate(t *testing.T) {
	ok := Frame{Style: FrameClassic, Background: "white", Camera: "Sony ILCE-7M4"}
	if err := (Recipe{Frame: &ok}).Validate(); err != nil {
		t.Fatal(err)
	}
	if (Recipe{Frame: &ok}).IsNoop() {
		t.Error("frame only recipe is not a noop")
	}
	bad := []Frame{
		{Style: "polaroid", Background: "white"},
		{Style: FrameSplit, Background: "red"},
		{Style: FrameSplit, Background: "black", Camera: strings.Repeat("x", 81)},
		{Style: FrameSplit, Background: "black", Font: "comic"},
		{Style: FrameSplit, Background: "black", TextScale: 3},
		{Style: FrameSplit, Background: "black", TextScale: 0.2},
	}
	for i, f := range bad {
		if err := (Recipe{Frame: &f}).Validate(); !errors.Is(err, ErrInvalidRecipe) {
			t.Errorf("bad[%d]: %v", i, err)
		}
	}
}

// 웹(frame.test.ts)과 같은 배치 값을 확인한다. 글자 너비는 "글자 수 x 크기 x 0.5" 로 단순화.
func fakeMeasure(text string, bold bool, size float64) float64 {
	return float64(len([]rune(text))) * size * 0.5
}

func TestLayoutFrameShared(t *testing.T) {
	f := Frame{Style: FrameClassic, Background: "white", Camera: "Sony ILCE-7M4", Settings: "35mm  f/2.8  1/250s  ISO 200"}
	l := layoutFrame(3000, 2000, f, fakeMeasure)
	if l.OutW != 3180 || l.OutH != 2312 || l.PhotoX != 90 || l.PhotoY != 90 || len(l.Texts) != 2 {
		t.Fatalf("classic layout = %+v", l)
	}
	t0, t1 := l.Texts[0], l.Texts[1]
	if t0.Text != "Sony ILCE-7M4" || !t0.Bold || t0.Size != 48 || t0.X != 1590 || math.Abs(t0.Y-2183.525) > 1e-9 || t0.Align != "center" {
		t.Errorf("line1 = %+v", t0)
	}
	if t1.Size != 37.5 || math.Abs(t1.Y-2249.375) > 1e-9 || !t1.Secondary {
		t.Errorf("line2 = %+v", t1)
	}

	// 글자 크기 배율: 글자와 띠가 같이 커진다.
	f.TextScale = 1.5
	big := layoutFrame(3000, 2000, f, fakeMeasure)
	if big.Texts[0].Size != 72 || big.OutH != 2000+90+333 {
		t.Errorf("scaled = %+v", big)
	}
	f.TextScale = 0

	// 렌즈가 있으면 첫 줄에 붙고, 길면 사진 너비의 92% 에 맞게 줄인다.
	f.Lens = strings.Repeat("L", 200)
	l = layoutFrame(3000, 2000, f, fakeMeasure)
	if w := fakeMeasure(l.Texts[0].Text, true, l.Texts[0].Size); math.Abs(w-3000*0.92) > 1e-6 {
		t.Errorf("long line width = %v", w)
	}

	s := layoutFrame(2000, 3000, Frame{Style: FrameSplit, Background: "black", Camera: "Sony ILCE-7M4", Lens: "FE 35mm F1.4 GM", Settings: "35mm f/1.4 1/500s ISO 100"}, fakeMeasure)
	if s.OutW != 2180 || s.OutH != 3292 || len(s.Texts) != 3 {
		t.Fatalf("split layout = %+v", s)
	}
	if s.Texts[0].Align != "left" || s.Texts[0].X != 90 || s.Texts[2].Align != "right" || s.Texts[2].X != 2090 {
		t.Errorf("split texts = %+v", s.Texts)
	}
	if !s.Texts[1].Secondary || s.Texts[1].Size >= s.Texts[0].Size {
		t.Errorf("lens = %+v", s.Texts[1])
	}
}

// 웹이 쓰는 글꼴 파일이 서버 것과 같아야 미리보기와 결과가 같다.
func TestFrameFontsMatchWeb(t *testing.T) {
	for family, files := range frameFontFiles {
		for _, file := range files {
			ours, err := fontFS.ReadFile("fonts/" + file)
			if err != nil {
				t.Fatalf("%s: %v", family, err)
			}
			web, err := os.ReadFile(filepath.Join("..", "..", "..", "web", "src", "assets", "fonts", file))
			if err != nil {
				t.Fatalf("%s: web copy: %v", family, err)
			}
			if !bytes.Equal(ours, web) {
				t.Errorf("%s: backend and web copies differ", file)
			}
			if _, err := frameFace(family, file == files[1], 20); err != nil {
				t.Errorf("%s: %v", file, err)
			}
		}
	}
}

func TestRenderWithFrame(t *testing.T) {
	data := encodeJPEG(t, solid(300, 200, color.NRGBA{40, 120, 200, 255}))
	for i, bg := range []string{"white", "black"} {
		out, err := Render(data, "image/jpeg", Recipe{Frame: &Frame{
			Style: FrameClassic, Background: bg, Camera: "Sony ILCE-7M4", Settings: "35mm  f/2.8  1/250s  ISO 200",
			Font: []string{"barlow", "serif"}[i], TextScale: 2,
		}})
		if err != nil {
			t.Fatal(err)
		}
		// pad = 9, 글자 9.6 + 7.5 → 띠 round(17.1 x 2.6) = 44
		if out.Width != 318 || out.Height != 253 {
			t.Fatalf("%s: size %dx%d", bg, out.Width, out.Height)
		}
		img, err := jpeg.Decode(bytes.NewReader(out.Data))
		if err != nil {
			t.Fatal(err)
		}
		corner := color.GrayModel.Convert(img.At(2, 2)).(color.Gray).Y
		photo := color.NRGBAModel.Convert(img.At(150, 100)).(color.NRGBA)
		if (bg == "white" && corner < 240) || (bg == "black" && corner > 30) {
			t.Errorf("%s: corner = %d", bg, corner)
		}
		if photo.B < 180 || photo.R > 70 {
			t.Errorf("%s: photo pixel = %v", bg, photo)
		}
		// 아래 띠에 글자가 찍혔는지: 배경과 많이 다른 픽셀이 있어야 한다.
		inked := 0
		for y := 209; y < 253; y++ {
			for x := 0; x < 318; x++ {
				g := color.GrayModel.Convert(img.At(x, y)).(color.Gray).Y
				if int(g)-int(corner) > 100 || int(corner)-int(g) > 100 {
					inked++
				}
			}
		}
		if inked < 50 {
			t.Errorf("%s: only %d text pixels", bg, inked)
		}
	}
}
