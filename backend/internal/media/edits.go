package media

import "context"

// EditPair 는 편집본 하나와 그 원본이다 (자동 보정 학습용).
type EditPair struct {
	EditID string
	// Source 는 원본 미디어다. 학습에 필요한 값(ID, Name, MimeType, Type, Path)만 채운다.
	Source Media
	// Recipe 는 편집 내용 JSON (imageedit.Recipe) 이다.
	Recipe string
}

// EditPairs 는 원본이 남아 있는 편집본을 오래된 편집부터 돌려준다.
func (s *Service) EditPairs(ctx context.Context) ([]EditPair, error) {
	rows, err := s.q.ListEditPairs(ctx)
	if err != nil {
		return nil, err
	}
	out := make([]EditPair, 0, len(rows))
	for _, r := range rows {
		out = append(out, EditPair{
			EditID: r.EditID,
			Recipe: r.EditRecipe.String,
			Source: Media{ID: r.SourceID, Name: r.SourceName, MimeType: r.SourceMimeType, Type: r.SourceType, Path: r.SourcePath},
		})
	}
	return out, nil
}
