package httpapi_test

import (
	"context"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/Kadrick/home/backend/internal/catalog"
	"github.com/Kadrick/home/backend/internal/config"
	"github.com/Kadrick/home/backend/internal/db"
	"github.com/Kadrick/home/backend/internal/gallery"
	"github.com/Kadrick/home/backend/internal/httpapi"
	"github.com/Kadrick/home/backend/internal/media"
	"github.com/Kadrick/home/backend/internal/settings"
)

func newServerInfoTest(t *testing.T, dev bool) (srv *httptest.Server, restarts *int) {
	t.Helper()
	dir := t.TempDir()
	conn, err := db.Open(context.Background(), filepath.Join(dir, "media.db"))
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
	restarts = new(int)
	info := &httpapi.ServerInfo{
		Version: "v1", Mode: "dev", StartedAt: time.Now(), PublicHost: "media.example.com",
		Config: config.Config{Port: 8080, DataDir: dir, MediaDir: filepath.Join(dir, "media")},
	}
	if !dev {
		path := filepath.Join(dir, config.FileName)
		if err := os.WriteFile(path, []byte("MAX_UPLOAD_MB=10\nFTP_PASSWORD=hunter2\n"), 0o600); err != nil {
			t.Fatal(err)
		}
		info.Mode = "service"
		info.Restart = func() { *restarts++ }
		if info.Settings, err = settings.New(path, &config.Environment{}); err != nil {
			t.Fatal(err)
		}
	}
	srv = httptest.NewServer(httpapi.New(httpapi.Options{
		Media: svc, Gallery: gal, Catalog: catalog.NewService(conn), MaxUploadBytes: 1 << 20, Logger: log, Server: info,
	}))
	t.Cleanup(srv.Close)
	return srv, restarts
}

