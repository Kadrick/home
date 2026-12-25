package httpapi

import (
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"net/http"
	"os"
	"path/filepath"
	"runtime"
	"strconv"
	"sync"
	"time"

	"github.com/go-chi/chi/v5"

	"github.com/Kadrick/home/backend/internal/config"
	"github.com/Kadrick/home/backend/internal/logfile"
	"github.com/Kadrick/home/backend/internal/settings"
	"github.com/Kadrick/home/backend/internal/storage"
	"github.com/Kadrick/home/backend/internal/sysinfo"
	"github.com/Kadrick/home/backend/internal/update"
)

// ServerInfo 는 웹 "서버" 화면(상태, 설정, 다시 시작)에 필요한 것이다.
type ServerInfo struct {
	Version        string
	Mode           string // service | terminal | dev
	StartedAt      time.Time
	Config         config.Config
	AutoAdjustMode string
	PublicHost     string // PUBLIC_URL 의 호스트. 이 주소로 접속해도 설정을 바꿀 수 있다
	// Settings 가 nil 이면(개발용 .env 실행) 웹에서 설정을 바꿀 수 없다.
	Settings *settings.Manager
	// Restart 는 다시 시작을 예약하고 바로 돌아온다. nil 이면 지원하지 않는다.
	Restart     func()
	LastRestart *RestartResult
	// Update 는 새 버전 확인과 업데이트. nil 이면 /api/update 가 없다.
	Update *update.Updater
	// Logs 는 서비스 로그 파일. 화면에 쓰는 실행이면 nil 이다.
	Logs *logfile.File
	// AI 는 모델 상태 화면에 필요한 것이다.
	AI AIInfo
}

// RestartResult 는 웹에서 시킨 마지막 다시 시작의 결과다.
type RestartResult struct {
	At time.Time `json:"at"`
	// RolledBack 이면 새 설정으로 시작하지 못해 이전 설정으로 되돌렸다.
	RolledBack bool `json:"rolledBack"`
}

type serverAPI struct {
	*server
	info  ServerInfo
	check storageCheck
}

func (a *serverAPI) routes(r chi.Router) {
	r.Get("/server", a.status)
	r.Get("/settings", a.getSettings)
	r.Get("/ai", a.aiStatus)
	r.Get("/ai/files", a.aiFiles)
	r.Group(func(r chi.Router) {
		r.Use(adminGuard(a.info.PublicHost))
		r.Put("/settings", a.putSettings)
		r.Post("/server/restart", a.restart)
		r.Post("/server/logs/clear", a.clearLogs)
		r.Post("/ai/gpu", a.setupGPU)
		r.Post("/ai/files/remove", a.removeAIFiles)
	})
	if a.info.Update != nil {
		r.Route("/update", updateAPI{a.info.Update, a.info.PublicHost}.routes)
	}
}

type serverStatus struct {
	Version       string         `json:"version"`
	Mode          string         `json:"mode"`
	OS            string         `json:"os"`
	Arch          string         `json:"arch"`
	Hostname      string         `json:"hostname"`
	Executable    string         `json:"executable"`
	StartedAt     time.Time      `json:"startedAt"`
	UptimeSeconds int64          `json:"uptimeSeconds"`
	MemoryBytes   uint64         `json:"memoryBytes"`
	Port          int            `json:"port"`
	GalleryPort   int            `json:"galleryPort"`
	LogPath       string         `json:"logPath,omitempty"`
	Logs          *logStatus     `json:"logs,omitempty"`
	Media         []mediaTotal   `json:"media"`
	DatabaseBytes int64          `json:"databaseBytes"`
	Disks         []diskStatus   `json:"disks"`
	Storage       storageStatus  `json:"storage"`
	Autotag       autotagStatus  `json:"autotag"`
	AutoAdjust    string         `json:"autoAdjust"`
	CanRestart    bool           `json:"canRestart"`
	LastRestart   *RestartResult `json:"lastRestart,omitempty"`
}

// logStatus 는 서비스 로그가 차지하는 크기와 자동 정리 기간이다.
type logStatus struct {
	Files    int    `json:"files"`
	Bytes    int64  `json:"bytes"`
	Oldest   string `json:"oldest,omitempty"` // 가장 오래된 로그의 날짜 (YYYY-MM-DD)
	KeepDays int    `json:"keepDays"`         // 0 이면 저절로 지우지 않는다
}

type mediaTotal struct {
	Type  string `json:"type"`
	Count int64  `json:"count"`
	Bytes int64  `json:"bytes"`
}

