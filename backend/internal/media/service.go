// Package media 는 미디어 파일 저장과 메타데이터 관리를 맡는다.
// 원본 파일은 저장소 어댑터(internal/storage: 기본은 MEDIA_DIR 폴더, 설정으로 S3·FTP)에,
// 메타데이터는 SQLite 에 둔다.
package media

import (
	"bytes"
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"log/slog"
	"os"
	"path"
	"path/filepath"
	"strings"
	"time"

	"github.com/google/uuid"

	"github.com/Kadrick/home/backend/internal/catalog"
	"github.com/Kadrick/home/backend/internal/db/dbq"
	"github.com/Kadrick/home/backend/internal/storage"
)

// 미디어 종류.
const (
	KindVideo = "video"
	KindImage = "image"
	KindAudio = "audio"
	KindOther = "other"
)

// ValidKind 는 k 가 목록 필터에 쓸 수 있는 종류인지 알려준다.
func ValidKind(k string) bool {
	switch k {
	case KindVideo, KindImage, KindAudio, KindOther:
		return true
	}
	return false
}

// ErrNotFound 는 해당 id 의 미디어가 없을 때 돌려준다.
var ErrNotFound = errors.New("media not found")

// Media 는 업로드된 미디어 하나의 정보다. JSON 모양은 웹과 맞춘 API 형식이다.
type Media struct {
	ID        string    `json:"id"`
	Name      string    `json:"name"`
	MimeType  string    `json:"mimeType"`
	Type      string    `json:"type"`
	Size      int64     `json:"size"`
	CreatedAt time.Time `json:"createdAt"`
	// SourceID 는 편집본일 때 원본(편집에 쓴 미디어)의 id 다. 원본이 지워지면 비어 있다.
	SourceID string `json:"sourceId,omitempty"`

	// 사진에서 읽은 정보 (photos.go). 모르면 null 이다.
	PhotoInfo

	// 사진 정리 라벨 (catalog). Caption 은 항상 채워지고, People·Tags 는
	// API 가 catalog 에서 읽어 채운다 (그 전에는 빈 목록).
	Caption string              `json:"caption"`
	People  []catalog.PersonRef `json:"people"`
	Tags    []catalog.TagRef    `json:"tags"`

	SHA256 string `json:"-"`
	Path   string `json:"-"` // 저장소 키 = MEDIA_DIR 기준 상대 경로 ('/' 구분)
	SortAt string `json:"-"` // 정렬·날짜 묶음 기준 (서버 현지 시각)
}

// Service 는 미디어 저장소다.
type Service struct {
	conn     *sql.DB
	q        *dbq.Queries
	mediaDir string
	log      *slog.Logger
	now      func() time.Time
	loc      *time.Location // 날짜 묶음에 쓰는 시간대 (기본: 서버 현지 시간대)

	store storage.Store // 원본을 두는 곳
	// 원격 저장소(S3·FTP)일 때만 쓴다.
	legacy storage.Store  // 원격으로 바꾸기 전에 MEDIA_DIR 에 올린 원본 (옮기기 전까지 여기서 읽는다)
	cache  *storage.Cache // MEDIA_DIR/cache: 원본 사본 (외부 프로그램에 경로를 넘기거나 방금 올린 사진)
}

// Options 는 NewServiceWith 의 선택 사항이다.
type Options struct {
	// Store 는 원본을 둘 저장소다. 비우면 mediaDir 폴더(storage.Local)다.
	Store storage.Store
	// CacheBytes 는 원격 저장소일 때 MEDIA_DIR/cache 에 둘 원본 사본의 최대 크기다.
	CacheBytes int64
}

// NewService 는 원본을 mediaDir 폴더에 두는 Service 를 만든다.
func NewService(conn *sql.DB, mediaDir string, log *slog.Logger) (*Service, error) {
	return NewServiceWith(conn, mediaDir, log, Options{})
}

