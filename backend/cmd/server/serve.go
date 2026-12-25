package main

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"time"

	"github.com/Kadrick/home/backend/internal/aidevice"
	"github.com/Kadrick/home/backend/internal/autoadjust"
	"github.com/Kadrick/home/backend/internal/autotag"
	"github.com/Kadrick/home/backend/internal/backup"
	"github.com/Kadrick/home/backend/internal/catalog"
	"github.com/Kadrick/home/backend/internal/config"
	"github.com/Kadrick/home/backend/internal/cutout"
	"github.com/Kadrick/home/backend/internal/db"
	"github.com/Kadrick/home/backend/internal/gallery"
	"github.com/Kadrick/home/backend/internal/httpapi"
	"github.com/Kadrick/home/backend/internal/logfile"
	"github.com/Kadrick/home/backend/internal/media"
	"github.com/Kadrick/home/backend/internal/settings"
	"github.com/Kadrick/home/backend/internal/storage"
	"github.com/Kadrick/home/backend/internal/update"
	"github.com/Kadrick/home/backend/internal/webui"
)

// runInfo 는 이번 실행에 대해 serve 밖(서비스, 개발용 실행)에서만 아는 것이다.
type runInfo struct {
	mode        string            // service | terminal | dev (웹 화면 표시용)
	logs        *logfile.File     // 서비스일 때 로그 파일. 아니면 nil
	settings    *settings.Manager // nil 이면 웹에서 설정을 못 바꾼다 (개발용)
	restart     func()            // nil 이면 웹에서 다시 시작할 수 없다 (개발용)
	lastRestart *httpapi.RestartResult
	ready       func() // 포트를 모두 연 뒤 한 번 부른다
	update      updateInfo
	configPath  string // 설정 파일. 비면 개발용 .env 실행이라 웹에서 프로그램을 설치할 수 없다
}