// diskStatus 는 폴더가 있는 디스크다. 사진과 데이터가 같은 디스크면 한 줄로 합친다.
type diskStatus struct {
	Uses  []string `json:"uses"` // media, data
	Path  string   `json:"path"`
	Total uint64   `json:"total"`
	Free  uint64   `json:"free"`
	Error bool     `json:"error,omitempty"`
}

type storageStatus struct {
	Kind  string `json:"kind"`
	State string `json:"state"` // checking | ok | error
}

type autotagStatus struct {
	Enabled  bool   `json:"enabled"`
	Analyzer string `json:"analyzer"`
	Pending  int64  `json:"pending"`
	Failed   int64  `json:"failed"`
}

// GET /api/server : 서버 상태
func (a *serverAPI) status(w http.ResponseWriter, r *http.Request) {
	totals, err := a.media.Totals(r.Context())
	if err != nil {
		a.internalError(w, r, err)
		return
	}
	var mem runtime.MemStats
	runtime.ReadMemStats(&mem)
	host, _ := os.Hostname()
	exe, _ := os.Executable()
	cfg := a.info.Config
	st := serverStatus{
		Version: a.info.Version, Mode: a.info.Mode, OS: runtime.GOOS, Arch: runtime.GOARCH, Hostname: host, Executable: exe,
		StartedAt: a.info.StartedAt, UptimeSeconds: int64(time.Since(a.info.StartedAt).Seconds()),
		MemoryBytes: mem.Sys - mem.HeapReleased,
		Port:        cfg.Port, GalleryPort: cfg.GalleryPort,
		Media: []mediaTotal{}, DatabaseBytes: databaseSize(cfg.DataDir), Disks: disks(cfg),
		Storage:    a.check.status(a.media.Store(), a.log),
		Autotag:    autotagStatus{Enabled: a.autotag.Enabled(), Analyzer: a.autotag.AnalyzerName()},
		AutoAdjust: a.info.AutoAdjustMode,
		CanRestart: a.info.Restart != nil, LastRestart: a.info.LastRestart,
	}
	if a.info.Logs != nil {
		st.LogPath, st.Logs = a.info.Logs.Path(), a.logStatus()
	}
	for _, t := range totals {
		st.Media = append(st.Media, mediaTotal{Type: t.Type, Count: t.Count, Bytes: t.Bytes})
	}
	if a.autotag != nil {
		counts, err := a.autotag.Counts(r.Context())
		if err != nil {
			a.internalError(w, r, err)
			return
		}
		st.Autotag.Pending, st.Autotag.Failed = counts["pending"], counts["failed"]
	}
	w.Header().Set("Cache-Control", "no-store")
	writeJSON(w, http.StatusOK, st)
}

// logStatus 는 로그 폴더를 읽지 못하면 nil 이다 (상태 화면의 나머지는 보여준다).
func (a *serverAPI) logStatus() *logStatus {
	st, err := a.info.Logs.Stats()
	if err != nil {
		a.log.Warn("could not read the log folder", "err", err)
		return nil
	}
	out := &logStatus{Files: st.Files, Bytes: st.Bytes, KeepDays: a.info.Logs.KeepDays()}
	if !st.Oldest.IsZero() {
		out.Oldest = st.Oldest.Format(time.DateOnly)
	}
	return out
}

// POST /api/server/logs/clear : 지난 로그를 모두 지우고 지금 로그도 비운다
func (a *serverAPI) clearLogs(w http.ResponseWriter, r *http.Request) {
	if a.info.Logs == nil {
		writeError(w, http.StatusConflict, "no_log_file", "서비스로 실행할 때만 로그 파일이 있습니다")
		return
	}
	freed, err := a.info.Logs.Clear()
	if err != nil {
		a.internalError(w, r, err)
		return
	}
	a.log.Info("logs cleared from web", "freed_bytes", freed)
	writeJSON(w, http.StatusOK, map[string]int64{"freed": freed})
}

func databaseSize(dataDir string) int64 {
	var n int64
	for _, name := range []string{"media.db", "media.db-wal"} {
		if fi, err := os.Stat(filepath.Join(dataDir, name)); err == nil {
			n += fi.Size()
		}
	}
	return n
}

func disks(cfg config.Config) []diskStatus {
	out := []diskStatus{}
	volumes := map[string]int{}
	for _, d := range []struct{ use, path string }{{"media", cfg.MediaDir}, {"data", cfg.DataDir}} {
		disk, err := sysinfo.DiskOf(d.path)
		if err != nil {
			out = append(out, diskStatus{Uses: []string{d.use}, Path: d.path, Error: true})
			continue
		}
		if i, ok := volumes[disk.Volume]; ok {
			out[i].Uses = append(out[i].Uses, d.use)
			continue
		}
		volumes[disk.Volume] = len(out)
		out = append(out, diskStatus{Uses: []string{d.use}, Path: d.path, Total: disk.Total, Free: disk.Free})
	}
	return out
}

