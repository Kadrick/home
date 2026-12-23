package media

// 사진 정리: 사진 파일의 EXIF 에서 기기·촬영 시각 등을 읽어 저장하고,
// 촬영 순 정렬, 기기별·날짜별 묶음, "N년 전 오늘" 조회를 제공한다.

import (
	"context"
	"database/sql"
	"encoding/base64"
	"errors"
	"fmt"
	"image"
	_ "image/gif"  // 크기 읽기
	_ "image/jpeg" // 크기 읽기
	_ "image/png"  // 크기 읽기
	"io"
	"regexp"
	"strings"
	"time"

	"github.com/Kadrick/home/backend/internal/db/dbq"
	"github.com/Kadrick/home/backend/internal/exifmeta"
	_ "golang.org/x/image/webp" // 크기 읽기
)

// metaVersion 은 메타데이터 추출기 버전이다. 추출 규칙을 바꾸면 올려서,
// 서버 시작 때 예전 버전으로 읽은 미디어를 다시 읽게 한다.
// 2: 가로·세로를 EXIF 대신 파일 머리(실제 픽셀)에서 읽는다 (편집본·PNG 도 크기가 맞게).
const metaVersion = 2

// sortLayout 은 sort_at 형식이다. 길이가 고정이라 문자열 순서가 시간 순서와 같다.
const sortLayout = "2006-01-02T15:04:05.000"

// DeviceUnknown 은 촬영 기기를 모르는 미디어 묶음의 키다.
const DeviceUnknown = "unknown"

// PhotoInfo 는 사진에서 읽은 정보다. Media JSON 에 그대로 펼쳐진다.
type PhotoInfo struct {
	// TakenAt 은 촬영 시각. 카메라가 시간대를 기록했으면 "2024-05-01T13:45:10+09:00",
	// 아니면 시간대 없이 "2024-05-01T13:45:10"(촬영지 현지 시각)이다.
	TakenAt     *string       `json:"takenAt"`
	Camera      *Camera       `json:"camera"`
	Width       *int          `json:"width"`
	Height      *int          `json:"height"`
	Orientation *int          `json:"orientation"` // EXIF Orientation 1~8 (6, 8 이면 세로 사진)
	Exif        *ExifSettings `json:"exif"`
	Location    *exifmeta.GPS `json:"location"`
}

// Camera 는 촬영 기기다.
type Camera struct {
	DeviceID string `json:"deviceId"` // 목록 필터 device= 에 쓰는 값 (예: "sony-ilce-7m4")
	Label    string `json:"label"`    // 화면 표시용 (예: "Sony ILCE-7M4")
	Make     string `json:"make"`     // EXIF 원문
	Model    string `json:"model"`    // EXIF 원문
}

// ExifSettings 는 촬영 설정이다. 없는 값은 JSON 에서 빠진다.
type ExifSettings struct {
	Lens         string  `json:"lens,omitempty"`
	ISO          int     `json:"iso,omitempty"`
	ExposureTime string  `json:"exposureTime,omitempty"` // "1/250"
	FNumber      float64 `json:"fNumber,omitempty"`
	FocalLength  float64 `json:"focalLength,omitempty"` // mm
}

func photoInfoFromRow(row dbq.Media) PhotoInfo {
	var p PhotoInfo
	if row.TakenAt.Valid {
		t := row.TakenAt.String + row.TakenOffset.String
		p.TakenAt = &t
	}
	if row.DeviceKey.Valid {
		p.Camera = &Camera{
			DeviceID: row.DeviceKey.String,
			Label:    exifmeta.DeviceLabel(row.CameraMake.String, row.CameraModel.String),
			Make:     row.CameraMake.String,
			Model:    row.CameraModel.String,
		}
	}
	p.Width = intPtr(row.Width)
	p.Height = intPtr(row.Height)
	p.Orientation = intPtr(row.Orientation)
	ex := ExifSettings{
		Lens:         row.LensModel.String,
		ISO:          int(row.Iso.Int64),
		ExposureTime: row.ExposureTime.String,
		FNumber:      row.FNumber.Float64,
		FocalLength:  row.FocalLength.Float64,
	}
	if ex != (ExifSettings{}) {
		p.Exif = &ex
	}
	if row.GpsLat.Valid && row.GpsLon.Valid {
		p.Location = &exifmeta.GPS{Lat: row.GpsLat.Float64, Lon: row.GpsLon.Float64}
	}
	return p
}

func intPtr(v sql.NullInt64) *int {
	if !v.Valid {
		return nil
	}
	n := int(v.Int64)
	return &n
}

