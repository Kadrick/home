// Package autoadjust 는 편집 화면의 "자동 보정" 값을 정한다.
//
// 기본(builtin)은 imageedit.AutoAdjust(자동 레벨) 그대로다. command 를 켜면 Python 학습기가
// 사용자가 저장한 편집(원본 → 최종 슬라이더 값)을 배워서, 자동 레벨 값에 "내가 보통 더 고치는 만큼"을
// 더해 돌려준다. 학습기가 없거나 느리거나 실패하면 언제나 자동 레벨 값으로 돌아간다.
package autoadjust

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"maps"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/Kadrick/home/backend/internal/catalog"
	"github.com/Kadrick/home/backend/internal/imageedit"
	"github.com/Kadrick/home/backend/internal/media"
)

// Store 는 학습에 쓸 편집 기록과 사진을 준다 (*media.Service).
type Store interface {
	EditPairs(ctx context.Context) ([]media.EditPair, error)
	// ReadFile 은 원본 파일 내용이다.
	ReadFile(ctx context.Context, m media.Media) ([]byte, error)
	// LocalPath 는 학습기 프로그램에 넘길 이 PC 의 파일 경로다. 원격 저장소면 사본을 내려받고,
	// release 를 부를 때까지 그 사본을 지우지 않는다.
	LocalPath(ctx context.Context, m media.Media) (path string, release func(), err error)
	Get(ctx context.Context, id string) (media.Media, error)
	List(ctx context.Context, opt media.ListOptions) ([]media.Media, string, error)
}

// Labels 는 사진에 붙은 태그와 모델을 준다 (*catalog.Service). 사진 종류마다 다른 보정 취향을 배우는 데 쓴다.
type Labels interface {
	LabelsFor(ctx context.Context, mediaIDs []string) (map[string]catalog.Labels, error)
}

// Tag 는 학습한 모델이 실제로 쓰는 태그다. Kind 는 태그 종류(category, character ...) 또는 person(모델).
type Tag struct {
	Kind string `json:"kind"`
	Name string `json:"name"`
}

// Suggestion 은 편집 화면에 넣을 추천 값이다.
type Suggestion struct {
	Adjust imageedit.Adjust `json:"adjust"`
	// Grade 는 전문 보정(노출·하이라이트·색상별·곡선 등) 추천이다. 내가 쓰는 항목이나 기본 성향이 있을 때만 있다.
	Grade *imageedit.Grade `json:"grade,omitempty"`
	// Background 는 배경 정리(흐리기·색 누르기·밝기) 추천이다. 인물 자리는 웹이 따로 찾는다.
	Background *imageedit.BackgroundAmount `json:"background,omitempty"`
	// Method 는 값을 정한 방식: "auto-levels-v1"(자동 레벨), "personal-v1"(내 편집 학습) 등.
	// 기본 성향을 켜면 "+skin-bright" 처럼 뒤에 붙는다.
	Method string `json:"method"`
	// Samples 는 학습에 쓴 편집 수다 (자동 레벨만 쓰면 0).
	Samples int `json:"samples"`
}

// Metrics 는 학습 때 잰 교차 검증 결과다. 처음 보는 사진에서 슬라이더 값(-1~1) 평균 오차.
type Metrics struct {
	Folds       int     `json:"folds"`
	BaselineMAE float64 `json:"baselineMae"`        // 자동 레벨 값과 내 최종값의 차이
	ModelMAE    float64 `json:"modelMae"`           // 학습한 추천과 내 최종값의 차이
	ColorMAE    float64 `json:"colorMae,omitempty"` // 태그 없이 색만 봤을 때의 차이 (태그를 쓸 때만)
}

