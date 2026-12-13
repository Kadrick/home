package preview

import (
	"bytes"
	"encoding/binary"
	"errors"
	"hash/crc32"
	"image"
	"image/color"
	"image/jpeg"
	"image/png"
	"testing"
)

// twoTone 은 왼쪽 절반은 빨강, 오른쪽 절반은 파랑인 w×h 이미지다.
func twoTone(w, h int) *image.RGBA {
	img := image.NewRGBA(image.Rect(0, 0, w, h))
	for y := range h {
		for x := range w {
			c := color.RGBA{220, 20, 20, 255}
			if x >= w/2 {
				c = color.RGBA{20, 20, 220, 255}
			}
			img.SetRGBA(x, y, c)
		}
	}
	return img
}

func encodeJPEG(t *testing.T, img image.Image) []byte {
	t.Helper()
	var buf bytes.Buffer
	if err := jpeg.Encode(&buf, img, &jpeg.Options{Quality: 95}); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

// exifSegment 는 Orientation 과 (가짜) GPS 정보 문자열을 담은 APP1 세그먼트를 만든다.
func exifSegment(orient uint16, secret string) []byte {
	le := binary.LittleEndian
	tiff := []byte("II*\x00")
	tiff = le.AppendUint32(tiff, 8) // IFD0 위치
	tiff = le.AppendUint16(tiff, 2) // 엔트리 2개
	// Orientation SHORT 1개
	tiff = le.AppendUint16(tiff, 0x0112)
	tiff = le.AppendUint16(tiff, 3)
	tiff = le.AppendUint32(tiff, 1)
	tiff = le.AppendUint16(tiff, orient)
	tiff = le.AppendUint16(tiff, 0)
	// ImageDescription ASCII (위치처럼 새면 안 되는 정보 대신)
	strOff := 8 + 2 + 2*12 + 4
	tiff = le.AppendUint16(tiff, 0x010E)
	tiff = le.AppendUint16(tiff, 2)
	tiff = le.AppendUint32(tiff, uint32(len(secret)+1))
	tiff = le.AppendUint32(tiff, uint32(strOff))
	tiff = le.AppendUint32(tiff, 0) // 다음 IFD 없음
	tiff = append(tiff, secret...)
	tiff = append(tiff, 0)

	body := append(append([]byte{}, exifHeader...), tiff...)
	seg := []byte{0xFF, 0xE1}
	seg = binary.BigEndian.AppendUint16(seg, uint16(len(body)+2))
	return append(seg, body...)
}

func iccSegment(profile string) []byte {
	body := append(append([]byte{}, iccHeader...), 1, 1)
	body = append(body, profile...)
	seg := []byte{0xFF, 0xE2}
	seg = binary.BigEndian.AppendUint16(seg, uint16(len(body)+2))
	return append(seg, body...)
}

func decodeJPEG(t *testing.T, data []byte) image.Image {
	t.Helper()
	img, err := jpeg.Decode(bytes.NewReader(data))
	if err != nil {
		t.Fatalf("파생본이 올바른 JPEG 이 아닙니다: %v", err)
	}
	return img
}

func isRed(c color.Color) bool {
	r, g, b, _ := c.RGBA()
	return r>>8 > 150 && g>>8 < 90 && b>>8 < 90
}

func isBlue(c color.Color) bool {
	r, g, b, _ := c.RGBA()
	return b>>8 > 150 && r>>8 < 90 && g>>8 < 90
}

func TestGenerateResizesBothVariants(t *testing.T) {
	set, err := Generate(encodeJPEG(t, twoTone(3000, 1500)), "image/jpeg")
	if err != nil {
		t.Fatal(err)
	}
	if set.Display.Width != 2048 || set.Display.Height != 1024 {
		t.Errorf("display = %dx%d, want 2048x1024", set.Display.Width, set.Display.Height)
	}
	if set.Thumb.Width != 640 || set.Thumb.Height != 320 {
		t.Errorf("thumb = %dx%d, want 640x320", set.Thumb.Width, set.Thumb.Height)
	}
	for name, im := range map[string]Image{"display": set.Display, "thumb": set.Thumb} {
		got := decodeJPEG(t, im.Data).Bounds()
		if got.Dx() != im.Width || got.Dy() != im.Height {
			t.Errorf("%s: 실제 크기 %v 가 기록한 크기 %dx%d 와 다릅니다", name, got, im.Width, im.Height)
		}
	}
}

func TestGenerateDoesNotUpscale(t *testing.T) {
	set, err := Generate(encodeJPEG(t, twoTone(300, 500)), "image/jpeg")
	if err != nil {
		t.Fatal(err)
	}
	if set.Display.Width != 300 || set.Display.Height != 500 || set.Thumb.Width != 300 {
		t.Errorf("작은 원본은 크기를 그대로 둬야 합니다: display %dx%d thumb %dx%d",
			set.Display.Width, set.Display.Height, set.Thumb.Width, set.Thumb.Height)
	}
}

func TestGenerateAppliesOrientationAndStripsEXIF(t *testing.T) {
	const secret = "GPS 37.5665N 126.9780E home"
	src := encodeJPEG(t, twoTone(400, 200))
	src = insertSegments(src, [][]byte{exifSegment(6, secret), iccSegment("fake-display-p3")})

	set, err := Generate(src, "image/jpeg")
	if err != nil {
		t.Fatal(err)
	}
	for name, im := range map[string]Image{"display": set.Display, "thumb": set.Thumb} {
		// 시계 방향 90° → 세로 사진이 되고, 원래 왼쪽(빨강)이 위로 간다.
		if im.Width != 200 || im.Height != 400 {
			t.Fatalf("%s = %dx%d, want 200x400", name, im.Width, im.Height)
		}
		img := decodeJPEG(t, im.Data)
		if top := img.At(100, 20); !isRed(top) {
			t.Errorf("%s: 위쪽이 빨강이어야 합니다, got %v", name, top)
		}
		if bottom := img.At(100, 380); !isBlue(bottom) {
			t.Errorf("%s: 아래쪽이 파랑이어야 합니다, got %v", name, bottom)
		}
		if bytes.Contains(im.Data, []byte(secret)) || bytes.Contains(im.Data, exifHeader) {
			t.Errorf("%s: EXIF 가 파생본에 남아 있습니다", name)
		}
		if !bytes.Contains(im.Data, []byte("fake-display-p3")) {
			t.Errorf("%s: ICC 색 프로필이 옮겨지지 않았습니다", name)
		}
		if m := readJPEGMeta(im.Data); m.orientation != 1 {
			t.Errorf("%s: 파생본 방향 값 = %d, want 1", name, m.orientation)
		}
	}
}

func TestOrientationAll(t *testing.T) {
	// 2×1 이미지 [A B] 를 각 방향으로 돌렸을 때 A 의 위치.
	a := color.RGBA{255, 0, 0, 255}
	src := image.NewRGBA(image.Rect(0, 0, 2, 1))
	src.SetRGBA(0, 0, a)
	src.SetRGBA(1, 0, color.RGBA{0, 0, 255, 255})
	cases := []struct {
		o      orientation
		w, h   int
		ax, ay int
	}{
		{1, 2, 1, 0, 0}, {2, 2, 1, 1, 0}, {3, 2, 1, 1, 0}, {4, 2, 1, 0, 0},
		{5, 1, 2, 0, 0}, {6, 1, 2, 0, 0}, {7, 1, 2, 0, 1}, {8, 1, 2, 0, 1},
	}
	for _, c := range cases {
		got := c.o.apply(src)
		if got.Rect.Dx() != c.w || got.Rect.Dy() != c.h {
			t.Errorf("orientation %d: size %v, want %dx%d", c.o, got.Rect, c.w, c.h)
			continue
		}
		if got.RGBAAt(c.ax, c.ay) != a {
			t.Errorf("orientation %d: A 가 (%d,%d) 에 있어야 합니다", c.o, c.ax, c.ay)
		}
	}
}

func TestGeneratePNGWithAlphaGetsWhiteBackground(t *testing.T) {
	img := image.NewNRGBA(image.Rect(0, 0, 50, 50)) // 완전히 투명
	var buf bytes.Buffer
	if err := png.Encode(&buf, img); err != nil {
		t.Fatal(err)
	}
	set, err := Generate(buf.Bytes(), "image/png")
	if err != nil {
		t.Fatal(err)
	}
	r, g, b, _ := decodeJPEG(t, set.Thumb.Data).At(25, 25).RGBA()
	if r>>8 < 240 || g>>8 < 240 || b>>8 < 240 {
		t.Errorf("투명한 부분은 흰색이어야 합니다, got %d %d %d", r>>8, g>>8, b>>8)
	}
}

func TestGenerateRejects(t *testing.T) {
	if _, err := Generate([]byte("not an image"), "image/heic"); !errors.Is(err, ErrUnsupported) {
		t.Errorf("HEIC: err = %v, want ErrUnsupported", err)
	}
	if _, err := Generate([]byte("garbage"), "image/jpeg"); !errors.Is(err, ErrUnsupported) {
		t.Errorf("깨진 JPEG: err = %v, want ErrUnsupported", err)
	}
	if _, err := Generate(hugePNGHeader(20000, 20000), "image/png"); !errors.Is(err, ErrTooLarge) {
		t.Errorf("4억 픽셀 PNG: err = %v, want ErrTooLarge", err)
	}
	if Supported("video/mp4") || !Supported("image/webp") {
		t.Error("Supported 결과가 이상합니다")
	}
}

// hugePNGHeader 는 헤더만 w×h 라고 주장하는 PNG 다 (디코딩 전에 막히는지 확인용).
func hugePNGHeader(w, h uint32) []byte {
	out := []byte("\x89PNG\r\n\x1a\n")
	ihdr := binary.BigEndian.AppendUint32([]byte("IHDR"), w)
	ihdr = binary.BigEndian.AppendUint32(ihdr, h)
	ihdr = append(ihdr, 8, 2, 0, 0, 0) // 8bit RGB
	out = binary.BigEndian.AppendUint32(out, 13)
	out = append(out, ihdr...)
	return binary.BigEndian.AppendUint32(out, crc32.ChecksumIEEE(ihdr))
}

func TestFitWithin(t *testing.T) {
	cases := [][5]int{
		{6000, 4000, 2048, 2048, 1365},
		{4000, 6000, 2048, 1365, 2048},
		{100, 50, 2048, 100, 50},
		{10000, 1, 640, 640, 1},
	}
	for _, c := range cases {
		w, h := fitWithin(c[0], c[1], c[2])
		if w != c[3] || h != c[4] {
			t.Errorf("fitWithin(%d,%d,%d) = %d,%d want %d,%d", c[0], c[1], c[2], w, h, c[3], c[4])
		}
	}
}

func BenchmarkGenerate24MP(b *testing.B) {
	var buf bytes.Buffer
	jpeg.Encode(&buf, twoTone(6000, 4000), &jpeg.Options{Quality: 90})
	data := buf.Bytes()
	b.ResetTimer()
	for range b.N {
		if _, err := Generate(data, "image/jpeg"); err != nil {
			b.Fatal(err)
		}
	}
}
