package autoadjust

import (
	"context"
	"errors"
	"fmt"
	"image"
	"image/jpeg"
	"math"
	"os"
	"strings"
	"time"

	"github.com/Kadrick/home/backend/internal/gallery"
	"github.com/Kadrick/home/backend/internal/imageedit"
	"github.com/Kadrick/home/backend/internal/media"
)

// Answer 는 보정값 파일에 담는 사진 한 장의 보정값이다. 내보내기와 가져오기가 같은 모양을 쓴다.
// 서버 밖에서(예: Claude 와의 대화에서 사진을 보고) 만든 파일은 서버의 사진 id 를 모르므로,
// 파일 내용·이름·생김새로 서버에 있는 사진을 찾는다.
type Answer struct {
	MediaID string `json:"mediaId,omitempty"` // 이 서버에서 내보낸 파일이면 사진 id
	Name    string `json:"name"`              // 사진 파일 이름
	SHA256  string `json:"sha256,omitempty"`  // 원본 파일 내용의 해시. 메신저 등으로 옮기며 다시 압축됐으면 맞지 않는다
	Look    []byte `json:"look,omitempty"`    // Look 이 만든 생김새

	Adjust imageedit.Adjust `json:"adjust"`
	Grade  *imageedit.Grade `json:"grade,omitempty"`
	// Background 는 배경 정리 값이다. 인물 자리는 사진마다 달라서 담지 않는다.
	Background *imageedit.BackgroundAmount `json:"background,omitempty"`
	Reason     string                      `json:"reason,omitempty"`
	Origin     string                      `json:"origin,omitempty"` // 누가 정했는지: OriginMe 또는 모델 이름 (예: claude-opus-5-6)
}

// ImportResult 는 정답을 가져온 결과다.
type ImportResult struct {
	Matched []ImportMatch `json:"matched"`
	Missing []string      `json:"missing"` // 서버에서 같은 사진을 찾지 못한 정답의 파일 이름
}

// ImportMatch 는 정답 한 장과 짝지은 서버의 사진이다.
type ImportMatch struct {
	Name      string `json:"name"`
	MediaID   string `json:"mediaId"`
	MediaName string `json:"mediaName"`
}

// OriginMe 는 내가 직접 편집한 값이라는 표시다.
const OriginMe = "me"

// MaxAnswers 는 파일 하나로 가져올 수 있는 최대 장수다.
const MaxAnswers = 5000

// ErrBadAnswers 는 정답 파일의 내용이 잘못됐을 때 돌려준다.
var ErrBadAnswers = errors.New("bad answers")

const (
	lookGrid = 8
	lookSize = lookGrid * lookGrid * 3
	// lookLimit 는 같은 사진으로 볼 평균 색 차이(0~255)다. 줄이거나 다시 압축해도 이보다 훨씬 작다.
	lookLimit = 5.0
	// lookBudget 은 생김새로 찾는 데 쓸 시간이다. 썸네일이 없는 사진은 새로 만드느라 오래 걸릴 수 있고,
	// 웹 응답은 2분을 넘기면 끊긴다. 만든 썸네일은 남으므로 다시 가져오면 이어서 찾는다.
	lookBudget = time.Minute
)

// Look 은 사진을 가로세로 8칸으로 나눈 칸마다의 평균 색(RGB)이다. 크기나 압축이 달라도 거의 같다.
func Look(img image.Image) []byte {
	b := img.Bounds()
	out := make([]byte, 0, lookSize)
	for gy := range lookGrid {
		for gx := range lookGrid {
			x0, x1 := b.Min.X+b.Dx()*gx/lookGrid, b.Min.X+b.Dx()*(gx+1)/lookGrid
			y0, y1 := b.Min.Y+b.Dy()*gy/lookGrid, b.Min.Y+b.Dy()*(gy+1)/lookGrid
			var sum [3]uint64
			for y := y0; y < y1; y++ {
				for x := x0; x < x1; x++ {
					r, g, bl, _ := img.At(x, y).RGBA()
					sum[0], sum[1], sum[2] = sum[0]+uint64(r>>8), sum[1]+uint64(g>>8), sum[2]+uint64(bl>>8)
				}
			}
			n := uint64(max(1, (x1-x0)*(y1-y0)))
			out = append(out, byte(sum[0]/n), byte(sum[1]/n), byte(sum[2]/n))
		}
	}
	return out
}

