package httpapi_test

import (
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/Kadrick/home/backend/internal/backup"
	"github.com/Kadrick/home/backend/internal/httpapi"
)

type fakeBackup struct {
	running  bool
	triggers int
}

func (f *fakeBackup) Status() backup.Status {
	return backup.Status{Enabled: true, Target: "backup PC http://laptop:8091", Schedule: "03:00", Running: f.running}
}
func (f *fakeBackup) Trigger() bool {
	if f.running {
		return false
	}
	f.triggers++
	return true
}

func TestBackupAPIOff(t *testing.T) {
	ts := newTestServer(t, 1<<20)
	resp, err := http.Get(ts.URL + "/api/backup")
	if err != nil {
		t.Fatal(err)
	}
	var st backup.Status
	json.NewDecoder(resp.Body).Decode(&st)
	resp.Body.Close()
	if resp.StatusCode != 200 || st.Enabled {
		t.Fatalf("status %d %+v", resp.StatusCode, st)
	}
	resp, _ = http.Post(ts.URL+"/api/backup/run", "", nil)
	resp.Body.Close()
	if resp.StatusCode != http.StatusConflict {
		t.Fatalf("run when off: %d", resp.StatusCode)
	}
}

func TestBackupAPIOn(t *testing.T) {
	fb := &fakeBackup{}
	srv := httptest.NewServer(httpapi.New(httpapi.Options{Backup: fb, Logger: slog.New(slog.NewTextHandler(io.Discard, nil))}))
	defer srv.Close()

	resp, _ := http.Get(srv.URL + "/api/backup")
	var st backup.Status
	json.NewDecoder(resp.Body).Decode(&st)
	resp.Body.Close()
	if !st.Enabled || st.Schedule != "03:00" {
		t.Fatalf("status = %+v", st)
	}
	resp, _ = http.Post(srv.URL+"/api/backup/run", "", nil)
	resp.Body.Close()
	if resp.StatusCode != http.StatusAccepted || fb.triggers != 1 {
		t.Fatalf("run: %d, triggers %d", resp.StatusCode, fb.triggers)
	}
	fb.running = true
	resp, _ = http.Post(srv.URL+"/api/backup/run", "", nil)
	resp.Body.Close()
	if resp.StatusCode != http.StatusConflict {
		t.Fatalf("run while running: %d", resp.StatusCode)
	}
	// 공개 갤러리 서버에는 백업 API 가 없다.
	pub := httptest.NewServer(httpapi.NewPublic(httpapi.PublicOptions{Logger: slog.New(slog.NewTextHandler(io.Discard, nil))}))
	defer pub.Close()
	resp, _ = http.Post(pub.URL+"/api/backup/run", "", nil)
	resp.Body.Close()
	if resp.StatusCode == http.StatusAccepted {
		t.Fatal("public server must not run backups")
	}
}
