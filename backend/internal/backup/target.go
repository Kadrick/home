package backup

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"net/http"
	"net/url"
	"os"
	"path"
	"strconv"
	"strings"
	"time"

	"github.com/Kadrick/home/backend/internal/storage"
)

// Target 은 백업을 보낼 곳이다.
type Target interface {
	// Describe 는 로그·안내에 쓸 설명이다. 비밀번호·토큰은 넣지 않는다.
	Describe() string
	// Check 는 닿을 수 있고 쓸 수 있는지 확인한다.
	Check(ctx context.Context) error
	// Put 은 r 의 내용(size 바이트)을 key 로 저장한다. sha256 (16진수) 을 알면 받는 쪽이 확인한다.
	Put(ctx context.Context, key string, r io.Reader, size int64, sha256hex string) error
	// Stat 은 key 의 크기다. 없으면 fs.ErrNotExist 를 감싼 오류다.
	Stat(ctx context.Context, key string) (int64, error)
	// Delete 는 key 를 지운다. 이미 없으면 nil 이다.
	Delete(ctx context.Context, key string) error
}

// StoreTarget 은 원본 저장소 어댑터(local, ftp, s3)를 백업 대상으로 쓴다.
type StoreTarget struct{ Store storage.Store }

func (t StoreTarget) Describe() string                { return t.Store.Describe() }
func (t StoreTarget) Check(ctx context.Context) error { return t.Store.Check(ctx) }
func (t StoreTarget) Delete(ctx context.Context, key string) error {
	if err := t.Store.Delete(ctx, key); err != nil {
		return err
	}
	// 이 PC 의 폴더면 정리한 스냅숏의 빈 폴더도 지운다.
	if lp, ok := t.Store.(storage.LocalPather); ok {
		for dir := path.Dir(key); dir != "." && dir != "/"; dir = path.Dir(dir) {
			p, err := lp.LocalPath(dir)
			if err != nil || os.Remove(p) != nil {
				break
			}
		}
	}
	return nil
}
func (t StoreTarget) Put(ctx context.Context, key string, r io.Reader, size int64, _ string) error {
	return t.Store.Put(ctx, key, r, size)
}
func (t StoreTarget) Stat(ctx context.Context, key string) (int64, error) {
	obj, err := t.Store.Open(ctx, key)
	if err != nil {
		return 0, err
	}
	defer obj.Close()
	return obj.Size(), nil
}

// HTTPTarget 은 다른 PC 에서 ROLE=backup 으로 도는 home 수신기(Receiver)에 보낸다.
type HTTPTarget struct {
	base   string
	token  string
	client *http.Client
}

// NewHTTPTarget 은 base(예: http://192.168.0.20:8091) 의 수신기에 보내는 대상을 만든다.
func NewHTTPTarget(base, token string, client *http.Client) *HTTPTarget {
	if client == nil {
		// 큰 영상도 보내므로 전체 시간 제한은 두지 않고, 연결·응답 대기에만 제한을 둔다.
		tr := http.DefaultTransport.(*http.Transport).Clone()
		tr.ResponseHeaderTimeout = 2 * time.Minute
		client = &http.Client{Transport: tr}
	}
	return &HTTPTarget{base: strings.TrimRight(base, "/"), token: token, client: client}
}

func (t *HTTPTarget) Describe() string { return "backup PC " + t.base }

func (t *HTTPTarget) fileURL(key string) (string, error) {
	if _, err := storage.CleanKey(key); err != nil {
		return "", err
	}
	parts := strings.Split(key, "/")
	for i, p := range parts {
		parts[i] = url.PathEscape(p)
	}
	return t.base + "/v1/files/" + strings.Join(parts, "/"), nil
}

