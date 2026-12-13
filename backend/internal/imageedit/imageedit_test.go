package imageedit

import (
	"bytes"
	"encoding/binary"
	"errors"
	"hash/crc32"
	"image"
	"image/color"
	"image/gif"
	"image/jpeg"
	"image/png"
	"math"
	"testing"
)

func TestMatrixZeroIsIdentity(t *testing.T) {
	in := [3]float64{0.1, 0.5, 0.9}
	out := Adjust{}.Matrix().Apply(in)
	for i := range 3 {
		if math.Abs(out[i]-in[i]) > 1e-9 {
			t.Fatalf("identity: got %v want %v", out, in)
		}
	}
}

// 웹(colorMatrix.test.ts)과 같은 값으로 확인한다. 한쪽 식을 바꾸면 양쪽 테스트가 같이 깨진다.
func TestMatrixSharedVector(t *testing.T) {
	a := Adjust{Brightness: 0.2, Contrast: 0.3, Saturation: -0.4, Warmth: 0.5}
	got := a.Matrix().Apply([3]float64{0.2, 0.5, 0.8})
	want := [3]float64{0.299706, 0.539946, 0.728706}
	for i := range 3 {
		if math.Abs(got[i]-want[i]) > 1e-6 {
			t.Fatalf("got %.6f want %.6f", got, want)
		}
	}
	// 범위를 넘으면 0~1 로 자른다.
	got = Adjust{Brightness: 1, Contrast: 1}.Matrix().Apply([3]float64{0.9, 0.05, 0.5})
	if got[0] != 1 || got[1] != 0 {
		t.Fatalf("clamp: %v", got)
	}
}

func TestValidate(t *testing.T) {
	ok := []Recipe{
		{},
		{Rotate: 270, FlipH: true, Crop: &Crop{X: 0.5, Y: 0.5, Width: 0.5, Height: 0.5}},
		{Adjust: Adjust{Brightness: -1, Contrast: 1, Saturation: 0.3, Warmth: -0.2}},
	}
	for i, r := range ok {
		if err := r.Validate(); err != nil {
			t.Errorf("ok[%d]: %v", i, err)
		}
	}
	bad := []Recipe{
		{Rotate: 45},
		{Rotate: -90},
		{Adjust: Adjust{Brightness: 1.5}},
		{Adjust: Adjust{Warmth: math.NaN()}},
		{Crop: &Crop{X: 0.6, Y: 0, Width: 0.5, Height: 1}},
		{Crop: &Crop{X: 0, Y: 0, Width: 0, Height: 1}},
		{Crop: &Crop{X: -0.1, Y: 0, Width: 0.5, Height: 1}},
	}
	for i, r := range bad {
		if err := r.Validate(); !errors.Is(err, ErrInvalidRecipe) {
			t.Errorf("bad[%d]: got %v", i, err)
		}
	}
	if !(Recipe{Crop: &Crop{Width: 1, Height: 1}}).IsNoop() || (Recipe{Rotate: 90}).IsNoop() {
		t.Error("IsNoop")
	}
}

// numbered 는 픽셀마다 다른 값을 넣은 w x h 이미지다 (R=x, G=y).
func numbered(w, h int) *image.NRGBA {
	img := image.NewNRGBA(image.Rect(0, 0, w, h))
	for y := range h {
		for x := range w {
			img.SetNRGBA(x, y, color.NRGBA{uint8(x), uint8(y), 0, 255})
		}
	}
	return img
}

func at(img *image.NRGBA, x, y int) [2]uint8 {
	c := img.NRGBAAt(x, y)
	return [2]uint8{c.R, c.G}
}

