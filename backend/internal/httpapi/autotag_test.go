package httpapi_test

import (
	"context"
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"testing"
	"time"

	"github.com/Kadrick/home/backend/internal/autotag"
	"github.com/Kadrick/home/backend/internal/db"
	"github.com/Kadrick/home/backend/internal/gallery"
	"github.com/Kadrick/home/backend/internal/httpapi"
	"github.com/Kadrick/home/backend/internal/media"
)

type stubAnalyzer struct{}

func (stubAnalyzer) Name() string { return "stub" }
func (stubAnalyzer) Analyze(ctx context.Context, img autotag.Image) ([]autotag.Label, error) {
	return []autotag.Label{{Tag: "landscape", Confidence: 0.9}, {Tag: "outdoor", Confidence: 0.3}}, nil
}

// newAutotagServer 는 자동 태깅(가짜 분석기)이 켜진 관리용 서버다. analyzer 가 nil 이면 꺼진 서버.
func newAutotagServer(t *testing.T, analyzer autotag.Analyzer) *httptest.Server {
	t.Helper()
	dir := t.TempDir()
	conn, err := db.Open(context.Background(), filepath.Join(dir, "media.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { conn.Close() })
	log := slog.New(slog.NewTextHandler(io.Discard, nil))
	mediaDir := filepath.Join(dir, "media")
	svc, err := media.NewService(conn, mediaDir, log)
	if err != nil {
		t.Fatal(err)
	}
	gal, err := gallery.New(conn, svc, mediaDir, log)
	if err != nil {
		t.Fatal(err)
	}
	tags := autotag.New(conn, svc, gal, autotag.Options{Analyzer: analyzer, MinConfidence: 0.5})
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() { tags.Run(ctx); close(done) }()
	t.Cleanup(func() { cancel(); <-done })
	srv := httptest.NewServer(httpapi.New(httpapi.Options{
		Media: svc, Gallery: gal, Autotag: tags, MaxUploadBytes: 50 << 20, Logger: log,
	}))
	t.Cleanup(srv.Close)
	return srv
}

func getAnalysis(t *testing.T, url string) autotag.Analysis {
	t.Helper()
	resp, err := http.Get(url)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("GET %s: %d", url, resp.StatusCode)
	}
	var a autotag.Analysis
	json.NewDecoder(resp.Body).Decode(&a)
	return a
}

func TestUploadIsAutoTagged(t *testing.T) {
	srv := newAutotagServer(t, stubAnalyzer{})
	photo := photoWithSecret(t, 40, 30, "secret")
	items := upload(t, srv.URL, file{"trip.jpg", photo}, file{"memo.txt", []byte("hi")})
	photoID, textID := items[0].ID, items[1].ID

	var a autotag.Analysis
	for deadline := time.Now().Add(10 * time.Second); ; {
		a = getAnalysis(t, srv.URL+"/api/media/"+photoID+"/analysis")
		if a.Status == autotag.StatusDone || time.Now().After(deadline) {
			break
		}
		time.Sleep(20 * time.Millisecond)
	}
	if a.Status != autotag.StatusDone || a.Analyzer != "stub" || len(a.Labels) != 1 || a.Labels[0].Tag != "landscape" {
		t.Fatalf("analysis %+v", a)
	}
	if got := getAnalysis(t, srv.URL+"/api/media/"+textID+"/analysis"); got.Status != autotag.StatusNone {
		t.Fatalf("text: %+v", got)
	}

	// 다시 분석
	resp, err := http.Post(srv.URL+"/api/media/"+photoID+"/analysis", "", nil)
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if resp.StatusCode != http.StatusAccepted {
		t.Fatalf("reanalyze: %d", resp.StatusCode)
	}
	resp, _ = http.Post(srv.URL+"/api/media/"+textID+"/analysis", "", nil)
	resp.Body.Close()
	if resp.StatusCode != http.StatusBadRequest {
		t.Fatalf("reanalyze text: %d", resp.StatusCode)
	}
	resp, _ = http.Get(srv.URL + "/api/media/nope/analysis")
	resp.Body.Close()
	if resp.StatusCode != http.StatusNotFound {
		t.Fatalf("missing: %d", resp.StatusCode)
	}

	// 설정·진행 상황
	resp, err = http.Get(srv.URL + "/api/autotag")
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	var info struct {
		Enabled    bool             `json:"enabled"`
		Analyzer   string           `json:"analyzer"`
		Vocabulary []string         `json:"vocabulary"`
		Counts     map[string]int64 `json:"counts"`
	}
	json.NewDecoder(resp.Body).Decode(&info)
	if !info.Enabled || info.Analyzer != "stub" || len(info.Vocabulary) != len(autotag.Vocabulary) {
		t.Fatalf("info %+v", info)
	}
}

func TestAutotagDisabled(t *testing.T) {
	srv := newAutotagServer(t, nil)
	items := upload(t, srv.URL, file{"a.jpg", photoWithSecret(t, 20, 20, "x")})
	if a := getAnalysis(t, srv.URL+"/api/media/"+items[0].ID+"/analysis"); a.Status != autotag.StatusNone {
		t.Fatalf("%+v", a)
	}
	resp, _ := http.Post(srv.URL+"/api/media/"+items[0].ID+"/analysis", "", nil)
	resp.Body.Close()
	if resp.StatusCode != http.StatusConflict {
		t.Fatalf("reanalyze when disabled: %d", resp.StatusCode)
	}
}

func TestAutotagReanalyzeAllAndTrain(t *testing.T) {
	srv := newAutotagServer(t, stubAnalyzer{})
	upload(t, srv.URL, file{"a.jpg", photoWithSecret(t, 20, 20, "x")}, file{"b.txt", []byte("hi")})
	post := func(path, origin string) *http.Response {
		t.Helper()
		req, _ := http.NewRequest(http.MethodPost, srv.URL+path, nil)
		if origin != "" {
			req.Header.Set("Origin", origin)
		}
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { resp.Body.Close() })
		return resp
	}
	resp := post("/api/autotag/reanalyze", "")
	var body struct {
		Queued int `json:"queued"`
	}
	json.NewDecoder(resp.Body).Decode(&body)
	if resp.StatusCode != http.StatusAccepted || body.Queued != 1 {
		t.Fatalf("reanalyze all: %d %+v", resp.StatusCode, body)
	}
	if resp := post("/api/autotag/reanalyze", "https://evil.example"); resp.StatusCode != http.StatusForbidden {
		t.Fatalf("cross origin: %d", resp.StatusCode)
	}
	// 배우지 못하는 분석기
	if resp := post("/api/autotag/train", ""); resp.StatusCode != http.StatusConflict {
		t.Fatalf("train without learner: %d", resp.StatusCode)
	}
	off := newAutotagServer(t, nil)
	resp, err := http.Post(off.URL+"/api/autotag/reanalyze", "", nil)
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if resp.StatusCode != http.StatusConflict {
		t.Fatalf("reanalyze when disabled: %d", resp.StatusCode)
	}
}

func upload(t *testing.T, base string, files ...file) []mediaJSON {
	t.Helper()
	body, ct := multipartBody(t, "files", files...)
	resp, err := http.Post(base+"/api/media", ct, body)
	if err != nil {
		t.Fatal(err)
	}
	if resp.StatusCode != http.StatusCreated {
		t.Fatalf("upload: %d", resp.StatusCode)
	}
	return decode[struct{ Items []mediaJSON }](t, resp).Items
}