func (t *HTTPTarget) do(ctx context.Context, method, u string, body io.Reader, size int64, hdr map[string]string) (*http.Response, error) {
	req, err := http.NewRequestWithContext(ctx, method, u, body)
	if err != nil {
		return nil, err
	}
	req.Header.Set("Authorization", "Bearer "+t.token)
	if body != nil {
		req.ContentLength = size
	}
	for k, v := range hdr {
		req.Header.Set(k, v)
	}
	resp, err := t.client.Do(req)
	if err != nil {
		return nil, fmt.Errorf("%w: %w", storage.ErrUnavailable, err)
	}
	return resp, nil
}

// statusErr 는 수신기의 오류 응답을 오류로 바꾼다. 인증 실패·서버 오류는 나머지도 실패하므로 ErrUnavailable 로 감싼다.
func statusErr(op string, resp *http.Response) error {
	msg, _ := io.ReadAll(io.LimitReader(resp.Body, 512))
	text := strings.TrimSpace(string(msg))
	switch {
	case resp.StatusCode == http.StatusNotFound:
		return fmt.Errorf("%s: %w", op, fs.ErrNotExist)
	case resp.StatusCode == http.StatusUnauthorized:
		return fmt.Errorf("%s: %w: BACKUP_TOKEN does not match the backup PC", op, storage.ErrUnavailable)
	case resp.StatusCode >= 500 || resp.StatusCode == http.StatusInsufficientStorage:
		return fmt.Errorf("%s: %w: %s %s", op, storage.ErrUnavailable, resp.Status, text)
	}
	return fmt.Errorf("%s: %s %s", op, resp.Status, text)
}

func (t *HTTPTarget) Check(ctx context.Context) error {
	resp, err := t.do(ctx, http.MethodGet, t.base+"/v1/ping", nil, 0, nil)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return statusErr("check", resp)
	}
	return nil
}

func (t *HTTPTarget) Put(ctx context.Context, key string, r io.Reader, size int64, sha string) error {
	u, err := t.fileURL(key)
	if err != nil {
		return err
	}
	hdr := map[string]string{"Content-Type": "application/octet-stream"}
	if sha != "" {
		hdr[HeaderSHA256] = sha
	}
	resp, err := t.do(ctx, http.MethodPut, u, r, size, hdr)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusCreated && resp.StatusCode != http.StatusNoContent && resp.StatusCode != http.StatusOK {
		return statusErr("put "+key, resp)
	}
	return nil
}

func (t *HTTPTarget) Stat(ctx context.Context, key string) (int64, error) {
	u, err := t.fileURL(key)
	if err != nil {
		return 0, err
	}
	resp, err := t.do(ctx, http.MethodHead, u, nil, 0, nil)
	if err != nil {
		return 0, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return 0, statusErr("stat "+key, resp)
	}
	return strconv.ParseInt(resp.Header.Get("Content-Length"), 10, 64)
}

func (t *HTTPTarget) Delete(ctx context.Context, key string) error {
	u, err := t.fileURL(key)
	if err != nil {
		return err
	}
	resp, err := t.do(ctx, http.MethodDelete, u, nil, 0, nil)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusNoContent && resp.StatusCode != http.StatusOK {
		if err := statusErr("delete "+key, resp); !errors.Is(err, fs.ErrNotExist) {
			return err
		}
	}
	return nil
}

// HeaderSHA256 은 보내는 파일의 SHA-256 (16진수) 을 담는 헤더다. 받는 쪽이 다 받은 뒤 확인한다.
const HeaderSHA256 = "X-Content-SHA256"

// hashReader 는 읽은 내용의 SHA-256 을 같이 계산한다.
type hashReader struct {
	r io.Reader
	h interface {
		io.Writer
		Sum([]byte) []byte
	}
}

func newHashReader(r io.Reader) *hashReader { return &hashReader{r: r, h: sha256.New()} }

func (h *hashReader) Read(p []byte) (int, error) {
	n, err := h.r.Read(p)
	h.h.Write(p[:n])
	return n, err
}

func (h *hashReader) Sum() string { return hex.EncodeToString(h.h.Sum(nil)) }
