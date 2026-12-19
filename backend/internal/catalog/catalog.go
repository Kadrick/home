// Package catalog 는 사진 정리용 라벨을 맡는다: 모델(촬영한 인물)과 SNS, 사진별 캡션,
// 종류가 있는 태그(행사·작품·캐릭터·일반·자동 분류).
//
// 자동 태깅(분석기)도 EnsureTag + AttachAutoTag 로 같은 표에 태그를 붙인다.
// 사용자가 직접 단 태그(manual)와 지운 자동 태그(rejected)는 분석기가 덮어쓰지 않는다.
package catalog

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"net/url"
	"regexp"
	"slices"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/google/uuid"

	"github.com/Kadrick/home/backend/internal/db/dbq"
)

// 태그 종류.
const (
	KindEvent     = "event"     // 행사
	KindWork      = "work"      // 작품 (게임, 애니 등)
	KindCharacter = "character" // 캐릭터 (부모: 작품)
	KindGeneral   = "general"   // 그 밖의 자유 태그
	KindCategory  = "category"  // 자동 분류용 고정 영어 slug
)

// ValidKind 는 k 가 태그 종류인지 알려준다.
func ValidKind(k string) bool {
	switch k {
	case KindEvent, KindWork, KindCharacter, KindGeneral, KindCategory:
		return true
	}
	return false
}

// 태그 출처.
const (
	SourceManual   = "manual"
	SourceAuto     = "auto"
	SourceRejected = "rejected"
)

// 길이 제한 (글자 수).
const (
	MaxNameLen    = 100
	MaxNoteLen    = 1000
	MaxCaptionLen = 2000
	MaxLabels     = 50 // 사진 한 장에 붙일 수 있는 모델·태그 수
)

var (
	ErrNotFound    = errors.New("not found")
	ErrDuplicate   = errors.New("duplicate name")
	ErrInvalid     = errors.New("invalid")
	ErrMediaAbsent = errors.New("media not found")
)

// InvalidError 는 입력값이 잘못됐을 때 돌려준다. errors.Is(err, ErrInvalid) 가 참이다.
type InvalidError struct {
	Field, Message string
}

func (e *InvalidError) Error() string   { return e.Field + ": " + e.Message }
func (e *InvalidError) Is(t error) bool { return t == ErrInvalid }

func invalid(field, msg string) error { return &InvalidError{Field: field, Message: msg} }

// PersonRef 는 사진에 붙은 모델 하나다.
type PersonRef struct {
	ID        string `json:"id"`
	Name      string `json:"name"`
	Instagram string `json:"instagram"`
	X         string `json:"x"`
}

// TagRef 는 사진에 붙은 태그 하나다.
type TagRef struct {
	ID         string   `json:"id"`
	Kind       string   `json:"kind"`
	Name       string   `json:"name"`
	ParentID   string   `json:"parentId,omitempty"`
	ParentName string   `json:"parentName,omitempty"`
	Source     string   `json:"source"` // manual | auto
	Confidence *float64 `json:"confidence,omitempty"`
	Analyzer   string   `json:"analyzer,omitempty"`
}

// Labels 는 사진 하나의 모델·태그다.
type Labels struct {
	People []PersonRef
	Tags   []TagRef
}

// Person 은 모델 목록의 한 줄이다.
type Person struct {
	ID         string    `json:"id"`
	Name       string    `json:"name"`
	Instagram  string    `json:"instagram"`
	X          string    `json:"x"`
	Note       string    `json:"note"`
	MediaCount int64     `json:"mediaCount"`
	LastAt     string    `json:"lastAt,omitempty"` // 가장 최근 촬영(정렬 기준) 시각, 사진이 없으면 비어 있음
	CreatedAt  time.Time `json:"createdAt"`
}

// PersonInput 은 모델을 만들거나 고칠 때 받는 값이다.
type PersonInput struct {
	Name      string `json:"name"`
	Instagram string `json:"instagram"`
	X         string `json:"x"`
	Note      string `json:"note"`
}

// Tag 는 태그 목록의 한 줄이다.
type Tag struct {
	ID         string `json:"id"`
	Kind       string `json:"kind"`
	Name       string `json:"name"`
	ParentID   string `json:"parentId,omitempty"`
	MediaCount int64  `json:"mediaCount"`
}

