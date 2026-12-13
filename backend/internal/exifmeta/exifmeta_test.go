package exifmeta_test

import (
	"bytes"
	"errors"
	"math/rand/v2"
	"testing"

	"github.com/Kadrick/home/backend/internal/exifmeta"
	"github.com/Kadrick/home/backend/internal/exifmeta/exiftest"
)

func extract(t *testing.T, data []byte) exifmeta.Meta {
	t.Helper()
	m, err := exifmeta.Extract(bytes.NewReader(data), int64(len(data)))
	if err != nil {
		t.Fatalf("Extract: %v", err)
	}
	return m
}

var sony = exiftest.Photo{
	Make: "SONY", Model: "ILCE-7M4",
	DateTimeOrig: "2024:05:01 13:45:10", OffsetTimeOrig: "+09:00",
	Orientation: 1, ISO: 400,
	ExposureTime: [2]uint32{10, 2500}, FNumber: [2]uint32{28, 10}, FocalLength: [2]uint32{35, 1},
	LensModel: "FE 35mm F1.8",
	LatRef:    "N", Lat: [3][2]uint32{{37, 1}, {33, 1}, {3600, 100}},
	LonRef: "E", Lon: [3][2]uint32{{126, 1}, {58, 1}, {4800, 100}},
}

var iphone = exiftest.Photo{
	Make: "Apple", Model: "iPhone 15 Pro",
	DateTimeOrig: "2025:12:25 09:00:00", OffsetTimeOrig: "+09:00",
	Orientation: 6, ISO: 50,
	ExposureTime: [2]uint32{1, 120}, FNumber: [2]uint32{178, 100}, FocalLength: [2]uint32{6765, 1000},
	LensModel: "iPhone 15 Pro back triple camera 6.765mm f/1.78",
	PixelX:    4032, PixelY: 3024,
	BigEndian: true,
}

func TestJPEG(t *testing.T) {
	m := extract(t, exiftest.JPEG(sony, 64, 48))
	want := exifmeta.Meta{
		Make: "SONY", Model: "ILCE-7M4",
		TakenAt: "2024-05-01T13:45:10", TakenOffset: "+09:00",
		Width: 64, Height: 48, Orientation: 1,
		LensModel: "FE 35mm F1.8", ISO: 400, ExposureTime: "1/250", FNumber: 2.8, FocalLength: 35,
		GPS: &exifmeta.GPS{Lat: 37.56, Lon: 126.98},
	}
	assertMeta(t, m, want)
}

func TestSonyARW(t *testing.T) {
	// ARW 는 리틀 엔디언 TIFF 다. 센서 데이터가 뒤에 길게 붙어 있어도 앞부분만 읽는다.
	p := sony
	p.LatRef = "" // 위치 정보가 없는 사진
	m := extract(t, exiftest.RAW(p, 1<<20))
	if m.Make != "SONY" || m.Model != "ILCE-7M4" || m.TakenAt != "2024-05-01T13:45:10" || m.TakenOffset != "+09:00" {
		t.Fatalf("got %+v", m)
	}
	if m.GPS != nil {
		t.Fatalf("GPS = %+v, want nil", m.GPS)
	}
}

func TestIPhoneHEIC(t *testing.T) {
	m := extract(t, exiftest.HEIC(iphone, 4032, 3024))
	want := exifmeta.Meta{
		Make: "Apple", Model: "iPhone 15 Pro",
		TakenAt: "2025-12-25T09:00:00", TakenOffset: "+09:00",
		Width: 4032, Height: 3024, Orientation: 6,
		LensModel: iphone.LensModel, ISO: 50, ExposureTime: "1/120", FNumber: 1.8, FocalLength: 6.8,
	}
	assertMeta(t, m, want)
}

func TestPNG(t *testing.T) {
	m := extract(t, exiftest.PNG(exiftest.Photo{Make: "Google", Model: "Pixel 8", DateTimeOrig: "2023:01:02 03:04:05"}))
	if m.Model != "Pixel 8" || m.TakenAt != "2023-01-02T03:04:05" || m.TakenOffset != "" || m.Width != 1 {
		t.Fatalf("got %+v", m)
	}
}

