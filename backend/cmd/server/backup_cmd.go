package main

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"flag"
	"fmt"
	"io"
	"log/slog"
	"net"
	"os"
	"os/signal"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/joho/godotenv"

	"github.com/Kadrick/home/backend/internal/backup"
	"github.com/Kadrick/home/backend/internal/config"
	"github.com/Kadrick/home/backend/internal/db"
	"github.com/Kadrick/home/backend/internal/media"
	"github.com/Kadrick/home/backend/internal/storage"
)

// cmdBackup 은 매일 백업을 손으로 다룬다.
//
//	home backup run    [--config FILE | --dotenv] [--full]   지금 백업 (서비스가 매일 하는 것과 같다)
//	home backup status [--config FILE | --dotenv]            마지막 백업 결과
//	home backup serve  [--config FILE | --dotenv] [--dir DIR] [--port N]   백업 받기 (서비스 없이 시험할 때)
//	home backup token                                        새 BACKUP_TOKEN 만들기
func cmdBackup(args []string, d deps) error {
	fs := flag.NewFlagSet("backup", flag.ContinueOnError)
	cfgPath := fs.String("config", d.configPath, "")
	dotenv := fs.Bool("dotenv", false, "")
	full := fs.Bool("full", false, "")
	dir := fs.String("dir", "", "")
	port := fs.Int("port", 0, "")
	rest, err := parseFlags(fs, args)
	if err != nil {
		return err
	}
	if len(rest) != 1 {
		return usageError{msg: "backup needs a subcommand: run, status, serve or token", showUsage: true}
	}
	if rest[0] == "token" {
		fmt.Fprintln(d.stdout, newBackupToken())
		return nil
	}
	cfg, err := loadCommandConfig(*cfgPath, *dotenv)
	if err != nil {
		return err
	}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt)
	defer stop()

	switch rest[0] {
	case "serve":
		recvDir := *dir
		if recvDir == "" {
			recvDir = os.Getenv("BACKUP_DIR")
		}
		p := *port
		if p == 0 {
			p = backup.DefaultReceiverPort
			if cfg.Role == config.RoleBackup {
				p = cfg.Port
			}
		}
		log := slog.New(slog.NewTextHandler(d.stdout, nil))
		return backup.Serve(ctx, log, net.JoinHostPort(cfg.BindAddr, strconv.Itoa(p)), recvDir, os.Getenv("BACKUP_TOKEN"))
	case "run", "status":
	default:
		return usageError{msg: fmt.Sprintf("unknown backup command %q", rest[0]), showUsage: true}
	}

	if cfg.Role == config.RoleBackup {
		return errors.New("this PC is set up to receive backups (ROLE=backup); run this on the media server")
	}
	bk, err := backup.ConfigFromEnv(os.Getenv)
	if err != nil {
		return err
	}
	if !bk.Enabled() {
		return errors.New("backup is off: set BACKUP_URL and BACKUP_TOKEN (see docs/backup.md)")
	}
	target, err := bk.BuildTarget()
	if err != nil {
		return err
	}
	runner := &backup.Runner{DataDir: cfg.DataDir, Target: target, Keep: bk.Keep}

	if rest[0] == "status" {
		printBackupStatus(d.stdout, backup.StatusOf(runner), bk.Schedule())
		return nil
	}

	if _, err := os.Stat(cfg.DataDir); err != nil {
		return fmt.Errorf("no data folder at %s: is this the media server PC? (%w)", cfg.DataDir, err)
	}
	conn, err := db.Open(ctx, filepath.Join(cfg.DataDir, "media.db"))
	if err != nil {
		return err
	}
	defer conn.Close()
	stCfg, err := storage.ConfigFromEnv(os.Getenv)
	if err != nil {
		return err
	}
	store, err := stCfg.Build(cfg.MediaDir)
	if err != nil {
		return err
	}
	quiet := slog.New(slog.NewTextHandler(io.Discard, nil))
	svc, err := media.NewServiceWith(conn, cfg.MediaDir, quiet, media.Options{Store: store, CacheBytes: stCfg.CacheBytes})
	if err != nil {
		return err
	}
	runner.DB, runner.Source = conn, backup.MediaSource{Media: svc}

	fmt.Fprintf(d.stdout, "backing up to %s ...\n", target.Describe())
	copied := 0
	res, err := runner.Run(ctx, backup.Options{Full: *full, Progress: func(key, result string) {
		switch {
		case strings.HasPrefix(result, "failed"):
			fmt.Fprintf(d.stderr, "  %s: %s\n", key, result)
		case result == "copied":
			if copied++; copied%100 == 0 {
				fmt.Fprintf(d.stdout, "  %d files sent...\n", copied)
			}
		}
	}})
	fmt.Fprintf(d.stdout, "done: %d sent, %d already there, %d missing on this PC, %d failed (%s)\n",
		res.Copied, res.Skipped, res.Missing, res.Failed, humanBytes(res.Bytes))
	if err != nil {
		return err
	}
	fmt.Fprintf(d.stdout, "snapshot: %s (keeping the last %d)\n", res.Snapshot, bk.Keep)
	return nil
}

