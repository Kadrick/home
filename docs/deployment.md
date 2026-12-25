# 배포·설치 설계

서버를 Windows, Linux, macOS에서 **한 번에 설치하고, 재부팅 후에도 계속 실행되게** 만드는 방법을 정리한 문서입니다.
아직 구현 전 설계이며, 구현하면서 바뀌는 내용은 이 문서에 같이 고칩니다.

## 결정 사항

| 항목 | 결정 |
| --- | --- |
| 배포 형태 | Go **단일 실행 파일** (React 빌드를 `go:embed`로 내장) |
| 상시 실행 | OS 서비스로 등록: Windows 서비스 / systemd / launchd |
| 설정 받는 곳 | 설치 후 브라우저에서 여는 **웹 첫 실행 마법사** (모든 OS 동일) |
| 화면 없는 서버 | 명령 옵션·환경 변수로 마법사 없이 설정 가능 |
| Docker | 보조 경로로 `Dockerfile` + `docker-compose.yml` 제공 |

설치 단계는 **"파일 복사 + 서비스 등록 + 브라우저 열기"** 만 합니다.
미디어 경로·포트 같은 설정은 OS마다 다른 설치 화면을 만들지 않고, 웹 마법사 한 곳에서 받습니다.

## 전체 흐름

```
설치 (OS별 방법)
  └─ 실행 파일 복사 → 서비스 등록·시작 → 브라우저로 http://localhost:8080/setup 열기
        └─ 웹 마법사: 미디어 폴더 → (고급: 데이터 폴더·포트) → 관리자 계정 → 완료
              └─ 설정 파일 저장 → (포트가 바뀌면) 서비스 자동 재시작 → 메인 화면
```

## OS별 설치 방법

### Windows: 설치 마법사 `HomeMedia-Setup.exe`

