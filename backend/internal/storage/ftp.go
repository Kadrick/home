package storage

import (
	"context"
	"crypto/rand"
	"crypto/tls"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"net"
	"net/textproto"
	"path"
	"strings"
	"time"

	"github.com/jlaffaye/ftp"
)

// FTPConfig 는 다른 PC(NAS 등)의 FTP 서버 설정이다.
type FTPConfig struct {
	Addr     string // 호스트[:포트], 포트를 빼면 21
	User     string
	Password string
	Dir      string // 저장할 폴더 (예: /photos). 비우면 로그인한 사용자의 시작 폴더
	// TLS 는 "off"(기본, 평문 FTP), "explicit"(FTPS, AUTH TLS), "implicit"(FTPS, 보통 990 포트)
	TLS string
	// TLSSkipVerify 는 인증서를 확인하지 않는다 (집 NAS 의 자체 서명 인증서용). 같은 집 네트워크에서만 쓰기.
	TLSSkipVerify bool
	Timeout       time.Duration // 접속·응답 대기 시간. 0 이면 15초
}

// FTP 는 FTP 서버에 파일을 둔다. 연결은 작업마다 새로 맺는다 (FTP 연결은 동시에 쓸 수 없어서).
type FTP struct {
	cfg FTPConfig
	dir string
}

