// Package gallery 는 사진 파생본(썸네일·크게 보기용)과 외부 공개 목록을 맡는다.
//
// 원본은 절대 밖으로 나가지 않는다. 공개한 사진은 위치 정보(EXIF)를 지운 파생본으로만 보인다.
// 파생본은 MEDIA_DIR/derived/{id}/ 에 파일로 두고, 처음 필요할 때 한 번 만든다.
package gallery

import (
	"context"
	"database/sql"
	"encoding/base64"
	"errors"
	"fmt"
	"image/jpeg"
	"log/slog"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"time"

	"github.com/google/uuid"
	"golang.org/x/sync/singleflight"

	"github.com/Kadrick/home/backend/internal/db/dbq"
	"github.com/Kadrick/home/backend/internal/media"
	"github.com/Kadrick/home/backend/internal/preview"
)

// Size 는 파생본 종류다.
type Size string

const (
	SizeThumb   Size = "thumb"   // 격자용, 긴 변 preview.ThumbEdge
	SizeDisplay Size = "display" // 크게 보기용, 긴 변 preview.DisplayEdge
)

// Valid 는 알려진 크기인지 알려준다.
func (s Size) Valid() bool { return s == SizeThumb || s == SizeDisplay }

var (
	// ErrNotFound 는 미디어가 없거나, 공개 목록 조회에서 공개되지 않은 사진일 때 돌려준다.
	// 공개 서버에서는 "없음"과 "비공개"를 구분하지 않는다 (비공개 사진이 있다는 것도 알리지 않기 위해).
	ErrNotFound = errors.New("gallery: not found")
	// ErrNoPreview 는 파생본을 만들 수 없는 미디어일 때 돌려준다 (영상, RAW, HEIC, 깨진 파일 등).
	ErrNoPreview = errors.New("gallery: preview not available")
	// ErrBadCursor 는 nextCursor 가 아닌 값을 cursor 로 받았을 때 돌려준다.
	ErrBadCursor = errors.New("gallery: bad cursor")
)

// Item 은 공개된 사진 하나다. 촬영 위치 같은 정보는 넣지 않는다 (이름과 찍은 날은 Details).
type Item struct {
	ID          string    `json:"id"`
	Width       int       `json:"width"`  // 크게 보기용 파생본 크기 (바로 세운 방향)
	Height      int       `json:"height"` // 썸네일은 같은 비율로 긴 변 640px
	PublishedAt time.Time `json:"publishedAt"`
}

// Service 는 파생본 저장소이자 공개 목록이다.
type Service struct {
	q     *dbq.Queries
	media *media.Service
	dir   string // MEDIA_DIR/derived
	log   *slog.Logger
	now   func() time.Time

	// 큰 사진 한 장을 줄이는 데 CPU 1개로 1초 정도, 메모리 수백 MB 가 든다.
	// 동시에 만드는 수를 제한하고, 같은 사진을 여러 요청이 동시에 원하면 한 번만 만든다.
	slots chan struct{}
	group singleflight.Group
	// failed 는 파생본을 만들다 실패한 미디어 id 다 (깨진 파일을 요청마다 다시 읽지 않게).
	// 서버를 다시 시작하면 다시 시도한다.
	failed sync.Map
}

// New 는 Service 를 만든다. 파생본은 mediaDir/derived 에 둔다.
func New(conn *sql.DB, mediaSvc *media.Service, mediaDir string, log *slog.Logger) (*Service, error) {
	dir := filepath.Join(mediaDir, "derived")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return nil, fmt.Errorf("create %s: %w", dir, err)
	}
	return &Service{
		q:     dbq.New(conn),
		media: mediaSvc,
		dir:   dir,
		log:   log,
		now:   time.Now,
		slots: make(chan struct{}, max(1, min(2, runtime.NumCPU()/2))),
	}, nil
}

// CanPreview 는 m 으로 파생본을 만들 수 있는 형식인지 알려준다 (파일을 열어 보지는 않는다).
func CanPreview(m media.Media) bool {
	return m.Type == media.KindImage && preview.Supported(m.MimeType)
}

func (s *Service) previewDir(id string) string { return filepath.Join(s.dir, id) }

// previewPath 는 파생본 파일 경로다. 생성 방식이 바뀌면(preview.Version) 이름이 바뀌어 새로 만든다.
func (s *Service) previewPath(id string, size Size) string {
	return filepath.Join(s.previewDir(id), fmt.Sprintf("v%d-%s.jpg", preview.Version, size))
}

// Preview 는 m 의 파생본 파일 경로를 돌려준다. 아직 없으면 만든다.
func (s *Service) Preview(ctx context.Context, m media.Media, size Size) (string, error) {
	if !size.Valid() {
		return "", fmt.Errorf("gallery: unknown size %q", size)
	}
	if !CanPreview(m) {
		return "", ErrNoPreview
	}
	p := s.previewPath(m.ID, size)
	if _, err := os.Stat(p); err == nil {
		return p, nil
	}
	if _, err := s.ensure(ctx, m); err != nil {
		return "", err
	}
	return p, nil
}

type dims struct{ w, h int }