func send(t *testing.T, method, url, body string, edit func(*http.Request)) (int, string) {
	t.Helper()
	req, err := http.NewRequest(method, url, strings.NewReader(body))
	if err != nil {
		t.Fatal(err)
	}
	if edit != nil {
		edit(req)
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	b, _ := io.ReadAll(resp.Body)
	return resp.StatusCode, string(b)
}

func TestServerStatus(t *testing.T) {
	srv, _ := newServerInfoTest(t, false)
	up := &testServer{Server: srv}
	up.upload(t, file{"a.txt", []byte("12345")}).Body.Close()

	resp, err := http.Get(srv.URL + "/api/server")
	if err != nil {
		t.Fatal(err)
	}
	st := decode[struct {
		Version, Mode string
		CanRestart    bool
		DatabaseBytes int64
		Media         []struct {
			Type         string
			Count, Bytes int64
		}
		Disks []struct {
			Uses        []string
			Total, Free uint64
		}
		Storage struct{ Kind, State string }
	}](t, resp)
	if st.Version != "v1" || st.Mode != "service" || !st.CanRestart || st.DatabaseBytes == 0 {
		t.Errorf("status = %+v", st)
	}
	if len(st.Media) != 1 || st.Media[0].Count != 1 || st.Media[0].Bytes != 5 {
		t.Errorf("media = %+v", st.Media)
	}
	if len(st.Disks) != 1 || len(st.Disks[0].Uses) != 2 || st.Disks[0].Total == 0 {
		t.Errorf("같은 디스크는 한 줄이어야 합니다: %+v", st.Disks)
	}
	if st.Storage.Kind != "local" {
		t.Errorf("storage = %+v", st.Storage)
	}
	for deadline := time.Now().Add(5 * time.Second); ; time.Sleep(20 * time.Millisecond) {
		if _, body := send(t, "GET", srv.URL+"/api/server", "", nil); strings.Contains(body, `"state":"ok"`) {
			break
		} else if time.Now().After(deadline) {
			t.Fatalf("storage never became ok: %s", body)
		}
	}
}

func TestSettingsAPI(t *testing.T) {
	srv, restarts := newServerInfoTest(t, false)
	code, body := send(t, "PUT", srv.URL+"/api/settings", `{"values":{"MAX_UPLOAD_MB":"20"}}`, nil)
	if code != 200 || !strings.Contains(body, `"pending":true`) {
		t.Fatalf("save: %d %s", code, body)
	}
	if _, body = send(t, "GET", srv.URL+"/api/settings", "", nil); strings.Contains(body, "hunter2") || strings.Contains(body, "FTP_") {
		t.Errorf("비밀값이 보입니다: %s", body)
	}
	code, body = send(t, "PUT", srv.URL+"/api/settings", `{"values":{"MAX_UPLOAD_MB":"0"}}`, nil)
	if code != 422 || !strings.Contains(body, `"field":"MAX_UPLOAD_MB"`) {
		t.Errorf("bad value: %d %s", code, body)
	}
	if code, _ = send(t, "PUT", srv.URL+"/api/settings", `{"values":{"AUTOTAG_COMMAND":"calc"}}`, nil); code != 422 {
		t.Errorf("command: %d", code)
	}
	if code, _ = send(t, "POST", srv.URL+"/api/server/restart", "", nil); code != 202 || *restarts != 1 {
		t.Errorf("restart: %d, called %d", code, *restarts)
	}
}

func TestSettingsDev(t *testing.T) {
	srv, _ := newServerInfoTest(t, true)
	if _, body := send(t, "GET", srv.URL+"/api/settings", "", nil); !strings.Contains(body, `"editable":false`) {
		t.Errorf("settings = %s", body)
	}
	if code, _ := send(t, "PUT", srv.URL+"/api/settings", `{"values":{}}`, nil); code != 409 {
		t.Errorf("save: %d", code)
	}
	if code, _ := send(t, "POST", srv.URL+"/api/server/restart", "", nil); code != 409 {
		t.Errorf("restart: %d", code)
	}
}

// 로그인이 없으므로 다른 사이트가 브라우저를 시켜 보낸 요청은 막아야 한다.
func TestAdminGuard(t *testing.T) {
	srv, restarts := newServerInfoTest(t, false)
	for _, c := range []struct {
		name, host, origin, site string
		want                     int
	}{
		{"다른 사이트", "", "https://evil.example", "", 403},
		{"Sec-Fetch-Site", "", "", "cross-site", 403},
		{"DNS 리바인딩", "evil.example:8080", "http://evil.example:8080", "same-origin", 403},
		{"내부망 IP", "192.168.0.10:8080", "http://192.168.0.10:8080", "same-origin", 202},
		{"IPv6", "[fd00::1]:8080", "http://[fd00::1]:8080", "same-origin", 202},
		{"Tailscale", "pc.tail1234.ts.net", "https://pc.tail1234.ts.net", "same-origin", 202},
		{"컴퓨터 이름", "my-pc:8080", "http://my-pc:8080", "same-origin", 202},
		{"PUBLIC_URL", "media.example.com", "https://media.example.com", "same-origin", 202},
	} {
		before := *restarts
		code, body := send(t, "POST", srv.URL+"/api/server/restart", "", func(r *http.Request) {
			if c.host != "" {
				r.Host = c.host
			}
			if c.origin != "" {
				r.Header.Set("Origin", c.origin)
			}
			if c.site != "" {
				r.Header.Set("Sec-Fetch-Site", c.site)
			}
		})
		if code != c.want || (*restarts > before) != (c.want == 202) {
			t.Errorf("%s: %d %s", c.name, code, body)
		}
	}
}

// 인터넷에 여는 공개 서버에는 이 API 가 아예 없어야 한다.
func TestPublicServerHasNoServerAPI(t *testing.T) {
	srv := newTestServer(t, 1<<20)
	for _, p := range []string{"/api/server", "/api/settings"} {
		if code, _ := send(t, "GET", srv.public.URL+p, "", nil); code != 404 {
			t.Errorf("%s on public server: %d", p, code)
		}
	}
	if code, _ := send(t, "POST", srv.public.URL+"/api/server/restart", "", nil); code != 405 {
		t.Errorf("restart on public server: %d", code)
	}
}