func nullStr(s string) sql.NullString { return sql.NullString{String: s, Valid: s != ""} }

func nullInt(n int) sql.NullInt64 { return sql.NullInt64{Int64: int64(n), Valid: n != 0} }

func nullFloat(f float64) sql.NullFloat64 { return sql.NullFloat64{Float64: f, Valid: f != 0} }

// applyMetadata 는 m 의 원본 파일에서 사진 정보를 읽어 DB 와 m 에 반영한다.
// 사진이 아니거나 EXIF 가 없어도 정렬 기준(sort_at)은 업로드 시각으로 채운다.
func (s *Service) applyMetadata(ctx context.Context, m *Media) error {
	var meta exifmeta.Meta
	var readErr error
	if m.Type == KindImage {
		meta, readErr = s.readMeta(ctx, *m)
		if errors.Is(readErr, exifmeta.ErrNoMetadata) {
			readErr = nil
		}
	}

	sortAt := m.CreatedAt.In(s.loc).Format(sortLayout)
	if meta.TakenAt != "" {
		sortAt = meta.TakenAt + ".000"
	}
	deviceKey := exifmeta.DeviceKey(meta.Make, meta.Model)
	p := dbq.UpdateMediaMetadataParams{
		ID:           m.ID,
		TakenAt:      nullStr(meta.TakenAt),
		TakenOffset:  nullStr(meta.TakenOffset),
		CameraMake:   nullStr(meta.Make),
		CameraModel:  nullStr(meta.Model),
		DeviceKey:    nullStr(deviceKey),
		LensModel:    nullStr(meta.LensModel),
		Width:        nullInt(meta.Width),
		Height:       nullInt(meta.Height),
		Orientation:  nullInt(meta.Orientation),
		Iso:          nullInt(meta.ISO),
		ExposureTime: nullStr(meta.ExposureTime),
		FNumber:      nullFloat(meta.FNumber),
		FocalLength:  nullFloat(meta.FocalLength),
		SortAt:       sortAt,
		MetaVersion:  metaVersion,
	}
	if meta.GPS != nil {
		p.GpsLat = sql.NullFloat64{Float64: meta.GPS.Lat, Valid: true}
		p.GpsLon = sql.NullFloat64{Float64: meta.GPS.Lon, Valid: true}
	}
	if err := s.q.UpdateMediaMetadata(ctx, p); err != nil {
		return fmt.Errorf("update metadata: %w", err)
	}

	// m 도 DB 와 같은 모양으로 맞춘다.
	row := dbq.Media{
		TakenAt: p.TakenAt, TakenOffset: p.TakenOffset, CameraMake: p.CameraMake, CameraModel: p.CameraModel,
		DeviceKey: p.DeviceKey, LensModel: p.LensModel, Width: p.Width, Height: p.Height,
		Orientation: p.Orientation, Iso: p.Iso, ExposureTime: p.ExposureTime, FNumber: p.FNumber,
		FocalLength: p.FocalLength, GpsLat: p.GpsLat, GpsLon: p.GpsLon,
	}
	m.PhotoInfo = photoInfoFromRow(row)
	m.SortAt = sortAt
	return readErr
}

func (s *Service) readMeta(ctx context.Context, m Media) (exifmeta.Meta, error) {
	f, err := s.Open(ctx, m)
	if err != nil {
		return exifmeta.Meta{}, err
	}
	defer f.Close()
	meta, err := exifmeta.Extract(f, f.Size())
	// EXIF 의 크기 값은 편집하면서 그대로 옮겨져 틀릴 수 있다. 브라우저가 그릴 수 있는 형식은
	// 파일 머리에서 실제 픽셀 크기를 읽는다 (방향을 바로잡기 전 크기, EXIF 와 같은 기준).
	if w, h, ok := pixelSize(f); ok {
		meta.Width, meta.Height = w, h
	}
	return meta, err
}

// pixelSize 는 JPEG·PNG·GIF·WebP 의 실제 가로·세로를 읽는다.
func pixelSize(f io.ReadSeeker) (int, int, bool) {
	if _, err := f.Seek(0, io.SeekStart); err != nil {
		return 0, 0, false
	}
	cfg, _, err := image.DecodeConfig(f)
	if err != nil || cfg.Width <= 0 || cfg.Height <= 0 {
		return 0, 0, false
	}
	return cfg.Width, cfg.Height, true
}

