package main

import (
	"context"
	"log/slog"
	"os"
	"sync/atomic"
	"time"

	"github.com/Kadrick/home/backend/internal/config"
	"github.com/Kadrick/home/backend/internal/httpapi"
	"github.com/Kadrick/home/backend/internal/logfile"
	"github.com/Kadrick/home/backend/internal/settings"
)

// supervisor 는 serve 를 돌리면서 웹에서 "다시 시작"을 누르면 설정 파일을 새로 읽어 다시 돌린다.
//
// 프로세스를 끝내고 서비스 관리자에게 맡기지 않고 안에서 다시 시작한다. 서비스 관리자는 다시 켜는 데
// 오래 걸리고(systemd 등록값은 120초), 터미널에서 실행 중이면 아무도 다시 켜 주지 않기 때문이다.
//
// 새 설정으로 시작하지 못하면 마지막으로 잘 떴던 설정으로 파일을 되돌리고 다시 띄운다.
// 웹 화면으로만 서버를 관리할 때 설정 실수로 화면 자체를 잃지 않게 하려는 것이다.
type supervisor struct {
	configPath string
	env        *config.Environment
	log        *slog.Logger
	mode       string
	logs       *logfile.File // 화면에 쓰면 nil
	serve      func(context.Context, *slog.Logger, config.Config, runInfo) error
	// portChanged 는 관리용 포트가 바뀐 채로 뜬 뒤 부른다 (Windows 방화벽). nil 이면 할 일이 없다.
	portChanged func(port int) error
	update      *selfUpdate // nil 이면 스스로 업데이트하지 않는다
}

func (s *supervisor) run(ctx context.Context, cfg config.Config) error {
	var good []byte // 마지막으로 잘 떴던 설정 파일 내용
	var last *httpapi.RestartResult
	lastPort := cfg.Port

	for {
		content, err := os.ReadFile(s.configPath)
		if err != nil {
			return err
		}
		mgr, err := settings.New(s.configPath, s.env)
		if err != nil {
			return err
		}
		if s.logs != nil {
			s.logs.SetKeepDays(cfg.LogKeepDays)
		}
		runCtx, stop := context.WithCancel(ctx)
		var requested, ready atomic.Bool
		port := cfg.Port
		err = s.serve(runCtx, s.log, cfg, runInfo{
			mode: s.mode, logs: s.logs, configPath: s.configPath, settings: mgr, lastRestart: last,
			restart: func() { requested.Store(true); stop() },
			update:  s.update.info(),
			ready: func() {
				ready.Store(true)
				if s.portChanged != nil && port != lastPort {
					go func() {
						if err := s.portChanged(port); err != nil {
							s.log.Warn("could not update the firewall rule for the new port", "port", port, "err", err)
						}
					}()
				}
				lastPort = port
				s.update.ready(ctx)
			},
		})
		stop()
		if ctx.Err() != nil {
			return err
		}
		if ready.Load() {
			good = content
		}

		rollback := false
		switch {
		case requested.Load():
			if err != nil {
				s.log.Warn("restart: some requests were cut off", "err", err)
			}
			if cfg, err = s.reload(); err != nil {
				s.log.Error("restart: new settings do not load", "err", err)
				rollback = true
			}
		case !ready.Load() && good != nil:
			s.log.Error("restart: server did not start with the new settings", "err", err)
			rollback = true
		default:
			return err
		}
		last = &httpapi.RestartResult{At: time.Now(), RolledBack: rollback}
		if !rollback {
			continue
		}

		s.log.Warn("restoring the last working settings", "config", s.configPath, "kept", s.configPath+".failed")
		if err := config.Restore(s.configPath, good); err != nil {
			return err
		}
		good = nil // 되돌린 설정으로도 못 뜨면 더 돌지 않고 끝낸다
		if cfg, err = s.reload(); err != nil {
			return err
		}
	}
}

// reload 는 바뀐 설정 파일을 환경 변수와 Config 로 새로 읽는다.
func (s *supervisor) reload() (config.Config, error) {
	notes, err := prepareServiceEnv(s.env, s.configPath)
	if err != nil {
		return config.Config{}, err
	}
	for _, n := range notes {
		s.log.Warn("command setting", "note", n)
	}
	return config.LoadFile(s.configPath)
}
