# 홈 서버 설정 가이드

집의 Windows 데스크톱(또는 Linux PC)을 미디어 서버로 24시간 켜 두기 위한 설정입니다.
서버 실행 파일의 설치·서비스 등록은 [deploy/](../deploy/README.md) 쪽에서 다룹니다.

## 한눈에 보기

| 항목 | 방식 | 도구 |
| --- | --- | --- |
| 설정값 | `.env` (환경 변수) | [.env.example](../.env.example) |
| 저장 경로 | 미디어 / 서버 데이터 분리 | `MEDIA_DIR`, `DATA_DIR` |
| 꺼지지 않게 | 절전·최대 절전·디스크 절전 끄기 | [setup-power.ps1](../deploy/windows/setup-power.ps1) |
| 방화벽 | 집 내부망 + Tailscale에서만 허용 | [setup-firewall.ps1](../deploy/windows/setup-firewall.ps1) |
| 재부팅 후 자동 실행 | 서비스 등록 (로그인 없이 실행) | deploy 설치 과정 |
| 외부 접속 (지금) | Tailscale | 아래 참고 |
| 외부 접속 (나중) | 리버스 프록시 + 도메인 + HTTPS | 아래 "공개 전 체크리스트" |

## 1. 설정값 (.env)

```bash
cp .env.example .env
```

| 변수 | 기본값 | 설명 |
| --- | --- | --- |
| `BIND_ADDR` | `0.0.0.0` | 서버가 받을 주소. 리버스 프록시 뒤에 둘 때는 `127.0.0.1` |
| `SERVER_PORT` | `8080` | 서버 포트 |
| `PUBLIC_URL` | (비움) | 외부에 보이는 주소. 공유 링크 등에 사용 |
| `TRUSTED_PROXIES` | (비움) | 리버스 프록시 IP. 비워두면 `X-Forwarded-*` 헤더 무시 |
| `MEDIA_DIR` | `./media` | 업로드된 미디어 저장 위치 |
| `DATA_DIR` | `./data` | DB, 썸네일 등 서버 데이터 |
| `LOG_DIR` | `./logs` | 로그 파일 |
| `MAX_UPLOAD_MB` | `4096` | 업로드 최대 크기 |

서버는 **환경 변수 → `.env` → 기본값** 순서로 값을 읽습니다.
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

1. 서버를 **Windows 서비스로 등록**합니다 (deploy 설치 과정에서 처리). 서비스는 로그인하지 않아도 부팅 직후 실행됩니다.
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

## 7. 나중에: 일반 공개로 전환

구성: `인터넷 → 공유기(80/443 포트포워딩) → Caddy(HTTPS) → 미디어 서버(127.0.0.1:8080)`

바꾸는 것:

- `.env`: `BIND_ADDR=127.0.0.1`, `PUBLIC_URL=https://<내 도메인>`, `TRUSTED_PROXIES=127.0.0.1`
- 리버스 프록시(Caddy 등) 설치: 도메인만 지정하면 HTTPS 인증서를 자동으로 받습니다.
- 방화벽: 80/443만 인터넷에 열고, 8080 규칙은 지금처럼 둡니다.
- 공유기: 80/443을 서버 PC로 포트포워딩합니다. 서버 PC는 공유기에서 고정 IP(DHCP 예약)로 둡니다.
- 집 IP가 바뀌는 회선이면 DDNS를 씁니다.

Tailscale과 공개 접속을 함께 써도 됩니다 (관리 화면은 Tailscale로만 등).

### 공개 전 체크리스트

공개하기 전에 아래가 모두 갖춰져 있어야 합니다.

- [ ] 로그인 기능 (관리자 계정, 비밀번호 해시 저장)
- [ ] HTTPS (리버스 프록시)
- [ ] 업로드는 로그인한 사용자만, 크기 제한(`MAX_UPLOAD_MB`) 적용
- [ ] 로그인 시도 횟수 제한
- [ ] 공유 링크는 추측할 수 없는 값 + 만료 시간
- [ ] 서버가 관리자 권한이 아닌 일반 계정으로 실행
- [ ] `DATA_DIR` 백업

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

자동 실행은 systemd 서비스로 등록합니다 (deploy 설치 과정에서 처리).
