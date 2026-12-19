// Command server 는 홈 미디어 서버(API + 내장 웹 화면)를 실행한다.
package main

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"os"
	"os/signal"
	"path/filepath"
	"syscall"
	"time"

	"github.com/Kadrick/home/backend/internal/autotag"
	"github.com/Kadrick/home/backend/internal/catalog"
	"github.com/Kadrick/home/backend/internal/config"
	"github.com/Kadrick/home/backend/internal/db"
	"github.com/Kadrick/home/backend/internal/gallery"
	"github.com/Kadrick/home/backend/internal/httpapi"
	"github.com/Kadrick/home/backend/internal/media"
	"github.com/Kadrick/home/backend/internal/webui"
)

func main() {
	log := slog.New(slog.NewTextHandler(os.Stdout, nil))
	if err := run(log); err != nil {
		log.Error("server stopped", "err", err)
		os.Exit(1)
	}
}

func run(log *slog.Logger) error {
	cfg, err := config.Load()
	if err != nil {
		return err
	}
	if err := os.MkdirAll(cfg.DataDir, 0o755); err != nil {
		return fmt.Errorf("create data dir: %w", err)
	}

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	conn, err := db.Open(ctx, filepath.Join(cfg.DataDir, "media.db"))
	if err != nil {
		return err
	}
	defer conn.Close()

	mediaSvc, err := media.NewService(conn, cfg.MediaDir, log)
	if err != nil {
		return err
	}

	// 예전에 올린 사진(또는 추출기가 바뀐 뒤)의 촬영 정보를 백그라운드로 채운다.
	go func() {
		start := time.Now()
		n, err := mediaSvc.BackfillMetadata(ctx)
		if err != nil && !errors.Is(err, context.Canceled) {
			log.Warn("photo metadata backfill stopped", "done", n, "err", err)
			return
		}
		if n > 0 {
			log.Info("photo metadata backfilled", "count", n, "dur", time.Since(start).Round(time.Millisecond))
		}
	}()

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
		Analyzer:      tagCfg.Build(log),
		MinConfidence: tagCfg.MinConfidence,
		Timeout:       tagCfg.Timeout,
		Sink:          autotag.NewCatalogSink(conn, catalogSvc),
		Logger:        log,
	})
	if tagSvc.Enabled() {
		log.Info("autotag enabled", "analyzer", tagSvc.AnalyzerName(), "min_confidence", tagCfg.MinConfidence)
		go func() {
			if err := tagSvc.Run(ctx); err != nil && !errors.Is(err, context.Canceled) {
				log.Error("autotag stopped", "err", err)
			}
		}()
	}
	web := webui.Handler(webui.Dist())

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

	errc := make(chan error, len(servers))
	for i, srv := range servers {
		go func() {
			if i == 0 {
				log.Info("server started",
					"addr", srv.Addr, "media_dir", cfg.MediaDir, "data_dir", cfg.DataDir,
					"max_upload_mb", cfg.MaxUploadBytes>>20)
			} else {
				log.Info("public gallery server started", "addr", srv.Addr)
			}
			errc <- srv.ListenAndServe()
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

// shutdown 은 모든 서버를 멈춘다 (진행 중인 요청은 10초까지 기다린다).
func shutdown(servers []*http.Server) error {
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	var errs []error
	for _, srv := range servers {
		if err := srv.Shutdown(ctx); err != nil && !errors.Is(err, http.ErrServerClosed) {
			errs = append(errs, err)
		}
	}
	return errors.Join(errs...)
}
