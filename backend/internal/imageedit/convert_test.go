package imageedit

import (
	"bytes"
	"encoding/binary"
	"errors"
	"image"
	"image/color"
	"image/jpeg"
	"image/png"
	"testing"

	"github.com/gen2brain/webp"
)

func TestValidateResizeAndOutput(t *testing.T) {
	ok := []Recipe{
		{Resize: &Size{Width: 1080, Height: 1350}},
		{Output: &OutputFormat{Format: FormatWebP, Quality: 80}},
		{Output: &OutputFormat{Format: FormatPNG}},
		{Output: &OutputFormat{Format: FormatJPEG}}, // 품질 0 = 기본값
	}
	for i, r := range ok {
		if err := r.Validate(); err != nil {
			t.Errorf("ok[%d]: %v", i, err)
		}
	}
	bad := []Recipe{
		{Resize: &Size{Width: 0, Height: 10}},
		{Resize: &Size{Width: MaxSide + 1, Height: 10}},
		{Resize: &Size{Width: 15000, Height: 15000}}, // MaxPixels 초과
		{Output: &OutputFormat{Format: "gif"}},
		{Output: &OutputFormat{Format: FormatJPEG, Quality: 101}},
		{Output: &OutputFormat{Format: FormatJPEG, Quality: -1}},
	}
	for i, r := range bad {
		if err := r.Validate(); !errors.Is(err, ErrInvalidRecipe) {
			t.Errorf("bad[%d]: got %v", i, err)
		}
	}
	// 형식만 바꾸거나 크기만 바꿔도 새 파일을 만든다.
	if (Recipe{Output: &OutputFormat{Format: FormatJPEG}}).IsNoop() || (Recipe{Resize: &Size{1, 1}}).IsNoop() {
		t.Error("conversion should not be a no-op")
	}
}

func TestOutputFor(t *testing.T) {
	cases := []struct {
		mime string
		in   *OutputFormat
		want OutputFormat
	}{
		{"image/jpeg", nil, OutputFormat{FormatJPEG, JPEGQuality}},
		{"image/png", nil, OutputFormat{FormatPNG, 0}},
		{"image/webp", nil, OutputFormat{FormatJPEG, JPEGQuality}},
		{"image/jpeg", &OutputFormat{Format: FormatWebP}, OutputFormat{FormatWebP, WebPQuality}},
		{"image/jpeg", &OutputFormat{Format: FormatPNG, Quality: 50}, OutputFormat{FormatPNG, 0}},
		{"image/png", &OutputFormat{Format: FormatJPEG, Quality: 70}, OutputFormat{FormatJPEG, 70}},
	}
	for _, c := range cases {
		if got := OutputFor(c.mime, c.in); got != c.want {
			t.Errorf("OutputFor(%s, %+v) = %+v, want %+v", c.mime, c.in, got, c.want)
		}
	}
}

func TestRenderCropThenResize(t *testing.T) {
	// 120 x 80 에서 가운데 60 x 80 을 잘라 30 x 40 으로 줄인다.
	src := encodePNG(t, solid(120, 80, color.NRGBA{200, 100, 50, 255}))
	out, err := Render(src, "image/png", Recipe{
		Crop:   &Crop{X: 0.25, Y: 0, Width: 0.5, Height: 1},
		Resize: &Size{Width: 30, Height: 40},
	})
	if err != nil {
		t.Fatal(err)
	}
	if out.Width != 30 || out.Height != 40 || out.MimeType != "image/png" {
		t.Fatalf("out = %dx%d %s", out.Width, out.Height, out.MimeType)
	}
	img, err := png.Decode(bytes.NewReader(out.Data))
	if err != nil {
		t.Fatal(err)
	}
	if b := img.Bounds(); b.Dx() != 30 || b.Dy() != 40 {
		t.Fatalf("decoded = %v", b)
	}
	// 단색은 크기를 바꿔도 같은 색이다.
	if c := color.NRGBAModel.Convert(img.At(15, 20)).(color.NRGBA); c != (color.NRGBA{200, 100, 50, 255}) {
		t.Errorf("color = %v", c)
	}

	// 키우기도 된다.
	out, err = Render(src, "image/png", Recipe{Resize: &Size{Width: 240, Height: 160}})
	if err != nil || out.Width != 240 || out.Height != 160 {
		t.Fatalf("upscale = %dx%d, %v", out.Width, out.Height, err)
	}
}

