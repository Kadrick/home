// Package recommend 는 벽걸이 디스플레이 같은 기기에 보여줄 미디어를 고른다.
// 지금은 완전 무작위이고, 기기마다 최근에 보낸 것만 피한다.
package recommend

import (
	"context"
	"errors"
	"slices"
	"sync"

	"github.com/Kadrick/home/backend/internal/media"
)

const (
	// DefaultDevice 는 기기 이름 없이 요청할 때 쓰는 이름이다.
	DefaultDevice = "default"
	// DefaultRecent 는 기기마다 기억해 두고 다시 보내지 않는 최근 항목 수다.
	DefaultRecent = 20
	// maxDevices 는 기억하는 기기 수 상한이다. 넘으면 가장 오래 안 쓴 기기를 잊는다.
	maxDevices = 64
)

// Picker 는 기기마다 최근 기록을 메모리에 두고 무작위로 하나씩 고른다.
// 서버를 다시 켜면 기록은 사라지는데, 무작위 추천에는 그걸로 충분하다.
type Picker struct {
	media  *media.Service
	recent int

	mu      sync.Mutex
	history map[string][]string // 기기 → 최근에 보낸 id (오래된 것부터)
	order   []string            // 기기 사용 순서 (오래된 것부터)
}

// NewPicker 는 Picker 를 만든다. recent 가 0 이하면 DefaultRecent 를 쓴다.
func NewPicker(svc *media.Service, recent int) *Picker {
	if recent <= 0 {
		recent = DefaultRecent
	}
	return &Picker{media: svc, recent: recent, history: map[string][]string{}}
}

// Next 는 device 에 보여줄 f 범위(종류·모델·태그)의 미디어 하나를 고르고 기록한다.
// 최근에 보낸 것과 exclude 를 피해서 고른다. 남은 게 없으면 한 바퀴를 다 돈 것이므로
// 기록을 비우고 바로 직전 것만 피해서 새 바퀴를 시작한다. 그래도 없으면(한 장뿐일 때)
// 아무거나 고른다. 미디어가 하나도 없으면 media.ErrNotFound.
func (p *Picker) Next(ctx context.Context, device string, f media.RandomFilter, exclude []string) (media.Media, error) {
	if device == "" {
		device = DefaultDevice
	}
	recent := p.recentOf(device)

	m, err := p.media.Random(ctx, f, append(slices.Clone(recent), exclude...))
	if errors.Is(err, media.ErrNotFound) && len(recent) > 0 {
		p.reset(device)
		m, err = p.media.Random(ctx, f, recent[len(recent)-1:])
	}
	if errors.Is(err, media.ErrNotFound) {
		m, err = p.media.Random(ctx, f, nil)
	}
	if err != nil {
		return media.Media{}, err
	}
	p.remember(device, m.ID)
	return m, nil
}

func (p *Picker) reset(device string) {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.history[device] = nil
}

func (p *Picker) recentOf(device string) []string {
	p.mu.Lock()
	defer p.mu.Unlock()
	return slices.Clone(p.history[device])
}

func (p *Picker) remember(device, id string) {
	p.mu.Lock()
	defer p.mu.Unlock()

	if i := slices.Index(p.order, device); i >= 0 {
		p.order = slices.Delete(p.order, i, i+1)
	} else if len(p.order) >= maxDevices {
		delete(p.history, p.order[0])
		p.order = p.order[1:]
	}
	p.order = append(p.order, device)

	h := append(p.history[device], id)
	if len(h) > p.recent {
		h = h[len(h)-p.recent:]
	}
	p.history[device] = h
}
