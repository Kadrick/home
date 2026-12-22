package backup

import (
	"context"
	"crypto/subtle"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"log/slog"
	"net/http"
	"os"
	"path"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/Kadrick/home/backend/internal/storage"
)

// Receiver 는 백업을 받는 쪽(랩탑)의 HTTP 핸들러다. BACKUP_TOKEN 을 아는 요청만 받는다.
//
//	GET    /v1/ping          연결·토큰 확인, 쓸 수 있는지 확인
//	PUT    /v1/files/{key}   파일 저장 (Content-Length 필수, X-Content-SHA256 이 있으면 확인)
//	HEAD   /v1/files/{key}   크기 (Content-Length)
//	DELETE /v1/files/{key}   지우기 (오래된 스냅숏 정리용)
type Receiver struct {
	dir   string
	token string
	store *storage.Local
	log   *slog.Logger
}

// NewReceiver 는 dir 에 받아 두는 수신기를 만든다.
func NewReceiver(dir, token string, log *slog.Logger) (*Receiver, error) {
	if dir == "" {
		return nil, errors.New("BACKUP_DIR is not set: where should backups be kept? (e.g. D:/HomeBackup)")
	}
	if len(token) < MinTokenLen {
		return nil, fmt.Errorf("BACKUP_TOKEN must be at least %d characters (make one with: home backup token)", MinTokenLen)
	}
	if err := os.MkdirAll(filepath.Join(dir, ".tmp"), 0o755); err != nil {
		return nil, err
	}
	if log == nil {
		log = slog.New(slog.NewTextHandler(io.Discard, nil))
	}
	return &Receiver{dir: dir, token: token, store: storage.NewLocal(dir), log: log}, nil
}

func (rc *Receiver) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	got, ok := strings.CutPrefix(r.Header.Get("Authorization"), "Bearer ")
	if !ok || subtle.ConstantTimeCompare([]byte(got), []byte(rc.token)) != 1 {
		http.Error(w, "unauthorized", http.StatusUnauthorized)
		return
	}
	if r.URL.Path == "/v1/ping" && r.Method == http.MethodGet {
		if err := rc.store.Check(r.Context()); err != nil {
			http.Error(w, err.Error(), http.StatusInsufficientStorage)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		fmt.Fprintln(w, `{"status":"ok"}`)
		return
	}
	raw, ok := strings.CutPrefix(r.URL.Path, "/v1/files/")
	if !ok {
		http.NotFound(w, r)
		return
	}
	key, err := storage.CleanKey(raw)
	if err != nil || strings.HasPrefix(key, ".tmp/") || key == ".tmp" {
		http.Error(w, "bad key", http.StatusBadRequest)
		return
	}
	switch r.Method {
	case http.MethodPut:
		rc.put(w, r, key)
	case http.MethodHead, http.MethodGet:
		obj, err := rc.store.Open(r.Context(), key)
		if errors.Is(err, fs.ErrNotExist) {
			http.NotFound(w, r)
			return
		} else if err != nil {
			http.Error(w, err.Error(), http.StatusInternalServerError)
			return
		}
		defer obj.Close()
		w.Header().Set("Content-Length", strconv.FormatInt(obj.Size(), 10))
		w.WriteHeader(http.StatusOK)
		if r.Method == http.MethodGet {
			io.Copy(w, obj)
		}
	case http.MethodDelete:
		if err := rc.store.Delete(r.Context(), key); err != nil {
			http.Error(w, err.Error(), http.StatusInternalServerError)
			return
		}
		rc.removeEmptyParents(key)
		w.WriteHeader(http.StatusNoContent)
	default:
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
	}
}

// removeEmptyParents 는 지운 파일 위의 빈 폴더를 지운다 (정리한 스냅숏 폴더가 남지 않게).
func (rc *Receiver) removeEmptyParents(key string) {
	for dir := path.Dir(key); dir != "." && dir != "/"; dir = path.Dir(dir) {
		if os.Remove(filepath.Join(rc.dir, filepath.FromSlash(dir))) != nil {
			return // 비어 있지 않거나 없음
		}
	}
}

// put 은 임시 파일에 받고, 크기·해시가 맞을 때만 제자리로 옮긴다 (반쯤 받은 파일이 보이지 않게).
func (rc *Receiver) put(w http.ResponseWriter, r *http.Request, key string) {
	if r.ContentLength < 0 {
		http.Error(w, "Content-Length is required", http.StatusLengthRequired)
		return
	}
	tmp, err := os.CreateTemp(filepath.Join(rc.dir, ".tmp"), "put-*")
	if err != nil {
		http.Error(w, err.Error(), http.StatusInsufficientStorage)
		return
	}
	defer os.Remove(tmp.Name())
	hr := newHashReader(r.Body)
	n, err := io.Copy(tmp, hr)
	if cerr := tmp.Close(); err == nil {
		err = cerr
	}
	if err != nil {
		rc.log.Warn("backup receive failed", "key", key, "err", err)
		http.Error(w, err.Error(), http.StatusInsufficientStorage)
		return
	}
	if n != r.ContentLength {
		http.Error(w, fmt.Sprintf("got %d bytes, expected %d", n, r.ContentLength), http.StatusBadRequest)
		return
	}
	if want := strings.ToLower(r.Header.Get(HeaderSHA256)); want != "" && want != hr.Sum() {
		http.Error(w, "sha256 mismatch: the file changed or was damaged on the way", http.StatusUnprocessableEntity)
		return
	}
	if err := rc.store.MoveFile(r.Context(), key, tmp.Name()); err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
	w.WriteHeader(http.StatusCreated)
}

// Serve 는 addr 에서 수신기를 실행하고 ctx 가 끝나면 멈춘다.
func Serve(ctx context.Context, log *slog.Logger, addr, dir, token string) error {
	rc, err := NewReceiver(dir, token, log)
	if err != nil {
		return err
	}
	srv := &http.Server{Addr: addr, Handler: rc, ReadHeaderTimeout: 10 * time.Second, IdleTimeout: 2 * time.Minute}
	errc := make(chan error, 1)
	go func() { errc <- srv.ListenAndServe() }()
	log.Info("backup receiver started", "addr", addr, "dir", dir)
	select {
	case err := <-errc:
		return err
	case <-ctx.Done():
	}
	sctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	return srv.Shutdown(sctx)
}