func lookDistance(a, b []byte) float64 {
	if len(a) != lookSize || len(b) != lookSize {
		return math.Inf(1)
	}
	sum := 0.0
	for i := range a {
		sum += math.Abs(float64(a[i]) - float64(b[i]))
	}
	return sum / lookSize
}

// SameLook 은 두 사진의 색까지 거의 같은지 알려준다. 비교할 수 없으면 false 다.
func (s *Service) SameLook(ctx context.Context, a, b media.Media) bool {
	la, err := s.photoLook(ctx, a)
	if err != nil {
		return false
	}
	lb, err := s.photoLook(ctx, b)
	return err == nil && lookDistance(la, lb) <= lookLimit
}

// SetPreviews 는 정답을 가져올 때 생김새를 비교할 썸네일을 어디서 얻을지 정한다.
func (s *Service) SetPreviews(p Previewer) { s.previews = p }

// Export 는 지금 배우는 데 쓰는 보정값 전부다: 내가 저장한 편집(사진마다 가장 최근 것)과 처음 정답.
// 학습기를 켜지 않아도 된다. 다른 서버로 옮길 때도 사진을 찾을 수 있게 내용 해시와 생김새를 함께 넣는다.
func (s *Service) Export(ctx context.Context) ([]Answer, error) {
	samples, err := s.samples(ctx, false)
	if err != nil {
		return nil, err
	}
	lctx, cancel := context.WithTimeout(ctx, lookBudget)
	defer cancel()
	out := make([]Answer, 0, len(samples))
	for _, sm := range samples {
		a := Answer{MediaID: sm.src.ID, Name: sm.src.Name, Adjust: sm.Target, Grade: sm.grade, Background: sm.background, Reason: sm.reason, Origin: sm.origin}
		if m, err := s.store.Get(ctx, sm.src.ID); err == nil {
			a.SHA256 = m.SHA256
			if lctx.Err() == nil { // 시간이 다 되면 생김새 없이 내보낸다
				a.Look, _ = s.photoLook(lctx, m)
			}
		}
		out = append(out, a)
	}
	return out, ctx.Err()
}

// Import 는 밖에서 정한 정답을 서버의 사진과 짝지어 처음 정답으로 저장하고, 뒤에서 다시 학습한다.
// 학습기를 아직 설치하지 않았으면 저장만 한다. 설치하고 서버를 켜면 Start 가 배운다.
func (s *Service) Import(ctx context.Context, answers []Answer) (ImportResult, error) {
	if len(answers) == 0 || len(answers) > MaxAnswers {
		return ImportResult{}, fmt.Errorf("%w: 정답은 1 ~ %d 장이어야 합니다", ErrBadAnswers, MaxAnswers)
	}
	for _, a := range answers {
		if err := (imageedit.Recipe{Adjust: a.Adjust, Grade: a.Grade}).Validate(); err != nil {
			return ImportResult{}, fmt.Errorf("%w: %s: %w", ErrBadAnswers, a.Name, err)
		}
		if err := a.Background.Validate(); err != nil {
			return ImportResult{}, fmt.Errorf("%w: %s: %w", ErrBadAnswers, a.Name, err)
		}
	}
	found, err := s.match(ctx, answers)
	if err != nil {
		return ImportResult{}, err
	}
	res := ImportResult{Matched: []ImportMatch{}, Missing: []string{}}
	var add []Seed
	for i, a := range answers {
		m, ok := found[i]
		if !ok {
			res.Missing = append(res.Missing, a.Name)
			continue
		}
		add = append(add, Seed{
			SourceID: m.ID, Name: m.Name, Adjust: a.Adjust, Grade: a.Grade, Background: a.Background,
			Reason: a.Reason, Origin: a.Origin, CreatedAt: time.Now().UTC(),
		})
		res.Matched = append(res.Matched, ImportMatch{Name: a.Name, MediaID: m.ID, MediaName: m.Name})
	}
	if len(add) == 0 {
		return res, nil
	}
	if err := s.addSeeds(add...); err != nil {
		return ImportResult{}, err
	}
	if s.cmd != nil {
		go s.trainInBackground("answers imported")
	}
	return res, nil
}