// Status 는 학습 상태다 (GET /api/auto-adjust/status).
type Status struct {
	Mode      string   `json:"mode"`
	Prior     string   `json:"prior,omitempty"`
	Teacher   string   `json:"teacher,omitempty"` // 처음 정답을 만들어 줄 모델 (AUTOADJUST_TEACHER). 비면 꺼짐
	Seeds     int      `json:"seeds"`             // Teacher 가 만든 정답 수 (내가 편집한 사진은 빼고 센다)
	Method    string   `json:"method"`
	Samples   int      `json:"samples"`   // 지금 모델이 배운 편집 수
	Available int      `json:"available"` // 지금 학습에 쓸 수 있는 편집 수
	Training  bool     `json:"training"`
	TrainedAt *string  `json:"trainedAt"`
	Metrics   *Metrics `json:"metrics,omitempty"`
	// Tags 는 모델이 함께 쓰는 태그다. 색만 볼 때보다 정확해질 때만 있다.
	Tags []Tag `json:"tags"`
	// Subjects 는 사진 주제(people, landscape 등)마다 배운 편집 수다. 배우지 않은 주제에는 자동 레벨만 쓴다.
	Subjects map[string]int `json:"subjects,omitempty"`
	Error    string         `json:"error,omitempty"`
	// Bootstrap 은 처음 정답 만들기 진행 상황이다 (한 번도 안 했으면 nil).
	Bootstrap *BootstrapStatus `json:"bootstrap,omitempty"`
}

// ErrTraining 은 이미 학습 중일 때 돌려준다.
var ErrTraining = errors.New("already training")

// ErrBuiltin 은 학습기 없이(AUTOADJUST=builtin) 학습을 부탁했을 때 돌려준다.
var ErrBuiltin = errors.New("AUTOADJUST is builtin: set AUTOADJUST=command to learn from edits")

// Service 는 자동 보정 추천과 학습을 맡는다.
type Service struct {
	cfg   Config
	store Store
	cmd   *Command // nil 이면 builtin
	log   *slog.Logger
	// baseline 은 자동 레벨 계산 (테스트에서 바꿀 수 있게).
	baseline func(data []byte, mimeType string) (imageedit.Adjust, error)

	labels   Labels // nil 이면 태그 없이 색만 배운다
	teacher  Teacher
	previews Previewer
	seeds    seedFile

	training      atomic.Bool
	bootstrapping atomic.Bool
	boot          BootstrapStatus // s.mu 로 지킨다
	mu            sync.Mutex
	tagsEvery     time.Duration               // 학습한 사진의 태그가 바뀌었는지 살펴보는 간격
	trainedKey    string                      // 모델이 배운 태그 상태 (tagsKey)
	triedKey      string                      // 마지막으로 학습해 본 태그 상태 (실패해도 되풀이하지 않게)
	pending       int                         // 마지막 학습 뒤 저장한 색 편집 수
	baselines     map[string]imageedit.Adjust // 원본 id → 자동 레벨 값 (학습 때 다시 계산하지 않게)
	last          Status                      // 학습기에서 마지막으로 받은 상태
}

// New 는 Service 를 만든다. dataDir 아래 autoadjust/model.json 에 모델을 둔다.
func New(cfg Config, store Store, dataDir string, log *slog.Logger) *Service {
	if log == nil {
		log = slog.New(slog.DiscardHandler)
	}
	s := &Service{cfg: cfg, store: store, log: log, baseline: imageedit.AutoAdjust, baselines: map[string]imageedit.Adjust{}, tagsEvery: time.Minute}
	if dataDir != "" {
		s.seeds.path = filepath.Join(dataDir, "autoadjust", "seeds.json")
	}
	if cfg.Mode == "command" {
		env := []string{
			"AUTOADJUST_MODEL_PATH=" + filepath.Join(dataDir, "autoadjust", "model.json"),
			"AUTOADJUST_PRIOR=" + cfg.Prior,
			"PYTHONIOENCODING=utf-8", // Windows 에서 한글 경로·로그가 깨지지 않게
		}
		s.cmd = NewCommand(cfg.Command, env, log)
	}
	s.last = Status{Mode: cfg.Mode, Prior: cfg.Prior, Method: imageedit.AutoMethod, Tags: []Tag{}}
	return s
}

// SetLabels 는 추천과 학습에 함께 쓸 태그를 어디서 읽을지 정한다.
func (s *Service) SetLabels(l Labels) { s.labels = l }

