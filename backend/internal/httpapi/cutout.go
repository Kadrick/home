package httpapi

import (
	"context"
	"errors"
	"net/http"
	"time"

	"github.com/Kadrick/home/backend/internal/gallery"
	"github.com/Kadrick/home/backend/internal/imageedit"
	"github.com/Kadrick/home/backend/internal/media"
)

// GET /api/media/{id}/subject.png
// 사진에서 인물이 흰색인 흑백 PNG(EXIF 방향을 바로 세운 사진 전체)를 만든다.
// 웹은 이것을 배경 정리(imageedit.Background)의 마스크로 쓴다. 한 장에 GPU 로는 금방, CPU 로는 몇 초에서 몇십 초 걸린다.
func (s *server) subjectMask(w http.ResponseWriter, r *http.Request) {
	m, ok := s.lookup(w, r)
	if !ok {
		return
	}
	if m.Type != media.KindImage || !imageedit.Supported(m.MimeType) {
		s.editError(w, r, imageedit.ErrUnsupported)
		return
	}
	if s.cutout == nil {
		writeError(w, http.StatusConflict, "cutout_off",
			"인물 찾기가 설치되지 않았습니다. 서버 PC 의 관리자 터미널에서 home cutout install 을 실행하세요")
		return
	}
	// 원본 대신 크게 보기용 사본을 쓴다: 작고, 방향이 바로 서 있고, 위치 정보가 없다.
	path, err := s.gallery.Preview(r.Context(), m, gallery.SizeDisplay)
	if err != nil {
		s.internalError(w, r, err)
		return
	}
	start := time.Now()
	res, err := s.cutout.Mask(r.Context(), path)
	switch {
	case r.Context().Err() != nil:
		return // 클라이언트가 떠났다
	case errors.Is(err, context.DeadlineExceeded):
		writeError(w, http.StatusGatewayTimeout, "cutout_timeout", "인물을 찾는 데 너무 오래 걸려 멈췄습니다")
		return
	case err != nil:
		s.log.Error("find subject", "id", m.ID, "err", err)
		writeError(w, http.StatusBadGateway, "cutout_failed", "인물을 찾지 못했습니다. 서버 로그에서 이유를 볼 수 있습니다")
		return
	}
	s.log.Info("subject found", "id", m.ID, "model", res.Model, "device", res.Runtime.Device, "dur", time.Since(start).Round(time.Millisecond))
	// 원본은 바뀌지 않으므로 편집 화면을 다시 열어도 새로 계산하지 않게 잠시 둔다.
	w.Header().Set("Content-Type", "image/png")
	w.Header().Set("Cache-Control", "private, max-age=86400")
	w.Write(res.PNG) //nolint:errcheck
}
