package httpapi_test

import (
	"net/http"
	"net/url"
	"slices"
	"testing"

	"github.com/Kadrick/home/backend/internal/exifmeta/exiftest"
)

type photoJSON struct {
	ID       string  `json:"id"`
	Name     string  `json:"name"`
	Type     string  `json:"type"`
	MimeType string  `json:"mimeType"`
	TakenAt  *string `json:"takenAt"`
	Camera   *struct {
		DeviceID string `json:"deviceId"`
		Label    string `json:"label"`
		Make     string `json:"make"`
		Model    string `json:"model"`
	} `json:"camera"`
	Width       *int `json:"width"`
	Height      *int `json:"height"`
	Orientation *int `json:"orientation"`
	Exif        *struct {
		Lens         string  `json:"lens"`
		ISO          int     `json:"iso"`
		ExposureTime string  `json:"exposureTime"`
		FNumber      float64 `json:"fNumber"`
		FocalLength  float64 `json:"focalLength"`
	} `json:"exif"`
	Location *struct {
		Lat float64 `json:"lat"`
		Lon float64 `json:"lon"`
	} `json:"location"`
}

type photoListJSON struct {
	Items      []photoJSON `json:"items"`
	NextCursor *string     `json:"nextCursor"`
}

var (
	sonyJPEG = exiftest.Photo{
		Make: "SONY", Model: "ILCE-7M4", DateTimeOrig: "2024:05:01 13:45:10", OffsetTimeOrig: "+09:00",
		Orientation: 1, ISO: 400, ExposureTime: [2]uint32{1, 250}, FNumber: [2]uint32{28, 10},
		FocalLength: [2]uint32{35, 1}, LensModel: "FE 35mm F1.8",
		LatRef: "N", Lat: [3][2]uint32{{37, 1}, {33, 1}, {3600, 100}},
		LonRef: "E", Lon: [3][2]uint32{{126, 1}, {58, 1}, {4800, 100}},
	}
	sonyARW    = exiftest.Photo{Make: "SONY", Model: "ILCE-7M4", DateTimeOrig: "2023:12:13 08:00:00"}
	iphoneHEIC = exiftest.Photo{
		Make: "Apple", Model: "iPhone 15 Pro", DateTimeOrig: "2025:12:25 09:00:00", OffsetTimeOrig: "+09:00",
		Orientation: 6, PixelX: 4032, PixelY: 3024, BigEndian: true,
	}
	// 같은 날(12-13)이지만 올해 사진이라 "N년 전 오늘"에는 안 나와야 한다.
	thisYear = exiftest.Photo{Make: "Apple", Model: "iPhone 15 Pro", DateTimeOrig: "2026:12:13 00:00:01"}
)

// uploadLibrary 는 기기·날짜가 섞인 사진들을 올리고 이름 → 항목을 돌려준다.
func uploadLibrary(t *testing.T, s *testServer) map[string]photoJSON {
	t.Helper()
	resp := s.upload(t,
		file{"DSC00001.JPG", exiftest.JPEG(sonyJPEG, 32, 24)},
		file{"DSC00002.ARW", exiftest.RAW(sonyARW, 4096)},
		file{"IMG_0001.HEIC", exiftest.HEIC(iphoneHEIC, 4032, 3024)},
		file{"IMG_0002.JPG", exiftest.JPEG(thisYear, 8, 8)},
		file{"screenshot.png", pngHeader}, // EXIF 없음 → 업로드 시각으로 정렬, 기기 모름
		file{"clip.mp4", []byte("not really a video")},
	)
	if resp.StatusCode != http.StatusCreated {
		t.Fatalf("upload status = %d", resp.StatusCode)
	}
	up := decode[struct{ Items []photoJSON }](t, resp)
	out := map[string]photoJSON{}
	for _, it := range up.Items {
		out[it.Name] = it
	}
	return out
}

func names(items []photoJSON) []string {
	out := make([]string, len(items))
	for i, it := range items {
		out[i] = it.Name
	}
	return out
}