// tagsOf 는 사진마다 학습기에 넘길 태그("종류:이름")다. 못 읽으면 색만으로 계속한다.
func (s *Service) tagsOf(ctx context.Context, ids ...string) map[string][]string {
	tags, err := s.readTags(ctx, ids)
	if err != nil {
		s.log.Warn("autoadjust: read tags, using colors only", "err", err)
	}
	return tags
}

func (s *Service) readTags(ctx context.Context, ids []string) (map[string][]string, error) {
	out := map[string][]string{}
	if s.labels == nil {
		return out, nil
	}
	labels, err := s.labels.LabelsFor(ctx, ids)
	if err != nil {
		return out, err
	}
	for id, l := range labels {
		for _, t := range l.Tags {
			out[id] = append(out[id], t.Kind+":"+t.Name)
		}
		for _, p := range l.People {
			out[id] = append(out[id], "person:"+p.Name)
		}
	}
	return out, nil
}

// tagsKey 는 학습에 쓸 사진들의 지금 태그 상태를 줄인 값이다. 못 읽으면 빈 값.
func (s *Service) tagsKey(ctx context.Context) string {
	if s.labels == nil {
		return ""
	}
	samples, err := s.samples(ctx, false)
	if err != nil || len(samples) == 0 {
		return ""
	}
	ids := make([]string, len(samples))
	for i, sm := range samples {
		ids[i] = sm.src.ID
	}
	tags, err := s.readTags(ctx, ids)
	if err != nil {
		return ""
	}
	slices.Sort(ids)
	h := sha256.New()
	for _, id := range ids {
		row := slices.Clone(tags[id])
		slices.Sort(row)
		fmt.Fprintf(h, "%q %q\n", id, row)
	}
	return hex.EncodeToString(h.Sum(nil)[:8])
}

// retrainIfTagged 는 배운 사진의 태그가 그 뒤에 바뀌었으면 다시 학습한다. 자동 분류는 업로드보다 늦게 끝나므로,
// 그 전에 배운 모델은 인물 사진인지 모른 채 배운 것이다.
func (s *Service) retrainIfTagged(ctx context.Context) {
	if s.training.Load() {
		return
	}
	key := s.tagsKey(ctx)
	s.mu.Lock()
	changed := key != "" && s.last.Samples > 0 && key != s.trainedKey && key != s.triedKey
	s.mu.Unlock()
	if changed {
		s.trainInBackground("tags changed")
	}
}

// Close 는 학습기 프로세스를 끝낸다.
func (s *Service) Close() error {
	if s.cmd == nil {
		return nil
	}
	return s.cmd.Close()
}

// Suggest 는 사진(data, 원본 src) 의 자동 보정 값을 정한다.
func (s *Service) Suggest(ctx context.Context, src media.Media, data []byte) (Suggestion, error) {
	base, err := s.baseline(data, src.MimeType)
	if err != nil {
		return Suggestion{}, err
	}
	s.mu.Lock()
	s.baselines[src.ID] = base
	s.mu.Unlock()
	fallback := Suggestion{Adjust: base, Method: imageedit.AutoMethod}
	if s.cmd == nil {
		return fallback, nil
	}
	cctx, cancel := context.WithTimeout(ctx, s.cfg.SuggestTimeout)
	defer cancel()
	var resp struct {
		Suggestion
		Extra map[string]float64 `json:"extra"`
	}
	image, release, err := s.store.LocalPath(cctx, src)
	if err != nil {
		if ctx.Err() != nil {
			return Suggestion{}, ctx.Err()
		}
		s.log.Warn("autoadjust: original not available, using auto levels", "id", src.ID, "err", err)
		return fallback, nil
	}
	err = s.cmd.Call(cctx, map[string]any{"op": "suggest", "image": image, "baseline": base, "tags": s.tagsOf(cctx, src.ID)[src.ID]}, &resp)
	release()
	if err != nil {
		if ctx.Err() != nil {
			return Suggestion{}, ctx.Err()
		}
		s.log.Warn("autoadjust suggest failed, using auto levels", "id", src.ID, "err", err)
		return fallback, nil
	}
	resp.Suggestion.Grade = imageedit.GradeFromVector(resp.Extra)
	resp.Suggestion.Background = imageedit.BackgroundFromVector(resp.Extra)
	return resp.Suggestion, nil
}

