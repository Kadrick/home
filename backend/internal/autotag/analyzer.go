package autotag

import (
	"context"
	"errors"
	"fmt"
	"math"
	"sort"
	"strings"
)

// Image 는 분석할 사진이다. 방향을 적용하고 EXIF 를 지운 JPEG 파생본이다.
type Image struct {
	Path     string // 파일 경로
	MimeType string // 지금은 항상 image/jpeg
}

// Label 은 분석 결과 태그 하나다.
type Label struct {
	Tag        string  `json:"tag"`
	Confidence float64 `json:"confidence"` // 0~1
	Analyzer   string  `json:"analyzer"`   // 이 태그를 낸 분석기 이름
	// Learned 는 사용자가 고친 태그로 배운 판단이라는 뜻이다. 다른 분석기의 결과보다 우선한다.
	Learned bool `json:"learned,omitempty"`
}

// Analyzer 는 사진 분석 어댑터다. 새 AI(외부 API, 로컬 모델 등)는 이것만 구현하면 붙는다.
// Analyze 는 Vocabulary 안의 태그만 돌려줘야 하며, 확신이 낮은 태그도 confidence 와 함께
// 돌려줘도 된다 (거르는 것은 Service 가 한다).
type Analyzer interface {
	Name() string
	Analyze(ctx context.Context, img Image) ([]Label, error)
}

// Closer 는 프로세스 같은 자원을 가진 분석기가 구현한다.
type Closer interface{ Close() error }

// Chain 은 여러 분석기를 차례로 돌려 결과를 합친다. 같은 태그는 사용자에게 배운(Learned) 결과를 먼저 쓰고,
// 그런 것이 없으면 confidence 가 높은 쪽을 쓴다 (지운 자동 태그를 다른 분석기가 계속 붙이지 않게).
// 일부가 실패해도 나머지 결과를 쓰고, 모두 실패했을 때만 오류를 돌려준다.
type Chain []Analyzer

// Name 은 "builtin+claude" 처럼 분석기 이름을 이은 것이다.
func (c Chain) Name() string {
	names := make([]string, len(c))
	for i, a := range c {
		names[i] = a.Name()
	}
	return strings.Join(names, "+")
}

// Analyze 는 모든 분석기를 돌려 결과를 합친다.
func (c Chain) Analyze(ctx context.Context, img Image) ([]Label, error) {
	best := map[string]Label{}
	var errs []error
	for _, a := range c {
		labels, err := a.Analyze(ctx, img)
		if err != nil {
			if ctx.Err() != nil {
				return nil, ctx.Err()
			}
			errs = append(errs, fmt.Errorf("%s: %w", a.Name(), err))
			continue
		}
		for _, l := range clean(labels, a.Name()) {
			if old, ok := best[l.Tag]; !ok || l.beats(old) {
				best[l.Tag] = l
			}
		}
	}
	if len(errs) == len(c) && len(c) > 0 {
		return nil, errors.Join(errs...)
	}
	out := make([]Label, 0, len(best))
	for _, l := range best {
		out = append(out, l)
	}
	sortLabels(out)
	if len(errs) > 0 {
		return out, &PartialError{Err: errors.Join(errs...)}
	}
	return out, nil
}

func (l Label) beats(old Label) bool {
	if l.Learned != old.Learned {
		return l.Learned
	}
	return l.Confidence > old.Confidence
}

// Close 는 자원을 가진 분석기를 모두 닫는다.
func (c Chain) Close() error {
	var errs []error
	for _, a := range c {
		if cl, ok := a.(Closer); ok {
			errs = append(errs, cl.Close())
		}
	}
	return errors.Join(errs...)
}

// PartialError 는 일부 분석기만 실패했다는 뜻이다. 결과는 함께 돌려준 것을 쓰면 된다.
type PartialError struct{ Err error }

func (e *PartialError) Error() string { return "some analyzers failed: " + e.Err.Error() }
func (e *PartialError) Unwrap() error { return e.Err }

// clean 은 목록 밖 태그·잘못된 값을 버리고, 분석기 이름을 채운다.
func clean(labels []Label, analyzer string) []Label {
	out := labels[:0:0]
	seen := map[string]bool{}
	for _, l := range labels {
		l.Tag = strings.ToLower(strings.TrimSpace(l.Tag))
		if !Known(l.Tag) || seen[l.Tag] || math.IsNaN(l.Confidence) {
			continue
		}
		seen[l.Tag] = true
		l.Confidence = math.Max(0, math.Min(1, l.Confidence))
		if l.Analyzer == "" {
			l.Analyzer = analyzer
		}
		out = append(out, l)
	}
	return out
}

// sortLabels 는 confidence 높은 순, 같으면 Vocabulary 순으로 정렬한다.
func sortLabels(ls []Label) {
	sort.SliceStable(ls, func(i, j int) bool {
		if ls[i].Confidence != ls[j].Confidence {
			return ls[i].Confidence > ls[j].Confidence
		}
		return vocabIndex[ls[i].Tag] < vocabIndex[ls[j].Tag]
	})
}