func TestUploadReadsPhotoMetadata(t *testing.T) {
	s := newTestServer(t, 10<<20)
	lib := uploadLibrary(t, s)

	jpg := lib["DSC00001.JPG"]
	if jpg.TakenAt == nil || *jpg.TakenAt != "2024-05-01T13:45:10+09:00" {
		t.Errorf("takenAt = %v", jpg.TakenAt)
	}
	if jpg.Camera == nil || jpg.Camera.DeviceID != "sony-ilce-7m4" || jpg.Camera.Label != "Sony ILCE-7M4" || jpg.Camera.Make != "SONY" {
		t.Errorf("camera = %+v", jpg.Camera)
	}
	if jpg.Width == nil || *jpg.Width != 32 || *jpg.Height != 24 {
		t.Errorf("size = %v x %v", jpg.Width, jpg.Height)
	}
	if jpg.Exif == nil || jpg.Exif.ISO != 400 || jpg.Exif.ExposureTime != "1/250" || jpg.Exif.FNumber != 2.8 || jpg.Exif.Lens != "FE 35mm F1.8" {
		t.Errorf("exif = %+v", jpg.Exif)
	}
	if jpg.Location == nil || jpg.Location.Lat != 37.56 || jpg.Location.Lon != 126.98 {
		t.Errorf("location = %+v", jpg.Location)
	}

	arw := lib["DSC00002.ARW"]
	if arw.Type != "image" || arw.MimeType != "image/x-sony-arw" {
		t.Errorf("ARW type = %s %s", arw.Type, arw.MimeType)
	}
	if arw.TakenAt == nil || *arw.TakenAt != "2023-12-13T08:00:00" { // 시간대 기록 없음
		t.Errorf("ARW takenAt = %v", arw.TakenAt)
	}

	heic := lib["IMG_0001.HEIC"]
	if heic.Camera == nil || heic.Camera.Label != "Apple iPhone 15 Pro" || heic.Orientation == nil || *heic.Orientation != 6 {
		t.Errorf("HEIC = %+v", heic)
	}
	if heic.Width == nil || *heic.Width != 4032 {
		t.Errorf("HEIC width = %v", heic.Width)
	}

	png := lib["screenshot.png"]
	if png.TakenAt != nil || png.Camera != nil || png.Exif != nil || png.Location != nil {
		t.Errorf("png without EXIF = %+v", png)
	}
	if lib["clip.mp4"].Camera != nil {
		t.Errorf("video camera = %+v", lib["clip.mp4"].Camera)
	}

	// 단건 조회에도 같은 정보가 나온다.
	one := decode[photoJSON](t, get(t, s.URL+"/api/media/"+jpg.ID))
	if one.Camera == nil || one.TakenAt == nil || *one.TakenAt != *jpg.TakenAt {
		t.Errorf("get = %+v", one)
	}
}

func TestListSortedByTakenWithPaging(t *testing.T) {
	s := newTestServer(t, 10<<20)
	uploadLibrary(t, s)

	// 촬영 시각이 없는 두 개(업로드 시각 = 지금)가 먼저, 나머지는 촬영 시각 최신순.
	var got []string
	next := ""
	for page := 0; page < 10; page++ {
		u := s.URL + "/api/media?sort=taken&limit=2"
		if next != "" {
			u += "&cursor=" + url.QueryEscape(next)
		}
		l := decode[photoListJSON](t, get(t, u))
		got = append(got, names(l.Items)...)
		if l.NextCursor == nil {
			break
		}
		next = *l.NextCursor
	}
	want := []string{"IMG_0002.JPG", "IMG_0001.HEIC", "DSC00001.JPG", "DSC00002.ARW"}
	if len(got) != 6 || !slices.Equal(got[2:], want) {
		t.Fatalf("taken order = %v, want [clip.mp4 screenshot.png (upload time)] + %v", got, want)
	}
	if !slices.Contains(got[:2], "clip.mp4") || !slices.Contains(got[:2], "screenshot.png") {
		t.Fatalf("taken order = %v", got)
	}
}

