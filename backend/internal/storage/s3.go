package storage

import (
	"context"
	"fmt"
	"io"
	"net/http"
	"path"
	"strings"

	"github.com/minio/minio-go/v7"
	"github.com/minio/minio-go/v7/pkg/credentials"
)

// S3Config 는 S3 호환 저장소(AWS S3, Cloudflare R2, Backblaze B2, MinIO, NAS 의 S3 서버 등) 설정이다.
type S3Config struct {
	Endpoint  string // 호스트[:포트] (예: s3.ap-northeast-2.amazonaws.com, 192.168.0.10:9000)
	Secure    bool   // https 로 접속 (http:// 로 적으면 false)
	Region    string // 비우면 서버에 묻는다
	Bucket    string
	Prefix    string // 버킷 안 폴더 (예: "home-media"). 비우면 버킷 맨 위
	AccessKey string
	SecretKey string
	PathStyle bool // 주소에 버킷 이름을 경로로 넣기 (MinIO·NAS 는 보통 true)

	Transport http.RoundTripper // 테스트용. 비우면 기본값
}

// S3 는 S3 호환 저장소에 파일을 둔다.
type S3 struct {
	c      *minio.Client
	cfg    S3Config
	prefix string
}

// NewS3 는 S3 를 만든다. 접속은 처음 쓸 때 한다.
func NewS3(cfg S3Config) (*S3, error) {
	if cfg.Endpoint == "" || cfg.Bucket == "" {
		return nil, fmt.Errorf("S3_ENDPOINT and S3_BUCKET are required")
	}
	lookup := minio.BucketLookupAuto
	if cfg.PathStyle {
		lookup = minio.BucketLookupPath
	}
	c, err := minio.New(cfg.Endpoint, &minio.Options{
		Creds:        credentials.NewStaticV4(cfg.AccessKey, cfg.SecretKey, ""),
		Secure:       cfg.Secure,
		Region:       cfg.Region,
		BucketLookup: lookup,
		Transport:    cfg.Transport,
	})
	if err != nil {
		return nil, fmt.Errorf("S3_ENDPOINT: %w", err)
	}
	return &S3{c: c, cfg: cfg, prefix: strings.Trim(cfg.Prefix, "/")}, nil
}

func (s *S3) Kind() string { return "s3" }
func (s *S3) Describe() string {
	scheme := "https"
	if !s.cfg.Secure {
		scheme = "http"
	}
	return fmt.Sprintf("s3 %s://%s/%s", scheme, s.cfg.Endpoint, path.Join(s.cfg.Bucket, s.prefix))
}

func (s *S3) object(key string) (string, error) {
	key, err := CleanKey(key)
	if err != nil {
		return "", err
	}
	if s.prefix == "" {
		return key, nil
	}
	return s.prefix + "/" + key, nil
}

func (s *S3) Put(ctx context.Context, key string, r io.Reader, size int64) error {
	name, err := s.object(key)
	if err != nil {
		return err
	}
	opts := minio.PutObjectOptions{ContentType: "application/octet-stream"}
	if size < 0 {
		opts.PartSize = 16 << 20 // 크기를 모를 때 기본값(수백 MB 버퍼) 대신 작은 조각으로 올린다
	}
	// S3 는 업로드가 끝나야 객체가 생기므로 중간에 실패해도 반쯤 쓴 파일이 남지 않는다.
	if _, err := s.c.PutObject(ctx, s.cfg.Bucket, name, r, size, opts); err != nil {
		return unavailable("s3 put "+key, err)
	}
	return nil
}

func (s *S3) Open(ctx context.Context, key string) (Object, error) {
	name, err := s.object(key)
	if err != nil {
		return nil, err
	}
	obj, err := s.c.GetObject(ctx, s.cfg.Bucket, name, minio.GetObjectOptions{})
	if err != nil {
		return nil, s.mapErr("s3 open "+key, err)
	}
	info, err := obj.Stat()
	if err != nil {
		obj.Close()
		return nil, s.mapErr("s3 open "+key, err)
	}
	return s3Object{obj, info.Size}, nil
}

func (s *S3) Delete(ctx context.Context, key string) error {
	name, err := s.object(key)
	if err != nil {
		return err
	}
	// S3 는 없는 객체를 지워도 성공으로 답한다.
	if err := s.c.RemoveObject(ctx, s.cfg.Bucket, name, minio.RemoveObjectOptions{}); err != nil {
		return s.mapErr("s3 delete "+key, err)
	}
	return nil
}

func (s *S3) Check(ctx context.Context) error {
	ok, err := s.c.BucketExists(ctx, s.cfg.Bucket)
	if err != nil {
		return unavailable("s3 check", err)
	}
	if !ok {
		return fmt.Errorf("s3 check: %w: bucket %q does not exist", ErrUnavailable, s.cfg.Bucket)
	}
	return nil
}

func (s *S3) mapErr(op string, err error) error {
	switch minio.ToErrorResponse(err).Code {
	case "NoSuchKey", "NotFound":
		return fmt.Errorf("%s: %w", op, ErrNotExist)
	}
	return unavailable(op, err)
}

type s3Object struct {
	*minio.Object
	size int64
}

func (o s3Object) Size() int64 { return o.size }