// BackfillMetadata 는 아직 사진 정보를 읽지 않은(또는 예전 버전으로 읽은) 미디어를 모두 처리한다.
// 이어서 촬영 시각이 없는 편집본에 원본의 촬영 시각을 채운다.
// 서버 시작 때 백그라운드로 돌린다. 사진 정보를 읽은 개수를 돌려준다.
func (s *Service) BackfillMetadata(ctx context.Context) (int, error) {
	done := 0
	after := ""
	for {
		rows, err := s.q.ListMediaNeedingMetadata(ctx, dbq.ListMediaNeedingMetadataParams{
			Version: metaVersion, After: after, Limit: 100,
		})
		if err != nil {
			return done, err
		}
		if len(rows) == 0 {
			return done, s.inheritTakenAt(ctx, "")
		}
		for _, row := range rows {
			after = row.ID
			m, err := fromRow(row)
			if err != nil {
				s.log.Warn("backfill metadata", "id", row.ID, "err", err)
				continue
			}
			if err := s.applyMetadata(ctx, &m); err != nil {
				if ctx.Err() != nil {
					return done, ctx.Err()
				}
				s.log.Warn("backfill metadata", "id", row.ID, "err", err)
			}
			done++
		}
	}
}

// inheritTakenAt 은 촬영 시각이 없는 편집본에 원본의 촬영 시각을 옮긴다. PNG·WebP 로 저장한
// 편집본은 EXIF 가 빠져서 파일만으로는 언제 찍었는지 알 수 없다. id 가 비어 있으면 모든 편집본.
func (s *Service) inheritTakenAt(ctx context.Context, id string) error {
	for {
		// 편집본을 다시 편집한 것은 앞 편집본이 채워진 다음 바퀴에 채워진다.
		n, err := s.q.InheritTakenAt(ctx, nullStr(id))
		if err != nil {
			return fmt.Errorf("inherit capture time: %w", err)
		}
		if n == 0 {
			return nil
		}
	}
}

// deviceParam 은 ListOptions.Device 를 쿼리 인자로 바꾼다: nil=전체, ""=모르는 기기.
func deviceParam(device string) any {
	switch device {
	case "":
		return nil
	case DeviceUnknown:
		return ""
	}
	return device
}

var deviceIDRe = regexp.MustCompile(`^[a-z0-9]+(-[a-z0-9]+)*$`)

// ValidDevice 는 device 가 목록 필터에 쓸 수 있는 모양인지 알려준다.
func ValidDevice(device string) bool {
	return device == DeviceUnknown || (len(device) <= 100 && deviceIDRe.MatchString(device))
}

var dateRe = regexp.MustCompile(`^\d{4}(-(0[1-9]|1[0-2])(-(0[1-9]|[12]\d|3[01]))?)?$`)

// ValidDate 는 d 가 'YYYY', 'YYYY-MM', 'YYYY-MM-DD' 중 하나인지 알려준다.
func ValidDate(d string) bool { return dateRe.MatchString(d) }

func encodeCursor(sortAt, id string) string {
	return base64.RawURLEncoding.EncodeToString([]byte(sortAt + "|" + id))
}

func decodeCursor(c string) (sortAt, id string, ok bool) {
	b, err := base64.RawURLEncoding.DecodeString(c)
	if err != nil {
		return "", "", false
	}
	sortAt, id, ok = strings.Cut(string(b), "|")
	return sortAt, id, ok && sortAt != "" && id != ""
}

// Device 는 기기별 묶음 하나다.
type Device struct {
	ID      string `json:"id"`    // 목록 필터 device= 값. 기기를 모르면 "unknown"
	Label   string `json:"label"` // 화면 표시용. 기기를 모르면 빈 문자열
	Make    string `json:"make"`
	Model   string `json:"model"`
	Count   int64  `json:"count"`
	FirstAt string `json:"firstAt"` // 가장 오래된 촬영(업로드) 시각 'YYYY-MM-DDTHH:MM:SS'
	LastAt  string `json:"lastAt"`  // 가장 최근
	CoverID string `json:"coverId"` // 대표 미디어 (가장 최근 사진)
}

// Devices 는 촬영 기기별 묶음을 최근에 쓴 기기부터 돌려준다. typ 이 비어 있지 않으면 그 종류만 센다.
func (s *Service) Devices(ctx context.Context, typ string) ([]Device, error) {
	t := nullStr(typ)
	rows, err := s.q.ListDevices(ctx, t)
	if err != nil {
		return nil, err
	}
	out := make([]Device, 0, len(rows))
	for _, r := range rows {
		d := Device{
			ID:      DeviceUnknown,
			Make:    anyString(r.CameraMake),
			Model:   anyString(r.CameraModel),
			Count:   r.Count,
			FirstAt: trimMillis(r.FirstAt),
			LastAt:  trimMillis(r.LastAt),
		}
		if r.DeviceKey.Valid {
			d.ID = r.DeviceKey.String
			d.Label = exifmeta.DeviceLabel(d.Make, d.Model)
		}
		d.CoverID, err = s.q.CoverMedia(ctx, dbq.CoverMediaParams{Type: t, Device: deviceParam(d.ID)})
		if err != nil {
			return nil, err
		}
		out = append(out, d)
	}
	return out, nil
}