- [Inno Setup](https://jrsoftware.org/isinfo.php)으로 만든 설치 파일. "다음"만 누르면 끝납니다.
- 하는 일: 실행 파일 복사 → 서비스 등록(실패 시 자동 재시작) → 방화벽 규칙 추가([setup-firewall.ps1](../deploy/windows/setup-firewall.ps1) 재사용) → 브라우저로 마법사 열기
- 선택 체크박스: "절전 모드 끄기"([setup-power.ps1](../deploy/windows/setup-power.ps1))
- 제거: "앱 및 기능"에서 제거. **미디어와 서버 데이터는 지우지 않습니다.**
- 코드 서명을 하지 않으면 처음 실행할 때 SmartScreen 경고("추가 정보 → 실행")가 뜹니다. 개인용이라 지금은 서명 없이 가고, README에 안내합니다.

### Linux: 한 줄 설치 스크립트

```bash
curl -fsSL https://raw.githubusercontent.com/Kadrick/home/main/deploy/install.sh | sh
```

- CPU 종류(amd64/arm64)에 맞는 파일을 GitHub Release에서 받고, 체크섬을 확인합니다.
- 전용 사용자 `home-media`를 만들고 systemd 서비스로 등록·시작합니다 (`Restart=on-failure`).
- 끝나면 마법사 주소를 출력합니다. 다른 PC에서 접속하는 경우를 위해 **일회용 설정 토큰**이 붙은 주소를 보여줍니다 (아래 "보안").
- 같은 내용을 `.deb` / `.rpm` 패키지로도 제공합니다 (`apt install ./home-media_x.y.z_amd64.deb`).
- 스크립트를 다시 실행하면 업데이트, `install.sh --uninstall`이면 제거입니다.

### macOS: Homebrew

```bash
brew install kadrick/tap/home-media
brew services start home-media
```

- `brew services`가 launchd에 등록해서 로그인할 때 자동 실행됩니다. 업데이트는 `brew upgrade`.
- Homebrew가 없는 경우 Linux와 같은 한 줄 스크립트도 동작합니다 (launchd 등록).
- 브라우저로 받은 서명 안 된 앱은 Gatekeeper가 막습니다 (공증에는 유료 Apple 개발자 계정 필요). brew나 curl로 받으면 이 문제가 없습니다.
- macOS는 `데스크탑`, `문서`, `다운로드`, 외장 디스크 접근에 별도 권한이 필요합니다. 마법사가 기본으로 `~/Movies/HomeMedia`를 제안하고, 권한이 없는 폴더를 고르면 설정 방법을 안내합니다.

### Docker (보조)

```bash
cp .env.example .env   # MEDIA_DIR 등 수정
docker compose -f deploy/docker-compose.yml up -d
```

- `restart: unless-stopped`로 재부팅 후 자동 실행. NAS나 Docker를 이미 쓰는 Linux 서버용입니다.
- 설정은 `.env`로 받고 마법사는 관리자 계정 만들기만 보여줍니다.

## 설정 파일 위치

서비스로 실행되면 현재 폴더가 예측할 수 없는 곳(Windows는 `C:\Windows\System32`)이 되므로, 설정 파일을 OS별 고정 위치에 둡니다.

| OS | 실행 파일 | 설정 파일 | 서버 데이터 기본값 |
| --- | --- | --- | --- |
| Windows | `C:\Program Files\HomeMedia\home.exe` | `C:\ProgramData\HomeMedia\home.env` | `C:\ProgramData\HomeMedia\data` |
| Linux | `/usr/local/bin/home-media` | `/etc/home-media/home.env` | `/var/lib/home-media` |
| macOS | `/usr/local/bin/home-media` | `/Library/Application Support/HomeMedia/home.env` | 설정 파일 옆 `data` |

- 설정 파일 형식은 지금 쓰는 `.env`와 같은 `KEY=VALUE`입니다. 변수 이름은 [server-setup.md](server-setup.md)의 표를 그대로 씁니다.
- `home run`(서비스가 부르는 명령)의 값 읽는 순서: **환경 변수 → `--config`로 지정한 파일(없으면 위 OS 기본 위치) → 기본값**. 상대 경로와 경로 기본값은 설정 파일 위치 기준입니다.
- 인자 없이 `home`만 실행하면 예전처럼 현재 폴더 `.env`를 읽습니다(개발용, `dev.sh`/`dev.cmd`가 쓰는 방식).
- 로그는 서비스로 실행할 때만 `LOG_DIR/server.log`에 씁니다. 날이 바뀌거나 10MB를 넘으면 `server-2026-12-25.log` 같은 이름으로 나누고, `LOG_KEEP_DAYS`(기본 30일)가 지나면 지웁니다. 0이면 지우지 않습니다. 기간 안이라도 지난 로그가 200MB를 넘으면 오래된 것부터 지웁니다.
- 마법사와 설정 화면은 이 파일을 고쳐 씁니다 (임시 파일에 쓰고 바꿔치기해서 중간에 깨지지 않게).
- 미디어 기본 폴더: Windows `D:\HomeMedia`(D 드라이브가 있으면) 또는 `C:\HomeMedia`, Linux `/srv/home-media`, macOS `~/Movies/HomeMedia`.

## 웹 첫 실행 마법사

설정 파일에 `SETUP_COMPLETED=true`가 없으면 서버는 **설정 모드**로 뜹니다. 이때는 `/setup`과 `/api/setup/*`만 열리고 다른 주소는 `/setup`으로 보냅니다.

| 단계 | 내용 | 확인하는 것 |
| --- | --- | --- |
| 1. 미디어 폴더 | 업로드한 파일을 둘 폴더. 서버 PC의 폴더를 탐색해서 고르기 | 존재·쓰기 가능 여부, 남은 용량 표시 |
| 2. 고급 (접어 둠) | 데이터 폴더, 포트, `BIND_ADDR`, 업로드 최대 크기 | 포트 사용 중 여부 |
| 3. 관리자 계정 | 아이디, 비밀번호 | 공개 전에 로그인이 필수라 처음부터 만듦 |
| 4. 완료 | 요약 보여주고 저장 | |

- **폴더 고르기**: 브라우저의 파일 선택 창은 서버 PC 폴더를 고를 수 없어서, 서버가 폴더 목록을 보여주는 API(`/api/setup/dirs`)를 설정 모드에서만 엽니다.
- **권한 문제**: Linux에서 `home-media` 사용자가 쓸 수 없는 폴더를 고르면, 실행할 명령(`sudo chown -R home-media: /경로`)을 그대로 보여주고 "다시 확인" 버튼을 둡니다.
- **포트 변경**: 저장 후 서버가 스스로 종료하고 서비스 관리자가 다시 띄웁니다. 화면은 새 포트 주소로 이동합니다. Windows에서는 방화벽 규칙도 새 포트로 바꿉니다.
- 마법사가 끝난 뒤에도 같은 항목을 관리자 **설정 페이지**(아래 "웹 서버 화면", 폴더는 아직 제외)에서 바꿀 수 있습니다. 미디어 폴더를 바꿀 때 기존 파일을 옮길지는 그때 정합니다.

### 보안

설정 모드에서는 아무나 관리자 계정을 만들 수 있으면 안 됩니다.

- 같은 PC(`localhost`)에서 접속하면 바로 열립니다. Windows·macOS 설치 후 자동으로 열리는 브라우저가 이 경우입니다.
- 다른 PC에서 접속하면 **일회용 설정 토큰**이 필요합니다. 토큰은 서버가 처음 뜰 때 만들어 로그와 `home setup-url` 명령으로 보여주고, 마법사가 끝나면 지워집니다.
- 리버스 프록시 뒤에서는 `TRUSTED_PROXIES`에 있는 프록시가 보낸 주소만 믿습니다.

## 웹 서버 화면 (`/server`)

서비스로 설치한 뒤에는 관리용 웹의 **서버** 메뉴에서 상태를 보고 설정을 바꿀 수 있습니다. 공개 갤러리 서버에는 이 화면과 API 가 없습니다.

- **상태**: 켜진 시간, 버전, 디스크 남은 공간, 원본 저장소 연결, 자동 태깅·보정, 공개 갤러리
- **바꿀 수 있는 설정**: `SERVER_PORT`, `GALLERY_PORT`, `MAX_UPLOAD_MB`, `AUTOTAG_ANALYZERS`, `AUTOTAG_MIN_CONFIDENCE`, `AUTOADJUST`, `AUTOADJUST_PRIOR`, `AUTOADJUST_RETRAIN_EVERY`, `AUTOADJUST_TEACHER`, `LOG_KEEP_DAYS`
- **서버 PC 에서만 바꾸는 설정**: 폴더, 원본 저장소, API 키·비밀번호, 실행할 프로그램, `BIND_ADDR`. 관리용 서버에는 로그인이 없어서, 같은 네트워크의 누군가가 서버 PC 에서 프로그램을 실행하거나 사진을 다른 곳으로 보낼 수 있는 설정은 웹에 열지 않습니다. 비밀값은 화면과 API 에 나오지 않습니다.
- **로그 비우기**: 서비스 로그의 크기를 보고, 지난 로그와 지금 로그를 한 번에 비웁니다.
- **다시 시작**: 프로세스를 끝내지 않고 안에서 `home.env` 를 새로 읽어 다시 뜹니다. 새 설정으로 뜨지 못하면 마지막으로 잘 떴던 설정으로 되돌리고, 실패한 내용은 `home.env.failed` 로 남깁니다. `LOG_DIR` 은 `home service restart` 를 해야 바뀝니다.
- **Windows 방화벽**: 웹에서 `SERVER_PORT` 를 바꾸면 설치할 때 만든 규칙의 포트도 같이 바꿉니다.
- **접속 주소**: 다른 사이트가 브라우저를 통해 설정을 바꾸지 못하게, IP·컴퓨터 이름·Tailscale 이름으로 접속했을 때만 저장됩니다. 직접 만든 도메인으로 접속한다면 서버 PC 에서 `PUBLIC_URL` 에 그 주소를 넣으세요.

## 명령어

실행 파일 하나가 서버와 관리 명령을 같이 합니다. 설치 프로그램과 스크립트도 이 명령을 부릅니다.

```
home                           서버 실행 (현재 폴더 .env, 개발용)
home run [--config FILE]       서버 실행 (서비스가 부르는 명령)
home service install           설정 파일 만들기 + 실행 파일 복사 + 서비스 등록·시작 (다시 실행하면 업데이트)
    --media-dir DIR --data-dir DIR --port N --config FILE --no-copy --no-firewall
    --role backup --backup-dir DIR (백업 받는 PC)
home service uninstall         서비스 제거   (미디어·데이터·설정은 남김)
home service start|stop|restart|status
home config path|show          설정 파일 위치 / 지금 설정
home config set KEY=VALUE...   설정 바꾸기 (검사 후 저장)
home storage check             원본 저장소(STORAGE=local|s3|ftp) 연결·쓰기 확인  → docs/storage.md
home storage migrate [--delete-local]   원격으로 바꾼 뒤 MEDIA_DIR 에 남은 원본 올리기
home service install --role backup --backup-dir DIR   다른 PC 를 백업 받는 PC 로 설치  → docs/backup.md
home backup run [--full] | status | token | serve      지금 백업 / 마지막 결과 / 토큰 만들기 / 시험용 받기
home setup-url                 마법사 주소(토큰 포함) 출력   ← 마법사와 같이 추가 예정
home version
```

Linux·macOS 에서는 실행 파일 이름이 `home-media` 입니다 (`/usr/local/bin/home` 이 다른 프로그램과 헷갈리지 않게).

화면 없는 서버에서 마법사 없이 설치하려면 옵션으로 값을 주고 `--unattended`를 붙입니다. 관리자 비밀번호는 `HOMEMEDIA_ADMIN_PASSWORD` 환경 변수로 받습니다.

```bash
sh install.sh --media-dir /srv/media --port 8080 --unattended
```

서비스 등록은 [kardianos/service](https://github.com/kardianos/service) 라이브러리로 Windows 서비스, systemd, launchd를 같은 코드로 처리합니다.
Windows 서비스는 처음에는 `LocalSystem` 계정으로 실행해 어떤 폴더든 고를 수 있게 하고, 공개 전에 권한이 좁은 계정으로 바꾸는 것을 검토합니다.

## 웹에서 업데이트

관리용 서버의 **서버** 화면에 업데이트 카드가 있습니다. main 에 새 버전이 있으면 바뀐 내용과 **업데이트** 버튼이 보입니다.
공개 갤러리 서버에는 이 화면도 API 도 없습니다.

**새 버전은 어디서 오나**: backend/ 나 web/ 이 바뀐 커밋이 main 에 머지되면 [release.yml](../.github/workflows/release.yml)이
테스트를 돌린 뒤 OS 별 실행 파일과 `update.json`(버전, 바뀐 내용, SHA-256)을 GitHub Release `build-N` 으로 올립니다.
머지하고 빌드가 끝날 때까지 몇 분 걸립니다. 서버는 켜질 때와 6시간마다 확인하고, **새 버전 확인** 버튼으로 바로 볼 수도 있습니다.

**버튼을 누르면**

1. 새 실행 파일을 지금 파일 옆에 내려받고 크기와 SHA-256 을 확인합니다.
2. 한 번 실행해서 이 PC 에서 도는 파일인지, 버전이 맞는지 봅니다.
3. DB 사본을 `DATA_DIR/media.db.before-update` 에 만듭니다.
4. 지금 실행 파일을 `home.old.exe` 로 옮기고 새 파일을 그 자리에 놓은 뒤 다시 시작합니다.
   Windows 는 서비스 관리자가 10초 뒤에 다시 켜고, Linux·macOS 는 바로 바뀝니다.
5. 새 버전이 포트를 열고 10초 동안 문제없이 돌면 끝입니다.

1~3 에서 실패하면 아무것도 바뀌지 않고 서버는 계속 돕니다. 새 버전이 시작하지 못하거나 두 번 시작해도 5를 넘기지 못하면
이전 실행 파일로 되돌립니다. 그 사이 새 버전이 DB 구조를 바꿨으면 DB 도 사본으로 되돌리고, 바뀐 DB 는 `media.db.failed-update` 로 남깁니다.

- 이 기능이 들어간 버전은 처음 한 번은 직접 설치해야 합니다 (`dev.cmd build` 후 `home service install`). 직접 빌드한 버전은 커밋 시각으로 새 버전인지 비교합니다.
- 서비스(`home run`)로 실행할 때만 됩니다. 인자 없이 `home` 으로 띄운 개발용 서버는 새 버전 확인만 합니다.
- 업데이트가 이 OS 에서 되는지 확인: `cd backend && go run ./tools/updatecheck` (Windows 는 관리자 터미널에서 `--service`). PR 마다 CI 가 Windows 서비스와 Linux 에서 돌립니다 (macOS 는 서버로 쓰지 않아 CI 에서 뺐습니다).

## 릴리스 빌드

main 의 `build-N` 릴리스는 위 업데이트용입니다. 아래는 설치 파일까지 만드는 정식 릴리스 계획입니다.
`v1.2.3` 같은 태그를 올리면 GitHub Actions가 자동으로 만듭니다.

1. 웹 빌드 (`web/` → `npm ci && npm run build`) → 백엔드에 내장
2. [GoReleaser](https://goreleaser.com)로 실행 파일 빌드: Windows amd64, Linux amd64/arm64, macOS amd64/arm64
3. Linux `.deb`/`.rpm` (GoReleaser nfpm), 체크섬 파일
4. Windows 러너에서 Inno Setup으로 `HomeMedia-Setup.exe`
5. Homebrew formula를 `Kadrick/homebrew-tap` 저장소에 자동 반영
6. Docker 이미지를 `ghcr.io/kadrick/home-media`에 올림
7. 모두 GitHub Release에 첨부

## 구현 순서

1. **설정 파일 위치·읽는 순서**: OS 기본 위치, `--config` ✅
2. **서비스 명령**: `home service ...`, `home config ...` (kardianos/service) ✅ 사용법은 [deploy/](../deploy/README.md)
3. **웹 마법사**: 설정 모드 API + `/setup` 화면 (백엔드·웹). 관리자 계정은 로그인 기능과 같이 정합니다.
4. **설치 수단**: `install.sh`(Linux/macOS), Inno Setup 스크립트(Windows), Dockerfile·compose
5. **릴리스 자동화**: GoReleaser + GitHub Actions, Homebrew tap

1~2만 있어도 Windows 홈 서버에 직접 올려서 쓸 수 있으므로 그것부터 하고, 실제 Windows PC에서 확인합니다.

## 아직 정할 것

- Homebrew tap 저장소(`Kadrick/homebrew-tap`) 만들기: 5단계에서 필요. 사용자가 직접 만들어야 합니다.
- ffmpeg: 트랜스코딩을 붙일 때 설치 파일에 포함할지, 따로 설치하게 할지
- 사람이 누르지 않아도 새벽에 스스로 업데이트하게 할지. 지금은 버튼을 눌러야 합니다
