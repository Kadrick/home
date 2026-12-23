package autotag

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"time"

	"github.com/Kadrick/home/backend/internal/aidevice"
	"github.com/Kadrick/home/backend/internal/catalog"
	"github.com/Kadrick/home/backend/internal/db/dbq"
	"github.com/Kadrick/home/backend/internal/gallery"
	"github.com/Kadrick/home/backend/internal/media"
)

const (
	// retrainEvery 는 직접 고친 분류 태그가 이만큼 늘거나 줄면 다시 배우는 기준이다.
	retrainEvery = 10
	// backgroundPhotos 는 정답은 없지만 "평소 사진은 이렇다"는 기준으로 함께 보여줄 사진 수다.
	backgroundPhotos = 200
	// learnTimeout 은 학습 한 번의 제한 시간이다. 처음에는 사진 특징을 모두 계산하느라 오래 걸린다.
	learnTimeout = 30 * time.Minute
)

// Learner 는 사용자가 직접 고친 태그를 배우는 분석기다 (Command 가 구현한다).
type Learner interface {
	// LearnStatus 는 지금 쓰고 있는 학습 결과다. 학습을 모르는 프로그램이면 오류를 돌려준다.
	LearnStatus(ctx context.Context) (Learned, error)
	Learn(ctx context.Context, samples []Sample, threshold float64) (Learned, error)
}

// Sample 은 학습에 쓸 사진 하나다.
type Sample struct {
	Image string `json:"image"` // EXIF 를 지운 파생본 경로
	Group string `json:"group"` // 원본과 편집본은 같은 값
	// Tags 는 사용자가 알려준 정답이다: 1 = 직접 단 태그, 0 = 지운 자동 태그. 비어 있으면 기준용 사진.
	Tags map[string]int `json:"tags,omitempty"`
}

// Learned 는 학습 결과다.
type Learned struct {
	Labels    int           `json:"labels"` // 배운 정답 수
	Tags      []string      `json:"tags"`   // 판단이 바뀐 태그 (기본 AI 보다 나아진 것만)
	TrainedAt *string       `json:"trainedAt"`
	Metrics   *LearnMetrics `json:"metrics,omitempty"`
}

// LearnMetrics 는 정답 일부를 숨기고 시험한 결과다 (교차 검증).
type LearnMetrics struct {
	Tested int `json:"tested"` // 시험한 정답 수
	Before int `json:"before"` // 기본 AI 가 맞힌 수
	After  int `json:"after"`  // 배운 뒤 맞힌 수
}

// Learning 은 화면에 보여줄 학습 상태다.
type Learning struct {
	Supported bool     `json:"supported"` // command 분석기가 켜져 있음
	Training  bool     `json:"training"`
	Labels    int      `json:"labels"` // 지금 배울 수 있는 정답 수
	Learned   *Learned `json:"learned,omitempty"`
	Error     string   `json:"error,omitempty"`
}

// 학습을 시작할 수 없는 이유.
var (
	ErrNoLearner = errors.New("no analyzer that can learn (AUTOTAG_ANALYZERS has no command)")
	ErrNoLabels  = errors.New("no corrected category tags yet")
)

// Model 은 화면에 보여줄 command 분석기의 상태다.
type Model struct {
	On      bool              // command 분석기가 켜져 있음
	Runtime *aidevice.Runtime // nil 이면 아직 뜨는 중이거나 알려 주지 않는 프로그램
	Error   string            // 띄우지 못한 이유
}

// Model 은 분석기 프로그램에 묻지 않으므로 바로 돌아온다.
func (s *Service) Model() Model {
	if !s.Enabled() || s.learner == nil {
		return Model{}
	}
	m := Model{On: true}
	if r, ok := s.learner.(interface{ Runtime() *aidevice.Runtime }); ok {
		m.Runtime = r.Runtime()
	}
	if m.Runtime == nil {
		s.mu.Lock()
		m.Error = s.learnErr
		s.mu.Unlock()
	}
	return m
}

