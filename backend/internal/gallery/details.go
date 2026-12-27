package gallery

import (
	"context"
	"path/filepath"
	"strings"
)

// Details 는 공개 사진의 정보 화면에 보여줄 이름과 날짜다. 인터넷에 나가는 값이라
// 확장자와 촬영한 시·분은 뺀다.
type Details struct {
	Title   string `json:"title,omitempty"`
	TakenOn string `json:"takenOn,omitempty"` // 찍은 날 "2024-05-01" (카메라 시계 기준). 기록이 없으면 빠진다
}

// DetailsFor 는 공개된 사진들의 Details 다. 공개되지 않은 id 는 map 에 없다.
func (s *Service) DetailsFor(ctx context.Context, ids []string) (map[string]Details, error) {
	out := make(map[string]Details, len(ids))
	if len(ids) == 0 {
		return out, nil
	}
	rows, err := s.q.ListPhotoDetails(ctx, ids)
	if err != nil {
		return nil, err
	}
	for _, row := range rows {
		d := Details{Title: photoTitle(row.Name)}
		if t := row.TakenAt.String; len(t) >= len("2006-01-02") {
			d.TakenOn = t[:len("2006-01-02")]
		}
		out[row.ID] = d
	}
	return out, nil
}

// photoTitle 은 파일 이름에서 확장자를 떼고 밑줄을 띄어쓰기로 바꾼다 (웹의 displayTitle 과 같다).
func photoTitle(name string) string {
	base := strings.TrimSuffix(name, filepath.Ext(name))
	title := strings.Join(strings.Fields(strings.ReplaceAll(base, "_", " ")), " ")
	if title == "" {
		return name
	}
	return title
}