// TagInput 은 태그를 만들거나 고칠 때 받는 값이다.
type TagInput struct {
	Kind     string `json:"kind"`
	Name     string `json:"name"`
	ParentID string `json:"parentId"`
}

// Service 는 라벨 저장소다.
type Service struct {
	conn *sql.DB
	q    *dbq.Queries
	now  func() time.Time
}

// NewService 는 Service 를 만든다.
func NewService(conn *sql.DB) *Service {
	return &Service{conn: conn, q: dbq.New(conn), now: time.Now}
}

func (s *Service) stamp() string { return s.now().UTC().Format(time.RFC3339Nano) }

// ---- 모델 ----

// 모델 목록 정렬.
const (
	SortName   = "name"   // 이름순 (기본)
	SortCount  = "count"  // 사진 많은 순
	SortRecent = "recent" // 최근 촬영순
)

// People 은 모델 목록이다.
func (s *Service) People(ctx context.Context, sortBy string) ([]Person, error) {
	rows, err := s.q.ListPeopleStats(ctx)
	if err != nil {
		return nil, err
	}
	out := make([]Person, 0, len(rows))
	for _, r := range rows {
		created, _ := time.Parse(time.RFC3339Nano, r.CreatedAt)
		out = append(out, Person{
			ID: r.ID, Name: r.Name, Instagram: r.Instagram, X: r.X, Note: r.Note,
			MediaCount: r.MediaCount, LastAt: r.LastAt, CreatedAt: created,
		})
	}
	// 쿼리가 이름순으로 주므로 안정 정렬이면 같은 값끼리는 이름순이 된다.
	switch sortBy {
	case SortCount:
		slices.SortStableFunc(out, func(a, b Person) int { return int(b.MediaCount - a.MediaCount) })
	case SortRecent:
		slices.SortStableFunc(out, func(a, b Person) int { return strings.Compare(b.LastAt, a.LastAt) })
	}
	return out, nil
}

// Person 은 모델 하나다.
func (s *Service) Person(ctx context.Context, id string) (Person, error) {
	people, err := s.People(ctx, SortName)
	if err != nil {
		return Person{}, err
	}
	for _, p := range people {
		if p.ID == id {
			return p, nil
		}
	}
	return Person{}, ErrNotFound
}

// CreatePerson 은 모델을 만든다. 같은 이름(대소문자 무시)이 있으면 ErrDuplicate.
func (s *Service) CreatePerson(ctx context.Context, in PersonInput) (Person, error) {
	in, err := cleanPerson(in)
	if err != nil {
		return Person{}, err
	}
	id, err := uuid.NewV7()
	if err != nil {
		return Person{}, err
	}
	now := s.stamp()
	err = s.q.CreatePerson(ctx, dbq.CreatePersonParams{
		ID: id.String(), Name: in.Name, Instagram: in.Instagram, X: in.X, Note: in.Note,
		CreatedAt: now, UpdatedAt: now,
	})
	if err != nil {
		return Person{}, uniqueErr(err)
	}
	return s.Person(ctx, id.String())
}

// UpdatePerson 은 모델 정보를 고친다.
func (s *Service) UpdatePerson(ctx context.Context, id string, in PersonInput) (Person, error) {
	in, err := cleanPerson(in)
	if err != nil {
		return Person{}, err
	}
	n, err := s.q.UpdatePerson(ctx, dbq.UpdatePersonParams{
		ID: id, Name: in.Name, Instagram: in.Instagram, X: in.X, Note: in.Note, UpdatedAt: s.stamp(),
	})
	if err != nil {
		return Person{}, uniqueErr(err)
	}
	if n == 0 {
		return Person{}, ErrNotFound
	}
	return s.Person(ctx, id)
}

// DeletePerson 은 모델을 지운다. 사진은 남고 연결만 끊긴다.
func (s *Service) DeletePerson(ctx context.Context, id string) error {
	n, err := s.q.DeletePerson(ctx, id)
	if err != nil {
		return err
	}
	if n == 0 {
		return ErrNotFound
	}
	return nil
}

var (
	instagramRe = regexp.MustCompile(`^[A-Za-z0-9._]{1,30}$`)
	xRe         = regexp.MustCompile(`^[A-Za-z0-9_]{1,15}$`)
)