// EditSaved 는 편집을 저장했을 때 부른다. 색을 바꾼 편집이 RetrainEvery 개 쌓이면 뒤에서 다시 학습한다.
func (s *Service) EditSaved(r imageedit.Recipe) {
	if s.cmd == nil || !changesColor(r) {
		return
	}
	s.mu.Lock()
	s.pending++
	due := s.pending >= s.cfg.RetrainEvery
	s.mu.Unlock()
	if due {
		go s.trainInBackground("edits saved")
	}
}

// changesColor 는 색을 바꾼 편집인지 알려준다. 자르기·프레임만 한 편집은 배울 것이 없다.
func changesColor(r imageedit.Recipe) bool { return !r.Adjust.IsZero() || !r.Grade.IsZero() }

// Start 는 서버가 뜰 때 부른다. 모델이 아직 배우지 못한 편집이 있으면 뒤에서 학습하고,
// ctx 가 끝날 때까지 배운 사진의 태그가 바뀌는지 살펴본다.
func (s *Service) Start(ctx context.Context) {
	if s.cmd == nil {
		return
	}
	go func() {
		st := s.Status(ctx)
		if st.Error == "" && st.Available > st.Samples {
			s.trainInBackground("startup")
		}
		tick := time.NewTicker(s.tagsEvery)
		defer tick.Stop()
		for {
			select {
			case <-ctx.Done():
				return
			case <-tick.C:
				s.retrainIfTagged(ctx)
			}
		}
	}()
}

func (s *Service) trainInBackground(reason string) {
	ctx, cancel := context.WithTimeout(context.Background(), s.cfg.TrainTimeout)
	defer cancel()
	st, err := s.Train(ctx)
	switch {
	case errors.Is(err, ErrTraining):
	case err != nil:
		s.log.Warn("autoadjust training failed", "reason", reason, "err", err)
	default:
		args := []any{"reason", reason, "samples", st.Samples, "method", st.Method}
		if st.Metrics != nil {
			args = append(args, "baseline_mae", st.Metrics.BaselineMAE, "model_mae", st.Metrics.ModelMAE)
		}
		s.log.Info("autoadjust trained", args...)
	}
}

type sample struct {
	Image    string           `json:"image"`
	Baseline imageedit.Adjust `json:"baseline"`
	Target   imageedit.Adjust `json:"target"`
	// Extra 는 전문 보정(grade)과 배경 정리 값을 이름 붙은 숫자로 편 것이다.
	Extra map[string]float64 `json:"extra,omitempty"`
	Tags  []string           `json:"tags,omitempty"`
	// Extra 로 펴기 전의 값 (내보내기용)
	grade      *imageedit.Grade
	background *imageedit.BackgroundAmount
	// 처음 정답이면 이유와 정한 쪽, 내 편집이면 origin 이 OriginMe 다.
	reason, origin string
	seed           bool        // Teacher 가 만든 정답
	src            media.Media // Image 를 채울 원본 (학습 직전에 경로로 바꾼다)
}

// extraOf 는 기본 슬라이더 밖의 값들을 학습기에 넘길 이름 붙은 숫자로 합친다.
func extraOf(g *imageedit.Grade, b *imageedit.BackgroundAmount) map[string]float64 {
	out := g.Vector()
	maps.Copy(out, b.Vector())
	return out
}

