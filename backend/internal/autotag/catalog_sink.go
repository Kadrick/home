package autotag

import (
	"context"
	"database/sql"
	"fmt"

	"github.com/Kadrick/home/backend/internal/catalog"
	"github.com/Kadrick/home/backend/internal/db/dbq"
)

// CatalogSink 는 분석 결과를 태그 목록(media_tags)에 source='auto' 로 붙인다.
// 태그는 kind='category', 이름은 Vocabulary 의 영어 slug 다.
//
// 다시 분석하면 이전 자동 태그를 지우고 새 결과로 바꾼다 (일부 분석기만 성공했으면 지우지 않고 더한다). 사용자가 직접 단 태그(manual)와
// 지운 자동 태그(rejected)는 그대로 두므로, 지운 태그는 다시 분석해도 살아나지 않는다.
type CatalogSink struct {
	catalog *catalog.Service
	q       *dbq.Queries
}

// NewCatalogSink 는 CatalogSink 를 만든다.
func NewCatalogSink(conn *sql.DB, c *catalog.Service) *CatalogSink {
	return &CatalogSink{catalog: c, q: dbq.New(conn)}
}

func (s *CatalogSink) ApplyAutoTags(ctx context.Context, mediaID string, labels []Label, partial bool) error {
	if !partial {
		if err := s.q.ClearAutoTags(ctx, mediaID); err != nil {
			return fmt.Errorf("clear old auto tags: %w", err)
		}
	}
	for _, l := range labels {
		tag, err := s.catalog.EnsureTag(ctx, catalog.KindCategory, l.Tag, nil)
		if err != nil {
			return fmt.Errorf("tag %s: %w", l.Tag, err)
		}
		if err := s.catalog.AttachAutoTag(ctx, mediaID, tag.ID, l.Confidence, l.Analyzer); err != nil {
			return fmt.Errorf("attach %s: %w", l.Tag, err)
		}
	}
	return nil
}
