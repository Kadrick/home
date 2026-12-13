package httpapi_test

import (
	"net/http"
	"testing"
)

type randomJSON struct {
	Item       mediaJSON `json:"item"`
	ContentURL string    `json:"contentUrl"`
}

func TestRandomRecommendation(t *testing.T) {
	s := newTestServer(t, 10<<20)

	resp := get(t, s.URL+"/api/recommendations/random")
	if resp.StatusCode != http.StatusNotFound {
		t.Fatalf("empty library status = %d, want 404", resp.StatusCode)
	}
	if e := decode[errJSON](t, resp); e.Error.Code != "no_media" {
		t.Errorf("error code = %q", e.Error.Code)
	}

	up := s.upload(t,
		file{"a.png", pngHeader},
		file{"b.png", pngHeader},
		file{"clip.mp4", []byte("video")},
	)
	if up.StatusCode != http.StatusCreated {
		t.Fatalf("upload status = %d", up.StatusCode)
	}
	up.Body.Close()

	// 기본은 이미지만, 그리고 같은 기기에는 바로 같은 걸 주지 않는다.
	seen := map[string]bool{}
	prev := ""
	for range 6 {
		resp := get(t, s.URL+"/api/recommendations/random?device=wall")
		if resp.StatusCode != http.StatusOK {
			t.Fatalf("status = %d", resp.StatusCode)
		}
		if cc := resp.Header.Get("Cache-Control"); cc != "no-store" {
			t.Errorf("Cache-Control = %q", cc)
		}
		r := decode[randomJSON](t, resp)
		if r.Item.Type != "image" {
			t.Fatalf("type = %q, want image", r.Item.Type)
		}
		if r.ContentURL != "/api/media/"+r.Item.ID+"/content" {
			t.Errorf("contentUrl = %q", r.ContentURL)
		}
		if r.Item.ID == prev {
			t.Fatalf("%s repeated immediately", r.Item.ID)
		}
		prev = r.Item.ID
		seen[r.Item.ID] = true
	}
	if len(seen) != 2 {
		t.Errorf("saw %d images, want 2", len(seen))
	}

	resp = get(t, s.URL+"/api/recommendations/random?type=video")
	if r := decode[randomJSON](t, resp); r.Item.Name != "clip.mp4" {
		t.Errorf("video pick = %+v", r.Item)
	}
}

func TestRandomRecommendationContentRedirects(t *testing.T) {
	s := newTestServer(t, 10<<20)
	up := s.upload(t, file{"a.png", pngHeader})
	item := decode[struct{ Items []mediaJSON }](t, up).Items[0]

	client := &http.Client{CheckRedirect: func(*http.Request, []*http.Request) error {
		return http.ErrUseLastResponse
	}}
	resp, err := client.Get(s.URL + "/api/recommendations/random/content?device=wall")
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if resp.StatusCode != http.StatusFound {
		t.Fatalf("status = %d, want 302", resp.StatusCode)
	}
	if loc := resp.Header.Get("Location"); loc != "/api/media/"+item.ID+"/content" {
		t.Errorf("Location = %q", loc)
	}

	// 리다이렉트를 따라가면 이미지 원본이 온다. <img src> 에 바로 쓸 수 있다.
	resp = get(t, s.URL+"/api/recommendations/random/content")
	resp.Body.Close()
	if resp.StatusCode != http.StatusOK || resp.Header.Get("Content-Type") != "image/png" {
		t.Errorf("followed: status %d, type %q", resp.StatusCode, resp.Header.Get("Content-Type"))
	}
}

func TestRandomRecommendationBadParams(t *testing.T) {
	s := newTestServer(t, 10<<20)
	cases := map[string]string{
		"?type=gif":            "invalid_type",
		"?device=" + "a%20b":   "invalid_device",
		"?device=" + long(65):  "invalid_device",
		"?exclude=" + ids(101): "invalid_exclude",
	}
	for q, code := range cases {
		resp := get(t, s.URL+"/api/recommendations/random"+q)
		if resp.StatusCode != http.StatusBadRequest {
			t.Errorf("%s: status = %d", q, resp.StatusCode)
		}
		if e := decode[errJSON](t, resp); e.Error.Code != code {
			t.Errorf("%s: code = %q, want %q", q, e.Error.Code, code)
		}
	}
}

func long(n int) string {
	b := make([]byte, n)
	for i := range b {
		b[i] = 'x'
	}
	return string(b)
}

func ids(n int) string {
	s := "x"
	for range n - 1 {
		s += ",x"
	}
	return s
}