// NewServiceWith 는 Service 를 만들고 저장 폴더를 준비한다.
// 이전 실행에서 남은 임시 업로드 파일은 지운다.
func NewServiceWith(conn *sql.DB, mediaDir string, log *slog.Logger, opt Options) (*Service, error) {
	s := &Service{conn: conn, q: dbq.New(conn), mediaDir: mediaDir, log: log, now: time.Now, loc: time.Local, store: opt.Store}
	if s.store == nil {
		s.store = storage.NewLocal(mediaDir)
	}
	dirs := []string{s.tmpDir()}
	if _, local := s.store.(storage.LocalPather); local {
		dirs = append(dirs, filepath.Join(mediaDir, "originals"))
	} else {
		s.legacy = storage.NewLocal(mediaDir)
		s.cache = storage.NewCache(filepath.Join(mediaDir, "cache"), opt.CacheBytes)
		dirs = append(dirs, s.cache.Dir())
	}
	if err := os.RemoveAll(s.tmpDir()); err != nil {
		return nil, fmt.Errorf("clean tmp dir: %w", err)
	}
	for _, dir := range dirs {
		if err := os.MkdirAll(dir, 0o755); err != nil {
			return nil, fmt.Errorf("create %s: %w", dir, err)
		}
	}
	return s, nil
}

func (s *Service) tmpDir() string { return filepath.Join(s.mediaDir, "tmp") }

// Store 는 원본을 두는 저장소다.
func (s *Service) Store() storage.Store { return s.store }

// Total 은 종류별 개수와 원본 크기 합이다.
type Total struct {
	Type  string
	Count int64
	Bytes int64
}

// Totals 는 올라온 미디어의 종류별 합계를 센다 (서버 상태 화면).
func (s *Service) Totals(ctx context.Context) ([]Total, error) {
	rows, err := s.q.MediaTotals(ctx)
	if err != nil {
		return nil, fmt.Errorf("media totals: %w", err)
	}
	out := make([]Total, 0, len(rows))
	for _, r := range rows {
		out = append(out, Total(r))
	}
	return out, nil
}

// Open 은 원본 파일을 연다. 없으면 fs.ErrNotExist 를 감싼 오류, 저장소에 닿지 못하면
// storage.ErrUnavailable 을 감싼 오류다.
func (s *Service) Open(ctx context.Context, m Media) (storage.Object, error) {
	if s.cache != nil {
		if p, ok := s.cache.Lookup(m.Path); ok {
			if obj, err := openLocal(p); err == nil {
				return obj, nil
			}
		}
	}
	obj, err := s.store.Open(ctx, m.Path)
	if errors.Is(err, fs.ErrNotExist) && s.legacy != nil {
		if lobj, lerr := s.legacy.Open(ctx, m.Path); lerr == nil {
			return lobj, nil
		}
	}
	return obj, err
}

// ReadFile 은 원본 파일 전체를 읽는다.
func (s *Service) ReadFile(ctx context.Context, m Media) ([]byte, error) {
	obj, err := s.Open(ctx, m)
	if err != nil {
		return nil, err
	}
	defer obj.Close()
	var buf bytes.Buffer
	if n := obj.Size(); n > 0 && n < 1<<31 {
		buf.Grow(int(n) + 1)
	}
	if _, err := buf.ReadFrom(obj); err != nil {
		return nil, err
	}
	return buf.Bytes(), nil
}

// LocalPath 는 원본 파일이 있는 이 PC 의 경로다. 외부 프로그램(자동 보정 학습기 등)에 넘길 때 쓴다.
// 원격 저장소면 MEDIA_DIR/cache 에 사본을 내려받아 그 경로를 돌려준다. 다 쓰면 release 를 부른다
// (그 전까지는 사본이 정리되지 않는다).
func (s *Service) LocalPath(ctx context.Context, m Media) (path string, release func(), err error) {
	noop := func() {}
	if lp, ok := s.store.(storage.LocalPather); ok {
		p, err := lp.LocalPath(m.Path)
		return p, noop, err
	}
	p, release, err := s.cache.Fetch(ctx, s.store, m.Path)
	if errors.Is(err, fs.ErrNotExist) && s.legacy != nil {
		if lpath, lerr := s.legacy.(storage.LocalPather).LocalPath(m.Path); lerr == nil {
			if _, serr := os.Stat(lpath); serr == nil {
				return lpath, noop, nil
			}
		}
	}
	return p, release, err
}

// put 은 임시 파일 tmpPath 를 key 로 저장한다. 성공하면 tmpPath 는 옮겨지거나 지워진다.
func (s *Service) put(ctx context.Context, key, tmpPath string, size int64) error {
	if mv, ok := s.store.(storage.FileMover); ok {
		return mv.MoveFile(ctx, key, tmpPath)
	}
	f, err := os.Open(tmpPath)
	if err != nil {
		return err
	}
	err = s.store.Put(ctx, key, f, size)
	f.Close()
	if err != nil {
		return err
	}
	// 방금 올린 사진은 곧 썸네일·촬영 정보·태깅이 읽으므로, 다시 내려받지 않게 사본으로 둔다.
	if s.cache == nil || s.cache.Add(key, tmpPath) != nil {
		os.Remove(tmpPath)
	}
	return nil
}