// NewFTP 는 FTP 를 만든다. 접속은 처음 쓸 때 한다.
func NewFTP(cfg FTPConfig) (*FTP, error) {
	if cfg.Addr == "" {
		return nil, fmt.Errorf("FTP_ADDR is required")
	}
	if _, _, err := net.SplitHostPort(cfg.Addr); err != nil {
		port := "21"
		if cfg.TLS == "implicit" {
			port = "990"
		}
		cfg.Addr = net.JoinHostPort(strings.Trim(cfg.Addr, "[]"), port)
	}
	switch cfg.TLS {
	case "", "off":
		cfg.TLS = "off"
	case "explicit", "implicit":
	default:
		return nil, fmt.Errorf("FTP_TLS: %q is not off, explicit or implicit", cfg.TLS)
	}
	if cfg.User == "" {
		cfg.User = "anonymous"
	}
	if cfg.Timeout <= 0 {
		cfg.Timeout = 15 * time.Second
	}
	dir := strings.TrimRight(strings.ReplaceAll(cfg.Dir, `\`, "/"), "/")
	return &FTP{cfg: cfg, dir: dir}, nil
}

func (f *FTP) Kind() string { return "ftp" }
func (f *FTP) Describe() string {
	scheme := "ftp"
	if f.cfg.TLS != "off" {
		scheme = "ftps"
	}
	return fmt.Sprintf("ftp %s://%s@%s%s", scheme, f.cfg.User, f.cfg.Addr, "/"+strings.TrimPrefix(f.dir, "/"))
}

// root 는 저장 폴더의 절대 경로다. FTP_DIR 이 상대 경로(또는 빈 값)면 로그인한 시작 폴더 기준이다.
// 폴더를 만들 때 ChangeDir 로 현재 폴더가 바뀌므로 항상 절대 경로로 다룬다.
func (f *FTP) root(c *ftp.ServerConn) string {
	if strings.HasPrefix(f.dir, "/") {
		return path.Clean(f.dir)
	}
	home, err := c.CurrentDir()
	if err != nil || !strings.HasPrefix(home, "/") {
		home = "/"
	}
	return path.Join(home, f.dir)
}

// remote 는 key 의 절대 경로다.
func (f *FTP) remote(c *ftp.ServerConn, key string) string {
	return path.Join(f.root(c), key)
}

func (f *FTP) dial(ctx context.Context) (*ftp.ServerConn, error) {
	opts := []ftp.DialOption{ftp.DialWithTimeout(f.cfg.Timeout), ftp.DialWithContext(ctx)}
	if f.cfg.TLS != "off" {
		host, _, _ := net.SplitHostPort(f.cfg.Addr)
		tc := &tls.Config{ServerName: host, InsecureSkipVerify: f.cfg.TLSSkipVerify, MinVersion: tls.VersionTLS12} //nolint:gosec // 사용자가 켠 경우만
		if f.cfg.TLS == "explicit" {
			opts = append(opts, ftp.DialWithExplicitTLS(tc))
		} else {
			opts = append(opts, ftp.DialWithTLS(tc))
		}
	}
	c, err := ftp.Dial(f.cfg.Addr, opts...)
	if err != nil {
		return nil, unavailable("ftp connect "+f.cfg.Addr, err)
	}
	if err := c.Login(f.cfg.User, f.cfg.Password); err != nil {
		c.Quit()
		// 비밀번호는 오류에 넣지 않는다.
		return nil, unavailable("ftp login as "+f.cfg.User, err)
	}
	return c, nil
}

func (f *FTP) Put(ctx context.Context, key string, r io.Reader, size int64) error {
	key, err := CleanKey(key)
	if err != nil {
		return err
	}
	c, err := f.dial(ctx)
	if err != nil {
		return err
	}
	defer c.Quit()
	dst := f.remote(c, key)
	if err := mkdirAll(c, path.Dir(dst)); err != nil {
		return unavailable("ftp mkdir "+path.Dir(dst), err)
	}
	// 임시 이름으로 올린 뒤 이름을 바꿔, 끊겨도 반쯤 올라간 파일이 key 로 보이지 않게 한다.
	tmp := path.Join(path.Dir(dst), ".upload-"+randomHex()+".tmp")
	if err := c.Stor(tmp, ctxReader{ctx, r}); err != nil {
		_ = c.Delete(tmp)
		if ctx.Err() != nil {
			return ctx.Err()
		}
		return unavailable("ftp upload "+key, err)
	}
	if err := c.Rename(tmp, dst); err != nil {
		// 이미 있는 파일 위로 이름을 못 바꾸는 서버가 있다: 지우고 한 번 더.
		_ = c.Delete(dst)
		if err2 := c.Rename(tmp, dst); err2 != nil {
			_ = c.Delete(tmp)
			return unavailable("ftp rename "+key, err)
		}
	}
	return nil
}

// mkdirAll 은 dir 과 그 위 폴더를 만든다. 이미 있으면 그냥 넘어간다.
func mkdirAll(c *ftp.ServerConn, dir string) error {
	if dir == "." || dir == "/" || dir == "" {
		return nil
	}
	if err := c.ChangeDir(dir); err == nil {
		return nil
	}
	if err := mkdirAll(c, path.Dir(dir)); err != nil {
		return err
	}
	if err := c.MakeDir(dir); err != nil {
		// 다른 업로드가 먼저 만들었을 수 있다.
		if cerr := c.ChangeDir(dir); cerr != nil {
			return err
		}
	}
	return nil
}

func (f *FTP) Open(ctx context.Context, key string) (Object, error) {
	key, err := CleanKey(key)
	if err != nil {
		return nil, err
	}
	c, err := f.dial(ctx)
	if err != nil {
		return nil, err
	}
	src := f.remote(c, key)
	size, err := c.FileSize(src)
	if err != nil {
		missing := isFTPNotFound(err) || (isFTPReply(err) && !existsInList(c, src))
		c.Quit()
		if missing {
			return nil, fmt.Errorf("ftp open %s: %w", key, ErrNotExist)
		}
		return nil, unavailable("ftp open "+key, err)
	}
	return &ftpObject{f: f, ctx: context.WithoutCancel(ctx), path: src, size: size, conn: c}, nil
}

func (f *FTP) Delete(ctx context.Context, key string) error {
	key, err := CleanKey(key)
	if err != nil {
		return err
	}
	c, err := f.dial(ctx)
	if err != nil {
		return err
	}
	defer c.Quit()
	p := f.remote(c, key)
	if err := c.Delete(p); err != nil && !isFTPNotFound(err) {
		return unavailable("ftp delete "+key, err)
	}
	return nil
}

func (f *FTP) Check(ctx context.Context) error {
	c, err := f.dial(ctx)
	if err != nil {
		return err
	}
	defer c.Quit()
	root := f.root(c)
	if err := mkdirAll(c, root); err != nil {
		return unavailable("ftp folder "+root, err)
	}
	name := path.Join(root, ".check-"+randomHex())
	if err := c.Stor(name, strings.NewReader("ok")); err != nil {
		return unavailable("ftp write test", err)
	}
	_ = c.Delete(name)
	return nil
}

func isFTPNotFound(err error) bool {
	var te *textproto.Error
	return errors.As(err, &te) && te.Code == ftp.StatusFileUnavailable
}

// isFTPReply 는 서버가 오류 코드로 답한 경우다 (연결이 끊긴 것과 구분).
func isFTPReply(err error) bool {
	var te *textproto.Error
	return errors.As(err, &te)
}

// existsInList 는 폴더 목록으로 파일이 있는지 본다. 없는 파일에 SIZE 가 550 이 아닌 코드(450 등)로
// 답하는 서버가 있어서, 그때 정말 없는지 확인한다.
func existsInList(c *ftp.ServerConn, p string) bool {
	entries, err := c.List(path.Dir(p))
	if err != nil {
		return false // 폴더도 없다
	}
	name := path.Base(p)
	for _, e := range entries {
		if e.Name == name || path.Base(e.Name) == name {
			return true
		}
	}
	return false
}

func randomHex() string {
	b := make([]byte, 8)
	_, _ = rand.Read(b)
	return hex.EncodeToString(b)
}

// ftpObject 는 FTP 파일을 읽는다. 처음 읽을 때 RETR 을 시작하고, 다른 위치로 Seek 하면
// 그 위치부터(REST) 다시 받는다. 크기는 열 때 알아 두므로 끝으로 Seek 해도 통신하지 않는다.
type ftpObject struct {
	f    *FTP
	ctx  context.Context
	path string
	size int64

	conn *ftp.ServerConn
	resp *ftp.Response
	pos  int64 // 다음에 읽을 위치
	rpos int64 // resp 가 다음에 줄 위치
}

func (o *ftpObject) Size() int64 { return o.size }

// ReadAt 은 off 부터 읽는다. Read·Seek 의 현재 위치는 바꾸지 않는다.
// 앞선 전송 바로 뒤를 읽으면 이어서 받고, 아니면 그 위치부터 다시 받는다.
func (o *ftpObject) ReadAt(p []byte, off int64) (int, error) {
	if off < 0 {
		return 0, errors.New("ftp: negative offset")
	}
	if off >= o.size {
		return 0, io.EOF
	}
	saved := o.pos
	o.pos = off
	n, err := io.ReadFull(o, p)
	o.pos = saved
	if errors.Is(err, io.ErrUnexpectedEOF) && off+int64(n) == o.size {
		err = io.EOF
	}
	return n, err
}

func (o *ftpObject) Read(p []byte) (int, error) {
	if o.pos >= o.size {
		return 0, io.EOF
	}
	if o.resp != nil && o.rpos != o.pos {
		o.drop()
	}
	if o.resp == nil {
		if o.conn == nil {
			c, err := o.f.dial(o.ctx)
			if err != nil {
				return 0, err
			}
			o.conn = c
		}
		resp, err := o.conn.RetrFrom(o.path, uint64(o.pos))
		if err != nil {
			o.drop()
			return 0, unavailable("ftp read "+o.path, err)
		}
		o.resp, o.rpos = resp, o.pos
	}
	if rest := o.size - o.pos; int64(len(p)) > rest {
		p = p[:rest]
	}
	n, err := o.resp.Read(p)
	o.pos += int64(n)
	o.rpos += int64(n)
	if errors.Is(err, io.EOF) {
		if o.pos < o.size {
			o.drop()
			return n, io.ErrUnexpectedEOF
		}
		err = nil
		if n == 0 {
			err = io.EOF
		}
	}
	return n, err
}

func (o *ftpObject) Seek(offset int64, whence int) (int64, error) {
	var abs int64
	switch whence {
	case io.SeekStart:
		abs = offset
	case io.SeekCurrent:
		abs = o.pos + offset
	case io.SeekEnd:
		abs = o.size + offset
	default:
		return 0, errors.New("ftp: bad whence")
	}
	if abs < 0 {
		return 0, errors.New("ftp: negative position")
	}
	o.pos = abs
	return abs, nil
}

// drop 은 진행 중인 전송과 연결을 끊는다. 중간에 멈춘 RETR 은 서버마다 다르게 끝나므로
// 연결째 닫고 다음에 새로 맺는다.
func (o *ftpObject) drop() {
	if o.resp != nil {
		_ = o.resp.SetDeadline(time.Now()) // 남은 데이터를 기다리지 않게
	}
	if o.conn != nil {
		_ = o.conn.Quit()
		o.conn = nil
	}
	if o.resp != nil {
		_ = o.resp.Close() // 데이터 연결을 닫는다 (제어 연결은 이미 닫혀 바로 끝난다)
		o.resp = nil
	}
}

func (o *ftpObject) Close() error {
	if o.resp != nil && o.rpos == o.size {
		err := o.resp.Close() // 끝까지 받았으면 정상 종료 응답을 읽는다
		o.resp = nil
		if o.conn != nil {
			o.conn.Quit()
			o.conn = nil
		}
		return err
	}
	o.drop()
	return nil
}