func cleanPerson(in PersonInput) (PersonInput, error) {
	in.Name = strings.TrimSpace(in.Name)
	in.Note = strings.TrimSpace(in.Note)
	if in.Name == "" {
		return in, invalid("name", "이름을 입력해 주세요")
	}
	if utf8.RuneCountInString(in.Name) > MaxNameLen {
		return in, invalid("name", fmt.Sprintf("이름은 %d자까지입니다", MaxNameLen))
	}
	if utf8.RuneCountInString(in.Note) > MaxNoteLen {
		return in, invalid("note", fmt.Sprintf("메모는 %d자까지입니다", MaxNoteLen))
	}
	var ok bool
	if in.Instagram, ok = NormalizeHandle(in.Instagram, []string{"instagram.com"}, instagramRe); !ok {
		return in, invalid("instagram", "인스타그램 아이디나 주소가 올바르지 않습니다")
	}
	if in.X, ok = NormalizeHandle(in.X, []string{"x.com", "twitter.com"}, xRe); !ok {
		return in, invalid("x", "X(트위터) 아이디나 주소가 올바르지 않습니다")
	}
	return in, nil
}

// NormalizeHandle 은 '@아이디', '아이디', 'https://instagram.com/아이디/' 같은 입력을 아이디로 바꾼다.
// 빈 입력은 빈 아이디로 통과한다.
func NormalizeHandle(v string, hosts []string, re *regexp.Regexp) (string, bool) {
	v = strings.TrimSpace(v)
	if v == "" {
		return "", true
	}
	low := strings.ToLower(v)
	if strings.HasPrefix(low, "http://") || strings.HasPrefix(low, "https://") || hasHostPrefix(low, hosts) {
		if !strings.Contains(low, "://") {
			v = "https://" + v
		}
		u, err := url.Parse(v)
		if err != nil {
			return "", false
		}
		host := strings.TrimPrefix(strings.ToLower(u.Hostname()), "www.")
		host = strings.TrimPrefix(host, "mobile.")
		if !slices.Contains(hosts, host) {
			return "", false
		}
		first, _, _ := strings.Cut(strings.Trim(u.Path, "/"), "/")
		v = first
	}
	v = strings.TrimPrefix(v, "@")
	return v, re.MatchString(v)
}

func hasHostPrefix(v string, hosts []string) bool {
	for _, h := range hosts {
		if strings.HasPrefix(v, h+"/") || strings.HasPrefix(v, "www."+h+"/") {
			return true
		}
	}
	return false
}

// ---- 태그 ----

// Tags 는 태그 목록이다. kind 가 비어 있으면 전체.
func (s *Service) Tags(ctx context.Context, kind string) ([]Tag, error) {
	rows, err := s.q.ListTagsStats(ctx, sql.NullString{String: kind, Valid: kind != ""})
	if err != nil {
		return nil, err
	}
	out := make([]Tag, 0, len(rows))
	for _, r := range rows {
		out = append(out, Tag{ID: r.ID, Kind: r.Kind, Name: r.Name, ParentID: r.ParentID.String, MediaCount: r.MediaCount})
	}
	return out, nil
}

// Tag 는 태그 하나다.
func (s *Service) Tag(ctx context.Context, id string) (Tag, error) {
	row, err := s.q.GetTag(ctx, id)
	if errors.Is(err, sql.ErrNoRows) {
		return Tag{}, ErrNotFound
	}
	if err != nil {
		return Tag{}, err
	}
	tags, err := s.Tags(ctx, row.Kind)
	if err != nil {
		return Tag{}, err
	}
	for _, t := range tags {
		if t.ID == id {
			return t, nil
		}
	}
	return Tag{}, ErrNotFound
}

var categoryRe = regexp.MustCompile(`^[a-z0-9]+(-[a-z0-9]+)*$`)

func (s *Service) cleanTag(ctx context.Context, in TagInput) (TagInput, error) {
	in.Name = strings.Join(strings.Fields(in.Name), " ")
	in.ParentID = strings.TrimSpace(in.ParentID)
	if !ValidKind(in.Kind) {
		return in, invalid("kind", "kind 는 event, work, character, general, category 중 하나여야 합니다")
	}
	if in.Name == "" {
		return in, invalid("name", "태그 이름을 입력해 주세요")
	}
	if utf8.RuneCountInString(in.Name) > MaxNameLen {
		return in, invalid("name", fmt.Sprintf("태그 이름은 %d자까지입니다", MaxNameLen))
	}
	if in.Kind == KindCategory && !categoryRe.MatchString(in.Name) {
		return in, invalid("name", "자동 분류 태그 이름은 영어 소문자 slug 여야 합니다")
	}
	if in.ParentID == "" {
		return in, nil
	}
	if in.Kind != KindCharacter {
		return in, invalid("parentId", "작품은 캐릭터 태그에만 지정할 수 있습니다")
	}
	parent, err := s.q.GetTag(ctx, in.ParentID)
	if errors.Is(err, sql.ErrNoRows) || (err == nil && parent.Kind != KindWork) {
		return in, invalid("parentId", "parentId 는 작품(work) 태그여야 합니다")
	}
	return in, err
}

