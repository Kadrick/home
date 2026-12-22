package autotag

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"sync"
	"time"

	"github.com/Kadrick/home/backend/internal/db/dbq"
	"github.com/Kadrick/home/backend/internal/gallery"
	"github.com/Kadrick/home/backend/internal/media"
)

// 분석 상태.
const (
	StatusNone    = "none"    // 분석 기록 없음 (사진이 아니거나 아직 큐에 안 들어감)
	StatusPending = "pending" // 기다리는 중
	StatusDone    = "done"
	StatusFailed  = "failed"
	StatusSkipped = "skipped" // 브라우저용 파생본을 만들 수 없는 형식 (RAW·HEIC 등)
)

// maxAutoRetry 는 서버를 다시 켤 때 실패한 분석을 자동으로 다시 시도하는 최대 횟수다.
const maxAutoRetry = 3

// TagSink 는 분석 결과를 태그 저장소에 붙인다 (media_tags 에 source='auto').
// 사용자가 지우거나 확정한 태그는 건드리지 않아야 한다.
type TagSink interface {
	// partial 이면 일부 분석기가 실패한 결과라서, 이전 자동 태그를 지우지 않고 더하기만 한다.
	ApplyAutoTags(ctx context.Context, mediaID string, labels []Label, partial bool) error
}

// Previewer 는 분석에 쓸 파생본(EXIF 를 지운 JPEG) 경로를 준다. gallery.Service 가 구현한다.
type Previewer interface {
	Preview(ctx context.Context, m media.Media, size gallery.Size) (string, error)
}

// Options 는 자동 태깅 설정이다.
type Options struct {
	Analyzer      Analyzer // nil 이면 자동 태깅을 끈다
	MinConfidence float64  // 이보다 낮은 결과는 버린다
	Sink          TagSink  // nil 이면 결과를 media_analysis 에만 남긴다
	Timeout       time.Duration
	Logger        *slog.Logger
}

// Service 는 분석 큐와 백그라운드 작업이다.
type Service struct {
	q        *dbq.Queries
	media    *media.Service
	previews Previewer
	opt      Options
	log      *slog.Logger
	now      func() time.Time
	wake     chan struct{}

	learner    Learner // nil 이면 배우지 못하는 분석기
	seenLabels int     // 마지막으로 배울 때의 정답 수 (Run 만 쓴다)

	mu       sync.Mutex // 아래 학습 상태를 지킨다
	trainNow bool
	training bool
	learned  *Learned
	learnErr string
}

// New 는 Service 를 만든다. Run 을 따로 돌려야 분석이 진행된다.
func New(conn *sql.DB, mediaSvc *media.Service, previews Previewer, opt Options) *Service {
	if opt.Logger == nil {
		opt.Logger = slog.New(slog.DiscardHandler)
	}
	if opt.Timeout <= 0 {
		opt.Timeout = 3 * time.Minute
	}
	return &Service{
		q: dbq.New(conn), media: mediaSvc, previews: previews, opt: opt,
		log: opt.Logger, now: time.Now, wake: make(chan struct{}, 1),
		learner: learnerOf(opt.Analyzer),
	}
}

// Enabled 는 분석기가 설정돼 있는지 알려준다.
func (s *Service) Enabled() bool { return s != nil && s.opt.Analyzer != nil }

// AnalyzerName 은 설정된 분석기 이름이다 (꺼져 있으면 빈 문자열).
func (s *Service) AnalyzerName() string {
	if !s.Enabled() {
		return ""
	}
	return s.opt.Analyzer.Name()
}

// Enqueue 는 사진을 분석 큐에 넣는다 (이미 분석한 사진이면 다시 분석한다).
// 사진이 아니거나 자동 태깅이 꺼져 있으면 아무것도 하지 않는다.
func (s *Service) Enqueue(ctx context.Context, m media.Media) error {
	if !s.Enabled() || m.Type != media.KindImage {
		return nil
	}
	if err := s.q.QueueAnalysis(ctx, dbq.QueueAnalysisParams{MediaID: m.ID, UpdatedAt: s.stamp()}); err != nil {
		return err
	}
	s.signal()
	return nil
}

func (s *Service) signal() {
	select {
	case s.wake <- struct{}{}:
	default:
	}
}

func (s *Service) stamp() string { return s.now().UTC().Format(time.RFC3339Nano) }

// Run 은 큐가 빌 때까지 사진을 하나씩 분석하고, 새 사진이 들어오길 기다린다. ctx 가 끝나면 멈춘다.
// 처음에 아직 분석하지 않은 예전 사진과, 몇 번 안 된 실패 건을 큐에 넣는다.
func (s *Service) Run(ctx context.Context) error {
	if !s.Enabled() {
		return nil
	}
	if cl, ok := s.opt.Analyzer.(Closer); ok {
		defer cl.Close()
	}
	if err := s.loadLearned(ctx); err != nil {
		return err
	}
	n, err := s.q.QueueMissingAnalysis(ctx, s.stamp())
	if err != nil {
		return fmt.Errorf("queue existing photos: %w", err)
	}
	if err := s.q.RequeueFailedAnalysis(ctx, dbq.RequeueFailedAnalysisParams{UpdatedAt: s.stamp(), Attempts: maxAutoRetry}); err != nil {
		return fmt.Errorf("requeue failed: %w", err)
	}
	if n > 0 {
		s.log.Info("autotag: queued existing photos", "count", n, "analyzer", s.AnalyzerName())
	}
	for {
		id, err := s.q.NextPendingAnalysis(ctx)
		idle := errors.Is(err, sql.ErrNoRows)
		if err != nil && !idle {
			return err
		}
		if due, err := s.takeTraining(ctx, idle); err != nil {
			return err
		} else if due {
			if err := s.train(ctx); err != nil {
				return err
			}
			continue
		}
		if idle {
			select {
			case <-ctx.Done():
				return ctx.Err()
			case <-s.wake:
				continue
			}
		}
		if err := s.process(ctx, id); err != nil {
			if ctx.Err() != nil {
				return ctx.Err() // 끝나는 중이면 pending 그대로 두고 다음 실행에서 이어 간다
			}
			return err
		}
	}
}