func TestNoMetadata(t *testing.T) {
	for name, data := range map[string][]byte{
		"empty": nil,
		"text":  []byte("hello world, not an image"),
		"mp4":   append([]byte{0, 0, 0, 16}, []byte("ftypisom\x00\x00\x00\x00")...),
	} {
		t.Run(name, func(t *testing.T) {
			_, err := exifmeta.Extract(bytes.NewReader(data), int64(len(data)))
			if !errors.Is(err, exifmeta.ErrNoMetadata) && err == nil {
				t.Fatalf("err = %v, want error", err)
			}
		})
	}
}

func TestBadDates(t *testing.T) {
	for _, s := range []string{"0000:00:00 00:00:00", "    :  :     :  :  ", "2024:13:01 00:00:00", "garbage"} {
		m, _ := exifmeta.Extract(bytes.NewReader(exiftest.RAW(exiftest.Photo{Make: "X", DateTimeOrig: s}, 0)), 1000)
		if m.TakenAt != "" {
			t.Errorf("%q: TakenAt = %q, want empty", s, m.TakenAt)
		}
	}
}

// 깨진 파일을 넣어도 패닉 없이 끝나야 한다.
func TestCorruptedInputsDoNotPanic(t *testing.T) {
	seeds := [][]byte{
		exiftest.JPEG(sony, 8, 8),
		exiftest.RAW(sony, 0),
		exiftest.HEIC(iphone, 100, 100),
		exiftest.PNG(sony),
	}
	rng := rand.New(rand.NewPCG(1, 2))
	for _, seed := range seeds {
		for i := 0; i < 2000; i++ {
			data := bytes.Clone(seed)
			for range 1 + rng.IntN(8) {
				data[rng.IntN(len(data))] = byte(rng.IntN(256))
			}
			if rng.IntN(4) == 0 {
				data = data[:rng.IntN(len(data))]
			}
			exifmeta.Extract(bytes.NewReader(data), int64(len(data)))
		}
	}
}

func FuzzExtract(f *testing.F) {
	f.Add(exiftest.JPEG(sony, 4, 4))
	f.Add(exiftest.RAW(iphone, 0))
	f.Add(exiftest.HEIC(iphone, 10, 10))
	f.Fuzz(func(t *testing.T, data []byte) {
		exifmeta.Extract(bytes.NewReader(data), int64(len(data)))
	})
}

func TestDevice(t *testing.T) {
	cases := []struct{ make, model, label, key string }{
		{"SONY", "ILCE-7M4", "Sony ILCE-7M4", "sony-ilce-7m4"},
		{"Apple", "iPhone 15 Pro", "Apple iPhone 15 Pro", "apple-iphone-15-pro"},
		{"Canon", "Canon EOS R5", "Canon EOS R5", "canon-eos-r5"},
		{"NIKON CORPORATION", "NIKON Z 6_2", "NIKON Z 6_2", "nikon-z-6-2"},
		{"samsung", "SM-S918N", "Samsung SM-S918N", "samsung-sm-s918n"},
		{"", "", "", ""},
		{"  FUJIFILM ", " X-T5  ", "Fujifilm X-T5", "fujifilm-x-t5"},
	}
	for _, c := range cases {
		if got := exifmeta.DeviceLabel(c.make, c.model); got != c.label {
			t.Errorf("DeviceLabel(%q, %q) = %q, want %q", c.make, c.model, got, c.label)
		}
		if got := exifmeta.DeviceKey(c.make, c.model); got != c.key {
			t.Errorf("DeviceKey(%q, %q) = %q, want %q", c.make, c.model, got, c.key)
		}
	}
}

func assertMeta(t *testing.T, got, want exifmeta.Meta) {
	t.Helper()
	gg, wg := got.GPS, want.GPS
	got.GPS, want.GPS = nil, nil
	if got != want {
		t.Errorf("meta mismatch\n got: %+v\nwant: %+v", got, want)
	}
	if (gg == nil) != (wg == nil) || gg != nil && *gg != *wg {
		t.Errorf("GPS = %+v, want %+v", gg, wg)
	}
}