// EnsureTag 는 (kind, parentID, name) 태그를 찾고, 없으면 만든다. 이름은 대소문자를 무시하고 비교한다.
// parentID 는 캐릭터의 작품이며, 다른 종류에서는 nil 이어야 한다.
func (s *Service) EnsureTag(ctx context.Context, kind, name string, parentID *string) (dbq.Tag, error) {
	in := TagInput{Kind: kind, Name: name}
	if parentID != nil {
		in.ParentID = *parentID
	}
	in, err := s.cleanTag(ctx, in)
	if err != nil {
		return dbq.Tag{}, err
	}
	id, err := uuid.NewV7()
	if err != nil {
		return dbq.Tag{}, err
	}
	parent := sql.NullString{String: in.ParentID, Valid: in.ParentID != ""}
	if err := s.q.InsertTagIfMissing(ctx, dbq.InsertTagIfMissingParams{
		ID: id.String(), Kind: in.Kind, Name: in.Name, ParentID: parent, CreatedAt: s.stamp(),
	}); err != nil {
		return dbq.Tag{}, err
	}
	return s.q.FindTag(ctx, dbq.FindTagParams{Kind: in.Kind, ParentID: parent, Name: in.Name})
}

// CreateTag 는 태그를 만든다. 같은 태그가 이미 있으면 그것을 돌려주고 created 는 false.
func (s *Service) CreateTag(ctx context.Context, in TagInput) (t Tag, created bool, err error) {
	in, err = s.cleanTag(ctx, in)
	if err != nil {
		return Tag{}, false, err
	}
	parent := sql.NullString{String: in.ParentID, Valid: in.ParentID != ""}
	if row, err := s.q.FindTag(ctx, dbq.FindTagParams{Kind: in.Kind, ParentID: parent, Name: in.Name}); err == nil {
		t, err := s.Tag(ctx, row.ID)
		return t, false, err
	} else if !errors.Is(err, sql.ErrNoRows) {
		return Tag{}, false, err
	}
	var pp *string
	if parent.Valid {
		pp = &in.ParentID
	}
	row, err := s.EnsureTag(ctx, in.Kind, in.Name, pp)
	if err != nil {
		return Tag{}, false, err
	}
	t, err = s.Tag(ctx, row.ID)
	return t, true, err
}

// UpdateTag 는 태그 이름(과 캐릭터의 작품)을 고친다. 종류는 바꾸지 않는다.
func (s *Service) UpdateTag(ctx context.Context, id string, in TagInput) (Tag, error) {
	cur, err := s.q.GetTag(ctx, id)
	if errors.Is(err, sql.ErrNoRows) {
		return Tag{}, ErrNotFound
	}
	if err != nil {
		return Tag{}, err
	}
	in.Kind = cur.Kind
	if in, err = s.cleanTag(ctx, in); err != nil {
		return Tag{}, err
	}
	if in.ParentID == id {
		return Tag{}, invalid("parentId", "자기 자신을 작품으로 지정할 수 없습니다")
	}
	_, err = s.q.UpdateTag(ctx, dbq.UpdateTagParams{
		ID: id, Name: in.Name, ParentID: sql.NullString{String: in.ParentID, Valid: in.ParentID != ""},
	})
	if err != nil {
		return Tag{}, uniqueErr(err)
	}
	return s.Tag(ctx, id)
}

// DeleteTag 는 태그를 지운다. 사진에서도 떨어지고, 캐릭터라면 작품 연결만 끊긴다.
func (s *Service) DeleteTag(ctx context.Context, id string) error {
	n, err := s.q.DeleteTag(ctx, id)
	if err != nil {
		return err
	}
	if n == 0 {
		return ErrNotFound
	}
	return nil
}