// storageCheck 는 저장소 연결 확인을 뒤에서 돌리고 마지막 결과를 기억한다.
// 원격 저장소가 꺼져 있으면 확인에 몇 초씩 걸려서, 상태 화면이 그것을 기다리지 않게 한다.
type storageCheck struct {
	mu      sync.Mutex
	state   string
	at      time.Time
	running bool
}

const storageCheckEvery = time.Minute

func (c *storageCheck) status(st storage.Store, log *slog.Logger) storageStatus {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.state == "" {
		c.state = "checking"
	}
	if !c.running && time.Since(c.at) > storageCheckEvery {
		c.running = true
		go func() {
			ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
			defer cancel()
			err := st.Check(ctx)
			c.mu.Lock()
			defer c.mu.Unlock()
			c.running, c.at, c.state = false, time.Now(), "ok"
			if err != nil {
				c.state = "error"
				log.Warn("photo storage check failed", "storage", st.Describe(), "err", err)
			}
		}()
	}
	return storageStatus{Kind: st.Kind(), State: c.state}
}

type settingsBody struct {
	// Editable 이 false 면 개발용 실행이라 웹에서 바꿀 수 없다.
	Editable   bool             `json:"editable"`
	ConfigPath string           `json:"configPath,omitempty"`
	Pending    bool             `json:"pending"` // 저장했지만 아직 다시 시작하지 않은 변경이 있다
	Items      []settings.Value `json:"items"`
}

// GET /api/settings : 웹에서 바꿀 수 있는 설정
func (a *serverAPI) getSettings(w http.ResponseWriter, r *http.Request) {
	if a.info.Settings == nil {
		writeJSON(w, http.StatusOK, settingsBody{Items: []settings.Value{}})
		return
	}
	items, err := a.info.Settings.List()
	if err != nil {
		a.internalError(w, r, err)
		return
	}
	a.writeSettings(w, r, items)
}

func (a *serverAPI) writeSettings(w http.ResponseWriter, r *http.Request, items []settings.Value) {
	pending, err := a.info.Settings.Pending()
	if err != nil {
		a.internalError(w, r, err)
		return
	}
	w.Header().Set("Cache-Control", "no-store")
	writeJSON(w, http.StatusOK, settingsBody{Editable: true, ConfigPath: a.info.Settings.Path(), Pending: pending, Items: items})
}

// PUT /api/settings {"values": {"KEY": "value"}} : 확인하고 저장. 다시 시작해야 적용된다
func (a *serverAPI) putSettings(w http.ResponseWriter, r *http.Request) {
	if a.info.Settings == nil {
		writeError(w, http.StatusConflict, "not_editable", "개발용으로 실행 중이라 .env 를 직접 고쳐야 합니다")
		return
	}
	var body struct {
		Values map[string]string `json:"values"`
	}
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 64<<10)).Decode(&body); err != nil {
		writeError(w, http.StatusBadRequest, "bad_request", "요청 본문을 읽지 못했습니다")
		return
	}
	items, err := a.info.Settings.Save(body.Values)
	var se *settings.Error
	if errors.As(err, &se) {
		status := http.StatusUnprocessableEntity
		switch se.Code {
		case "port_in_use", "setting_fixed":
			status = http.StatusConflict
		case "not_writable":
			status = http.StatusForbidden
		}
		writeJSON(w, status, map[string]any{"error": map[string]string{"code": se.Code, "message": se.Message, "field": se.Key}})
		return
	}
	if err != nil {
		a.internalError(w, r, err)
		return
	}
	for k := range body.Values {
		a.log.Info("setting saved from web", "key", k)
	}
	a.writeSettings(w, r, items)
}

// POST /api/server/restart : 202 로 답한 뒤 다시 시작한다.
// 화면은 GET /api/server 의 startedAt 이 바뀔 때까지 기다린다.
func (a *serverAPI) restart(w http.ResponseWriter, r *http.Request) {
	if a.info.Restart == nil {
		writeError(w, http.StatusConflict, "restart_unsupported", "개발용으로 실행 중이라 터미널에서 다시 실행해야 합니다")
		return
	}
	a.log.Info("restart requested from web")
	w.Header().Set("Connection", "close")
	w.Header().Set("Content-Length", strconv.Itoa(0))
	w.WriteHeader(http.StatusAccepted)
	a.info.Restart()
}
