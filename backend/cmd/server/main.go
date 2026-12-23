// Command server 는 홈 미디어 서버(API + 내장 웹 화면)를 실행하고,
// OS 서비스(Windows 서비스 / systemd / launchd)로 등록·관리하는 명령도 함께 제공한다.
//
//	home                         서버 실행 (현재 폴더 .env, 개발용)
//	home run [--config FILE]     서버 실행 (설정 파일, 서비스가 부르는 명령)
//	home service install ...     서비스 등록 + 시작
//	home config set KEY=VALUE    설정 바꾸기
//	home autotag install         이 PC 에서 도는 자동 태깅 AI 설치
//	home autoadjust install      내 편집을 배우는 자동 보정 설치
//	home cutout install          사진에서 인물을 나누는 AI 설치
//	home backup run|status       매일 백업 (다른 PC 로)
//
// 자세한 사용법: home help, docs/deployment.md
package main

import (
	"fmt"
	"io"
	"os"
)

// version 은 릴리스 빌드에서 -ldflags "-X main.version=build-12" 로 넣는다 (tools/release).
var version = "dev"

func main() {
	os.Exit(cli(os.Args[1:], defaultDeps()))
}

const usage = `Home Media Server

Usage:
  home                          Run the server with ./.env (development)
  home run [--config FILE]      Run the server with a config file (used by the service)

  home service install [options]   Install as a service that starts on boot, then start it
      --config FILE        Config file (default: %s)
      --media-dir DIR      Where uploaded media is stored, e.g. D:\media
      --data-dir DIR       Database and thumbnails
      --port N             Admin server port (default 8080)
      --no-copy            Run the service from this file instead of copying it to %s
      --no-firewall        Windows: do not add the firewall rule (home network + Tailscale only)
      --role backup        Install on a spare PC that only receives daily backups from the media server
      --backup-dir DIR     With --role backup: where to keep the backups, e.g. D:\HomeBackup (port 8091)
  home service uninstall        Stop and remove the service (media and data are kept)
  home service start|stop|restart|status

  home config path              Print the config file location
  home config show              Print the settings in effect
  home config set KEY=VALUE...  Change settings, then run: home service restart
      keys: %s

  home autotag install [--device auto|cpu|gpu] [--python FILE] [--config FILE]
                                Install the AI that tags photos on this PC (Python, CLIP model, about 2 GB) and turn it on.
                                With an NVIDIA GPU it installs the GPU version (a few GB more).
                                Free, photos stay on this PC. It learns from the category tags you correct

  home autoadjust install [--python FILE] [--config FILE]
                                Install the program that learns auto adjust from the edits you save (Python, about 100 MB)
                                and turn it on. Free, no GPU, photos stay on this PC

  home cutout install [--model auto|large|birefnet|isnet] [--python FILE] [--config FILE]
                                Install the AI that separates people from the background in the photo editor
                                (Python, about 500 MB) and turn it on. Uses the graphics card if there is one (--model large: best quality, 8 GB of graphics memory).
                                Free, photos stay on this PC

  home storage check [--config FILE | --dotenv]
                                Check that the photo storage (STORAGE=local|s3|ftp) is reachable and writable
  home storage migrate [--config FILE | --dotenv] [--delete-local]
                                After switching to STORAGE=s3 or ftp: upload originals that are still in MEDIA_DIR
                                (safe to run again; --delete-local frees the local copy once uploaded)

  home backup run [--config FILE | --dotenv] [--full]
                                Back up now: database snapshot + new originals to BACKUP_URL (the service does this daily)
                                (--full checks every file on the backup PC instead of trusting the last run)
  home backup status            Show the last backup
  home backup token             Make a new BACKUP_TOKEN
  home backup serve [--dir DIR] [--port N]
                                Receive backups in this terminal (to try it out without installing)

  home version

Install, service, autotag install, autoadjust install, cutout install and config set need an Administrator terminal on Windows (sudo on Linux/macOS).
`

func printUsage(w io.Writer) {
	fmt.Fprintf(w, usage, defaultConfigPathForHelp(), defaultInstallPathForHelp(), keysForHelp())
}

// cli 는 명령을 실행하고 종료 코드를 돌려준다. 테스트에서 deps 를 바꿔 끼운다.
func cli(args []string, d deps) int {
	if len(args) == 0 {
		return d.runDev()
	}
	var err error
	switch args[0] {
	case "run":
		err = cmdRun(args[1:], d)
	case "service":
		err = cmdService(args[1:], d)
	case "config":
		err = cmdConfig(args[1:], d)
	case "storage":
		err = cmdStorage(args[1:], d)
	case "autotag":
		err = cmdAutotag(args[1:], d)
	case "autoadjust":
		err = cmdAutoadjust(args[1:], d)
	case "cutout":
		err = cmdCutout(args[1:], d)
	case "backup":
		err = cmdBackup(args[1:], d)
	case "version", "--version", "-v":
		fmt.Fprintln(d.stdout, versionLine())
	case "help", "--help", "-h":
		printUsage(d.stdout)
	default:
		fmt.Fprintf(d.stderr, "unknown command %q\n\n", args[0])
		printUsage(d.stderr)
		return 2
	}
	if err != nil {
		fmt.Fprintln(d.stderr, "error:", err)
		if ue, ok := err.(usageError); ok && ue.showUsage {
			fmt.Fprintln(d.stderr)
			printUsage(d.stderr)
		}
		return 1
	}
	return 0
}

type usageError struct {
	msg       string
	showUsage bool
}

func (e usageError) Error() string { return e.msg }