// AttachAutoTag 는 분석기가 찾은 태그를 사진에 붙인다. 이미 직접 달았거나(manual)
// 사용자가 지운(rejected) 태그는 건드리지 않고, 자동 태그면 확신도·분석기만 새로 쓴다.
func (s *Service) AttachAutoTag(ctx context.Context, mediaID, tagID string, confidence float64, analyzer string) error {
	return s.q.AttachAutoTag(ctx, dbq.AttachAutoTagParams{
		MediaID: mediaID, TagID: tagID,
		Confidence: sql.NullFloat64{Float64: confidence, Valid: true},
		Analyzer:   sql.NullString{String: analyzer, Valid: analyzer != ""},
		CreatedAt:  s.stamp(),
	})
}

// ---- 사진 라벨 ----

// LabelsFor 는 사진들의 모델·태그다 (지운 자동 태그는 빼고). 라벨이 없는 사진은 map 에 없다.
func (s *Service) LabelsFor(ctx context.Context, mediaIDs []string) (map[string]Labels, error) {
	out := map[string]Labels{}
	if len(mediaIDs) == 0 {
		return out, nil
	}
	people, err := s.q.ListPeopleForMedia(ctx, mediaIDs)
	if err != nil {
		return nil, err
	}
	for _, p := range people {
		l := out[p.MediaID]
		l.People = append(l.People, PersonRef{ID: p.ID, Name: p.Name, Instagram: p.Instagram, X: p.X})
		out[p.MediaID] = l
	}
	tags, err := s.q.ListTagsForMedia(ctx, mediaIDs)
	if err != nil {
		return nil, err
	}
	for _, t := range tags {
		l := out[t.MediaID]
		ref := TagRef{
			ID: t.ID, Kind: t.Kind, Name: t.Name, ParentID: t.ParentID.String, ParentName: t.ParentName,
			Source: t.Source, Analyzer: t.Analyzer.String,
		}
		if t.Confidence.Valid {
			c := t.Confidence.Float64
			ref.Confidence = &c
		}
		l.Tags = append(l.Tags, ref)
		out[t.MediaID] = l
	}
	return out, nil
}

// PublicLabels 는 공개 갤러리에 보여줄 캡션·모델·태그다. 자동 분류(category) 태그는 뺀다.
type PublicLabels struct {
	Caption string      `json:"caption"`
	People  []PersonRef `json:"people"`
	Tags    []TagRef    `json:"tags"`
}

// PublicLabelsFor 는 공개 사진들의 PublicLabels 다. 모든 id 가 map 에 들어 있다.
func (s *Service) PublicLabelsFor(ctx context.Context, mediaIDs []string) (map[string]PublicLabels, error) {
	out := make(map[string]PublicLabels, len(mediaIDs))
	if len(mediaIDs) == 0 {
		return out, nil
	}
	labels, err := s.LabelsFor(ctx, mediaIDs)
	if err != nil {
		return nil, err
	}
	caps, err := s.q.ListCaptions(ctx, mediaIDs)
	if err != nil {
		return nil, err
	}
	captions := map[string]string{}
	for _, c := range caps {
		captions[c.ID] = c.Caption
	}
	for _, id := range mediaIDs {
		l := labels[id]
		pl := PublicLabels{Caption: captions[id], People: l.People, Tags: []TagRef{}}
		if pl.People == nil {
			pl.People = []PersonRef{}
		}
		for _, t := range l.Tags {
			if t.Kind == KindCategory {
				continue
			}
			// 공개 쪽에는 출처·분석기 같은 내부 정보를 내보내지 않는다.
			pl.Tags = append(pl.Tags, TagRef{ID: t.ID, Kind: t.Kind, Name: t.Name, ParentID: t.ParentID, ParentName: t.ParentName, Source: SourceManual})
		}
		out[id] = pl
	}
	return out, nil
}

// LabelsInput 은 사진 하나의 라벨을 통째로 바꿀 때 받는 값이다.
type LabelsInput struct {
	Caption string   `json:"caption"`
	People  []string `json:"people"` // 모델 id, 순서대로 표시
	Tags    []string `json:"tags"`   // 태그 id
}

