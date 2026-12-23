package autoadjust

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"sync"
	"time"

	"github.com/Kadrick/home/backend/internal/gallery"
	"github.com/Kadrick/home/backend/internal/imageedit"
	"github.com/Kadrick/home/backend/internal/media"
)

// Seed 는 내가 직접 편집하지 않은 사진에 Teacher(Claude)가 정해 준 보정 값이다.
// 편집 기록이 없을 때 학습기의 처음 정답으로 쓰고, 같은 사진을 내가 편집하면 내 편집이 이긴다.
type Seed struct {
	SourceID string           `json:"sourceId"`
	Name     string           `json:"name"`
	Adjust   imageedit.Adjust `json:"adjust"`
	// Grade 는 전문 보정 값이다. 전문 보정을 쓰지 않았거나 예전에 받은 정답이면 없다.
	Grade *imageedit.Grade `json:"grade,omitempty"`
	// Background 는 배경 정리 값이다. 정하지 않았으면 없다.
	Background *imageedit.BackgroundAmount `json:"background,omitempty"`
	// Baseline 은 그때의 자동 레벨 값이다. 가져온 정답에는 없고, 배울 때 사진에서 잰다.
	Baseline  *imageedit.Adjust `json:"baseline,omitempty"`
	Reason    string            `json:"reason,omitempty"`
	Origin    string            `json:"origin"` // 예: claude-opus-5-5
	CreatedAt time.Time         `json:"createdAt"`
}

// BootstrapStatus 는 처음 정답 만들기의 진행 상황이다.
type BootstrapStatus struct {
	Running    bool       `json:"running"`
	Total      int        `json:"total"`
	Done       int        `json:"done"`
	Failed     int        `json:"failed"`
	Error      string     `json:"error,omitempty"` // 마지막 실패 이유
	StartedAt  *time.Time `json:"startedAt,omitempty"`
	FinishedAt *time.Time `json:"finishedAt,omitempty"`
}

// Previewer 는 Teacher 에게 보낼, EXIF(위치 정보 등)를 지운 JPEG 파생본 경로를 준다 (*gallery.Service).
type Previewer interface {
	Preview(ctx context.Context, m media.Media, size gallery.Size) (string, error)
}

var (
	// ErrNoTeacher 는 AUTOADJUST_TEACHER 를 켜지 않고 처음 정답 만들기를 부탁했을 때 돌려준다.
	ErrNoTeacher = errors.New("AUTOADJUST_TEACHER is not set")
	// ErrBootstrapping 은 이미 처음 정답을 만드는 중일 때 돌려준다.
	ErrBootstrapping = errors.New("already bootstrapping")
	// ErrNoCandidates 는 정답을 받을 사진이 없을 때 돌려준다.
	ErrNoCandidates = errors.New("no photos to grade")
)

// MaxBootstrap 은 한 번에 Teacher 에게 맡길 수 있는 최대 장수다.
const MaxBootstrap = 50

// seedFile 은 DATA_DIR/autoadjust/seeds.json 을 읽고 쓴다.
type seedFile struct {
	path string
	mu   sync.Mutex
}

func (f *seedFile) load() ([]Seed, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.loadLocked()
}

func (f *seedFile) loadLocked() ([]Seed, error) {
	if f.path == "" {
		return nil, nil
	}
	b, err := os.ReadFile(f.path)
	if errors.Is(err, os.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	var seeds []Seed
	if err := json.Unmarshal(b, &seeds); err != nil {
		return nil, fmt.Errorf("%s: %w", f.path, err)
	}
	return seeds, nil
}

// update 는 시드 목록을 읽어 fn 으로 바꾼 뒤 저장한다.
func (f *seedFile) update(fn func([]Seed) []Seed) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.path == "" {
		return errors.New("autoadjust: no data dir for seeds")
	}
	seeds, err := f.loadLocked()
	if err != nil {
		return err
	}
	seeds = fn(seeds)
	if err := os.MkdirAll(filepath.Dir(f.path), 0o755); err != nil {
		return err
	}
	b, err := json.MarshalIndent(seeds, "", "  ")
	if err != nil {
		return err
	}
	tmp := f.path + ".tmp"
	if err := os.WriteFile(tmp, b, 0o644); err != nil {
		return err
	}
	return os.Rename(tmp, f.path) // 쓰다 끊겨도 옛 파일이 남게
}

