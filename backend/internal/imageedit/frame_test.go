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
		{Background: "red"},
		{Background: "white", Position: "left"},
		{Background: "white", Align: "justify"},
		{Background: "white", Padding: ptr(-1)},
		{Background: "white", Padding: ptr(3.5)},
		{Background: "white", Padding: ptr(math.NaN())},
		{Background: "none", Position: "none"},                   // 아무것도 없음
		{Background: "black", Position: "none", Padding: ptr(0)}, // 테두리 0 에 글자 없음
	}
	good := []Frame{
		{Background: "none", Position: "top", Align: "left"},
		{Background: "black", Position: "none"},
		{Background: "white", Position: "bottom", Align: "split", Padding: ptr(0)},
	}
	for i, f := range good {
		if err := (Recipe{Frame: &f}).Validate(); err != nil {
			t.Errorf("good[%d]: %v", i, err)
		}
	}
	for i, f := range bad {
		if err := (Recipe{Frame: &f}).Validate(); !errors.Is(err, ErrInvalidRecipe) {
			t.Errorf("bad[%d]: %v", i, err)
		}
	}
}

func ptr(v float64) *float64 { return &v }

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

// 위치·정렬·테두리 옵션. 기준 값은 TestLayoutFrameShared 의 classic 3000x2000 (띠 222, 테두리 90).
func TestLayoutFrameOptions(t *testing.T) {
	base := Frame{Background: "white", Camera: "Sony ILCE-7M4", Settings: "35mm  f/2.8  1/250s  ISO 200"}
	with := func(edit func(*Frame)) frameLayout {
		f := base
		edit(&f)
		return layoutFrame(3000, 2000, f, fakeMeasure)
	}
	near := func(a, b float64) bool { return math.Abs(a-b) < 1e-9 }

	// 예전 style 값은 align 으로 읽는다.
	legacy := with(func(f *Frame) { f.Style = FrameSplit })
	split := with(func(f *Frame) { f.Align = FrameAlignSplit })
	if legacy.OutH != split.OutH || legacy.Texts[1].Align != "right" {
		t.Errorf("legacy split = %+v", legacy)
	}

	top := with(func(f *Frame) { f.Position = FramePosTop })
	if top.OutW != 3180 || top.OutH != 2312 || top.PhotoX != 90 || top.PhotoY != 222 {
		t.Fatalf("top = %+v", top)
	}
	if !near(top.Texts[0].Y, 2183.525-2090) || !near(top.Texts[1].Y, 2249.375-2090) {
		t.Errorf("top texts = %+v", top.Texts)
	}

	left := with(func(f *Frame) { f.Align = FrameAlignLeft })
	right := with(func(f *Frame) { f.Align = FrameAlignRight })
	if left.Texts[0].X != 90 || left.Texts[1].Align != "left" || right.Texts[0].X != 3090 || right.Texts[0].Align != "right" {
		t.Errorf("left/right = %+v / %+v", left.Texts, right.Texts)
	}

	// 테두리 없음: 사진 크기 그대로, 글자 띠는 사진 안쪽 아래(위)에 얹고 그 자리를 어둡게 한다.
	over := with(func(f *Frame) { f.Background = FrameNone })
	if over.OutW != 3000 || over.OutH != 2000 || over.PhotoX != 0 || over.PhotoY != 0 || over.Texts[0].X != 1500 {
		t.Fatalf("overlay = %+v", over)
	}
	if !near(over.Texts[0].Y, 1778+93.525) || !over.HasScrim || !near(over.ScrimFrom, 2000-222*1.6) || over.ScrimTo != 2000 {
		t.Errorf("overlay = %+v", over)
	}
	overTop := with(func(f *Frame) { f.Background = FrameNone; f.Position = FramePosTop; f.Align = FrameAlignLeft })
	if !near(overTop.Texts[0].Y, 93.525) || overTop.Texts[0].X != 90 || !near(overTop.ScrimFrom, 222*1.6) || overTop.ScrimTo != 0 {
		t.Errorf("overlay top = %+v", overTop)
	}

	// 테두리 두께: 0 이면 글자 띠만(글자는 긴 변 3% 만큼 띄움), 2 면 두 배.
	thin := with(func(f *Frame) { f.Padding = ptr(0) })
	if thin.OutW != 3000 || thin.OutH != 2222 || thin.PhotoY != 0 || thin.Texts[0].X != 1500 || !near(thin.Texts[0].Y, 2000+93.525) {
		t.Errorf("padding 0 = %+v", thin)
	}
	thinLeft := with(func(f *Frame) { f.Padding = ptr(0); f.Align = FrameAlignLeft })
	if thinLeft.Texts[0].X != 90 {
		t.Errorf("padding 0 left = %+v", thinLeft.Texts)
	}
	wide := with(func(f *Frame) { f.Padding = ptr(2); f.Align = FrameAlignRight })
	if wide.OutW != 3360 || wide.OutH != 2000+180+222 || wide.PhotoX != 180 || wide.Texts[0].X != 3180 {
		t.Errorf("padding 2 = %+v", wide)
	}

	// 글자 없이 테두리만
	plain := with(func(f *Frame) { f.Position = FrameNone })
	if plain.OutW != 3180 || plain.OutH != 2180 || plain.PhotoY != 90 || len(plain.Texts) != 0 || plain.HasScrim {
		t.Errorf("border only = %+v", plain)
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

func TestRenderOverlayFrame(t *testing.T) {
	data := encodeJPEG(t, solid(300, 200, color.NRGBA{120, 120, 120, 255}))
	out, err := Render(data, "image/jpeg", Recipe{Frame: &Frame{
		Background: FrameNone, Align: FrameAlignLeft, Camera: "Sony ILCE-7M4", Settings: "35mm  f/2.8  1/250s  ISO 200", TextScale: 2,
	}})
	if err != nil {
		t.Fatal(err)
	}
	if out.Width != 300 || out.Height != 200 {
		t.Fatalf("size %dx%d", out.Width, out.Height)
	}
	img, err := jpeg.Decode(bytes.NewReader(out.Data))
	if err != nil {
		t.Fatal(err)
	}
	gray := func(x, y int) int { return int(color.GrayModel.Convert(img.At(x, y)).(color.Gray).Y) }
	// 위쪽은 그대로, 아래 가장자리는 어둡게(120 x 0.5 = 60 근처), 글자는 밝게
	if g := gray(150, 20); g < 110 || g > 130 {
		t.Errorf("top = %d", g)
	}
	if g := gray(295, 199); g > 75 {
		t.Errorf("bottom edge = %d", g)
	}
	bright := 0
	for y := 150; y < 200; y++ {
		for x := 0; x < 150; x++ {
			if gray(x, y) > 200 {
				bright++
			}
		}
	}
	if bright < 30 {
		t.Errorf("only %d bright text pixels", bright)
	}
}
