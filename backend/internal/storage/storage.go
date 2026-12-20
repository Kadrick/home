// Package storage 는 미디어 원본 파일을 어디에 둘지 고르는 어댑터다.
//
// 기본은 이 PC 의 폴더(MEDIA_DIR, Local)이고, 설정(STORAGE)으로 S3 호환 원격 저장소(S3)나
// 다른 PC 의 FTP 서버(FTP)로 바꿀 수 있다. 메타데이터(SQLite)·썸네일 같은 파생본은 어느 경우에도
// 이 PC 에 남는다. 원본만 어댑터로 간다.
//
// 키(key)는 '/' 로 나눈 상대 경로다 (예: "originals/2026/12/<id>.jpg"). DB 의 media.path 값과 같다.
package storage

import (
	"context"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"path"
	"strings"
)

// ErrNotExist 는 키에 해당하는 파일이 없을 때 돌려준다. errors.Is(err, fs.ErrNotExist) 로도 확인된다.
var ErrNotExist = fs.ErrNotExist

// ErrUnavailable 은 저장소에 닿지 못했거나(연결·로그인 실패 등) 저장소가 요청을 거절했을 때 감싸서 돌려준다.
var ErrUnavailable = errors.New("storage unavailable")

// Store 는 원본 파일을 두는 곳 하나다. 여러 고루틴에서 함께 써도 된다.
type Store interface {
	// Kind 는 "local", "s3", "ftp" 중 하나다.
	Kind() string
	// Describe 는 로그·안내에 쓸 설명이다. 비밀번호·키는 넣지 않는다.
	Describe() string
	// Put 은 r 의 내용(size 바이트, 모르면 -1)을 key 로 저장한다. 같은 키가 있으면 덮어쓴다.
	// 중간에 실패하면 반쯤 쓴 파일이 key 로 보이지 않게 한다.
	Put(ctx context.Context, key string, r io.Reader, size int64) error
	// Open 은 key 의 파일을 연다. 없으면 ErrNotExist 를 감싼 오류다.
	Open(ctx context.Context, key string) (Object, error)
	// Delete 는 key 의 파일을 지운다. 이미 없으면 nil 이다.
	Delete(ctx context.Context, key string) error
	// Check 는 저장소에 닿을 수 있고 쓸 수 있는 상태인지 확인한다 (시작할 때 안내용).
	Check(ctx context.Context) error
}

// Object 는 연 파일이다. Seek 를 지원하므로 http.ServeContent 의 Range 요청에 바로 쓸 수 있다.
// ReadAt 은 EXIF 처럼 파일 여기저기를 조금씩 읽을 때 쓴다.
type Object interface {
	io.ReadSeekCloser
	io.ReaderAt
	Size() int64
}

// FileMover 는 이 PC 의 파일을 복사 없이 옮겨 저장할 수 있는 저장소다 (Local).
// 성공하면 src 는 없어진다.
type FileMover interface {
	MoveFile(ctx context.Context, key, src string) error
}

// LocalPather 는 파일이 이 PC 의 디스크에 그대로 있는 저장소다 (Local).
// 외부 프로그램(자동 보정 학습기 등)에 경로를 넘길 때 내려받지 않아도 된다.
type LocalPather interface {
	LocalPath(key string) (string, error)
}

// CleanKey 는 키를 확인한다. 절대 경로, '..', 빈 조각, '\' 는 받지 않는다.
func CleanKey(key string) (string, error) {
	if key == "" || strings.Contains(key, `\`) || strings.HasPrefix(key, "/") {
		return "", fmt.Errorf("storage: bad key %q", key)
	}
	if path.Clean(key) != key {
		return "", fmt.Errorf("storage: bad key %q", key)
	}
	for _, part := range strings.Split(key, "/") {
		if part == "" || part == "." || part == ".." {
			return "", fmt.Errorf("storage: bad key %q", key)
		}
	}
	return key, nil
}

func unavailable(op string, err error) error {
	if err == nil || errors.Is(err, ErrUnavailable) || errors.Is(err, context.Canceled) || errors.Is(err, context.DeadlineExceeded) {
		return err
	}
	return fmt.Errorf("%s: %w: %w", op, ErrUnavailable, err)
}