// serve 는 서버를 실행하고 ctx 가 끝나면 멈춘다.
func serve(ctx context.Context, log *slog.Logger, cfg config.Config, run runInfo) error {
	if cfg.Role == config.RoleBackup {
		return serveBackupReceiver(ctx, log, cfg)
	}
	if err := os.MkdirAll(cfg.DataDir, 0o755); err != nil {
		return fmt.Errorf("create data dir: %w", err)
	}

	dbPath := filepath.Join(cfg.DataDir, "media.db")
	conn, err := db.Open(ctx, dbPath)
	if err != nil {
		return err
	}
	defer conn.Close()

	// 뒤에서 도는 일(백업, 자동 태깅 등)이 멈춘 뒤에 DB 를 닫는다. 웹에서 다시 시작하면 같은 프로세스에서
	// 바로 새로 뜨므로, 앞 실행의 백업이 남아 있으면 잠금 때문에 새 백업이 "이미 실행 중"으로 끝난다.
	ctx, stopBackground := context.WithCancel(ctx)
	var bg background
	defer func() {
		stopBackground()
		if !bg.wait(backgroundStopTimeout) {
			log.Warn("background jobs did not stop in time")
		}
	}()

	// 원본 사진을 둘 곳: 기본은 MEDIA_DIR, STORAGE=s3|ftp 면 원격 저장소 (썸네일·DB 는 이 PC 에 남는다).
	stCfg, err := storage.ConfigFromEnv(os.Getenv)
	if err != nil {
		return err
	}
	store, err := stCfg.Build(cfg.MediaDir)
	if err != nil {
		return err
	}
	mediaSvc, err := media.NewServiceWith(conn, cfg.MediaDir, log, media.Options{Store: store, CacheBytes: stCfg.CacheBytes})
	if err != nil {
		return err
	}
	// 저장소 PC·NAS 가 꺼져 있어도 서버는 뜬다 (갤러리 썸네일은 이 PC 에 있다). 대신 바로 알린다.
	bg.start(func() {
		cctx, cancel := context.WithTimeout(ctx, 30*time.Second)
		defer cancel()
		if err := store.Check(cctx); err != nil {
			if ctx.Err() == nil {
				log.Error("photo storage is not reachable: uploads and originals will fail until it is", "storage", store.Describe(), "err", err)
			}
			return
		}
		log.Info("photo storage ready", "storage", store.Describe())
	})

	// 예전에 올린 사진(또는 추출기가 바뀐 뒤)의 촬영 정보를 백그라운드로 채운다.
	bg.start(func() {
		start := time.Now()
		n, err := mediaSvc.BackfillMetadata(ctx)
		if err != nil && !errors.Is(err, context.Canceled) {
			log.Warn("photo metadata backfill stopped", "done", n, "err", err)
			return
		}
		if n > 0 {
			log.Info("photo metadata backfilled", "count", n, "dur", time.Since(start).Round(time.Millisecond))
		}
	})

	gallerySvc, err := gallery.New(conn, mediaSvc, cfg.MediaDir, log)
	if err != nil {
		return err
	}
	catalogSvc := catalog.NewService(conn)
	// 업로드한 사진에 '풍경', '인물' 같은 기본 태그를 백그라운드로 붙인다 (AUTOTAG_*).
	// 결과는 태그 목록(media_tags)에 자동 태그로 들어간다.
	tagCfg, err := autotag.ConfigFromEnv(os.Getenv)
	if err != nil {
		return err
	}
	tagSvc := autotag.New(conn, mediaSvc, gallerySvc, autotag.Options{
		Analyzer:      tagCfg.Build(log, cfg.DataDir),
		MinConfidence: tagCfg.MinConfidence,
		Timeout:       tagCfg.Timeout,
		Sink:          autotag.NewCatalogSink(conn, catalogSvc),
		Logger:        log,
	})
	if tagSvc.Enabled() {
		log.Info("autotag enabled", "analyzer", tagSvc.AnalyzerName(), "min_confidence", tagCfg.MinConfidence)
		bg.start(func() {
			if err := tagSvc.Run(ctx); err != nil && !errors.Is(err, context.Canceled) {
				log.Error("autotag stopped", "err", err)
			}
		})
	}
	web := webui.Handler(webui.Dist())

	// 편집 화면의 자동 보정: 기본은 자동 레벨, AUTOADJUST=command 면 내 편집을 배우는 Python 학습기.
	adjCfg, err := autoadjust.ConfigFromEnv(os.Getenv)
	if err != nil {
		return err
	}
	autoAdj := autoadjust.New(adjCfg, mediaSvc, cfg.DataDir, log.With("component", "autoadjust"))
	defer autoAdj.Close()
	autoAdj.SetLabels(catalogSvc)   // 사진 태그(인물·야간·캐릭터 등)마다 다른 취향도 배운다
	autoAdj.SetPreviews(gallerySvc) // 밖에서 정한 정답을 가져올 때 같은 사진인지 썸네일로 확인한다
	if t := adjCfg.BuildTeacher(); t != nil {
		// 처음 정답(시드)을 Claude 에게 받는다. 보내는 것은 위치 정보를 지운 파생본뿐이다.
		autoAdj.SetTeacher(t, gallerySvc)
	}
	autoAdj.Start(ctx)

	// 편집 화면의 배경 정리: 사진에서 인물을 나눠 주는 프로그램 (CUTOUT_COMMAND, 비우면 끔).
	cutDevice, err := aidevice.ParseChoice("CUTOUT_DEVICE", os.Getenv("CUTOUT_DEVICE"))
	if err != nil {
		return err
	}
	cutter, err := cutout.New(os.Getenv("CUTOUT_COMMAND"), cutDevice, log.With("component", "cutout"))
	if err != nil {
		return err
	}
	defer cutter.Close()

	// 매일 백업 (BACKUP_URL 등): 다른 PC(ROLE=backup 으로 띄운 home)로 DB 사본과 새 원본을 보낸다.
	bkCfg, err := backup.ConfigFromEnv(os.Getenv)
	if err != nil {
		return err
	}
	var bkSched *backup.Scheduler
	if bkCfg.Enabled() {
		target, err := bkCfg.BuildTarget()
		if err != nil {
			return err
		}
		bkSched = backup.NewScheduler(&backup.Runner{
			DB: conn, DataDir: cfg.DataDir, Source: backup.MediaSource{Media: mediaSvc},
			Target: target, Keep: bkCfg.Keep, Log: log.With("component", "backup"),
		}, bkCfg.Hour, bkCfg.Minute)
		log.Info("backup enabled", "target", target.Describe(), "daily_at", bkCfg.Schedule(), "keep", bkCfg.Keep)
		bg.start(func() { bkSched.Run(ctx) })
	}

	// main 의 새 빌드 확인과 웹에서 누르는 업데이트
	updater := update.New(update.Options{
		Context: ctx, Current: update.CurrentBuild(version),
		Exe: run.update.exe, Boot: run.update.boot, Restart: run.update.restart,
		DB: conn, DBPath: dbPath, Logger: log.With("component", "update"),
	})
	bg.start(func() { updater.Run(ctx) })

	card := aidevice.Cached(aidevice.Detect, time.Minute)
	gpu := newGPUSetup(ctx, run, card, log.With("component", "gpu-setup"), bg.start)
	ai := httpapi.AIInfo{Card: card, TagDevice: tagCfg.Device, CutoutDevice: cutDevice, Setup: gpu}
	if c := newAIFiles(run.configPath, os.Getenv, func() bool { return gpu.Status().Running }, log.With("component", "ai-files")); c != nil {
		ai.Files = c
	}

	// 관리용 서버: 업로드·삭제·편집까지 되므로 집 내부망·Tailscale 에만 연다.
	servers := []*http.Server{{
		Addr: cfg.Addr(),
		Handler: httpapi.New(httpapi.Options{
			Media:          mediaSvc,
			Gallery:        gallerySvc,
			Autotag:        tagSvc,
			Catalog:        catalogSvc,
			MaxUploadBytes: cfg.MaxUploadBytes,
			Logger:         log,
			WebUI:          web,
			AutoAdjust:     autoAdj,
			Cutout:         cutter,
			Server: &httpapi.ServerInfo{
				Version: version, Mode: run.mode, StartedAt: time.Now(), Config: cfg,
				AutoAdjustMode: adjCfg.Mode, PublicHost: publicHost(os.Getenv("PUBLIC_URL")),
				Settings: run.settings, Restart: run.restart, LastRestart: run.lastRestart,
				Update: updater,
				Logs:   run.logs,
				AI:     ai,
			},
			Backup: backupAPI(bkSched),
		}),
		// 큰 영상 업로드·재생이 끊기지 않도록 본문 읽기/쓰기 시간 제한은 두지 않는다.
		ReadHeaderTimeout: 10 * time.Second,
		IdleTimeout:       2 * time.Minute,
	}}
	// 공개 갤러리 서버: 공개한 사진의 파생본만 보이는 읽기 전용 서버. 인터넷(Cloudflare Tunnel 등)에 연다.
	// 보내는 것이 작은 JPEG 뿐이라 시간 제한을 짧게 둬서 느린 연결이 서버를 붙잡지 못하게 한다.
	if addr := cfg.GalleryListenAddr(); addr != "" {
		servers = append(servers, &http.Server{
			Addr: addr,
			Handler: httpapi.NewPublic(httpapi.PublicOptions{
				Gallery: gallerySvc,
				Catalog: catalogSvc,
				Logger:  log.With("server", "gallery"),
				WebUI:   web,
			}),
			ReadHeaderTimeout: 5 * time.Second,
			ReadTimeout:       10 * time.Second,
			WriteTimeout:      2 * time.Minute,
			IdleTimeout:       time.Minute,
			MaxHeaderBytes:    32 << 10,
		})
	}

	// 포트를 모두 연 뒤에 시작한다. 하나라도 못 열면 여기서 끝나므로 반쯤 뜬 상태가 없다.
	listeners := make([]net.Listener, 0, len(servers))
	for _, srv := range servers {
		l, err := net.Listen("tcp", srv.Addr)
		if err != nil {
			for _, open := range listeners {
				open.Close()
			}
			return err
		}
		listeners = append(listeners, l)
	}
	if run.ready != nil {
		run.ready()
	}

	errc := make(chan error, len(servers))
	for i, srv := range servers {
		go func() {
			if i == 0 {
				log.Info("server started",
					"addr", srv.Addr, "media_dir", cfg.MediaDir, "data_dir", cfg.DataDir, "storage", store.Kind(),
					"max_upload_mb", cfg.MaxUploadBytes>>20, "auto_adjust", adjCfg.Mode)
			} else {
				log.Info("public gallery server started", "addr", srv.Addr)
			}
			errc <- srv.Serve(listeners[i])
		}()
	}

	select {
	case err := <-errc:
		shutdown(servers)
		return err
	case <-ctx.Done():
	}
	log.Info("shutting down")
	return shutdown(servers)
}

