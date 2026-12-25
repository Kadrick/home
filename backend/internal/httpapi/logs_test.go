package httpapi_test

import (
	"context"
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"

	"github.com/Kadrick/home/backend/internal/db"
	"github.com/Kadrick/home/backend/internal/httpapi"
	"github.com/Kadrick/home/backend/internal/logfile"
	"github.com/Kadrick/home/backend/internal/media"
)

func TestClearLogs(t *testing.T) {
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
	logDir := filepath.Join(dir, "logs")
	logs, err := logfile.Open(logDir, 0)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { logs.Close() })
	old := filepath.Join(logDir, "server-2020-01-02.log")
	if err := os.WriteFile(old, []byte("12345"), 0o644); err != nil {
		t.Fatal(err)
	}
	srv := httptest.NewServer(httpapi.New(httpapi.Options{
		Media: svc, MaxUploadBytes: 1 << 20, Logger: log, Server: &httpapi.ServerInfo{Mode: "service", Logs: logs},
	}))
	t.Cleanup(srv.Close)

	type status struct {
		LogPath string
		Logs    struct {
			Files    int
			Bytes    int64
			Oldest   string
			KeepDays int
		}
	}
	get := func() (st status) {
		t.Helper()
		code, body := send(t, "GET", srv.URL+"/api/server", "", nil)
		if err := json.Unmarshal([]byte(body), &st); err != nil || code != 200 {
			t.Fatalf("status %d %s: %v", code, body, err)
		}
		return st
	}
	if st := get(); st.LogPath != logs.Path() || st.Logs.Files != 2 || st.Logs.Bytes != 5 || st.Logs.Oldest != "2020-01-02" {
		t.Errorf("status = %+v", st)
	}

	code, _ := send(t, "POST", srv.URL+"/api/server/logs/clear", "", func(r *http.Request) { r.Header.Set("Sec-Fetch-Site", "cross-site") })
	if code != http.StatusForbidden {
		t.Errorf("다른 사이트의 요청은 막아야 합니다: %d", code)
	}
	if _, err := os.Stat(old); err != nil {
		t.Errorf("막은 요청이 로그를 지웠습니다: %v", err)
	}

	code, body := send(t, "POST", srv.URL+"/api/server/logs/clear", "", nil)
	if code != 200 || body != "{\"freed\":5}\n" {
		t.Errorf("clear = %d %q", code, body)
	}
	if st := get(); st.Logs.Files != 1 || st.Logs.Bytes != 0 {
		t.Errorf("after clear = %+v", st)
	}
}

func TestClearLogsWithoutLogFile(t *testing.T) {
	srv, _ := newServerInfoTest(t, true)
	if code, _ := send(t, "POST", srv.URL+"/api/server/logs/clear", "", nil); code != http.StatusConflict {
		t.Errorf("code = %d", code)
	}
}
