# 매일 백업 (다른 PC 로)

미디어 서버(메인 PC)의 사진 원본과 DB 를 집의 다른 PC(예: 남는 랩탑)에 **매일 자동으로** 복사합니다.
받는 PC 에는 같은 `home` 실행 파일을 "백업 받기" 역할로 설치하면 되고, 공유 폴더·FTP 를 따로 설정할 필요가 없습니다.

```
메인 PC (ROLE=server, 기본)                  랩탑 (ROLE=backup)
home 서비스 ── 매일 03:00 ─ HTTP + 토큰 ──▶  home 서비스 (포트 8091)
  DATA_DIR/media.db  → 스냅숏                   BACKUP_DIR/
  원본 (STORAGE 어디든) → 새 것만                  originals/YYYY/MM/...
  DATA_DIR 의 작은 파일 (자동 보정 모델 등)          snapshots/20261221-030000/{media.db, data/, manifest.json}
```

## 무엇을 보내나

| 항목 | 방식 |
|---|---|
| DB (`media.db`) | 매번 `VACUUM INTO` 로 쓰는 중에도 일관된 사본을 만들어 `snapshots/<시각>/` 에 보냄. 최근 `BACKUP_KEEP`(기본 14)개만 남김 |
| 원본 사진·영상·편집본 | 지난번에 보낸 것은 건너뛰고 **새 것만** 보냄. 서버에서 지워도 백업에서는 지우지 않음(실수로 지운 사진을 되살릴 수 있게) |
| `DATA_DIR` 의 나머지 (자동 보정 모델·정답 등) | 스냅숏마다 같이 보냄 |
| 썸네일 (`MEDIA_DIR/derived`) | 보내지 않음 (원본에서 다시 만들어짐) |

- 받는 쪽은 파일을 임시 파일로 받아 **크기와 SHA-256 이 맞을 때만** 제자리에 둡니다. 반쯤 받은 파일은 보이지 않습니다.
- `manifest.json` 은 맨 마지막에 씁니다. 이 파일이 있는 스냅숏만 온전한 것입니다.
- 백업 PC 가 꺼져 있거나 연결이 안 되면 30분 간격으로 **하루 3번까지** 시도합니다 (03:00, 03:30, 04:00). 3번 다 실패하면 그날은 그만두고 **다음 날 정해진 시각**에 다시 합니다. 랩탑을 매일 켜 두지 않아도 되고, 켠 날 바로 백업하고 싶으면 `home backup run` 으로 언제든 할 수 있습니다.
- 서버를 하루 넘게 껐다 켜면 정해진 시각을 기다리지 않고 2분 뒤 바로 합니다 (이것도 3번 중 첫 번째로 칩니다).

## 1. 랩탑(받는 쪽)에 설치

관리자 터미널에서 (`home.exe` 를 내려받은 폴더):

```powershell
home service install --role backup --backup-dir D:\HomeBackup
```

- 서비스로 등록돼 부팅할 때마다 켜지고, 포트는 **8091**, 방화벽은 집 내부망·Tailscale 에서만 엽니다.
- 끝나면 **메인 PC 에 그대로 붙여 넣을 명령**(주소와 토큰 포함)을 보여 줍니다. 토큰은 랩탑의 `C:\ProgramData\HomeMedia\home.env` 에도 저장돼 있습니다.
- HDD 만 있는 랩탑이어도 괜찮습니다. 백업은 하루 한 번 새 파일만 쓰므로 느린 디스크로 충분합니다.

## 2. 메인 PC(보내는 쪽) 설정

1단계에서 보여 준 명령을 관리자 터미널에서 실행합니다:

```powershell
home config set BACKUP_URL=http://192.168.0.20:8091 BACKUP_TOKEN=<랩탑이 보여 준 토큰>
home service restart
home backup run        # 첫 백업을 바로 (사진이 많으면 오래 걸림, 중간에 끊겨도 다음에 이어서 함)
```