func TestListFilters(t *testing.T) {
	s := newTestServer(t, 10<<20)
	uploadLibrary(t, s)

	cases := []struct {
		query string
		want  []string
	}{
		{"device=sony-ilce-7m4&sort=taken", []string{"DSC00001.JPG", "DSC00002.ARW"}},
		{"device=apple-iphone-15-pro&sort=taken", []string{"IMG_0002.JPG", "IMG_0001.HEIC"}},
		{"device=unknown&type=image", []string{"screenshot.png"}},
		{"date=2024-05&sort=taken", []string{"DSC00001.JPG"}},
		{"date=2023-12-13", []string{"DSC00002.ARW"}},
		{"from=2023&to=2025-06&sort=taken", []string{"DSC00001.JPG", "DSC00002.ARW"}},
		{"from=2025-12-25&to=2025-12-25", []string{"IMG_0001.HEIC"}},
		{"device=nikon-z-8", []string{}},
	}
	for _, c := range cases {
		l := decode[photoListJSON](t, get(t, s.URL+"/api/media?"+c.query))
		if got := names(l.Items); !slices.Equal(got, c.want) {
			t.Errorf("%s: got %v, want %v", c.query, got, c.want)
		}
	}
}

func TestDevices(t *testing.T) {
	s := newTestServer(t, 10<<20)
	lib := uploadLibrary(t, s)

	type device struct {
		ID, Label, Make, Model string
		Count                  int
		FirstAt, LastAt        string
		CoverID                string
	}
	resp := decode[struct{ Items []device }](t, get(t, s.URL+"/api/media/devices"))
	if len(resp.Items) != 3 {
		t.Fatalf("devices = %+v", resp.Items)
	}
	// 최근에 쓴 기기부터: 기기 모름(업로드 시각 = 지금) → iPhone(2026-12-13) → Sony(2024)
	unknown, apple, sony := resp.Items[0], resp.Items[1], resp.Items[2]
	if unknown.ID != "unknown" || unknown.Count != 2 || unknown.Label != "" || unknown.CoverID != lib["screenshot.png"].ID {
		t.Errorf("unknown = %+v", unknown)
	}
	if apple.ID != "apple-iphone-15-pro" || apple.Count != 2 || apple.CoverID != lib["IMG_0002.JPG"].ID {
		t.Errorf("apple = %+v", apple)
	}
	if sony.ID != "sony-ilce-7m4" || sony.Label != "Sony ILCE-7M4" || sony.Count != 2 ||
		sony.FirstAt != "2023-12-13T08:00:00" || sony.LastAt != "2024-05-01T13:45:10" || sony.CoverID != lib["DSC00001.JPG"].ID {
		t.Errorf("sony = %+v", sony)
	}

	// 영상만 세면 영상이 있는 기기만 나온다.
	resp = decode[struct{ Items []device }](t, get(t, s.URL+"/api/media/devices?type=video"))
	if len(resp.Items) != 1 || resp.Items[0].ID != "unknown" || resp.Items[0].Count != 1 {
		t.Errorf("video devices = %+v", resp.Items)
	}
}

func TestDates(t *testing.T) {
	s := newTestServer(t, 10<<20)
	lib := uploadLibrary(t, s)

	type period struct {
		Date    string
		Count   int
		CoverID string
	}
	type datesJSON struct {
		Items      []period
		NextCursor *string
	}

	d := decode[datesJSON](t, get(t, s.URL+"/api/media/dates?group=year&device=sony-ilce-7m4"))
	if len(d.Items) != 2 || d.Items[0] != (period{"2024", 1, lib["DSC00001.JPG"].ID}) || d.Items[1] != (period{"2023", 1, lib["DSC00002.ARW"].ID}) {
		t.Errorf("sony years = %+v", d.Items)
	}

	d = decode[datesJSON](t, get(t, s.URL+"/api/media/dates?group=month&type=image&limit=2"))
	if len(d.Items) != 2 || d.NextCursor == nil {
		t.Fatalf("months page 1 = %+v", d)
	}
	rest := decode[datesJSON](t, get(t, s.URL+"/api/media/dates?group=month&type=image&limit=2&cursor="+*d.NextCursor))
	all := append(d.Items, rest.Items...)
	// 사진이 있는 달: (지금 업로드한 png 의 달), 2026-12(겹칠 수 있음), 2025-12, 2024-05, 2023-12
	var dates []string
	for _, p := range all {
		dates = append(dates, p.Date)
	}
	for _, want := range []string{"2026-12", "2025-12", "2024-05", "2023-12"} {
		if !slices.Contains(dates, want) {
			t.Errorf("months = %v, missing %s", dates, want)
		}
	}
	if !slices.IsSortedFunc(dates, func(a, b string) int { return -cmpStr(a, b) }) {
		t.Errorf("months not newest first: %v", dates)
	}

	d = decode[datesJSON](t, get(t, s.URL+"/api/media/dates?group=day&device=apple-iphone-15-pro"))
	if len(d.Items) != 2 || d.Items[0].Date != "2026-12-13" || d.Items[1].Date != "2025-12-25" {
		t.Errorf("apple days = %+v", d.Items)
	}
}

