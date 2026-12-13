package httpapi

import (
	"net/http"
	"strconv"
	"time"

	"github.com/Kadrick/home/backend/internal/media"
)

const (
	defaultDateLimit    = 100
	maxDateLimit        = 1000
	defaultOnThisDayMax = 50
)

type devicesResponse struct {
	Items []media.Device `json:"items"`
}

// GET /api/media/devices?type=
// 촬영 기기별 묶음. 최근에 쓴 기기부터.
func (s *server) listDevices(w http.ResponseWriter, r *http.Request) {
	typ := r.URL.Query().Get("type")
	if !validTypeParam(w, typ) {
		return
	}
	items, err := s.media.Devices(r.Context(), typ)
	if err != nil {
		s.internalError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, devicesResponse{Items: items})
}

type datesResponse struct {
	Items      []media.Period `json:"items"`
	NextCursor *string        `json:"nextCursor"`
}

// GET /api/media/dates?group=day|month|year&type=&device=&limit=&cursor=
// 날짜별 묶음. 최근 날짜부터.
func (s *server) listDates(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	opt := media.PeriodOptions{Group: q.Get("group"), Type: q.Get("type"), Device: q.Get("device"), Cursor: q.Get("cursor")}
	if opt.Group == "" {
		opt.Group = "day"
	}
	if !media.ValidGroup(opt.Group) {
		writeError(w, http.StatusBadRequest, "invalid_group", "group 은 day, month, year 중 하나여야 합니다")
		return
	}
	if !validTypeParam(w, opt.Type) || !validDeviceParam(w, opt.Device) {
		return
	}
	if opt.Cursor != "" && !media.ValidDate(opt.Cursor) {
		writeError(w, http.StatusBadRequest, "invalid_cursor", "cursor 는 이전 응답의 nextCursor 여야 합니다")
		return
	}
	limit, ok := limitParam(w, q.Get("limit"), defaultDateLimit, maxDateLimit)
	if !ok {
		return
	}
	opt.Limit = limit

	items, next, err := s.media.Periods(r.Context(), opt)
	if err != nil {
		s.internalError(w, r, err)
		return
	}
	resp := datesResponse{Items: items}
	if next != "" {
		resp.NextCursor = &next
	}
	writeJSON(w, http.StatusOK, resp)
}

type onThisDayResponse struct {
	Date  string            `json:"date"`
	Years []media.YearGroup `json:"years"`
}

// GET /api/media/on-this-day?date=YYYY-MM-DD&type=&limit=
// "N년 전 오늘": 지난 해들의 같은 날에 찍은 미디어. date 를 빼면 서버 기준 오늘.
func (s *server) onThisDay(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	day := s.media.Today()
	if v := q.Get("date"); v != "" {
		d, err := time.Parse(time.DateOnly, v)
		if err != nil {
			writeError(w, http.StatusBadRequest, "invalid_date", "date 는 YYYY-MM-DD 여야 합니다")
			return
		}
		day = d
	}
	typ := q.Get("type")
	if !validTypeParam(w, typ) {
		return
	}
	limit, ok := limitParam(w, q.Get("limit"), defaultOnThisDayMax, maxListLimit)
	if !ok {
		return
	}
	years, err := s.media.OnThisDay(r.Context(), day, typ, limit)
	if err != nil {
		s.internalError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, onThisDayResponse{Date: day.Format(time.DateOnly), Years: years})
}

func validTypeParam(w http.ResponseWriter, typ string) bool {
	if typ != "" && !media.ValidKind(typ) {
		writeError(w, http.StatusBadRequest, "invalid_type", "type 은 video, image, audio, other 중 하나여야 합니다")
		return false
	}
	return true
}

func validDeviceParam(w http.ResponseWriter, device string) bool {
	if device != "" && !media.ValidDevice(device) {
		writeError(w, http.StatusBadRequest, "invalid_device", "device 는 /api/media/devices 의 id 여야 합니다")
		return false
	}
	return true
}

func limitParam(w http.ResponseWriter, v string, def, maxN int) (int, bool) {
	if v == "" {
		return def, true
	}
	n, err := strconv.Atoi(v)
	if err != nil || n < 1 {
		writeError(w, http.StatusBadRequest, "invalid_limit", "limit 은 1 이상의 숫자여야 합니다")
		return 0, false
	}
	return min(n, maxN), true
}