| 설정 | 기본 | 설명 |
|---|---|---|
| `BACKUP_URL` | (끔) | 랩탑 주소. 랩탑 IP 가 바뀌지 않게 공유기에서 **DHCP 예약**을 해 두세요. Tailscale 주소(100.x)도 됩니다 |
| `BACKUP_TOKEN` | | 랩탑과 같은 값 (16자 이상). 새로 만들기: `home backup token` |
| `BACKUP_AT` | `03:00` | 매일 백업 시각 (서버 현지 시각) |
| `BACKUP_KEEP` | `14` | 남길 DB 스냅숏 수 |

연결은 HTTP 입니다. 토큰은 지키지만 내용은 암호화하지 않으므로 **집 내부망이나 Tailscale 주소**로만 쓰세요.

## 확인

```powershell
home backup status     # 마지막 성공 시각, 백업된 원본 수, 스냅숏 수, 마지막 오류
```

웹/API: `GET /api/backup` (상태), `POST /api/backup/run` (지금 백업). 관리용 서버에만 있고 공개 갤러리 서버에는 없습니다.
로그: 서비스 로그(`LOG_DIR/server.log`)에 `backup started` / `backup done` / `backup failed` 가 남습니다.

랩탑의 백업 폴더를 지우거나 다른 디스크로 옮겼다면, 기록을 믿지 않고 하나하나 확인해서 빠진 것을 다시 보내세요:

```powershell
home backup run --full
```

## 되살리기

메인 PC 디스크가 고장 났을 때:

1. 새 PC 에 `home service install --media-dir D:\media` 로 설치한 뒤 `home service stop`.
2. 랩탑 `BACKUP_DIR\originals` 폴더를 새 `MEDIA_DIR\originals` 로 복사.
3. 가장 최근의, `manifest.json` 이 있는 `snapshots\<시각>\media.db` 를 `DATA_DIR\media.db` 로, `snapshots\<시각>\data\` 안의 것을 `DATA_DIR\` 로 복사.
4. `home service start`. 썸네일은 처음 볼 때 다시 만들어집니다.

## 다른 곳으로 보내기 (선택)

`BACKUP_TARGET` 으로 받는 곳을 바꿀 수 있습니다. 원본 저장소(docs/storage.md)와 같은 어댑터를 쓰고, 키 앞에 `BACKUP_` 을 붙입니다.

| `BACKUP_TARGET` | 설정 | 쓰임 |
|---|---|---|
| `home` (BACKUP_URL 이 있으면 기본) | `BACKUP_URL`, `BACKUP_TOKEN` | 집의 다른 PC (위 설명) |
| `local` | `BACKUP_DIR=E:/HomeBackup` | 이 PC 에 꽂은 외장 디스크 |
| `ftp` | `BACKUP_FTP_ADDR`, `BACKUP_FTP_USER`, `BACKUP_FTP_PASSWORD`, `BACKUP_FTP_DIR`, `BACKUP_FTP_TLS` | NAS 의 FTP |
| `s3` | `BACKUP_S3_ENDPOINT`, `BACKUP_S3_BUCKET`, `BACKUP_S3_ACCESS_KEY_ID`, `BACKUP_S3_SECRET_ACCESS_KEY`, ... | 클라우드(R2, B2 등). 3-2-1 원칙의 "집 밖 사본" |

`local` 에 네트워크 경로(`\\laptop\share`)를 쓰면 Windows 서비스 계정이 그 공유 폴더에 로그인하지 못해 실패하기 쉽습니다. 다른 PC 로 보낼 때는 `home` 을 쓰세요.

## 랩탑을 백업 PC 로 쓸 때

- 덮개를 닫아도 꺼지지 않게: 제어판 > 전원 옵션 > "덮개를 닫으면" = **아무것도 안 함**, 절전 = **안 함** (`deploy/windows` 스크립트 참고).
- 충전기를 계속 꽂아 둘 거면 바이오스나 제조사 앱의 **충전 제한**(60~80%)을 켜고, 배터리가 부풀지 않는지 가끔 확인하세요.
- 유선 랜으로 연결하세요. USB 외장 디스크를 쓰면 장치 관리자에서 USB 선택적 절전을 끄세요.
- 왜 이렇게 나눴는지: 메인 PC 가 서버 전체(DB·원본·보정 모델)를 맡고, 2017년형 HDD 랩탑은 백업만 받는 구성이 지금 코드와 사양에 가장 잘 맞기 때문입니다 (자세한 비교는 프로젝트 조사 보고서 참고).