func cmpStr(a, b string) int {
	switch {
	case a < b:
		return -1
	case a > b:
		return 1
	}
	return 0
}

func TestOnThisDay(t *testing.T) {
	s := newTestServer(t, 10<<20)
	lib := uploadLibrary(t, s)

	type resp struct {
		Date  string
		Years []struct {
			Year     int
			YearsAgo int
			Items    []photoJSON
		}
	}
	r := decode[resp](t, get(t, s.URL+"/api/media/on-this-day?date=2026-12-13"))
	if r.Date != "2026-12-13" || len(r.Years) != 1 {
		t.Fatalf("on this day = %+v", r)
	}
	y := r.Years[0]
	if y.Year != 2023 || y.YearsAgo != 3 || len(y.Items) != 1 || y.Items[0].ID != lib["DSC00002.ARW"].ID {
		t.Errorf("year group = %+v", y)
	}

	r = decode[resp](t, get(t, s.URL+"/api/media/on-this-day?date=2027-12-25&type=image"))
	// 촬영 날짜 없는 사진은 업로드한 날(오늘)로 묶여서, 12월 25일에 테스트를 돌리면 올해 묶음이 하나 더 있다.
	last := len(r.Years) - 1
	if last < 0 || r.Years[last].Year != 2025 || r.Years[last].YearsAgo != 2 || len(r.Years[last].Items) != 1 {
		t.Errorf("2027-12-25 = %+v", r)
	}

	r = decode[resp](t, get(t, s.URL+"/api/media/on-this-day?date=2026-01-01"))
	if r.Years == nil || len(r.Years) != 0 {
		t.Errorf("empty day should give years: [], got %+v", r.Years)
	}

	// date 를 빼면 서버의 오늘 날짜를 쓴다.
	r = decode[resp](t, get(t, s.URL+"/api/media/on-this-day"))
	if len(r.Date) != 10 {
		t.Errorf("default date = %q", r.Date)
	}
}

func TestPhotoAPIBadParams(t *testing.T) {
	s := newTestServer(t, 10<<20)
	for _, c := range []struct{ path, code string }{
		{"/api/media?sort=random", "invalid_sort"},
		{"/api/media?device=Sony%20A7", "invalid_device"},
		{"/api/media?date=2024-13", "invalid_date"},
		{"/api/media?from=yesterday", "invalid_date"},
		{"/api/media?sort=taken&cursor=!!!", "invalid_cursor"},
		{"/api/media/devices?type=photo", "invalid_type"},
		{"/api/media/dates?group=week", "invalid_group"},
		{"/api/media/dates?cursor=abc", "invalid_cursor"},
		{"/api/media/dates?limit=0", "invalid_limit"},
		{"/api/media/on-this-day?date=12-13", "invalid_date"},
	} {
		resp := get(t, s.URL+c.path)
		if resp.StatusCode != http.StatusBadRequest {
			t.Errorf("%s: status = %d", c.path, resp.StatusCode)
		}
		if e := decode[errJSON](t, resp); e.Error.Code != c.code {
			t.Errorf("%s: code = %q, want %q", c.path, e.Error.Code, c.code)
		}
	}
}
