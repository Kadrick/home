package backup

import (
	"context"
	"errors"
	"sync"
	"time"
)

// Scheduler 는 매일 정해진 시각에 백업하고, 실패하면(백업 PC 가 꺼져 있는 등) 조금 뒤 다시 시도한다.
type Scheduler struct {
	runner   *Runner
	hour     int
	minute   int
	retry    time.Duration
	now      func() time.Time
	trigger  chan struct{}
	newTimer func(time.Duration) (<-chan time.Time, func() bool)

	mu      sync.Mutex
	running bool
	next    time.Time
}

// RetryAfter 는 실패한 뒤 다시 시도할 때까지의 시간이다.
const RetryAfter = 30 * time.Minute

// MaxAttempts 는 하루에 시도하는 횟수다. 이만큼 연달아 실패하면(백업 PC 가 꺼져 있는 날)
// 그날은 그만두고 다음 날 정해진 시각에 다시 한다. 손으로 하는 백업(Trigger)은 언제든 된다.
const MaxAttempts = 3

// NewScheduler 는 매일 hour:minute (서버 현지 시각) 에 r 을 실행하는 스케줄러를 만든다.
func NewScheduler(r *Runner, hour, minute int) *Scheduler {
	return &Scheduler{
		runner: r, hour: hour, minute: minute, retry: RetryAfter,
		now:     time.Now,
		trigger: make(chan struct{}, 1),
		newTimer: func(d time.Duration) (<-chan time.Time, func() bool) {
			t := time.NewTimer(d)
			return t.C, t.Stop
		},
	}
}

// NextDaily 는 now 이후 처음 오는 hour:minute 이다.
func NextDaily(now time.Time, hour, minute int) time.Time {
	t := time.Date(now.Year(), now.Month(), now.Day(), hour, minute, 0, 0, now.Location())
	if !t.After(now) {
		t = t.AddDate(0, 0, 1)
	}
	return t
}

// firstRun 은 서버가 켜진 뒤 첫 백업 시각이다. 마지막 성공이 하루 넘게 지났으면(서버가 꺼져 있었거나
// 처음 켠 경우) 정해진 시각까지 기다리지 않고 몇 분 뒤에 한다.
func firstRun(now time.Time, lastSuccess time.Time, hour, minute int) time.Time {
	daily := NextDaily(now, hour, minute)
	if lastSuccess.IsZero() || now.Sub(lastSuccess) > 25*time.Hour {
		if soon := now.Add(2 * time.Minute); soon.Before(daily) {
			return soon
		}
	}
	return daily
}

// afterRun 은 실행이 끝난 뒤 다음 시각이다. failures 는 이번까지 연달아 실패한 횟수(성공이면 0)다.
// MaxAttempts 번 안이면 retry 뒤에 다시(단, 정해진 시각이 더 빠르면 그때), 아니면 다음 정해진 시각.
// retrying 은 다음이 재시도인지다 (아니면 실패 횟수를 0 으로 되돌린다).
func afterRun(now time.Time, failures int, retry time.Duration, hour, minute int) (next time.Time, retrying bool) {
	daily := NextDaily(now, hour, minute)
	if failures > 0 && failures < MaxAttempts {
		if r := now.Add(retry); r.Before(daily) {
			return r, true
		}
	}
	return daily, false
}

// Run 은 ctx 가 끝날 때까지 스케줄대로 백업한다.
func (s *Scheduler) Run(ctx context.Context) {
	var last time.Time
	if st, err := s.runner.LoadState(); err == nil && st.LastSuccess != nil {
		last = st.LastSuccess.Finished
	}
	next := firstRun(s.now(), last, s.hour, s.minute)
	failures := 0
	for {
		s.setNext(next)
		c, stop := s.newTimer(max(0, next.Sub(s.now())))
		select {
		case <-ctx.Done():
			stop()
			return
		case <-s.trigger:
			stop()
		case <-c:
		}
		err := s.runOnce(ctx)
		if ctx.Err() != nil {
			return
		}
		switch {
		case err == nil:
			failures = 0
		case !errors.Is(err, ErrBusy):
			failures++
		}
		var retrying bool
		next, retrying = afterRun(s.now(), failures, s.retry, s.hour, s.minute)
		if !retrying && failures > 0 {
			s.runner.log().Warn("backup gave up for today, will try again at the scheduled time",
				"attempts", failures, "next", next.Format(time.DateTime))
			failures = 0
		}
	}
}

func (s *Scheduler) runOnce(ctx context.Context) error {
	s.mu.Lock()
	s.running = true
	s.mu.Unlock()
	defer func() {
		s.mu.Lock()
		s.running = false
		s.mu.Unlock()
	}()
	log := s.runner.log()
	log.Info("backup started", "target", s.runner.Target.Describe())
	res, err := s.runner.Run(ctx, Options{})
	if err != nil {
		log.Warn("backup failed", "target", s.runner.Target.Describe(), "err", err,
			"copied", res.Copied, "failed", res.Failed)
		return err
	}
	log.Info("backup done", "snapshot", res.Snapshot, "copied", res.Copied, "skipped", res.Skipped,
		"missing", res.Missing, "mb", res.Bytes>>20, "dur", res.Finished.Sub(res.Started).Round(time.Second))
	return nil
}

// Trigger 는 지금 바로 백업하게 한다. 이미 도는 중이면 false 다.
func (s *Scheduler) Trigger() bool {
	s.mu.Lock()
	running := s.running
	s.mu.Unlock()
	if running {
		return false
	}
	select {
	case s.trigger <- struct{}{}:
	default: // 이미 요청됨
	}
	return true
}

func (s *Scheduler) setNext(t time.Time) {
	s.mu.Lock()
	s.next = t
	s.mu.Unlock()
}

// Status 는 웹·API 에 보여 줄 백업 상태다.
type Status struct {
	Enabled     bool       `json:"enabled"`
	Target      string     `json:"target,omitempty"`
	Schedule    string     `json:"schedule,omitempty"` // 매일 "03:00"
	Running     bool       `json:"running"`
	NextRun     *time.Time `json:"nextRun,omitempty"`
	LastSuccess *Result    `json:"lastSuccess,omitempty"`
	LastRun     *Result    `json:"lastRun,omitempty"`
	LastError   string     `json:"lastError,omitempty"`
	Originals   int        `json:"originals"` // 백업에 있는 원본 수
	Snapshots   []string   `json:"snapshots,omitempty"`
}

// Status 는 지금 상태다.
func (s *Scheduler) Status() Status {
	s.mu.Lock()
	out := Status{Enabled: true, Target: s.runner.Target.Describe(), Running: s.running}
	if !s.next.IsZero() {
		n := s.next
		out.NextRun = &n
	}
	s.mu.Unlock()
	out.Schedule = time.Date(2000, 1, 1, s.hour, s.minute, 0, 0, time.UTC).Format("15:04")
	fillFromState(&out, s.runner)
	return out
}

func fillFromState(out *Status, r *Runner) {
	st, err := r.LoadState()
	if err != nil {
		out.LastError = err.Error()
		return
	}
	out.LastSuccess, out.LastRun, out.Originals = st.LastSuccess, st.LastRun, len(st.Files)
	if out.LastError == "" {
		out.LastError = st.LastError
	}
	for _, sn := range st.Snapshots {
		out.Snapshots = append(out.Snapshots, sn.Name)
	}
}

// StatusOf 는 스케줄러 없이 저장된 상태만 읽는다 ("home backup status").
func StatusOf(r *Runner) Status {
	out := Status{Enabled: true, Target: r.Target.Describe()}
	fillFromState(&out, r)
	return out
}
