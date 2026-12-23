package media

// 같은 이름의 파일을 다시 올릴 때: 이미 있는 파일과 같은 사진인지 가리고, 새 파일로 대치한다.
//
// 카메라 파일 이름(DSC01234.JPG)은 번호가 한 바퀴 돌면 다시 나오므로 이름만으로는 같은 사진이라고 믿지 않는다.

import (
	"bytes"
	"context"
	"database/sql"
	"errors"
	"fmt"
	"io"

	"golang.org/x/text/unicode/norm"

	"github.com/Kadrick/home/backend/internal/db/dbq"
	"github.com/Kadrick/home/backend/internal/exifmeta"
)

// Sameness 는 이름이 같은 두 파일이 얼마나 같은지다.
type Sameness string

const (
	SameFile  Sameness = "same"      // 내용이 같은 파일
	SameShot  Sameness = "sameShot"  // 같은 기기로 같은 시각에 찍은 사진 (다시 내보낸 파일 등)
	Unsure    Sameness = "unknown"   // 촬영 정보가 없어 알 수 없음
	Different Sameness = "different" // 촬영 시각이나 기기가 다른, 이름만 같은 사진
)

// sameRank 는 확실히 같은 쪽이 작다.
var sameRank = map[Sameness]int{SameFile: 0, SameShot: 1, Unsure: 2, Different: 3}

// CompareHead 는 Compare 에 넘길 파일 앞부분의 최대 크기다. EXIF(최대 64KB)가 다 들어간다.
const CompareHead = 128 << 10

// nameForms 는 name 을 저장할 때와 같이 다듬고, 한글을 합쳐 쓴 것(NFC)과 풀어 쓴 것(NFD)을 함께 돌려준다.
// macOS 는 파일 이름을 풀어 써서, 그대로 비교하면 눈에는 같은 이름이 다르게 된다.
func nameForms(name string) []string {
	name = cleanName(name)
	return []string{name, norm.NFC.String(name), norm.NFD.String(name)}
}

func (s *Service) byNames(ctx context.Context, names []string) ([]Media, error) {
	if len(names) == 0 {
		return nil, nil
	}
	rows, err := s.q.ListMediaByNames(ctx, names)
	if err != nil {
		return nil, err
	}
	out := make([]Media, 0, len(rows))
	for _, row := range rows {
		m, err := fromRow(row)
		if err != nil {
			return nil, err
		}
		out = append(out, m)
	}
	return out, nil
}

// TakenNames 는 names 중 이미 보관함에 같은 이름의 파일이 있는 것을 받은 그대로, 받은 순서로 돌려준다.
func (s *Service) TakenNames(ctx context.Context, names []string) ([]string, error) {
	forms := make([]string, 0, len(names)*3)
	for _, n := range names {
		forms = append(forms, nameForms(n)...)
	}
	found, err := s.byNames(ctx, forms)
	if err != nil {
		return nil, err
	}
	have := map[string]bool{}
	for _, m := range found {
		have[norm.NFC.String(m.Name)] = true
	}
	taken := []string{}
	for _, n := range names {
		if have[norm.NFC.String(cleanName(n))] {
			taken = append(taken, n)
		}
	}
	return taken, nil
}

// Match 는 올리려는 파일과 이름이 같은, 보관함에 있는 파일이다.
type Match struct {
	// Media 는 이름이 같은 파일 중 올리려는 파일과 가장 비슷한 것이다.
	Media Media
	Kind  Sameness
	Count int // 이름이 같은 파일 수
}

// Compare 는 아직 올리지 않은 파일(이름, 크기, 앞부분)을 이름이 같은 파일들과 비교한다.
// 이름이 같은 파일이 없으면 ErrNotFound.
func (s *Service) Compare(ctx context.Context, name string, size int64, head []byte) (Match, error) {
	found, err := s.byNames(ctx, nameForms(name))
	if err != nil {
		return Match{}, err
	}
	if len(found) == 0 {
		return Match{}, ErrNotFound
	}
	// 뒤가 잘린 파일이라 오류가 날 수 있다. 읽은 만큼만 쓴다.
	meta, _ := exifmeta.Extract(bytes.NewReader(head), int64(len(head)))
	device := exifmeta.DeviceKey(meta.Make, meta.Model)

	best := Match{Count: len(found)}
	for _, m := range found {
		kind := sameShot(m, meta.TakenAt, device)
		if m.Size == size {
			same, err := s.startsWith(ctx, m, head)
			if err != nil {
				// 원본을 못 읽어도 촬영 정보만으로 답할 수 있다.
				s.log.Warn("compare upload", "id", m.ID, "err", err)
			} else if same {
				kind = SameFile
			}
		}
		if best.Kind == "" || sameRank[kind] < sameRank[best.Kind] {
			best.Media, best.Kind = m, kind
		}
	}
	return best, nil
}