func TestRenderResizeBeforeFrame(t *testing.T) {
	// 프레임은 줄인 사진 바깥에 둘러진다 (60x40 → 30x20, 여백 1, 아래 띠 2 → 32x23).
	src := encodeJPEG(t, solid(60, 40, color.NRGBA{90, 90, 90, 255}))
	plain, err := Render(src, "image/jpeg", Recipe{Resize: &Size{30, 20}})
	if err != nil {
		t.Fatal(err)
	}
	framed, err := Render(src, "image/jpeg", Recipe{
		Resize: &Size{30, 20},
		Frame:  &Frame{Background: "white", Camera: "Sony", Settings: "35mm"},
	})
	if err != nil {
		t.Fatal(err)
	}
	if framed.Width <= plain.Width || framed.Height <= plain.Height || plain.Width != 30 {
		t.Fatalf("plain %dx%d, framed %dx%d", plain.Width, plain.Height, framed.Width, framed.Height)
	}
}

func TestRenderConvertFormats(t *testing.T) {
	exif := exifSegment(binary.BigEndian, 6)
	src := encodeJPEG(t, gradient(0.1, 0.9, [3]float64{1, 1, 1}), exif, iccSegment())

	// JPEG → WebP: 메타데이터 없이 WebP 로, 방향은 픽셀에 적용된다.
	out, err := Render(src, "image/jpeg", Recipe{Output: &OutputFormat{Format: FormatWebP, Quality: 80}})
	if err != nil {
		t.Fatal(err)
	}
	if out.MimeType != "image/webp" || out.Ext != ".webp" {
		t.Fatalf("webp out = %s %s", out.MimeType, out.Ext)
	}
	img, err := webp.Decode(bytes.NewReader(out.Data))
	if err != nil {
		t.Fatal(err)
	}
	if b := img.Bounds(); b.Dx() != out.Width || b.Dy() != out.Height {
		t.Fatalf("webp size %v vs %dx%d", b, out.Width, out.Height)
	}
	if bytes.Contains(out.Data, []byte("Exif")) {
		t.Error("webp should not carry EXIF")
	}

	// JPEG → PNG
	out, err = Render(src, "image/jpeg", Recipe{Output: &OutputFormat{Format: FormatPNG}})
	if err != nil || out.MimeType != "image/png" {
		t.Fatalf("png out = %s, %v", out.MimeType, err)
	}
	if _, err := png.Decode(bytes.NewReader(out.Data)); err != nil {
		t.Fatal(err)
	}

	// JPEG 품질을 낮추면 파일이 작아지고, EXIF·ICC 는 그대로 옮겨진다.
	hi, err := Render(src, "image/jpeg", Recipe{Output: &OutputFormat{Format: FormatJPEG, Quality: 100}})
	if err != nil {
		t.Fatal(err)
	}
	lo, err := Render(src, "image/jpeg", Recipe{Output: &OutputFormat{Format: FormatJPEG, Quality: 30}})
	if err != nil {
		t.Fatal(err)
	}
	if len(lo.Data) >= len(hi.Data) {
		t.Errorf("quality 30 (%d B) should be smaller than 100 (%d B)", len(lo.Data), len(hi.Data))
	}
	if m := readJPEGMeta(lo.Data); m.Orientation != 1 || len(m.segments) != 2 {
		t.Errorf("jpeg meta = %+v", m)
	}
}

func TestRenderTransparentPNGToJPEGIsWhite(t *testing.T) {
	src := encodePNG(t, solid(10, 10, color.NRGBA{0, 0, 0, 0}))
	out, err := Render(src, "image/png", Recipe{Output: &OutputFormat{Format: FormatJPEG}})
	if err != nil {
		t.Fatal(err)
	}
	img, err := jpeg.Decode(bytes.NewReader(out.Data))
	if err != nil {
		t.Fatal(err)
	}
	r, g, b, _ := img.At(5, 5).RGBA()
	if r>>8 < 250 || g>>8 < 250 || b>>8 < 250 {
		t.Errorf("transparent should become white, got %d %d %d", r>>8, g>>8, b>>8)
	}
	var _ image.Image = img
}