func openLocal(p string) (storage.Object, error) {
	dir, name := filepath.Split(p)
	return storage.NewLocal(dir).Open(context.Background(), name)
}

// Save 는 r 의 내용을 원본 파일로 저장하고 메타데이터를 기록한다.
// 임시 파일에 먼저 쓴 뒤 옮기므로, 중간에 끊겨도 깨진 파일이 남지 않는다.
func (s *Service) Save(ctx context.Context, name string, r io.Reader) (Media, error) {
	id, err := uuid.NewV7()
	if err != nil {
		return Media{}, err
	}
	name = cleanName(name)
	ext := safeExt(name)

	tmp, err := os.CreateTemp(s.tmpDir(), "upload-*")
	if err != nil {
		return Media{}, fmt.Errorf("create temp file: %w", err)
	}
	tmpPath := tmp.Name()
	keepTmp := false
	defer func() {
		if !keepTmp {
			tmp.Close()
			os.Remove(tmpPath)
		}
	}()

	head := make([]byte, 512)
	n, err := io.ReadFull(r, head)
	if err != nil && !errors.Is(err, io.EOF) && !errors.Is(err, io.ErrUnexpectedEOF) {
		return Media{}, err
	}
	head = head[:n]

	hash := sha256.New()
	w := io.MultiWriter(tmp, hash)
	if _, err := w.Write(head); err != nil {
		return Media{}, fmt.Errorf("write temp file: %w", err)
	}
	rest, err := io.Copy(w, r)
	if err != nil {
		return Media{}, err
	}
	if err := tmp.Close(); err != nil {
		return Media{}, fmt.Errorf("close temp file: %w", err)
	}

	now := s.now().UTC()
	mimeType := detectMIME(ext, head)
	m := Media{
		ID:        id.String(),
		Name:      name,
		MimeType:  mimeType,
		Type:      kindOf(mimeType),
		Size:      int64(n) + rest,
		CreatedAt: now,
		SHA256:    hex.EncodeToString(hash.Sum(nil)),
		Path:      path.Join("originals", now.Format("2006"), now.Format("01"), id.String()+ext),
	}

	if err := s.put(ctx, m.Path, tmpPath, m.Size); err != nil {
		return Media{}, fmt.Errorf("store upload (%s): %w", s.store.Kind(), err)
	}
	keepTmp = true // 이미 옮겼으므로 지울 임시 파일이 없다

	err = s.q.CreateMedia(ctx, dbq.CreateMediaParams{
		ID:        m.ID,
		Name:      m.Name,
		MimeType:  m.MimeType,
		Type:      m.Type,
		Size:      m.Size,
		Sha256:    m.SHA256,
		Path:      m.Path,
		CreatedAt: m.CreatedAt.Format(time.RFC3339Nano),
	})
	if err != nil {
		s.removeFile(context.WithoutCancel(ctx), m, true)
		return Media{}, fmt.Errorf("save metadata: %w", err)
	}
	// 촬영 정보는 못 읽어도 업로드는 성공으로 둔다 (다음 시작 때 다시 시도).
	if err := s.applyMetadata(ctx, &m); err != nil {
		s.log.Warn("read photo metadata", "id", m.ID, "err", err)
	}
	return m, nil
}

// SaveEdit 은 편집 결과를 원본과 연결된 새 미디어로 저장한다. 원본 파일은 건드리지 않는다.
// name 은 편집본 파일명, recipe 는 편집 내용 JSON 이다.
func (s *Service) SaveEdit(ctx context.Context, source Media, name string, r io.Reader, recipe string) (Media, error) {
	m, err := s.Save(ctx, name, r)
	if err != nil {
		return Media{}, err
	}
	err = s.q.SetMediaSource(ctx, dbq.SetMediaSourceParams{
		SourceID:   sql.NullString{String: source.ID, Valid: true},
		EditRecipe: sql.NullString{String: recipe, Valid: recipe != ""},
		ID:         m.ID,
	})
	if err != nil {
		if derr := s.Delete(context.WithoutCancel(ctx), m.ID); derr != nil {
			s.log.Warn("rollback edit", "id", m.ID, "err", derr)
		}
		return Media{}, fmt.Errorf("link edit to source: %w", err)
	}
	m.SourceID = source.ID
	if m.TakenAt == nil && source.TakenAt != nil {
		// 못 옮겨도 편집본은 이미 저장됐으니 성공으로 둔다 (다음 시작 때 다시 채운다).
		if err := s.inheritTakenAt(ctx, m.ID); err != nil {
			s.log.Warn("edit capture time", "id", m.ID, "err", err)
		} else {
			m.TakenAt, m.SortAt = source.TakenAt, source.SortAt
		}
	}
	return m, nil
}