// SetTeacher 는 처음 정답을 만들어 줄 Teacher 와, Teacher 에게 보낼 파생본을 만들 Previewer 를 정한다.
func (s *Service) SetTeacher(t Teacher, p Previewer) {
	s.teacher, s.previews = t, p
}

// Seeds 는 Teacher 가 만든 정답 목록을 돌려준다 (오래된 것부터).
func (s *Service) Seeds() ([]Seed, error) { return s.seeds.load() }

// addSeeds 는 정답을 더한다. 같은 사진의 옛 정답은 바꾼다.
func (s *Service) addSeeds(add ...Seed) error {
	fresh := map[string]bool{}
	for _, sd := range add {
		fresh[sd.SourceID] = true
	}
	return s.seeds.update(func(seeds []Seed) []Seed {
		return append(slices.DeleteFunc(seeds, func(sd Seed) bool { return fresh[sd.SourceID] }), add...)
	})
}

// gradable 은 정답을 붙일 수 있는 사진인지 알려준다 (편집본이 아니고, 편집기가 여는 형식).
func gradable(m media.Media) bool {
	return m.Type == media.KindImage && imageedit.Supported(m.MimeType) && m.SourceID == ""
}

// DeleteSeed 는 정답 하나를 지운다 (마음에 안 드는 값). 없으면 아무 일도 하지 않는다.
// 다음 학습부터 빠진다.
func (s *Service) DeleteSeed(sourceID string) error {
	if s.seeds.path == "" {
		return nil // 저장할 곳이 없으면 지울 것도 없다
	}
	return s.seeds.update(func(seeds []Seed) []Seed {
		out := seeds[:0]
		for _, sd := range seeds {
			if sd.SourceID != sourceID {
				out = append(out, sd)
			}
		}
		return out
	})
}

// MoveSeed 는 사진 from 의 정답을 내용이 똑같은 사진 to 로 옮긴다 (두 번 올린 사진의 한쪽을 지울 때).
// to 에 이미 정답이 있으면 그것을 남긴다. from 에 정답이 없으면 아무 일도 하지 않는다.
func (s *Service) MoveSeed(from, to string) error {
	has := func(seeds []Seed, id string) bool {
		return slices.ContainsFunc(seeds, func(sd Seed) bool { return sd.SourceID == id })
	}
	if seeds, err := s.seeds.load(); err != nil || !has(seeds, from) {
		return err
	}
	return s.seeds.update(func(seeds []Seed) []Seed {
		if has(seeds, to) {
			return slices.DeleteFunc(seeds, func(sd Seed) bool { return sd.SourceID == from })
		}
		for i := range seeds {
			if seeds[i].SourceID == from {
				seeds[i].SourceID = to
			}
		}
		return seeds
	})
}

// Bootstrap 은 사진 count 장(또는 ids 로 고른 사진)을 Teacher 에게 맡겨 처음 정답을 만들고, 끝나면 학습한다.
// 뒤에서 돌고 바로 돌아온다. 진행 상황은 Status().Bootstrap 에 있다.
func (s *Service) Bootstrap(ctx context.Context, ids []string, count int) (BootstrapStatus, error) {
	if s.cmd == nil {
		return BootstrapStatus{}, ErrBuiltin
	}
	if s.teacher == nil || s.previews == nil {
		return BootstrapStatus{}, ErrNoTeacher
	}
	count = min(max(count, 1), MaxBootstrap)
	if !s.bootstrapping.CompareAndSwap(false, true) {
		return BootstrapStatus{}, ErrBootstrapping
	}
	picks, err := s.candidates(ctx, ids, count)
	if err == nil && len(picks) == 0 {
		err = ErrNoCandidates
	}
	if err != nil {
		s.bootstrapping.Store(false)
		return BootstrapStatus{}, err
	}
	now := time.Now().UTC()
	st := BootstrapStatus{Running: true, Total: len(picks), StartedAt: &now}
	s.mu.Lock()
	s.boot = st
	s.mu.Unlock()
	go s.runBootstrap(picks)
	return st, nil
}