// samples 는 학습에 쓸 편집을 고른다: 원본마다 가장 최근 편집 하나, 색을 바꾼 것만.
// 자르기·프레임만 한 편집은 "색은 이대로 좋다"는 뜻인지 알 수 없어서 뺀다.
func (s *Service) samples(ctx context.Context, withBaseline bool) ([]sample, error) {
	pairs, err := s.store.EditPairs(ctx)
	if err != nil {
		return nil, err
	}
	latest := map[string]int{}
	var order []media.EditPair
	for _, p := range pairs {
		var r imageedit.Recipe
		if json.Unmarshal([]byte(p.Recipe), &r) != nil || !changesColor(r) {
			continue
		}
		if p.Source.Type != media.KindImage || !imageedit.Supported(p.Source.MimeType) {
			continue
		}
		if i, ok := latest[p.Source.ID]; ok {
			order[i] = p
			continue
		}
		latest[p.Source.ID] = len(order)
		order = append(order, p)
	}
	seeds, err := s.seeds.load()
	if err != nil {
		s.log.Warn("autoadjust: read seeds", "err", err)
	}
	out := make([]sample, 0, len(order)+len(seeds))
	for _, p := range order {
		var r imageedit.Recipe
		_ = json.Unmarshal([]byte(p.Recipe), &r)
		sm := sample{src: p.Source, Target: r.Adjust, Extra: extraOf(r.Grade, r.Background.Amount()), grade: r.Grade, background: r.Background.Amount(), origin: OriginMe}
		if withBaseline {
			if err := ctx.Err(); err != nil {
				return nil, err
			}
			base, err := s.baselineOf(ctx, p.Source)
			if err != nil {
				s.log.Warn("autoadjust: skip edit", "edit", p.EditID, "source", p.Source.ID, "err", err)
				continue
			}
			sm.Baseline = base
		}
		out = append(out, sm)
	}
	// Teacher 의 정답은 내가 편집하지 않은 사진에만 쓴다 (같은 사진은 내 편집이 이긴다).
	for _, sd := range seeds {
		if _, mine := latest[sd.SourceID]; mine {
			continue
		}
		m, err := s.store.Get(ctx, sd.SourceID)
		if err != nil {
			continue // 지운 사진
		}
		sm := sample{src: m, Target: sd.Adjust, Extra: extraOf(sd.Grade, sd.Background), grade: sd.Grade, background: sd.Background, reason: sd.Reason, origin: sd.Origin, seed: true}
		if sd.Baseline != nil {
			sm.Baseline = *sd.Baseline
		} else if withBaseline {
			if err := ctx.Err(); err != nil {
				return nil, err
			}
			if sm.Baseline, err = s.baselineOf(ctx, m); err != nil {
				s.log.Warn("autoadjust: skip answer", "source", m.ID, "err", err)
				continue
			}
		}
		out = append(out, sm)
	}
	return out, nil
}

// withImages 는 samples 의 Image 에 학습기가 읽을 파일 경로를 채운다. 원본을 못 가져온 것은 뺀다.
// 학습이 끝나면 release 를 불러야 원격 저장소의 사본을 정리할 수 있다.
func (s *Service) withImages(ctx context.Context, samples []sample) ([]sample, func(), error) {
	var releases []func()
	release := func() {
		for _, r := range releases {
			r()
		}
	}
	out := samples[:0]
	for _, sm := range samples {
		if err := ctx.Err(); err != nil {
			release()
			return nil, func() {}, err
		}
		p, rel, err := s.store.LocalPath(ctx, sm.src)
		if err != nil {
			s.log.Warn("autoadjust: skip sample, original not available", "source", sm.src.ID, "err", err)
			continue
		}
		releases = append(releases, rel)
		sm.Image = p
		out = append(out, sm)
	}
	return out, release, nil
}

// edits 는 samples 중 내가 직접 편집한 것의 수다.
func edits(samples []sample) int {
	n := 0
	for _, sm := range samples {
		if !sm.seed {
			n++
		}
	}
	return n
}

func (s *Service) baselineOf(ctx context.Context, src media.Media) (imageedit.Adjust, error) {
	s.mu.Lock()
	base, ok := s.baselines[src.ID]
	s.mu.Unlock()
	if ok {
		return base, nil
	}
	data, err := s.store.ReadFile(ctx, src)
	if err != nil {
		return imageedit.Adjust{}, err
	}
	base, err = s.baseline(data, src.MimeType)
	if err != nil {
		return imageedit.Adjust{}, err
	}
	s.mu.Lock()
	s.baselines[src.ID] = base
	s.mu.Unlock()
	return base, nil
}