// publicHost 는 PUBLIC_URL 에서 호스트 이름만 뗀다. 비었거나 잘못된 주소면 빈 문자열이다.
func publicHost(raw string) string {
	u, err := url.Parse(raw)
	if err != nil {
		return ""
	}
	return u.Hostname()
}

// backupAPI 는 백업이 꺼져 있을 때 nil 인터페이스를 돌려준다 (nil *Scheduler 를 넣지 않게).
func backupAPI(s *backup.Scheduler) httpapi.BackupControl {
	if s == nil {
		return nil
	}
	return s
}

// serveBackupReceiver 는 ROLE=backup 일 때다: 미디어 서버 대신 백업 수신기만 띄운다.
// 받는 쪽에 필요한 값은 BACKUP_DIR(받아 둘 폴더)과 BACKUP_TOKEN 뿐이다.
func serveBackupReceiver(ctx context.Context, log *slog.Logger, cfg config.Config) error {
	return backup.Serve(ctx, log, cfg.Addr(), os.Getenv("BACKUP_DIR"), os.Getenv("BACKUP_TOKEN"))
}

// shutdown 은 모든 서버를 멈춘다. 진행 중인 요청은 10초까지 기다리고, 그래도 남으면 연결을 끊는다.
func shutdown(servers []*http.Server) error {
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	var errs []error
	for _, srv := range servers {
		if err := srv.Shutdown(ctx); err != nil && !errors.Is(err, http.ErrServerClosed) {
			errs = append(errs, err)
			srv.Close()
		}
	}
	return errors.Join(errs...)
}
