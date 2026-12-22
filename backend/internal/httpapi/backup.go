package httpapi

import (
	"net/http"

	"github.com/Kadrick/home/backend/internal/backup"
)

// backupStatus 는 GET /api/backup 이다: 매일 백업 설정과 마지막 결과.
func (s *server) backupStatus(w http.ResponseWriter, r *http.Request) {
	if s.backup == nil {
		writeJSON(w, http.StatusOK, backup.Status{Enabled: false})
		return
	}
	writeJSON(w, http.StatusOK, s.backup.Status())
}

// runBackup 은 POST /api/backup/run 이다: 지금 바로 백업한다 (끝나기를 기다리지 않는다).
func (s *server) runBackup(w http.ResponseWriter, r *http.Request) {
	if s.backup == nil {
		writeError(w, http.StatusConflict, "backup_off", "백업이 꺼져 있습니다 (BACKUP_URL, BACKUP_TOKEN 설정)")
		return
	}
	if !s.backup.Trigger() {
		writeError(w, http.StatusConflict, "backup_running", "백업이 이미 진행 중입니다")
		return
	}
	writeJSON(w, http.StatusAccepted, s.backup.Status())
}
