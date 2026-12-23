package httpapi_test

import (
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"testing"

	"github.com/Kadrick/home/backend/internal/aidevice"
	"github.com/Kadrick/home/backend/internal/catalog"
	"github.com/Kadrick/home/backend/internal/db"
	"github.com/Kadrick/home/backend/internal/gallery"
	"github.com/Kadrick/home/backend/internal/httpapi"
	"github.com/Kadrick/home/backend/internal/media"
)

type fakeGPUSetup struct {
	started int
	err     error
}

func (f *fakeGPUSetup) Available() bool        { return true }
func (f *fakeGPUSetup) Status() aidevice.Setup { return aidevice.Setup{Running: true, Step: 2} }
func (f *fakeGPUSetup) Start() error           { f.started++; return f.err }

func newAITest(t *testing.T, ai httpapi.AIInfo) *httptest.Server {
	t.Helper()
	dir := t.TempDir()
	conn, err := db.Open(t.Context(), filepath.Join(dir, "media.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { conn.Close() })
	log := slog.New(slog.NewTextHandler(io.Discard, nil))
	svc, err := media.NewService(conn, filepath.Join(dir, "media"), log)
	if err != nil {
		t.Fatal(err)
	}
	gal, err := gallery.New(conn, svc, filepath.Join(dir, "media"), log)
	if err != nil {
		t.Fatal(err)
	}
	srv := httptest.NewServer(httpapi.New(httpapi.Options{
		Media: svc, Gallery: gal, Catalog: catalog.NewService(conn), Logger: log, Server: &httpapi.ServerInfo{AI: ai},
	}))
	t.Cleanup(srv.Close)
	return srv
}

func TestAIStatus(t *testing.T) {
	setup := &fakeGPUSetup{}
	srv := newAITest(t, httpapi.AIInfo{
		Card:      func() *aidevice.Card { return &aidevice.Card{Name: "RTX", MemoryMB: 16376} },
		TagDevice: "auto", Setup: setup,
	})
	resp, err := http.Get(srv.URL + "/api/ai")
	if err != nil {
		t.Fatal(err)
	}
	st := decode[struct {
		GPU         *aidevice.Card
		CanSetupGPU bool
		Setup       aidevice.Setup
		Models      []struct{ ID, State, Setting, Choice string }
	}](t, resp)
	if st.GPU == nil || st.GPU.Name != "RTX" || !st.CanSetupGPU || st.Setup.Step != 2 {
		t.Errorf("status = %+v", st)
	}
	if len(st.Models) != 2 || st.Models[0].ID != "autotag" || st.Models[0].State != "off" || st.Models[0].Choice != "auto" ||
		st.Models[1].ID != "autoadjust" || st.Models[1].Setting != "" {
		t.Errorf("models = %+v", st.Models)
	}
}

func TestSetupGPU(t *testing.T) {
	setup := &fakeGPUSetup{}
	srv := newAITest(t, httpapi.AIInfo{Setup: setup})
	url := srv.URL + "/api/ai/gpu"
	// 다른 사이트가 시킨 요청은 받지 않는다
	if code, _ := send(t, "POST", url, "", func(r *http.Request) { r.Header.Set("Sec-Fetch-Site", "cross-site") }); code != http.StatusForbidden || setup.started != 0 {
		t.Errorf("cross-site: %d, started %d", code, setup.started)
	}
	if code, body := send(t, "POST", url, "", nil); code != http.StatusAccepted || setup.started != 1 {
		t.Errorf("%d %s", code, body)
	}
	setup.err = aidevice.ErrDiskSpace
	if code, _ := send(t, "POST", url, "", nil); code != http.StatusConflict {
		t.Errorf("disk space: %d", code)
	}
	if code, _ := send(t, "POST", newAITest(t, httpapi.AIInfo{}).URL+"/api/ai/gpu", "", nil); code != http.StatusConflict {
		t.Errorf("개발용 실행: %d", code)
	}
}
