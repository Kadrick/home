package httpapi_test

import (
	"encoding/base64"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Kadrick/home/backend/internal/aidevice"
	"github.com/Kadrick/home/backend/internal/aifiles"
	"github.com/Kadrick/home/backend/internal/catalog"
	"github.com/Kadrick/home/backend/internal/cutout"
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
	return newAITestCutout(t, ai, nil)
}

func newAITestCutout(t *testing.T, ai httpapi.AIInfo, cut *cutout.Service) *httptest.Server {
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
		Media: svc, Gallery: gal, Catalog: catalog.NewService(conn), Logger: log, Cutout: cut, Server: &httpapi.ServerInfo{AI: ai},
	}))
	t.Cleanup(srv.Close)
	return srv
}

func TestAIStatus(t *testing.T) {
	setup := &fakeGPUSetup{}
	srv := newAITest(t, httpapi.AIInfo{
		Card:      func() *aidevice.Card { return &aidevice.Card{Name: "RTX", MemoryMB: 16376} },
		TagDevice: "auto", CutoutDevice: "gpu", Setup: setup,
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
	if len(st.Models) != 3 || st.Models[0].ID != "autotag" || st.Models[0].State != "off" || st.Models[0].Choice != "auto" ||
		st.Models[1].ID != "autoadjust" || st.Models[1].Setting != "" ||
		st.Models[2].ID != "cutout" || st.Models[2].State != "off" || st.Models[2].Choice != "gpu" {
		t.Errorf("models = %+v", st.Models)
	}
}

// 인물 찾기는 쓰기 전에는 대기 중이고, 한 번 쓰면 어디서 돌았는지 보여준다.
func TestAIStatusCutout(t *testing.T) {
	py, err := exec.LookPath("python3")
	if err != nil {
		t.Skip("python3 이 없다")
	}
	script := filepath.Join(t.TempDir(), "fake.py")
	os.WriteFile(script, []byte(`import json, os, sys
for line in sys.stdin:
    r = json.loads(line)
    device = "cpu" if os.environ["CUTOUT_DEVICE"] == "cpu" else "dml"
    print(json.dumps({"id": r["id"], "mask": "`+base64.StdEncoding.EncodeToString(leftHalfMask(t, false))+`",
        "model": "birefnet", "runtime": {"device": device, "library": "onnxruntime 1"}}), flush=True)
`), 0o644)
	cut, err := cutout.New(`"`+filepath.ToSlash(py)+`" "`+filepath.ToSlash(script)+`"`, "cpu", slog.New(slog.DiscardHandler))
	if err != nil {
		t.Fatal(err)
	}
	defer cut.Close()
	srv := newAITestCutout(t, httpapi.AIInfo{CutoutDevice: "cpu"}, cut)
	type model struct {
		ID, State string
		Runtime   *aidevice.Runtime
	}
	status := func() model {
		return decode[struct{ Models []model }](t, get(t, srv.URL+"/api/ai")).Models[2]
	}
	if m := status(); m.ID != "cutout" || m.State != "idle" || m.Runtime != nil {
		t.Errorf("쓰기 전 = %+v", m)
	}
	if _, err := cut.Mask(t.Context(), "x.jpg"); err != nil {
		t.Fatal(err)
	}
	if m := status(); m.State != "ready" || m.Runtime == nil || m.Runtime.Device != "cpu" || m.Runtime.Model != "birefnet" {
		t.Errorf("쓴 뒤 = %+v", m)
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

type fakeAIFiles struct {
	removed []string
	err     error
}

func (f *fakeAIFiles) List() ([]aifiles.Item, error) {
	return []aifiles.Item{{ID: "autotag/venv", Tool: "autotag", Kind: aifiles.KindEnv, Bytes: 5, Removable: true}}, nil
}

func (f *fakeAIFiles) Remove(ids []string) (int64, error) { f.removed = ids; return 5, f.err }

func TestAIFiles(t *testing.T) {
	files := &fakeAIFiles{}
	srv := newAITest(t, httpapi.AIInfo{Files: files})
	if st := decode[struct{ CanClean bool }](t, get(t, srv.URL+"/api/ai")); !st.CanClean {
		t.Error("canClean = false")
	}
	list := decode[struct{ Items []aifiles.Item }](t, get(t, srv.URL+"/api/ai/files"))
	if len(list.Items) != 1 || !list.Items[0].Removable {
		t.Errorf("items = %+v", list)
	}
	url := srv.URL + "/api/ai/files/remove"
	body := `{"ids":["autotag/venv"]}`
	if code, _ := send(t, "POST", url, body, func(r *http.Request) { r.Header.Set("Sec-Fetch-Site", "cross-site") }); code != http.StatusForbidden || files.removed != nil {
		t.Errorf("cross-site: %d, %v", code, files.removed)
	}
	if code, _ := send(t, "POST", url, `{"ids":[]}`, nil); code != http.StatusBadRequest || files.removed != nil {
		t.Errorf("빈 목록: %d", code)
	}
	if code, got := send(t, "POST", url, body, nil); code != http.StatusOK || !strings.Contains(got, `"freed":5`) || len(files.removed) != 1 {
		t.Errorf("%d %s", code, got)
	}
	for _, c := range []struct {
		err  error
		code string
	}{{aifiles.ErrInUse, "ai_files_changed"}, {aifiles.ErrBusy, "gpu_setup_running"}, {errors.New("access denied"), "ai_files_failed"}} {
		files.err = c.err
		if code, got := send(t, "POST", url, body, nil); code != http.StatusConflict || !strings.Contains(got, c.code) {
			t.Errorf("%v: %d %s", c.err, code, got)
		}
	}
	if code, _ := send(t, "POST", newAITest(t, httpapi.AIInfo{}).URL+"/api/ai/files/remove", body, nil); code != http.StatusConflict {
		t.Errorf("개발용 실행: %d", code)
	}
}