func (s *Service) startsWith(ctx context.Context, m Media, head []byte) (bool, error) {
	f, err := s.Open(ctx, m)
	if err != nil {
		return false, err
	}
	defer f.Close()
	got := make([]byte, len(head))
	if _, err := io.ReadFull(f, got); err != nil {
		return false, err
	}
	return bytes.Equal(got, head), nil
}

// CompareSaved 는 이미 저장한 두 파일을 비교한다. 앞부분만 보는 Compare 와 달리 내용 전체의 해시를 쓴다.
func CompareSaved(old, m Media) Sameness {
	if old.SHA256 == m.SHA256 {
		return SameFile
	}
	taken, device := "", ""
	if m.TakenAt != nil {
		taken = *m.TakenAt
	}
	if m.Camera != nil {
		device = m.Camera.DeviceID
	}
	return sameShot(old, taken, device)
}

func sameShot(old Media, takenAt, device string) Sameness {
	if old.Camera != nil && device != "" && old.Camera.DeviceID != device {
		return Different
	}
	if old.TakenAt == nil || takenAt == "" {
		return Unsure
	}
	// 시간대('+09:00')는 다시 내보낼 때 빠지기도 해서 시각만 본다.
	if localTime(*old.TakenAt) != localTime(takenAt) {
		return Different
	}
	return SameShot
}

func localTime(takenAt string) string { return takenAt[:min(len(takenAt), len("2006-01-02T15:04:05"))] }

// Carry 는 대치할 때 옛 파일에서 새 파일로 옮길 것이다. 공개 여부는 gallery 가 옮긴다.
type Carry struct {
	Labels bool // 캡션, 모델, 태그
	Edits  bool // 이 사진으로 만든 편집본의 연결 (편집본을 대치하면 그 원본과의 연결도)
	// Answers 는 편집본의 보정값을 새 파일로도 배울지다. 색이 달라진 파일에 옛 보정값을 붙여 배우면
	// 틀린 것을 배우므로, 그때는 끈다. Edits 가 꺼져 있으면 쓰지 않는다.
	Answers bool
}

// Replace 는 old 에 붙은 것을 이미 저장한 m 으로 옮기고 old 를 지운다.
// 실패하면 old 는 그대로 남는다 (m 을 지우는 것은 부른 쪽이 한다).
func (s *Service) Replace(ctx context.Context, old, m Media, carry Carry) (Media, error) {
	tx, err := s.conn.BeginTx(ctx, nil)
	if err != nil {
		return Media{}, err
	}
	defer tx.Rollback()
	q := s.q.WithTx(tx)

	var steps []error
	if carry.Labels {
		steps = append(steps,
			q.MoveMediaCaption(ctx, dbq.MoveMediaCaptionParams{OldID: old.ID, NewID: m.ID}),
			q.MoveMediaPeople(ctx, dbq.MoveMediaPeopleParams{OldID: old.ID, NewID: m.ID}),
			q.MoveMediaTags(ctx, dbq.MoveMediaTagsParams{OldID: old.ID, NewID: m.ID}))
	}
	oldID := sql.NullString{String: old.ID, Valid: true}
	if !carry.Answers {
		// old 와 똑같은 사진이 또 있으면(두 번 올린 사진) 편집본과 보정값은 그쪽이 맞는 원본이다 (Delete 와 같다).
		twin, err := q.TwinMedia(ctx, old.ID)
		if err != nil && !errors.Is(err, sql.ErrNoRows) {
			return Media{}, fmt.Errorf("find same photo: %w", err)
		}
		if err == nil {
			steps = append(steps, q.MoveEdits(ctx, dbq.MoveEditsParams{FromID: oldID, ToID: sql.NullString{String: twin, Valid: true}}))
		}
	}
	if carry.Edits {
		steps = append(steps, q.MoveMediaSource(ctx, dbq.MoveMediaSourceParams{OldID: old.ID, NewID: m.ID}))
		if !carry.Answers {
			steps = append(steps, q.ForgetEditRecipes(ctx, oldID))
		}
		steps = append(steps, q.MoveEdits(ctx, dbq.MoveEditsParams{
			FromID: oldID, ToID: sql.NullString{String: m.ID, Valid: true},
		}))
	}
	if err := errors.Join(steps...); err != nil {
		return Media{}, fmt.Errorf("move to replacement: %w", err)
	}
	n, err := q.DeleteMedia(ctx, old.ID)
	if err != nil {
		return Media{}, err
	}
	if n == 0 {
		return Media{}, ErrNotFound
	}
	if err := tx.Commit(); err != nil {
		return Media{}, err
	}
	s.removeFile(context.WithoutCancel(ctx), old, true)
	return s.Get(ctx, m.ID)
}