// EditName 은 편집본 파일명을 만든다: "IMG_0001.JPG" → "IMG_0001 편집본.jpg"
func EditName(sourceName, ext string) string {
	base := strings.TrimSuffix(sourceName, path.Ext(sourceName))
	base = strings.TrimSuffix(base, " 편집본") // 편집본을 다시 편집해도 이름이 길어지지 않게
	if base == "" {
		base = "사진"
	}
	return base + " 편집본" + ext
}

// Get 은 id 의 미디어 정보를 돌려준다.
func (s *Service) Get(ctx context.Context, id string) (Media, error) {
	row, err := s.q.GetMedia(ctx, id)
	if errors.Is(err, sql.ErrNoRows) {
		return Media{}, ErrNotFound
	}
	if err != nil {
		return Media{}, err
	}
	return fromRow(row)
}

// 정렬 기준.
const (
	SortUploaded = "uploaded" // 업로드 순 (기본)
	SortTaken    = "taken"    // 촬영 순 (촬영 시각이 없으면 업로드 시각)
)

// ListOptions 는 목록 조회 조건이다.
type ListOptions struct {
	Type   string // 빈 값이면 전체
	Sort   string // SortUploaded(기본) 또는 SortTaken. 둘 다 최신 것 먼저.
	Device string // 기기 키 (Device.ID). DeviceUnknown 이면 기기를 모르는 미디어. 빈 값이면 전체.
	From   string // 'YYYY', 'YYYY-MM', 'YYYY-MM-DD' (포함). 빈 값이면 제한 없음.
	To     string // 같은 모양 (포함). 예: From=To="2024-05" 는 2024년 5월 전체.
	Person string // 모델 id. 빈 값이면 전체.
	Tag    string // 태그 id. 작품 태그면 그 작품의 캐릭터 태그가 붙은 것도 포함한다.
	Cursor string // 이전 페이지의 nextCursor
	Limit  int
}

// ErrBadCursor 는 nextCursor 가 아닌 값을 cursor 로 받았을 때 돌려준다.
var ErrBadCursor = errors.New("bad cursor")

// List 는 최신순으로 미디어를 돌려준다. 다음 페이지가 있으면 nextCursor 가 비어 있지 않다.
func (s *Service) List(ctx context.Context, opt ListOptions) (items []Media, nextCursor string, err error) {
	device := deviceParam(opt.Device)
	from := sql.NullString{String: opt.From, Valid: opt.From != ""}
	until := sql.NullString{String: opt.To + "~", Valid: opt.To != ""} // '~' 는 숫자·'-'·'T' 보다 뒤라서 To 로 시작하는 값을 모두 포함한다
	typ := sql.NullString{String: opt.Type, Valid: opt.Type != ""}
	limit := int64(opt.Limit) + 1 // 한 개 더 읽어서 다음 페이지가 있는지 본다

	var rows []dbq.Media
	if opt.Sort == SortTaken {
		p := dbq.ListMediaByTakenParams{
			Type: typ, Device: device, RangeFrom: from, RangeUntil: until,
			Person: optional(opt.Person), Tag: optional(opt.Tag), Limit: limit,
		}
		if opt.Cursor != "" {
			sortAt, id, ok := decodeCursor(opt.Cursor)
			if !ok {
				return nil, "", ErrBadCursor
			}
			p.CursorSort, p.CursorID = sortAt, sql.NullString{String: id, Valid: true}
		}
		rows, err = s.q.ListMediaByTaken(ctx, p)
	} else {
		rows, err = s.q.ListMedia(ctx, dbq.ListMediaParams{
			Type: typ, Device: device, RangeFrom: from, RangeUntil: until,
			Person: optional(opt.Person), Tag: optional(opt.Tag),
			Cursor: sql.NullString{String: opt.Cursor, Valid: opt.Cursor != ""},
			Limit:  limit,
		})
	}
	if err != nil {
		return nil, "", err
	}
	if len(rows) > opt.Limit {
		rows = rows[:opt.Limit]
		last := rows[len(rows)-1]
		nextCursor = last.ID
		if opt.Sort == SortTaken {
			nextCursor = encodeCursor(last.SortAt, last.ID)
		}
	}
	items = make([]Media, 0, len(rows))
	for _, row := range rows {
		m, err := fromRow(row)
		if err != nil {
			return nil, "", err
		}
		items = append(items, m)
	}
	return items, nextCursor, nil
}