// SetLabels 는 사진의 캡션·모델·태그를 in 으로 바꾼다.
// 태그: in 에 없는 직접 단 태그는 떨어지고, 없는 자동 태그는 rejected 가 되어 다시 붙지 않는다.
// in 에 있는 자동 태그는 자동 태그로 남고, 새로 넣은 태그는 직접 단 태그가 된다.
func (s *Service) SetLabels(ctx context.Context, mediaID string, in LabelsInput) error {
	in.Caption = strings.TrimSpace(in.Caption)
	if utf8.RuneCountInString(in.Caption) > MaxCaptionLen {
		return invalid("caption", fmt.Sprintf("캡션은 %d자까지입니다", MaxCaptionLen))
	}
	in.People = dedupe(in.People)
	in.Tags = dedupe(in.Tags)
	if len(in.People) > MaxLabels || len(in.Tags) > MaxLabels {
		return invalid("tags", fmt.Sprintf("모델과 태그는 각각 %d개까지 붙일 수 있습니다", MaxLabels))
	}

	tx, err := s.conn.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	q := s.q.WithTx(tx)

	n, err := q.SetMediaCaption(ctx, dbq.SetMediaCaptionParams{ID: mediaID, Caption: in.Caption})
	if err != nil {
		return err
	}
	if n == 0 {
		return ErrMediaAbsent
	}

	if err := q.ClearMediaPeople(ctx, mediaID); err != nil {
		return err
	}
	for i, pid := range in.People {
		if _, err := q.GetPerson(ctx, pid); errors.Is(err, sql.ErrNoRows) {
			return invalid("people", "없는 모델입니다: "+pid)
		} else if err != nil {
			return err
		}
		if err := q.AddMediaPerson(ctx, dbq.AddMediaPersonParams{MediaID: mediaID, PersonID: pid, Position: int64(i)}); err != nil {
			return err
		}
	}

	rows, err := q.ListMediaTagRows(ctx, mediaID)
	if err != nil {
		return err
	}
	current := map[string]string{} // tag id → source
	for _, r := range rows {
		current[r.TagID] = r.Source
	}
	now := s.stamp()
	for _, tid := range in.Tags {
		if _, err := q.GetTag(ctx, tid); errors.Is(err, sql.ErrNoRows) {
			return invalid("tags", "없는 태그입니다: "+tid)
		} else if err != nil {
			return err
		}
		switch current[tid] {
		case SourceManual, SourceAuto:
			// 그대로 둔다
		default: // 새 태그이거나, 지웠던 자동 태그를 다시 단 경우
			if err := q.SetMediaTagManual(ctx, dbq.SetMediaTagManualParams{MediaID: mediaID, TagID: tid, CreatedAt: now}); err != nil {
				return err
			}
		}
	}
	for tid, src := range current {
		if slices.Contains(in.Tags, tid) {
			continue
		}
		switch src {
		case SourceManual:
			err = q.DeleteMediaTag(ctx, dbq.DeleteMediaTagParams{MediaID: mediaID, TagID: tid})
		case SourceAuto:
			err = q.RejectMediaTag(ctx, dbq.RejectMediaTagParams{MediaID: mediaID, TagID: tid})
		}
		if err != nil {
			return err
		}
	}
	return tx.Commit()
}

func dedupe(ids []string) []string {
	out := make([]string, 0, len(ids))
	for _, id := range ids {
		id = strings.TrimSpace(id)
		if id != "" && !slices.Contains(out, id) {
			out = append(out, id)
		}
	}
	return out
}

func uniqueErr(err error) error {
	if err != nil && strings.Contains(err.Error(), "UNIQUE constraint failed") {
		return ErrDuplicate
	}
	return err
}

// CopyLabels 는 편집본이 원본의 캡션·모델·직접 단 태그를 이어받게 한다 (자동 태그는 편집본에서 다시 분석한다).
func (s *Service) CopyLabels(ctx context.Context, fromID, toID string) error {
	labels, err := s.LabelsFor(ctx, []string{fromID})
	if err != nil {
		return err
	}
	caps, err := s.q.ListCaptions(ctx, []string{fromID})
	if err != nil {
		return err
	}
	in := LabelsInput{}
	if len(caps) > 0 {
		in.Caption = caps[0].Caption
	}
	l := labels[fromID]
	for _, p := range l.People {
		in.People = append(in.People, p.ID)
	}
	for _, t := range l.Tags {
		if t.Source == SourceManual {
			in.Tags = append(in.Tags, t.ID)
		}
	}
	return s.SetLabels(ctx, toID, in)
}