type modelStatus struct {
	Samples   int            `json:"samples"`
	Method    string         `json:"method"`
	TrainedAt *string        `json:"trainedAt"`
	Metrics   *Metrics       `json:"metrics"`
	Tags      []string       `json:"tags"`
	Subjects  map[string]int `json:"subjects"`
	TagsKey   string         `json:"tagsKey"`
}

func (s *Service) remember(ms modelStatus) Status {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.last.Samples, s.last.Method, s.last.TrainedAt = ms.Samples, ms.Method, ms.TrainedAt
	s.last.Subjects, s.trainedKey = ms.Subjects, ms.TagsKey
	s.last.Metrics = nil
	s.last.Tags = make([]Tag, 0, len(ms.Tags))
	for _, t := range ms.Tags {
		kind, name, _ := strings.Cut(t, ":")
		s.last.Tags = append(s.last.Tags, Tag{Kind: kind, Name: name})
	}
	if ms.Metrics != nil && ms.Metrics.Folds > 0 {
		s.last.Metrics = ms.Metrics
	}
	s.last.Error = ""
	return s.last
}

// Train 은 지금까지의 편집으로 다시 학습한다. 이미 학습 중이면 ErrTraining.
func (s *Service) Train(ctx context.Context) (Status, error) {
	if s.cmd == nil {
		return Status{}, ErrBuiltin
	}
	if !s.training.CompareAndSwap(false, true) {
		return Status{}, ErrTraining
	}
	defer s.training.Store(false)
	s.mu.Lock()
	s.pending = 0
	s.mu.Unlock()
	key := s.tagsKey(ctx) // 태그를 읽기 전에 정한다. 그 사이 바뀌면 다음에 다시 배운다
	s.mu.Lock()
	s.triedKey = key
	s.mu.Unlock()

	samples, err := s.samples(ctx, true)
	if err != nil {
		return Status{}, fmt.Errorf("collect edits: %w", err)
	}
	samples, release, err := s.withImages(ctx, samples)
	if err != nil {
		return Status{}, fmt.Errorf("collect edits: %w", err)
	}
	defer release()
	ids := make([]string, len(samples))
	for i, sm := range samples {
		ids[i] = sm.src.ID
	}
	tags := s.tagsOf(ctx, ids...)
	for i := range samples {
		samples[i].Tags = tags[ids[i]]
	}
	var ms modelStatus
	if err := s.cmd.Call(ctx, map[string]any{"op": "train", "samples": samples, "tagsKey": key}, &ms); err != nil {
		s.mu.Lock()
		s.last.Error = err.Error()
		s.mu.Unlock()
		return Status{}, err
	}
	st := s.remember(ms)
	st.Available = len(samples)
	return st, nil
}

// Status 는 학습 상태를 돌려준다. 학습 중이면 학습기에 묻지 않고 마지막 상태를 쓴다.
func (s *Service) Status(ctx context.Context) Status {
	// 진행 상황을 먼저 읽는다. 나중에 읽으면, 그 사이 학습이 끝났을 때 "끝났다"면서 배우기 전 숫자를
	// 돌려주고, 화면은 끝난 줄 알고 더 묻지 않는다.
	training := s.training.Load()
	s.mu.Lock()
	boot := s.boot
	s.mu.Unlock()
	var st Status
	if s.cmd != nil && !training {
		cctx, cancel := context.WithTimeout(ctx, 5*time.Second)
		var ms modelStatus
		err := s.cmd.Call(cctx, map[string]any{"op": "status"}, &ms)
		cancel()
		if err != nil {
			s.mu.Lock()
			s.last.Error = err.Error()
			st = s.last
			s.mu.Unlock()
		} else {
			st = s.remember(ms)
		}
	} else {
		s.mu.Lock()
		st = s.last
		s.mu.Unlock()
	}
	st.Training = training
	if samples, err := s.samples(ctx, false); err == nil {
		st.Available = len(samples)
		st.Seeds = len(samples) - edits(samples)
	}
	if s.teacher != nil && s.previews != nil {
		st.Teacher = s.teacher.Name()
	}
	if boot.StartedAt != nil {
		st.Bootstrap = &boot
	}
	return st
}
