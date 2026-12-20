package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"log/slog"
	"os"
	"os/signal"
	"path/filepath"
	"strings"
	"time"

	"github.com/Kadrick/home/backend/internal/config"
	"github.com/Kadrick/home/backend/internal/db"
	"github.com/Kadrick/home/backend/internal/media"
	"github.com/Kadrick/home/backend/internal/storage"
)

// cmdStorage 는 원본 파일 저장소(STORAGE)를 확인하거나, 예전에 MEDIA_DIR 에 올린 원본을 원격 저장소로 옮긴다.
//
//	home storage check   [--config FILE | --dotenv]
//	home storage migrate [--config FILE | --dotenv] [--delete-local]
func cmdStorage(args []string, d deps) error {
	fs := flag.NewFlagSet("storage", flag.ContinueOnError)
	cfgPath := fs.String("config", d.configPath, "")
	dotenv := fs.Bool("dotenv", false, "")
	deleteLocal := fs.Bool("delete-local", false, "")
	rest, err := parseFlags(fs, args)
	if err != nil {
		return err
	}
	if len(rest) != 1 || (rest[0] != "check" && rest[0] != "migrate") {
		return usageError{msg: "storage needs a subcommand: check or migrate", showUsage: true}
	}

	var cfg config.Config
	if *dotenv {
		cfg, err = config.Load() // 현재 폴더 .env (개발용 "home" 실행과 같은 설정)
	} else {
		if _, serr := os.Stat(*cfgPath); serr != nil {
			return fmt.Errorf("no config file at %s (use --config FILE, or --dotenv to use ./.env)", *cfgPath)
		}
		if err = config.ExportFile(*cfgPath); err == nil {
			cfg, err = config.LoadFile(*cfgPath)
		}
	}
	if err != nil {
		return err
	}
	stCfg, err := storage.ConfigFromEnv(os.Getenv)
	if err != nil {
		return err
	}
	store, err := stCfg.Build(cfg.MediaDir)
	if err != nil {
		return err
	}

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt)
	defer stop()
	fmt.Fprintf(d.stdout, "storage: %s\n", store.Describe())

	cctx, cancel := context.WithTimeout(ctx, 30*time.Second)
	err = store.Check(cctx)
	cancel()
	if err != nil {
		return fmt.Errorf("cannot use the storage: %w", err)
	}
	fmt.Fprintln(d.stdout, "check: OK (connected, can write)")
	if rest[0] == "check" {
		return nil
	}

	if store.Kind() == "local" {
		return media.ErrLocalStore
	}
	conn, err := db.Open(ctx, filepath.Join(cfg.DataDir, "media.db"))
	if err != nil {
		return err
	}
	defer conn.Close()
	log := slog.New(slog.NewTextHandler(io.Discard, nil))
	svc, err := media.NewServiceWith(conn, cfg.MediaDir, log, media.Options{Store: store, CacheBytes: stCfg.CacheBytes})
	if err != nil {
		return err
	}
	fmt.Fprintf(d.stdout, "moving originals from %s ...\n", cfg.MediaDir)
	res, err := svc.MigrateLocal(ctx, *deleteLocal, func(m media.Media, result string) {
		if strings.HasPrefix(result, "failed") || strings.HasPrefix(result, "uploaded, but") {
			fmt.Fprintf(d.stderr, "  %s (%s): %s\n", m.Name, m.ID, result)
		} else if result == "copied" {
			fmt.Fprintf(d.stdout, "  uploaded %s\n", m.Name)
		}
	})
	fmt.Fprintf(d.stdout, "done: %d uploaded, %d already there, %d missing, %d failed", res.Copied, res.Already, res.Missing, res.Failed)
	if *deleteLocal {
		fmt.Fprintf(d.stdout, ", %d local files deleted", res.Removed)
	}
	fmt.Fprintln(d.stdout)
	if err != nil {
		return err
	}
	if res.Failed > 0 {
		return errors.New("some files were not uploaded: run the same command again to retry")
	}
	return nil
}