// ensure 는 m 의 파생본이 모두 있게 하고, 크게 보기용 파생본의 크기를 돌려준다.
func (s *Service) ensure(ctx context.Context, m media.Media) (dims, error) {
	if d, err := s.displayDims(m.ID); err == nil {
		if _, err := os.Stat(s.previewPath(m.ID, SizeThumb)); err == nil {
			return d, nil
		}
	}
	if _, ok := s.failed.Load(m.ID); ok {
		return dims{}, ErrNoPreview
	}
	ch := s.group.DoChan(m.ID, func() (any, error) {
		// 요청한 쪽이 끊겨도 끝까지 만들어 둔다 (다음 요청이 그대로 쓴다).
		return s.generate(context.WithoutCancel(ctx), m)
	})
	select {
	case res := <-ch:
		if res.Err != nil {
			return dims{}, res.Err
		}
		return res.Val.(dims), nil
	case <-ctx.Done():
		return dims{}, ctx.Err()
	}
}

func (s *Service) displayDims(id string) (dims, error) {
	f, err := os.Open(s.previewPath(id, SizeDisplay))
	if err != nil {
		return dims{}, err
	}
	defer f.Close()
	cfg, err := jpeg.DecodeConfig(f)
	if err != nil {
		return dims{}, err
	}
	return dims{cfg.Width, cfg.Height}, nil
}

func (s *Service) generate(ctx context.Context, m media.Media) (dims, error) {
	s.slots <- struct{}{}
	defer func() { <-s.slots }()

	start := time.Now()
	data, err := s.media.ReadFile(ctx, m)
	if err != nil {
		return dims{}, fmt.Errorf("read original: %w", err)
	}
	set, err := preview.Generate(data, m.MimeType)
	if errors.Is(err, preview.ErrUnsupported) || errors.Is(err, preview.ErrTooLarge) {
		s.failed.Store(m.ID, struct{}{})
		s.log.Warn("preview not available", "id", m.ID, "mime", m.MimeType, "err", err)
		return dims{}, fmt.Errorf("%w: %v", ErrNoPreview, err)
	}
	if err != nil {
		return dims{}, err
	}

	dir := s.previewDir(m.ID)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return dims{}, err
	}
	// 썸네일을 먼저, 크게 보기용을 나중에 쓴다: ensure 는 두 파일이 모두 있어야 건너뛴다.
	for _, v := range []struct {
		size Size
		img  preview.Image
	}{{SizeThumb, set.Thumb}, {SizeDisplay, set.Display}} {
		if err := writeAtomic(s.previewPath(m.ID, v.size), v.img.Data); err != nil {
			return dims{}, err
		}
	}
	s.removeStale(m.ID)
	s.log.Info("preview generated", "id", m.ID,
		"display", fmt.Sprintf("%dx%d", set.Display.Width, set.Display.Height),
		"dur", time.Since(start).Round(time.Millisecond))
	return dims{set.Display.Width, set.Display.Height}, nil
}

// removeStale 는 예전 버전의 파생본 파일을 지운다.
func (s *Service) removeStale(id string) {
	entries, err := os.ReadDir(s.previewDir(id))
	if err != nil {
		return
	}
	current := fmt.Sprintf("v%d-", preview.Version)
	for _, e := range entries {
		if !strings.HasPrefix(e.Name(), current) {
			os.Remove(filepath.Join(s.previewDir(id), e.Name()))
		}
	}
}

// writeAtomic 은 임시 파일에 다 쓴 뒤 이름을 바꿔, 읽는 쪽이 반쯤 쓴 파일을 보지 않게 한다.
func writeAtomic(path string, data []byte) error {
	tmp, err := os.CreateTemp(filepath.Dir(path), ".tmp-*")
	if err != nil {
		return err
	}
	_, werr := tmp.Write(data)
	cerr := tmp.Close()
	if err := errors.Join(werr, cerr); err != nil {
		os.Remove(tmp.Name())
		return err
	}
	if err := os.Rename(tmp.Name(), path); err != nil {
		os.Remove(tmp.Name())
		return err
	}
	return nil
}

// Forget 은 미디어를 지운 뒤 남은 파생본 파일을 지운다. 공개 목록은 DB 가 함께 지운다.
func (s *Service) Forget(id string) error {
	if _, err := uuid.Parse(id); err != nil { // 경로로 쓰므로 id 모양을 한 번 더 확인한다
		return nil
	}
	s.failed.Delete(id)
	return os.RemoveAll(s.previewDir(id))
}

// Publish 는 사진을 공개 목록에 넣는다. 파생본을 이때 만들어 두므로,
// 공개 서버에 들어온 요청이 무거운 변환을 일으키지 않는다. 이미 공개된 사진이면 그대로 둔다.
func (s *Service) Publish(ctx context.Context, id string) (Item, error) {
	return s.publishAt(ctx, id, s.now())
}