func TestExifOrientations(t *testing.T) {
	src := numbered(3, 2) // 가로 3, 세로 2
	// 각 방향 값에서 똑바로 세운 이미지의 왼쪽 위 픽셀이 원본의 어디였는지와 결과 크기.
	cases := []struct {
		v       int
		w, h    int
		topLeft [2]uint8
	}{
		{1, 3, 2, [2]uint8{0, 0}},
		{2, 3, 2, [2]uint8{2, 0}}, // 좌우 반전
		{3, 3, 2, [2]uint8{2, 1}}, // 180°
		{4, 3, 2, [2]uint8{0, 1}}, // 상하 반전
		{5, 2, 3, [2]uint8{0, 0}}, // 전치
		{6, 2, 3, [2]uint8{0, 1}}, // 시계 90°
		{7, 2, 3, [2]uint8{2, 1}}, // 반대 전치
		{8, 2, 3, [2]uint8{2, 0}}, // 반시계 90°
	}
	for _, c := range cases {
		out := exifOrient(c.v).apply(src)
		if out.Rect.Dx() != c.w || out.Rect.Dy() != c.h {
			t.Errorf("orientation %d: size %v", c.v, out.Rect)
			continue
		}
		if got := at(out, 0, 0); got != c.topLeft {
			t.Errorf("orientation %d: top-left %v want %v", c.v, got, c.topLeft)
		}
	}
	// 전치(5)는 (x, y) → (y, x)
	out := exifOrient(5).apply(src)
	if at(out, 1, 2) != [2]uint8{2, 1} {
		t.Errorf("transpose: %v", at(out, 1, 2))
	}
}

func allOrients() []orient {
	var all []orient
	for _, f := range []bool{false, true} {
		for r := range 4 {
			all = append(all, orient{flip: f, rot: r})
		}
	}
	return all
}

func TestOrientComposeMatchesSequential(t *testing.T) {
	src := numbered(4, 3)
	for _, a := range allOrients() {
		for _, b := range allOrients() {
			seq := b.apply(a.apply(src))
			one := a.then(b).apply(src)
			if !bytes.Equal(seq.Pix, one.Pix) || seq.Rect != one.Rect {
				t.Fatalf("%+v then %+v = %+v differs from sequential", a, b, a.then(b))
			}
		}
	}
}

func TestUserOrientIsRotateThenFlip(t *testing.T) {
	src := numbered(4, 3)
	flip := orient{flip: true}
	for _, deg := range []int{0, 90, 180, 270} {
		rot := orient{rot: deg / 90}
		want := flip.apply(rot.apply(src))
		got := userOrient(deg, true).apply(src)
		if !bytes.Equal(want.Pix, got.Pix) {
			t.Errorf("rotate %d + flip mismatch", deg)
		}
	}
}

// exifSegment 는 방향 값 하나만 든 APP1 EXIF 세그먼트를 만든다.
func exifSegment(bo binary.ByteOrder, orientation uint16) []byte {
	tiff := make([]byte, 8+2+12+4)
	if bo == binary.LittleEndian {
		copy(tiff, "II")
	} else {
		copy(tiff, "MM")
	}
	bo.PutUint16(tiff[2:], 42)
	bo.PutUint32(tiff[4:], 8)
	bo.PutUint16(tiff[8:], 1)
	e := tiff[10:]
	bo.PutUint16(e[0:], 0x0112)
	bo.PutUint16(e[2:], 3)
	bo.PutUint32(e[4:], 1)
	bo.PutUint16(e[8:], orientation)
	body := append([]byte("Exif\x00\x00"), tiff...)
	seg := []byte{0xFF, 0xE1, 0, 0}
	binary.BigEndian.PutUint16(seg[2:], uint16(len(body)+2))
	return append(seg, body...)
}

func iccSegment() []byte {
	body := append([]byte("ICC_PROFILE\x00\x01\x01"), []byte("fake-profile")...)
	seg := []byte{0xFF, 0xE2, 0, 0}
	binary.BigEndian.PutUint16(seg[2:], uint16(len(body)+2))
	return append(seg, body...)
}

func encodeJPEG(t *testing.T, img image.Image, segments ...[]byte) []byte {
	t.Helper()
	var buf bytes.Buffer
	if err := jpeg.Encode(&buf, img, &jpeg.Options{Quality: 95}); err != nil {
		t.Fatal(err)
	}
	return insertSegments(buf.Bytes(), segments)
}