func learnerOf(a Analyzer) Learner {
	if c, ok := a.(Chain); ok {
		for _, x := range c {
			if l, ok := x.(Learner); ok {
				return l
			}
		}
		return nil
	}
	l, _ := a.(Learner)
	return l
}

// LabelsChanged 는 사용자가 사진의 태그를 고쳤을 때 부른다. 충분히 쌓였으면 뒤에서 다시 배운다.
func (s *Service) LabelsChanged() {
	if s.Enabled() && s.learner != nil {
		s.signal()
	}
}

// RequestTraining 은 바로 다시 배우게 한다. 학습은 Run 이 뒤에서 한다.
func (s *Service) RequestTraining(ctx context.Context) error {
	if !s.Enabled() || s.learner == nil {
		return ErrNoLearner
	}
	fb, err := s.feedback(ctx)
	if err != nil {
		return err
	}
	if len(fb) == 0 {
		return ErrNoLabels
	}
	s.mu.Lock()
	s.trainNow = true
	s.mu.Unlock()
	s.signal()
	return nil
}

// Learning 은 학습 상태다. 분석기 프로그램에 묻지 않으므로 바로 돌아온다.
func (s *Service) Learning(ctx context.Context) (Learning, error) {
	if !s.Enabled() || s.learner == nil {
		return Learning{}, nil
	}
	fb, err := s.feedback(ctx)
	if err != nil {
		return Learning{}, err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	return Learning{
		Supported: true, Training: s.training || s.trainNow, Labels: len(fb), Learned: s.learned, Error: s.learnErr,
	}, nil
}

// feedback 은 사용자가 알려준 정답이다 (자동 분류 목록에 있는 태그만).
func (s *Service) feedback(ctx context.Context) ([]dbq.ListTagFeedbackRow, error) {
	rows, err := s.q.ListTagFeedback(ctx)
	if err != nil {
		return nil, err
	}
	out := rows[:0]
	for _, r := range rows {
		if Known(r.Tag) {
			out = append(out, r)
		}
	}
	return out, nil
}

// loadLearned 는 시작할 때 분석기를 띄워 지난 학습 결과를 읽고, 그 사이 정답이 바뀌었으면 학습을 예약한다.
// 설치가 잘못됐으면 사진을 올리기 전에 여기서 드러난다.
func (s *Service) loadLearned(ctx context.Context) error {
	if s.learner == nil {
		return nil
	}
	cctx, cancel := context.WithTimeout(ctx, learnTimeout)
	defer cancel()
	res, err := s.learner.LearnStatus(cctx)
	if ctx.Err() != nil {
		return ctx.Err()
	}
	if err != nil {
		s.log.Warn("autotag: analyzer cannot learn", "err", err)
		s.setLearned(nil, err)
		return nil
	}
	s.setLearned(&res, nil)
	fb, err := s.feedback(ctx)
	if err != nil {
		return err
	}
	s.seenLabels = res.Labels
	if len(fb) != res.Labels && len(fb) > 0 {
		s.mu.Lock()
		s.trainNow = true
		s.mu.Unlock()
	}
	return nil
}

func (s *Service) setLearned(res *Learned, err error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.learnErr = ""
	if err != nil {
		s.learnErr = err.Error()
	}
	if res == nil {
		return // 실패해도 앞서 배운 것은 계속 쓴다
	}
	s.learned = nil
	if res.TrainedAt != nil {
		s.learned = res
	}
}

// takeTraining 은 지금 배워야 하는지 본다. 사용자가 시킨 학습은 바로, 쌓인 정답은 큐가 비었을 때 배운다.
func (s *Service) takeTraining(ctx context.Context, idle bool) (bool, error) {
	if s.learner == nil {
		return false, nil
	}
	s.mu.Lock()
	due := s.trainNow
	s.training = due
	s.trainNow = false
	s.mu.Unlock()
	if due || !idle {
		return due, nil
	}
	fb, err := s.feedback(ctx)
	if err != nil {
		return false, err
	}
	diff := len(fb) - s.seenLabels
	due = len(fb) > 0 && (diff >= retrainEvery || -diff >= retrainEvery)
	s.mu.Lock()
	s.training = due
	s.mu.Unlock()
	return due, nil
}

// train 은 정답을 모아 배우게 한다. DB 오류와 종료만 돌려준다 (학습 실패는 상태에 남긴다).
func (s *Service) train(ctx context.Context) error {
	defer func() {
		s.mu.Lock()
		s.training = false
		s.mu.Unlock()
	}()
	start := time.Now()
	samples, labels, err := s.samples(ctx)
	if err != nil {
		return err
	}
	s.seenLabels = labels // 실패해도 정답이 더 쌓이기 전에는 되풀이하지 않는다
	cctx, cancel := context.WithTimeout(ctx, learnTimeout)
	defer cancel()
	res, err := s.learner.Learn(cctx, samples, s.opt.MinConfidence)
	if ctx.Err() != nil {
		return ctx.Err()
	}
	if err != nil {
		s.log.Warn("autotag: learning failed", "labels", labels, "err", err)
		s.setLearned(nil, err)
		return nil
	}
	s.setLearned(&res, nil)
	args := []any{"labels", res.Labels, "photos", len(samples), "tags", res.Tags, "dur", time.Since(start).Round(time.Millisecond)}
	if m := res.Metrics; m != nil {
		args = append(args, "tested", m.Tested, "before", m.Before, "after", m.After)
	}
	s.log.Info("autotag learned", args...)
	return nil
}

func (s *Service) samples(ctx context.Context) (out []Sample, labels int, err error) {
	fb, err := s.feedback(ctx)
	if err != nil {
		return nil, 0, err
	}
	index := map[string]int{} // media id → out 의 위치. 파생본을 못 만드는 사진은 -1
	add := func(id, group string) (int, error) {
		if i, ok := index[id]; ok {
			return i, nil
		}
		index[id] = -1
		m, err := s.media.Get(ctx, id)
		if errors.Is(err, media.ErrNotFound) || (err == nil && !gallery.CanPreview(m)) {
			return -1, nil
		}
		if err != nil {
			return -1, err
		}
		path, err := s.previews.Preview(ctx, m, gallery.SizeDisplay)
		if err != nil {
			if ctx.Err() != nil {
				return -1, ctx.Err()
			}
			s.log.Warn("autotag: skip photo for learning", "id", id, "err", err)
			return -1, nil
		}
		index[id] = len(out)
		out = append(out, Sample{Image: path, Group: group, Tags: map[string]int{}})
		return index[id], nil
	}
	for _, r := range fb {
		i, err := add(r.MediaID, r.GroupID)
		if err != nil {
			return nil, 0, err
		}
		if i < 0 {
			continue
		}
		v := 0
		if r.Source == catalog.SourceManual {
			v = 1
		}
		out[i].Tags[r.Tag] = v
	}
	rest, err := s.q.ListAnalyzedSample(ctx, backgroundPhotos)
	if err != nil {
		return nil, 0, err
	}
	for _, r := range rest {
		if _, err := add(r.MediaID, r.GroupID); err != nil {
			return nil, 0, err
		}
	}
	return out, len(fb), nil
}

// ReanalyzeAll 은 모든 사진을 다시 분석 큐에 넣고 그 수를 돌려준다.
func (s *Service) ReanalyzeAll(ctx context.Context) (int64, error) {
	if !s.Enabled() {
		return 0, nil
	}
	n, err := s.q.QueueAllAnalysis(ctx, s.stamp())
	if err != nil {
		return 0, fmt.Errorf("queue all photos: %w", err)
	}
	s.signal()
	return n, nil
}

// LastError 는 실패한 분석 가운데 가장 최근 오류다. 없으면 빈 문자열.
func (s *Service) LastError(ctx context.Context) (string, error) {
	msg, err := s.q.LastAnalysisError(ctx)
	if errors.Is(err, sql.ErrNoRows) {
		return "", nil
	}
	return msg, err
}