// process 는 사진 하나를 분석해 결과를 기록한다. DB 오류만 돌려준다 (분석 실패는 기록).
func (s *Service) process(ctx context.Context, id string) error {
	m, err := s.media.Get(ctx, id)
	if errors.Is(err, media.ErrNotFound) {
		return nil // 그 사이 지워짐 (분석 행도 함께 지워진다)
	}
	if err != nil {
		return err
	}
	finish := func(status string, labels []Label, msg string) error {
		if labels == nil {
			labels = []Label{}
		}
		raw, _ := json.Marshal(labels)
		return s.q.FinishAnalysis(context.WithoutCancel(ctx), dbq.FinishAnalysisParams{
			Status: status, Analyzer: s.AnalyzerName(), Labels: string(raw), Error: msg,
			UpdatedAt: s.stamp(), MediaID: id,
		})
	}
	if !gallery.CanPreview(m) {
		return finish(StatusSkipped, nil, "")
	}

	start := time.Now()
	actx, cancel := context.WithTimeout(ctx, s.opt.Timeout)
	defer cancel()
	labels, err := s.analyze(actx, m)
	if ctx.Err() != nil {
		return ctx.Err()
	}
	var partial *PartialError
	switch {
	case errors.As(err, &partial):
		s.log.Warn("autotag: some analyzers failed", "id", id, "err", err)
	case err != nil:
		s.log.Warn("autotag failed", "id", id, "err", err)
		return finish(StatusFailed, nil, err.Error())
	}
	labels = s.filter(labels)
	if s.opt.Sink != nil {
		if err := s.opt.Sink.ApplyAutoTags(ctx, id, labels, partial != nil); err != nil {
			s.log.Warn("autotag: apply tags", "id", id, "err", err)
			return finish(StatusFailed, labels, "apply tags: "+err.Error())
		}
	}
	if partial != nil {
		// 되는 분석기의 태그는 붙였지만 실패로 남겨, 화면에 이유가 보이고 다음 시작 때 다시 시도하게 한다.
		return finish(StatusFailed, labels, partial.Error())
	}
	s.log.Info("autotag", "id", id, "tags", len(labels), "dur", time.Since(start).Round(time.Millisecond))
	return finish(StatusDone, labels, "")
}

func (s *Service) analyze(ctx context.Context, m media.Media) ([]Label, error) {
	path, err := s.previews.Preview(ctx, m, gallery.SizeDisplay)
	if err != nil {
		return nil, fmt.Errorf("preview: %w", err)
	}
	labels, err := s.opt.Analyzer.Analyze(ctx, Image{Path: path, MimeType: "image/jpeg"})
	var partial *PartialError
	if err != nil && !errors.As(err, &partial) {
		return nil, err
	}
	return clean(labels, s.opt.Analyzer.Name()), err
}

// filter 는 MinConfidence 보다 낮은 결과를 버리고 정렬한다.
func (s *Service) filter(labels []Label) []Label {
	out := labels[:0:0]
	for _, l := range labels {
		if l.Confidence >= s.opt.MinConfidence {
			out = append(out, l)
		}
	}
	sortLabels(out)
	return out
}

// Analysis 는 사진 하나의 분석 상태다 (GET /api/media/{id}/analysis).
type Analysis struct {
	MediaID   string  `json:"mediaId"`
	Status    string  `json:"status"`
	Analyzer  string  `json:"analyzer,omitempty"`
	Labels    []Label `json:"labels"`
	Error     string  `json:"error,omitempty"`
	UpdatedAt *string `json:"updatedAt"`
}

// Get 은 사진의 분석 상태를 돌려준다. 기록이 없으면 Status 가 none 이다.
func (s *Service) Get(ctx context.Context, id string) (Analysis, error) {
	row, err := s.q.GetAnalysis(ctx, id)
	if errors.Is(err, sql.ErrNoRows) {
		return Analysis{MediaID: id, Status: StatusNone, Labels: []Label{}}, nil
	}
	if err != nil {
		return Analysis{}, err
	}
	a := Analysis{MediaID: id, Status: row.Status, Analyzer: row.Analyzer, Error: row.Error, UpdatedAt: &row.UpdatedAt}
	if err := json.Unmarshal([]byte(row.Labels), &a.Labels); err != nil || a.Labels == nil {
		a.Labels = []Label{}
	}
	return a, nil
}

// Counts 는 상태별 사진 수다.
func (s *Service) Counts(ctx context.Context) (map[string]int64, error) {
	rows, err := s.q.CountAnalysisByStatus(ctx)
	if err != nil {
		return nil, err
	}
	out := map[string]int64{StatusPending: 0, StatusDone: 0, StatusFailed: 0, StatusSkipped: 0}
	for _, r := range rows {
		out[r.Status] = r.N
	}
	return out, nil
}