// match 는 정답마다 서버의 사진을 찾는다 (정답 순서 → 사진). 확실한 것부터 짝짓고, 한 사진은 한 번만 쓴다.
//  0. 이 서버에서 내보낸 파일이면 사진 id
//  1. 파일 내용이 같은 사진
//  2. 이름이 같고 생김새도 같은 사진. 카메라가 번호를 다시 쓰므로 이름만으로는 믿지 않는다.
//     비교할 생김새가 없으면 그 이름이 하나뿐일 때만 쓴다.
//  3. 모든 사진 중 생김새가 같은 사진 (이름이 바뀐 경우)
func (s *Service) match(ctx context.Context, answers []Answer) (map[int]media.Media, error) {
	photos, err := s.originals(ctx)
	if err != nil {
		return nil, err
	}
	found := map[int]media.Media{}
	used := map[string]bool{}
	take := func(i int, m media.Media) {
		found[i] = m
		used[m.ID] = true
	}
	byID, bySum := map[string]media.Media{}, map[string]media.Media{}
	for _, m := range photos {
		byID[m.ID] = m
		if m.SHA256 != "" {
			bySum[strings.ToLower(m.SHA256)] = m
		}
	}
	for i, a := range answers {
		if m, ok := byID[a.MediaID]; ok && !used[m.ID] {
			take(i, m)
		}
	}
	for i, a := range answers {
		if _, ok := found[i]; ok {
			continue
		}
		if m, ok := bySum[strings.ToLower(a.SHA256)]; ok && !used[m.ID] {
			take(i, m)
		}
	}

	looks := map[string][]byte{}
	lookOf := func(ctx context.Context, m media.Media) []byte {
		if l, ok := looks[m.ID]; ok {
			return l
		}
		l, err := s.photoLook(ctx, m)
		if err != nil {
			if ctx.Err() == nil {
				s.log.Warn("autoadjust import: no thumbnail to compare", "id", m.ID, "err", err)
			}
			l = nil
		}
		looks[m.ID] = l
		return l
	}
	closest := func(ctx context.Context, a Answer, pool []media.Media) (media.Media, bool) {
		best, at := lookLimit, -1
		for j, m := range pool {
			if ctx.Err() != nil {
				break
			}
			if used[m.ID] {
				continue
			}
			if d := lookDistance(a.Look, lookOf(ctx, m)); d <= best {
				best, at = d, j
			}
		}
		if at < 0 {
			return media.Media{}, false
		}
		return pool[at], true
	}

	for i, a := range answers {
		if _, ok := found[i]; ok || a.Name == "" {
			continue
		}
		var same []media.Media
		for _, m := range photos {
			if strings.EqualFold(a.Name, m.Name) && !used[m.ID] {
				same = append(same, m)
			}
		}
		if len(a.Look) == 0 {
			if len(same) == 1 {
				take(i, same[0])
			}
		} else if m, ok := closest(ctx, a, same); ok {
			take(i, m)
		}
	}

	bctx, cancel := context.WithTimeout(ctx, lookBudget)
	defer cancel()
	for i, a := range answers {
		if _, ok := found[i]; ok || len(a.Look) == 0 {
			continue
		}
		if m, ok := closest(bctx, a, photos); ok {
			take(i, m)
		}
	}
	return found, ctx.Err()
}

// originals 는 학습할 수 있는 원본 사진 전부다 (편집본 제외).
func (s *Service) originals(ctx context.Context) ([]media.Media, error) {
	var out []media.Media
	cursor := ""
	for {
		items, next, err := s.store.List(ctx, media.ListOptions{Type: media.KindImage, Sort: media.SortTaken, Cursor: cursor, Limit: 100})
		if err != nil {
			return nil, err
		}
		for _, m := range items {
			if gradable(m) {
				out = append(out, m)
			}
		}
		if next == "" {
			return out, nil
		}
		cursor = next
	}
}

func (s *Service) photoLook(ctx context.Context, m media.Media) ([]byte, error) {
	if s.previews == nil {
		return nil, errors.New("no previews")
	}
	path, err := s.previews.Preview(ctx, m, gallery.SizeThumb)
	if err != nil {
		return nil, err
	}
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	img, err := jpeg.Decode(f)
	if err != nil {
		return nil, err
	}
	return Look(img), nil
}