func (s *Service) publishAt(ctx context.Context, id string, at time.Time) (Item, error) {
	m, err := s.getMedia(ctx, id)
	if err != nil {
		return Item{}, err
	}
	if !CanPreview(m) {
		return Item{}, ErrNoPreview
	}
	d, err := s.ensure(ctx, m)
	if err != nil {
		return Item{}, err
	}
	err = s.q.PublishMedia(ctx, dbq.PublishMediaParams{
		MediaID:     m.ID,
		PublishedAt: at.UTC().Format(time.RFC3339Nano),
		Width:       int64(d.w),
		Height:      int64(d.h),
	})
	if err != nil {
		return Item{}, err
	}
	return s.Get(ctx, m.ID)
}

// CopyPublic 은 oldID 가 공개된 사진이면 그 자리를 대신할 newID 도 같은 공개 시각으로 공개한다
// (사진을 대치할 때, 옛 사진을 지우기 전에). 새 파일로 파생본을 만들 수 없으면 ErrNoPreview.
func (s *Service) CopyPublic(ctx context.Context, oldID, newID string) error {
	old, err := s.q.GetPublicMedia(ctx, oldID)
	if errors.Is(err, sql.ErrNoRows) {
		return nil
	}
	if err != nil {
		return err
	}
	at, err := time.Parse(time.RFC3339Nano, old.PublishedAt)
	if err != nil {
		return fmt.Errorf("public_media %s: bad published_at: %w", oldID, err)
	}
	_, err = s.publishAt(ctx, newID, at)
	return err
}

// Unpublish 는 사진을 공개 목록에서 뺀다. 공개되지 않은 사진이어도 오류가 아니다.
func (s *Service) Unpublish(ctx context.Context, id string) error {
	if _, err := s.getMedia(ctx, id); err != nil {
		return err
	}
	return s.q.UnpublishMedia(ctx, id)
}

// Status 는 미디어의 공개 여부다. 미디어가 없으면 ErrNotFound.
func (s *Service) Status(ctx context.Context, id string) (item Item, public bool, err error) {
	if _, err := s.getMedia(ctx, id); err != nil {
		return Item{}, false, err
	}
	item, err = s.Get(ctx, id)
	if errors.Is(err, ErrNotFound) {
		return Item{}, false, nil
	}
	return item, err == nil, err
}

// Get 은 공개된 사진 하나다. 공개되지 않았으면 ErrNotFound.
func (s *Service) Get(ctx context.Context, id string) (Item, error) {
	row, err := s.q.GetPublicMedia(ctx, id)
	if errors.Is(err, sql.ErrNoRows) {
		return Item{}, ErrNotFound
	}
	if err != nil {
		return Item{}, err
	}
	return fromRow(row)
}

// PublicMedia 는 공개된 사진의 미디어 정보다 (파생본 파일을 찾을 때 쓴다). 공개되지 않았으면 ErrNotFound.
func (s *Service) PublicMedia(ctx context.Context, id string) (media.Media, error) {
	if _, err := s.Get(ctx, id); err != nil {
		return media.Media{}, err
	}
	return s.getMedia(ctx, id)
}

// List 는 최근에 공개한 사진부터 돌려준다. 다음 페이지가 있으면 nextCursor 가 비어 있지 않다.
func (s *Service) List(ctx context.Context, limit int, cursor string) (items []Item, nextCursor string, err error) {
	p := dbq.ListPublicMediaParams{Limit: int64(limit) + 1}
	if cursor != "" {
		at, id, ok := decodeCursor(cursor)
		if !ok {
			return nil, "", ErrBadCursor
		}
		p.CursorPublished = sql.NullString{String: at, Valid: true}
		p.CursorID = sql.NullString{String: id, Valid: true}
	}
	rows, err := s.q.ListPublicMedia(ctx, p)
	if err != nil {
		return nil, "", err
	}
	if len(rows) > limit {
		rows = rows[:limit]
		last := rows[len(rows)-1]
		nextCursor = encodeCursor(last.PublishedAt, last.MediaID)
	}
	items = make([]Item, 0, len(rows))
	for _, row := range rows {
		it, err := fromRow(row)
		if err != nil {
			return nil, "", err
		}
		items = append(items, it)
	}
	return items, nextCursor, nil
}

func (s *Service) getMedia(ctx context.Context, id string) (media.Media, error) {
	m, err := s.media.Get(ctx, id)
	if errors.Is(err, media.ErrNotFound) {
		return media.Media{}, ErrNotFound
	}
	return m, err
}

func fromRow(row dbq.PublicMedia) (Item, error) {
	at, err := time.Parse(time.RFC3339Nano, row.PublishedAt)
	if err != nil {
		return Item{}, fmt.Errorf("public_media %s: bad published_at: %w", row.MediaID, err)
	}
	return Item{ID: row.MediaID, Width: int(row.Width), Height: int(row.Height), PublishedAt: at}, nil
}

func encodeCursor(publishedAt, id string) string {
	return base64.RawURLEncoding.EncodeToString([]byte(publishedAt + "|" + id))
}

func decodeCursor(c string) (publishedAt, id string, ok bool) {
	b, err := base64.RawURLEncoding.DecodeString(c)
	if err != nil {
		return "", "", false
	}
	publishedAt, id, ok = strings.Cut(string(b), "|")
	if !ok || publishedAt == "" || id == "" {
		return "", "", false
	}
	return publishedAt, id, true
}
