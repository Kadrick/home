package media

import (
	"context"
	"database/sql"
	"errors"

	"github.com/Kadrick/home/backend/internal/db/dbq"
)

// Random 은 종류가 kind 인 미디어 중 exclude 에 없는 것을 하나 무작위로 고른다.
// 고를 수 있는 것이 없으면 ErrNotFound 를 돌려준다.
// 집 서버 규모(수만 장)에서는 ORDER BY RANDOM() 으로 충분하다.
func (s *Service) Random(ctx context.Context, kind string, exclude []string) (Media, error) {
	if len(exclude) == 0 {
		// sqlc 는 빈 목록을 NOT IN (NULL) 로 바꾸는데, 그러면 아무 행도 안 나온다.
		exclude = []string{""}
	}
	row, err := s.q.RandomMedia(ctx, dbq.RandomMediaParams{Kind: kind, Exclude: exclude})
	if errors.Is(err, sql.ErrNoRows) {
		return Media{}, ErrNotFound
	}
	if err != nil {
		return Media{}, err
	}
	return fromRow(row)
}
