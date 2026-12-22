package backup

import (
	"context"
	"io"

	"github.com/Kadrick/home/backend/internal/media"
)

// MediaSource 는 서버의 미디어(원본·편집본 모두)를 백업 원본 목록으로 쓴다.
// 원본이 원격 저장소(STORAGE=s3|ftp)에 있어도 media.Service 가 읽어 온다.
type MediaSource struct{ Media *media.Service }

func (s MediaSource) Each(ctx context.Context, fn func(File) error) error {
	cursor := ""
	for {
		items, next, err := s.Media.List(ctx, media.ListOptions{Limit: 200, Cursor: cursor})
		if err != nil {
			return err
		}
		for _, m := range items {
			if m.Path == "" {
				continue
			}
			if err := fn(File{Key: m.Path, Size: m.Size, SHA256: m.SHA256}); err != nil {
				return err
			}
		}
		if next == "" {
			return nil
		}
		cursor = next
	}
}

func (s MediaSource) Open(ctx context.Context, key string) (io.ReadCloser, error) {
	return s.Media.Open(ctx, media.Media{Path: key})
}