func anyString(v any) string {
	switch v := v.(type) {
	case string:
		return v
	case []byte:
		return string(v)
	}
	return ""
}

func trimMillis(sortAt string) string {
	if len(sortAt) > 19 {
		return sortAt[:19]
	}
	return sortAt
}

// 날짜 묶음 단위.
var periodLen = map[string]int64{"year": 4, "month": 7, "day": 10}

// ValidGroup 은 g 가 날짜 묶음 단위(year, month, day)인지 알려준다.
func ValidGroup(g string) bool { _, ok := periodLen[g]; return ok }

// PeriodOptions 는 날짜별 묶음 조회 조건이다.
type PeriodOptions struct {
	Group  string // year, month, day
	Type   string
	Device string
	Cursor string // 이전 페이지의 nextCursor (마지막 묶음의 date)
	Limit  int
}

// Period 는 날짜별 묶음 하나다.
type Period struct {
	Date    string `json:"date"` // '2024', '2024-05', '2024-05-01'. 목록의 from=&to= 에 그대로 쓸 수 있다
	Count   int64  `json:"count"`
	CoverID string `json:"coverId"`
}

// Periods 는 최근 날짜부터 날짜별 묶음을 돌려준다.
func (s *Service) Periods(ctx context.Context, opt PeriodOptions) (items []Period, nextCursor string, err error) {
	n := periodLen[opt.Group]
	if n == 0 {
		return nil, "", fmt.Errorf("bad group %q", opt.Group)
	}
	t := nullStr(opt.Type)
	device := deviceParam(opt.Device)
	rows, err := s.q.ListPeriods(ctx, dbq.ListPeriodsParams{
		PrefixLen: n, Type: t, Device: device, Cursor: nullStr(opt.Cursor), Limit: int64(opt.Limit) + 1,
	})
	if err != nil {
		return nil, "", err
	}
	if len(rows) > opt.Limit {
		rows = rows[:opt.Limit]
		nextCursor = rows[len(rows)-1].Period
	}
	items = make([]Period, 0, len(rows))
	for _, r := range rows {
		cover, err := s.q.CoverMedia(ctx, dbq.CoverMediaParams{
			Type: t, Device: device,
			RangeFrom: nullStr(r.Period), RangeUntil: nullStr(r.Period + "~"),
		})
		if err != nil {
			return nil, "", err
		}
		items = append(items, Period{Date: r.Period, Count: r.Count, CoverID: cover})
	}
	return items, nextCursor, nil
}

// YearGroup 은 "N년 전 오늘" 의 한 해 묶음이다.
type YearGroup struct {
	Year     int     `json:"year"`
	YearsAgo int     `json:"yearsAgo"`
	Items    []Media `json:"items"`
}

// Today 는 오늘(서버 현지 날짜)이다.
func (s *Service) Today() time.Time { return s.now().In(s.loc) }

// OnThisDay 는 지난 해들의 같은 날(월-일)에 찍은 미디어를 최근 해부터 묶어 돌려준다.
// 올해 찍은 것은 넣지 않는다. limit 은 전체 개수 제한이다.
func (s *Service) OnThisDay(ctx context.Context, day time.Time, typ string, limit int) ([]YearGroup, error) {
	rows, err := s.q.ListOnThisDay(ctx, dbq.ListOnThisDayParams{
		MonthDay: day.Format("01-02"),
		Before:   day.Format("2006"),
		Type:     nullStr(typ),
		Limit:    int64(limit),
	})
	if err != nil {
		return nil, err
	}
	groups := []YearGroup{}
	for _, row := range rows {
		m, err := fromRow(row)
		if err != nil {
			return nil, err
		}
		var year int
		fmt.Sscanf(row.SortAt[:4], "%d", &year)
		if len(groups) == 0 || groups[len(groups)-1].Year != year {
			groups = append(groups, YearGroup{Year: year, YearsAgo: day.Year() - year})
		}
		g := &groups[len(groups)-1]
		g.Items = append(g.Items, m)
	}
	return groups, nil
}