func (s *Service) runBootstrap(picks []media.Media) {
	defer s.bootstrapping.Store(false)
	ctx, cancel := context.WithTimeout(context.Background(), time.Duration(len(picks))*3*time.Minute)
	defer cancel()
	added := 0
	for _, m := range picks {
		seed, err := s.grade(ctx, m)
		if err == nil {
			err = s.addSeeds(seed)
		}
		s.mu.Lock()
		if err != nil {
			s.boot.Failed++
			s.boot.Error = err.Error()
			s.log.Warn("autoadjust bootstrap: grade failed", "id", m.ID, "err", err)
		} else {
			s.boot.Done++
			added++
		}
		s.mu.Unlock()
		if ctx.Err() != nil {
			break
		}
	}
	if added > 0 {
		st, err := s.Train(ctx)
		if err != nil && !errors.Is(err, ErrTraining) {
			s.log.Warn("autoadjust bootstrap: training failed", "err", err)
		} else if err == nil {
			s.log.Info("autoadjust bootstrapped", "seeds", added, "samples", st.Samples)
		}
	}
	now := time.Now().UTC()
	s.mu.Lock()
	s.boot.Running = false
	s.boot.FinishedAt = &now
	s.mu.Unlock()
}

// grade 는 사진 한 장을 Teacher 에게 맡긴다. 보내는 것은 EXIF 를 지운 크게 보기용 파생본(긴 변 2048px)뿐이다.
func (s *Service) grade(ctx context.Context, m media.Media) (Seed, error) {
	base, err := s.baselineOf(ctx, m)
	if err != nil {
		return Seed{}, fmt.Errorf("auto levels: %w", err)
	}
	path, err := s.previews.Preview(ctx, m, gallery.SizeDisplay)
	if err != nil {
		return Seed{}, fmt.Errorf("preview: %w", err)
	}
	fix, err := s.teacher.Grade(ctx, path, base)
	if err != nil {
		return Seed{}, err
	}
	return Seed{
		SourceID: m.ID, Name: m.Name, Adjust: fix.Adjust, Grade: fix.Grade, Baseline: &base, Reason: fix.Reason,
		Origin: s.teacher.Name(), CreatedAt: time.Now().UTC(),
	}, nil
}

// candidates 는 정답을 받을 사진을 고른다. ids 가 있으면 그 사진들, 없으면 최근 사진 300장 중
// 아직 편집하지도 정답을 받지도 않은 것에서 고르게 count 장 (한 행사에 몰리지 않게 띄엄띄엄).
func (s *Service) candidates(ctx context.Context, ids []string, count int) ([]media.Media, error) {
	if len(ids) > 0 {
		var out []media.Media
		for _, id := range ids {
			m, err := s.store.Get(ctx, id)
			if err != nil {
				return nil, fmt.Errorf("%s: %w", id, err)
			}
			if !gradable(m) {
				return nil, fmt.Errorf("%s: %w", id, imageedit.ErrUnsupported)
			}
			out = append(out, m)
			if len(out) == MaxBootstrap {
				break
			}
		}
		return out, nil
	}

	taken := map[string]bool{}
	pairs, err := s.store.EditPairs(ctx)
	if err != nil {
		return nil, err
	}
	for _, p := range pairs {
		taken[p.Source.ID] = true
	}
	seeds, err := s.seeds.load()
	if err != nil {
		return nil, err
	}
	for _, sd := range seeds {
		taken[sd.SourceID] = true
	}
	var pool []media.Media
	cursor := ""
	for len(pool) < 300 {
		items, next, err := s.store.List(ctx, media.ListOptions{Type: media.KindImage, Sort: media.SortTaken, Cursor: cursor, Limit: 100})
		if err != nil {
			return nil, err
		}
		for _, m := range items {
			if gradable(m) && !taken[m.ID] {
				pool = append(pool, m)
			}
		}
		if next == "" {
			break
		}
		cursor = next
	}
	if len(pool) <= count {
		return pool, nil
	}
	out := make([]media.Media, 0, count)
	for i := range count {
		out = append(out, pool[i*len(pool)/count])
	}
	return out, nil
}