// loadCommandConfig 는 서비스 설정 파일(또는 --dotenv 면 현재 폴더 .env)을 읽고 값을 환경 변수로 올린다.
func loadCommandConfig(cfgPath string, dotenv bool) (config.Config, error) {
	if dotenv {
		return config.Load()
	}
	if _, err := os.Stat(cfgPath); err != nil {
		return config.Config{}, fmt.Errorf("no config file at %s (use --config FILE, or --dotenv to use ./.env)", cfgPath)
	}
	if err := config.ExportFile(cfgPath); err != nil {
		return config.Config{}, err
	}
	return config.LoadFile(cfgPath)
}

func printBackupStatus(w io.Writer, st backup.Status, schedule string) {
	fmt.Fprintf(w, "target:    %s\nschedule:  every day at %s\n", st.Target, schedule)
	if st.LastSuccess != nil {
		r := st.LastSuccess
		fmt.Fprintf(w, "last OK:   %s (snapshot %s, %d sent, %s)\n", r.Finished.Format(time.DateTime), r.Snapshot, r.Copied, humanBytes(r.Bytes))
	} else {
		fmt.Fprintln(w, "last OK:   never")
	}
	if st.LastError != "" {
		fmt.Fprintf(w, "last error: %s\n", st.LastError)
	}
	fmt.Fprintf(w, "originals: %d backed up\nsnapshots: %d\n", st.Originals, len(st.Snapshots))
}

func humanBytes(n int64) string {
	switch {
	case n >= 1<<30:
		return fmt.Sprintf("%.1f GB", float64(n)/(1<<30))
	case n >= 1<<20:
		return fmt.Sprintf("%.1f MB", float64(n)/(1<<20))
	}
	return fmt.Sprintf("%d KB", (n+1023)>>10)
}

func newBackupToken() string {
	b := make([]byte, 20)
	if _, err := rand.Read(b); err != nil {
		panic(err) // crypto/rand 는 실패하지 않는다 (Go 1.24+)
	}
	return hex.EncodeToString(b)
}

// backupRoleUpdates 는 "service install --role backup" 의 설정 값이다:
// ROLE=backup, BACKUP_DIR (필수), 포트 기본 8091, BACKUP_TOKEN 이 없으면 새로 만든다.
func backupRoleUpdates(o installOptions, updates map[string]string) error {
	existing, _ := godotenv.Read(o.configPath) // 없으면 빈 값
	updates["ROLE"] = config.RoleBackup
	if o.backupDir != "" {
		abs, err := filepath.Abs(o.backupDir)
		if err != nil {
			return err
		}
		updates["BACKUP_DIR"] = abs
	} else if existing["BACKUP_DIR"] == "" {
		return usageError{msg: "--role backup needs --backup-dir DIR (where to keep the backups, e.g. D:\\HomeBackup)"}
	}
	// 처음 받는 쪽으로 설치할 때만 포트를 8091 로 (다시 설치할 때는 바꿔 둔 포트를 그대로).
	if o.port == "" && existing["ROLE"] != config.RoleBackup {
		updates["SERVER_PORT"] = strconv.Itoa(backup.DefaultReceiverPort)
	}
	if len(existing["BACKUP_TOKEN"]) < backup.MinTokenLen {
		updates["BACKUP_TOKEN"] = newBackupToken()
	}
	return nil
}

// backupDirOf 는 설정 파일의 BACKUP_DIR 이다.
func backupDirOf(configPath string) string {
	vals, _ := godotenv.Read(configPath)
	return filepath.FromSlash(vals["BACKUP_DIR"])
}

// printBackupInstalled 는 받는 쪽 설치가 끝났을 때 서버에 넣을 값을 알려준다.
// 토큰은 사용자가 서버 PC 에 옮겨 적어야 하므로 이 PC 의 관리자 터미널에만 보여 준다.
func printBackupInstalled(w io.Writer, configPath string, cfg config.Config, program string) {
	vals, _ := godotenv.Read(configPath)
	host := "<this-pc-address>"
	if ips := lanAddrs(); len(ips) > 0 {
		host = ips[0]
	}
	fmt.Fprintf(w, `Installed and started as a backup receiver. It will start again after every reboot.

  Backups go to:  %s
  Port:           %d
  Program:        %s
  Settings:       %s

On the media server PC, run (Administrator terminal):

  home config set BACKUP_URL=http://%s:%d BACKUP_TOKEN=%s
  home service restart
  home backup run

`, filepath.FromSlash(vals["BACKUP_DIR"]), cfg.Port, program, configPath, host, cfg.Port, vals["BACKUP_TOKEN"])
	if ips := lanAddrs(); len(ips) > 1 {
		fmt.Fprintf(w, "This PC's other addresses: %s\n", strings.Join(ips[1:], ", "))
	}
}

// lanAddrs 는 이 PC 의 사설망(192.168.x, 10.x, 172.16-31.x)·Tailscale(100.64/10) IPv4 주소다.
func lanAddrs() []string {
	addrs, err := net.InterfaceAddrs()
	if err != nil {
		return nil
	}
	_, cgnat, _ := net.ParseCIDR("100.64.0.0/10")
	var lan, ts []string
	for _, a := range addrs {
		ipn, ok := a.(*net.IPNet)
		if !ok || ipn.IP.To4() == nil || ipn.IP.IsLoopback() {
			continue
		}
		switch {
		case ipn.IP.IsPrivate():
			lan = append(lan, ipn.IP.String())
		case cgnat.Contains(ipn.IP):
			ts = append(ts, ipn.IP.String())
		}
	}
	return append(lan, ts...)
}
