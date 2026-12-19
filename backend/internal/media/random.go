package media

import (
	"context"
	"database/sql"
	"errors"

	"github.com/Kadrick/home/backend/internal/db/dbq"
)

// DisplayableImageTypes 는 브라우저(벽걸이 디스플레이 등)가 <img> 로 바로 띄울 수 있는
// 이미지 MIME 이다. RAW(.arw 등), HEIC, SVG 는 넣지 않는다.
var DisplayableImageTypes = []string{"image/jpeg", "image/png", "image/webp", "image/gif", "image/avif", "image/bmp"}

// RandomFilter 는 무작위로 고를 범위다.
type RandomFilter struct {
	Kind   string // 미디어 종류 (필수)
	Person string // 모델 id. 빈 값이면 전체.
	Tag    string // 태그 id. 작품 태그면 그 작품의 캐릭터도 포함. 빈 값이면 전체.
}

// Random 은 f 범위의 미디어 중 exclude 에 없는 것을 하나 무작위로 고른다.
// 종류가 image 이면 DisplayableImageTypes 인 것만 고른다.
// 고를 수 있는 것이 없으면 ErrNotFound 를 돌려준다.
// 집 서버 규모(수만 장)에서는 ORDER BY RANDOM() 으로 충분하다.
func (s *Service) Random(ctx context.Context, f RandomFilter, exclude []string) (Media, error) {
	if len(exclude) == 0 {
		// sqlc 는 빈 목록을 NOT IN (NULL) 로 바꾸는데, 그러면 아무 행도 안 나온다.
		exclude = []string{""}
	}
	row, err := s.q.RandomMedia(ctx, dbq.RandomMediaParams{
		Kind:    f.Kind,
		AnyMime: f.Kind != KindImage,
		Mimes:   DisplayableImageTypes,
		Exclude: exclude,
		Person:  optional(f.Person),
		Tag:     optional(f.Tag),
	})
	if errors.Is(err, sql.ErrNoRows) {
		return Media{}, ErrNotFound
	}
	if err != nil {
		return Media{}, err
	}
	return fromRow(row)
}
