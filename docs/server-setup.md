# 홈 서버 설정 가이드

집의 Windows 데스크톱(또는 Linux PC)을 미디어 서버로 24시간 켜 두기 위한 설정입니다.
서버 실행 파일의 설치·서비스 등록은 [deploy/](../deploy/README.md#windows-에-설치하기-지금-되는-방법) 쪽에서 다룹니다.

## 한눈에 보기

| 항목 | 방식 | 도구 |
| --- | --- | --- |
| 설정값 | `.env` (환경 변수) | [.env.example](../.env.example) |
| 저장 경로 | 미디어 / 서버 데이터 분리 | `MEDIA_DIR`, `DATA_DIR` |
| 꺼지지 않게 | 절전·최대 절전·디스크 절전 끄기 | [setup-power.ps1](../deploy/windows/setup-power.ps1) |
| 방화벽 | 집 내부망 + Tailscale에서만 허용 | [setup-firewall.ps1](../deploy/windows/setup-firewall.ps1) |
| 재부팅 후 자동 실행 | 서비스 등록 (로그인 없이 실행) | `home service install` ([deploy/](../deploy/README.md)) |
| 관리 화면 접속 | Tailscale (나만) | 6장 |
| 사진 갤러리 공개 | 읽기 전용 갤러리 서버 + Cloudflare Tunnel | 7장 |

## 1. 설정값 (.env)

```bash
cp .env.example .env
```

| 변수 | 기본값 | 설명 |
| --- | --- | --- |
| `BIND_ADDR` | `0.0.0.0` | 서버가 받을 주소. 리버스 프록시 뒤에 둘 때는 `127.0.0.1` |
| `SERVER_PORT` | `8080` | 관리용 서버 포트 (업로드·삭제 포함) |
| `GALLERY_PORT` | `0` (끔) | 공개 갤러리 서버 포트 (읽기 전용) |
| `GALLERY_BIND_ADDR` | `127.0.0.1` | 공개 갤러리 서버가 받을 주소 |
| `PUBLIC_URL` | (비움) | 외부에 보이는 주소. 공유 링크 등에 사용 |
| `TRUSTED_PROXIES` | (비움) | 리버스 프록시 IP. 비워두면 `X-Forwarded-*` 헤더 무시 |
| `MEDIA_DIR` | `./media` | 업로드된 미디어 저장 위치 |
| `DATA_DIR` | `./data` | DB, 썸네일 등 서버 데이터 |
| `LOG_DIR` | `./logs` | 로그 파일 |
| `LOG_KEEP_DAYS` | `30` | 로그를 보관할 날수. `0`이면 지우지 않음 |
| `MAX_UPLOAD_MB` | `4096` | 업로드 최대 크기 |

서버는 **환경 변수 → `.env` → 기본값** 순서로 값을 읽습니다.
서비스로 설치하면 `.env` 대신 설정 파일(Windows `C:\ProgramData\HomeMedia\home.env`)을 읽고, `home config set KEY=VALUE` 로 바꿉니다.
비밀값(로그인 키 등)이 생기면 `.env`에만 넣고, 저장소에는 절대 올리지 않습니다.

## 2. 저장 경로

- **미디어(`MEDIA_DIR`)**: 용량이 큰 디스크에 둡니다. 예: `D:/media`
- **서버 데이터(`DATA_DIR`)**: 미디어와 분리합니다. 예: `D:/media-server/data`
- 경로는 Windows에서도 `/`를 써도 됩니다 (`D:/media`).
- **백업**: `DATA_DIR`은 작고 중요하니 자주, `MEDIA_DIR`은 외장 디스크나 다른 PC로 주기적으로 복사합니다.

## 3. 꺼지지 않게 하기 (Windows)

관리자 PowerShell에서 실행합니다.

```powershell
powershell -ExecutionPolicy Bypass -File .\deploy\windows\setup-power.ps1
```

- 전원 연결 상태에서 절전, 최대 절전, 디스크 절전을 끕니다. 모니터는 꺼져도 됩니다.
- 되돌리기: `setup-power.ps1 -Revert`
- **정전 대비(선택)**: BIOS/UEFI의 `Restore on AC Power Loss` (또는 `AC Back`) 를 `Power On`으로 두면 정전 후 전기가 들어올 때 PC가 자동으로 켜집니다.

## 4. 재부팅·Windows Update 대비

Windows Update는 결국 재부팅을 합니다. 막기보다 **재부팅돼도 서버가 알아서 다시 뜨게** 만드는 게 핵심입니다.

1. 서버를 **Windows 서비스로 등록**합니다 (`home service install`, [deploy/](../deploy/README.md)). 서비스는 로그인하지 않아도 부팅 직후 실행됩니다.
2. Tailscale도 서비스로 실행되므로, Tailscale 트레이 메뉴에서 **Run unattended**를 켜 둡니다. 로그아웃 상태에서도 Tailscale 연결이 유지됩니다.
3. **설정 → Windows 업데이트 → 고급 옵션 → 사용 시간**을 주로 쓰는 시간대로 지정하면 그 시간에는 재부팅하지 않습니다.
4. 업데이트 후 확인: 다른 기기에서 서버 주소로 접속되는지 한 번 봅니다.

## 5. 방화벽

관리자 PowerShell에서 실행합니다.

```powershell
powershell -ExecutionPolicy Bypass -File .\deploy\windows\setup-firewall.ps1 -Port 8080
```

- 같은 집 네트워크(`LocalSubnet`)와 Tailscale 주소(`100.64.0.0/10`)에서 오는 접속만 허용합니다.
- 공유기에서 실수로 포트를 열어도 인터넷에서 오는 접속은 막힙니다.
- 제거: `setup-firewall.ps1 -Remove`
- 포트를 바꾸면 `.env`의 `SERVER_PORT`와 함께 이 스크립트도 다시 실행합니다.

## 6. 외부 접속: Tailscale (현재 방식)

Tailscale은 내 기기들끼리만 연결되는 VPN입니다. 공유기 포트를 열 필요가 없습니다.
개인 용도는 무료(Personal 플랜, 사용자 6명, 기기 수 제한 없음)입니다.

1. 서버 PC와 접속할 기기(휴대폰, 노트북 등)에 Tailscale을 설치하고 같은 계정으로 로그인합니다.
2. 서버 PC 트레이 메뉴에서 **Run unattended**를 켭니다.
3. 관리 콘솔에서 서버 PC의 **Key expiry를 끕니다** (꺼두지 않으면 몇 달 뒤 인증이 만료되어 접속이 끊깁니다).
4. 다른 기기에서 `http://<서버 PC 이름>:8080` 으로 접속합니다 (MagicDNS). 안 되면 Tailscale IP(`100.x.y.z`)로 접속합니다.
5. 휴대폰에 앱처럼 설치하고 공유 메뉴로 올리려면 HTTPS 주소가 필요합니다. 서버 PC에서 `tailscale serve --bg 8080` 으로 켭니다 ([mobile-app.md](mobile-app.md)).
6. 속도 확인: 서버 PC에서 `tailscale status` 를 실행해 상대 기기가 `direct`인지 봅니다. `relay`로 나오면 중계 서버를 거치는 것이라 느릴 수 있습니다.

서버 코드는 Tailscale 전용 기능을 쓰지 않습니다. 그래서 나중에 Tailscale을 빼도 서버는 그대로이고,
접속 경로(아래 공개 방식)만 바꾸면 됩니다.

## 7. 사진 갤러리 공개하기

로그인 없이 공개하므로 서버를 둘로 나눠 씁니다.

```
나 (Tailscale) ──────────────▶ 관리용 서버 :8080   업로드·삭제·공개 설정 (인터넷에 열지 않음)
인터넷 ─▶ Cloudflare ─▶ cloudflared ─▶ 갤러리 서버 127.0.0.1:8090   공개한 사진만, 보기만
```

- 갤러리 서버에는 업로드·삭제·원본 파일 경로가 **아예 없습니다**. 관리 화면은 지금처럼 Tailscale로만 씁니다.
- 공개한 사진도 원본 대신 위치 정보(EXIF GPS)를 지운 작은 사본(긴 변 2048px)만 나갑니다.
- 사진마다 공개를 켜야 보입니다 (`PUT /api/media/{id}/public`). 기본은 비공개입니다.

### 7-1. 갤러리 서버 켜기

`.env`:

```
GALLERY_PORT=8090
GALLERY_BIND_ADDR=127.0.0.1
```

`127.0.0.1`이면 이 PC 안에서만 받으므로 방화벽에 8090 규칙을 만들 필요가 없습니다.
서버를 다시 시작하면 로그에 `public gallery server started addr=127.0.0.1:8090`이 찍힙니다.

### 7-2. Cloudflare Tunnel 연결 (추천)

공유기 포트를 열지 않고, 집 IP도 드러나지 않는 방법입니다. 서버 PC의 `cloudflared`가 Cloudflare에 먼저 연결해 두고, 방문자의 요청을 받아 `127.0.0.1:8090`으로 넘깁니다.

준비: Cloudflare 계정(무료)과 Cloudflare에 연결한 도메인 하나.

1. Cloudflare 대시보드 → **Networking → Tunnels → Create Tunnel**, 이름을 정합니다 (예: `home-gallery`).
2. 설치 환경으로 Windows를 고르면 명령이 나옵니다. `cloudflared`를 설치하고, 관리자 명령 프롬프트에서 `cloudflared.exe service install <토큰>`을 실행합니다. Windows 서비스로 등록되어 재부팅 후에도 자동으로 켜집니다.
3. 터널의 **Routes → Add route → Published application**에서 Hostname(예: `photos.<내 도메인>`)을 정하고, Service URL에 `http://localhost:8090`을 넣습니다.
4. `https://photos.<내 도메인>/api/gallery`가 열리면 끝입니다. HTTPS 인증서는 Cloudflare가 처리합니다.

시험만 해 볼 때는 계정 없이 `cloudflared tunnel --url http://localhost:8090`으로 임시 주소(`*.trycloudflare.com`)를 받을 수 있습니다 (개발용, 주소가 매번 바뀜).

주의:

- Cloudflare 무료 플랜 약관은 **영상**이나 큰 파일 위주의 전송을 금지합니다. 갤러리 서버는 작은 JPEG만 보내므로 괜찮지만, 영상 공개는 이 경로로 하지 않습니다.
- Cloudflare 대시보드의 보안(WAF) 설정에 있는 **Rate limiting rules**로 IP당 요청 수를 제한할 수 있습니다 (무료 플랜도 규칙 1개).
- 공개를 취소해도 브라우저·Cloudflare 캐시에는 최대 하루 남을 수 있습니다. 바로 지워야 하면 대시보드의 **Caching → Purge Cache**를 씁니다.

### 7-3. 포트포워딩으로 직접 열 때

`인터넷 → 공유기(443) → Caddy(HTTPS) → 갤러리 서버(127.0.0.1:8090)` 구성입니다.
Caddy 설정은 `photos.<내 도메인> { reverse_proxy 127.0.0.1:8090 }` 한 줄이면 인증서도 자동입니다.
공유기에서 80/443만 서버 PC로 넘기고, 관리용 8080은 절대 포트포워딩하지 않습니다. 집 IP가 바뀌는 회선이면 DDNS가 필요하고 집 IP가 방문자에게 보입니다.

### 공개 전 체크리스트

- [x] 인터넷에는 읽기 전용 갤러리 서버만 (관리용 8080은 Tailscale·내부망 전용)
- [x] 원본 대신 위치 정보를 지운 파생본만 공개
- [x] 사진마다 공개 여부 선택 (기본 비공개)
- [ ] HTTPS (Cloudflare Tunnel 또는 Caddy)
- [ ] 요청 수 제한 (Cloudflare Rate limiting rules)
- [ ] 서버가 관리자 권한이 아닌 일반 계정으로 실행
- [ ] `DATA_DIR`, `MEDIA_DIR/originals` 백업 (`MEDIA_DIR/derived`는 다시 만들어지므로 제외해도 됨)
- [ ] 나중에 관리 화면까지 인터넷에 열게 되면 그때는 로그인 기능이 필수

## 8. Linux에서

```bash
# 절전 끄기
sudo systemctl mask sleep.target suspend.target hibernate.target hybrid-sleep.target

# 방화벽 (ufw): 집 내부망과 Tailscale에서만 8080 허용
# 집 내부망 대역은 환경에 맞게 바꾸세요 (예: 192.168.0.0/24)
sudo ufw allow from 192.168.0.0/24 to any port 8080 proto tcp
sudo ufw allow from 100.64.0.0/10 to any port 8080 proto tcp

# Tailscale
curl -fsSL https://tailscale.com/install.sh | sh
sudo tailscale up
```

자동 실행은 systemd 서비스로 등록합니다 (`sudo home-media service install`, [deploy/](../deploy/README.md)).