// Twin 은 id 와 파일 내용이 똑같은 다른 원본(두 번 올린 사진)의 id 다. 없으면 빈 값.
func (s *Service) Twin(ctx context.Context, id string) (string, error) {
	twin, err := s.q.TwinMedia(ctx, id)
	if errors.Is(err, sql.ErrNoRows) {
		return "", nil
	}
	return twin, err
}

// Delete 는 메타데이터와 원본 파일을 지운다. 내용이 똑같은 사진이 남아 있으면, 지운 사진으로 만든
// 편집본은 남은 사진에 이어 준다 (그래야 자동 보정이 배운 편집이 사라지지 않는다).
func (s *Service) Delete(ctx context.Context, id string) error {
	m, err := s.Get(ctx, id)
	if err != nil {
		return err
	}
	if s.legacy != nil {
		// 원격 저장소는 꺼져 있을 수 있다: 먼저 지워 보고, 닿지 않으면 목록에서도 지우지 않는다
		// (지운 줄 알았는데 원격에 파일만 남는 일을 막는다).
		if err := s.store.Delete(ctx, m.Path); err != nil {
			return fmt.Errorf("delete original (%s): %w", s.store.Kind(), err)
		}
	}
	twin, err := s.Twin(ctx, id)
	if err != nil {
		return fmt.Errorf("find same photo: %w", err)
	}
	if twin != "" {
		if err := s.q.MoveEdits(ctx, dbq.MoveEditsParams{ToID: sql.NullString{String: twin, Valid: true}, FromID: sql.NullString{String: id, Valid: true}}); err != nil {
			return fmt.Errorf("move edits: %w", err)
		}
	}
	n, err := s.q.DeleteMedia(ctx, id)
	if err != nil {
		return err
	}
	if n == 0 {
		return ErrNotFound
	}
	s.removeFile(ctx, m, s.legacy == nil) // 원격은 위에서 이미 지웠다
	return nil
}

// removeFile 은 원본 파일(과 사본·옮기기 전 파일)을 지운다.
// DB 에서는 이미 지워졌으니 실패해도 오류로 돌려주지 않고 기록만 남긴다.
func (s *Service) removeFile(ctx context.Context, m Media, primary bool) {
	if primary {
		if err := s.store.Delete(ctx, m.Path); err != nil {
			s.log.Warn("remove media file", "id", m.ID, "storage", s.store.Kind(), "err", err)
		}
	}
	if s.legacy != nil {
		if err := s.legacy.Delete(ctx, m.Path); err != nil {
			s.log.Warn("remove local media file", "id", m.ID, "err", err)
		}
	}
	if s.cache != nil {
		s.cache.Remove(m.Path)
	}
}

func fromRow(row dbq.Media) (Media, error) {
	createdAt, err := time.Parse(time.RFC3339Nano, row.CreatedAt)
	if err != nil {
		return Media{}, fmt.Errorf("media %s: bad created_at: %w", row.ID, err)
	}
	return Media{
		ID:        row.ID,
		Name:      row.Name,
		MimeType:  row.MimeType,
		Type:      row.Type,
		Size:      row.Size,
		CreatedAt: createdAt,
		SourceID:  row.SourceID.String,
		PhotoInfo: photoInfoFromRow(row),
		Caption:   row.Caption,
		People:    []catalog.PersonRef{},
		Tags:      []catalog.TagRef{},
		SHA256:    row.Sha256,
		Path:      row.Path,
		SortAt:    row.SortAt,
	}, nil
}

// optional 은 빈 문자열을 "조건 없음"(NULL)으로 바꾼다.
func optional(v string) any {
	if v == "" {
		return nil
	}
	return v
}
