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

	"github.com/Kadrick/home/backend/internal/config"
	"github.com/Kadrick/home/backend/internal/db"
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

	srv := &http.Server{
		Addr: fmt.Sprintf(":%d", cfg.Port),
		Handler: httpapi.New(httpapi.Options{
			Media:          mediaSvc,
			MaxUploadBytes: cfg.MaxUploadBytes,
			Logger:         log,
			WebUI:          webui.Handler(webui.Dist()),
		}),
		// 큰 영상 업로드·재생이 끊기지 않도록 본문 읽기/쓰기 시간 제한은 두지 않는다.
		ReadHeaderTimeout: 10 * time.Second,
		IdleTimeout:       2 * time.Minute,
	}

	errc := make(chan error, 1)
	go func() {
		log.Info("server started",
			"addr", srv.Addr, "media_dir", cfg.MediaDir, "data_dir", cfg.DataDir,
			"max_upload_mb", cfg.MaxUploadBytes>>20)
		errc <- srv.ListenAndServe()
	}()

	select {
	case err := <-errc:
		return err
	case <-ctx.Done():
	}
	log.Info("shutting down")
	shutdownCtx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	if err := srv.Shutdown(shutdownCtx); err != nil && !errors.Is(err, http.ErrServerClosed) {
		return err
	}
	return nil
}