func encodePNG(t *testing.T, img image.Image) []byte {
	t.Helper()
	var buf bytes.Buffer
	if err := png.Encode(&buf, img); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

func solid(w, h int, c color.NRGBA) *image.NRGBA {
	img := image.NewNRGBA(image.Rect(0, 0, w, h))
	for i := 0; i < len(img.Pix); i += 4 {
		img.Pix[i], img.Pix[i+1], img.Pix[i+2], img.Pix[i+3] = c.R, c.G, c.B, c.A
	}
	return img
}

func TestReadJPEGMeta(t *testing.T) {
	for _, bo := range []binary.ByteOrder{binary.LittleEndian, binary.BigEndian} {
		data := encodeJPEG(t, solid(8, 8, color.NRGBA{100, 100, 100, 255}), exifSegment(bo, 6), iccSegment())
		meta := readJPEGMeta(data)
		if meta.Orientation != 6 {
			t.Fatalf("%v: orientation %d", bo, meta.Orientation)
		}
		if len(meta.segments) != 2 {
			t.Fatalf("%v: %d segments", bo, len(meta.segments))
		}
		// 옮길 EXIF 의 방향 값은 1 로 바뀌어 있어야 한다.
		if o, _ := exifOrientation(meta.segments[0][10:]); o != 1 {
			t.Fatalf("%v: patched orientation %d", bo, o)
		}
	}
	if m := readJPEGMeta([]byte("not a jpeg")); m.Orientation != 1 || m.segments != nil {
		t.Fatalf("garbage: %+v", m)
	}
	// 길이가 잘린 세그먼트에서도 멈추지 않는다.
	broken := []byte{0xFF, 0xD8, 0xFF, 0xE1, 0xFF, 0xFF, 'E', 'x'}
	if m := readJPEGMeta(broken); m.Orientation != 1 {
		t.Fatalf("broken: %+v", m)
	}
}

func TestRenderAppliesExifOrientationAndKeepsMeta(t *testing.T) {
	// 가로 40 x 세로 20, 방향 6(시계 90°) → 똑바로 세우면 20 x 40.
	src := solid(40, 20, color.NRGBA{120, 130, 140, 255})
	data := encodeJPEG(t, src, exifSegment(binary.LittleEndian, 6), iccSegment())

	out, err := Render(data, "image/jpeg", Recipe{})
	if err != nil {
		t.Fatal(err)
	}
	if out.MimeType != "image/jpeg" || out.Ext != ".jpg" || out.Width != 20 || out.Height != 40 {
		t.Fatalf("out = %s %s %dx%d", out.MimeType, out.Ext, out.Width, out.Height)
	}
	meta := readJPEGMeta(out.Data)
	if meta.Orientation != 1 || len(meta.segments) != 2 {
		t.Fatalf("meta = %d, %d segments", meta.Orientation, len(meta.segments))
	}
	img, err := jpeg.Decode(bytes.NewReader(out.Data))
	if err != nil {
		t.Fatal(err)
	}
	if b := img.Bounds(); b.Dx() != 20 || b.Dy() != 40 {
		t.Fatalf("decoded %v", b)
	}
}

func TestRenderCropRotateColorPNG(t *testing.T) {
	// 왼쪽 절반 빨강, 오른쪽 절반 파랑, 일부 투명.
	src := image.NewNRGBA(image.Rect(0, 0, 10, 4))
	for y := range 4 {
		for x := range 10 {
			c := color.NRGBA{200, 0, 0, 255}
			if x >= 5 {
				c = color.NRGBA{0, 0, 200, 128}
			}
			src.SetNRGBA(x, y, c)
		}
	}
	data := encodePNG(t, src)

	// 시계 90° → 4 x 10, 빨강은 위쪽 절반. 위 절반만 자르고 밝기를 올린다.
	out, err := Render(data, "image/png", Recipe{
		Rotate: 90,
		Crop:   &Crop{X: 0, Y: 0, Width: 1, Height: 0.5},
		Adjust: Adjust{Brightness: 0.2},
	})
	if err != nil {
		t.Fatal(err)
	}
	if out.MimeType != "image/png" || out.Width != 4 || out.Height != 5 {
		t.Fatalf("out = %s %dx%d", out.MimeType, out.Width, out.Height)
	}
	img, err := png.Decode(bytes.NewReader(out.Data))
	if err != nil {
		t.Fatal(err)
	}
	c := color.NRGBAModel.Convert(img.At(2, 2)).(color.NRGBA)
	if c != (color.NRGBA{220, 0, 0, 255}) { // 200 x 1.1
		t.Fatalf("pixel = %v", c)
	}

	// 오른쪽(투명한 파랑)을 자르면 투명도가 남아 있어야 한다.
	out, err = Render(data, "image/png", Recipe{Crop: &Crop{X: 0.5, Y: 0, Width: 0.5, Height: 1}})
	if err != nil {
		t.Fatal(err)
	}
	img, _ = png.Decode(bytes.NewReader(out.Data))
	if c := color.NRGBAModel.Convert(img.At(0, 0)).(color.NRGBA); c.A != 128 || c.B != 200 {
		t.Fatalf("alpha pixel = %v", c)
	}
}

func TestRenderRejects(t *testing.T) {
	var gifBuf bytes.Buffer
	gif.Encode(&gifBuf, solid(4, 4, color.NRGBA{0, 0, 0, 255}), nil)
	if _, err := Render(gifBuf.Bytes(), "image/gif", Recipe{}); !errors.Is(err, ErrUnsupported) {
		t.Errorf("gif: %v", err)
	}
	if _, err := Render([]byte("broken"), "image/jpeg", Recipe{}); !errors.Is(err, ErrUnsupported) {
		t.Errorf("broken jpeg: %v", err)
	}
	if _, err := Render(nil, "image/png", Recipe{Rotate: 45}); !errors.Is(err, ErrInvalidRecipe) {
		t.Errorf("bad recipe: %v", err)
	}

	// IHDR 의 크기만 아주 크게 바꾼 PNG: 디코딩 전에 막아야 한다.
	data := encodePNG(t, solid(2, 2, color.NRGBA{0, 0, 0, 255}))
	ihdr := data[8:]
	binary.BigEndian.PutUint32(ihdr[8:], 20000)
	binary.BigEndian.PutUint32(ihdr[12:], 20000)
	binary.BigEndian.PutUint32(ihdr[21:], crc32.ChecksumIEEE(ihdr[4:21]))
	if _, err := Render(data, "image/png", Recipe{}); !errors.Is(err, ErrTooLarge) {
		t.Errorf("too large: %v", err)
	}
}

// gradient 는 lo~hi 밝기의 가로 그라디언트에 색을 살짝 섞은 사진이다.
func gradient(lo, hi float64, tint [3]float64) *image.NRGBA {
	img := image.NewNRGBA(image.Rect(0, 0, 200, 100))
	for y := range 100 {
		for x := range 200 {
			v := lo + (hi-lo)*float64(x)/199
			img.SetNRGBA(x, y, color.NRGBA{
				to8(v * tint[0] * 255), to8(v * tint[1] * 255), to8(v * tint[2] * 255), 255,
			})
		}
	}
	return img
}

func TestAutoAdjust(t *testing.T) {
	// 흐릿하고 어두운 사진 → 대비와 밝기를 올린다.
	flat := encodePNG(t, gradient(0.15, 0.45, [3]float64{1, 1, 1}))
	a, err := AutoAdjust(flat, "image/png")
	if err != nil {
		t.Fatal(err)
	}
	if a.Contrast <= 0.1 || a.Brightness <= 0 || a.Warmth != 0 || a.Saturation != 0 {
		t.Errorf("flat dark: %+v", a)
	}

	// 푸르게 틀어진 사진 → 따뜻하게.
	blue := encodePNG(t, gradient(0.05, 0.95, [3]float64{0.8, 0.9, 1}))
	a, err = AutoAdjust(blue, "image/png")
	if err != nil {
		t.Fatal(err)
	}
	if a.Warmth <= 0 {
		t.Errorf("blue cast: %+v", a)
	}

	// 이미 고르게 찍힌 사진은 거의 그대로 둔다.
	good := encodePNG(t, gradient(0.01, 0.99, [3]float64{1, 1, 1}))
	a, err = AutoAdjust(good, "image/png")
	if err != nil {
		t.Fatal(err)
	}
	if math.Abs(a.Contrast) > 0.05 || math.Abs(a.Brightness) > 0.1 || a.Warmth != 0 {
		t.Errorf("well exposed: %+v", a)
	}

	// 결과는 항상 Validate 를 통과한다.
	if err := (Recipe{Adjust: a}).Validate(); err != nil {
		t.Error(err)
	}
	if _, err := AutoAdjust([]byte("x"), "image/heic"); !errors.Is(err, ErrUnsupported) {
		t.Errorf("heic: %v", err)
	}
}
