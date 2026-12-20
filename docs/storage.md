# 사진 저장소 (원본 파일을 어디에 둘지)

업로드한 원본 파일은 **저장소 어댑터**(`backend/internal/storage`)를 거쳐 저장됩니다.
기본은 이 PC 의 폴더(`MEDIA_DIR`)이고, 설정 하나(`STORAGE`)로 원격 저장소나 다른 PC 의 FTP 서버로 바꿀 수 있습니다.

| `STORAGE` | 원본을 두는 곳 | 예 |
| --- | --- | --- |
| `local` (기본) | 이 PC 의 `MEDIA_DIR/originals/YYYY/MM/` | `D:/media` |
| `s3` | S3 호환 저장소 | AWS S3, Cloudflare R2, Backblaze B2, MinIO, Synology·QNAP 의 S3 서버 |
| `ftp` | 다른 PC·NAS 의 FTP(또는 FTPS) 서버 | 집의 다른 PC, NAS |

어느 경우에도 **DB(`DATA_DIR`)와 썸네일·크게 보기용 파생본(`MEDIA_DIR/derived`)은 이 PC 에 남습니다.**
그래서 저장소 PC 가 꺼져 있어도 목록과 공개 갤러리는 그대로 보이고, 원본이 필요한 일(원본 보기·영상 재생·편집·업로드)만 잠시 안 됩니다.

## 설정

설정 파일(`home.env`, 서비스) 또는 `.env`(개발용)에 적습니다. 비밀번호·키는 저장소에 커밋하지 마세요.

### S3 호환 저장소

```bash
home config set STORAGE=s3 S3_ENDPOINT=https://<계정>.r2.cloudflarestorage.com S3_BUCKET=photos \
  S3_ACCESS_KEY_ID=... S3_SECRET_ACCESS_KEY=...
```

| 키 | 설명 |
| --- | --- |
| `S3_ENDPOINT` | 호스트[:포트]. `http://` 로 적으면 암호화 없이(집 안 MinIO 등), 나머지는 https |
| `S3_BUCKET` | 버킷 (미리 만들어 두기) |
| `S3_PREFIX` | 버킷 안 폴더 (선택, 예: `home-media`) |
| `S3_REGION` | 리전 (선택, 비우면 서버에 물어봄) |
| `S3_ACCESS_KEY_ID`, `S3_SECRET_ACCESS_KEY` | 접근 키 |
| `S3_PATH_STYLE` | `true` 면 주소에 버킷을 경로로 넣음 (MinIO·NAS 가 요구할 때) |

### 다른 PC 의 FTP 서버

```bash
home config set STORAGE=ftp FTP_ADDR=192.168.0.20 FTP_USER=home FTP_PASSWORD=... FTP_DIR=/photos
```

| 키 | 설명 |
| --- | --- |
| `FTP_ADDR` | 호스트[:포트] (포트를 빼면 21, `FTP_TLS=implicit` 면 990) |
| `FTP_USER`, `FTP_PASSWORD` | 로그인 정보 (비우면 anonymous) |
| `FTP_DIR` | 저장할 폴더. 없으면 만듭니다. 비우면 로그인한 사용자의 시작 폴더 |
| `FTP_TLS` | `off`(기본) / `explicit`(FTPS, AUTH TLS) / `implicit`(FTPS, 990) |
| `FTP_TLS_SKIP_VERIFY` | `true` 면 인증서를 확인하지 않음 (NAS 의 자체 서명 인증서용, 집 네트워크에서만) |

평문 FTP 는 비밀번호와 사진이 암호화 없이 오갑니다. 집 내부망이나 Tailscale 안에서만 쓰고, 가능하면 `FTP_TLS=explicit` 를 켜세요.
연결은 작업마다 새로 맺습니다(FTP 연결은 동시에 여러 일을 못 해서). 영상 탐색(Range 요청)은 그 위치부터(REST) 다시 받아 처리합니다.

### 이 PC 에 두는 사본 (`STORAGE_CACHE_MB`)

원격 저장소일 때, 방금 올린 원본과 자동 보정 학습기처럼 파일 경로가 필요한 프로그램이 쓴 원본은 `MEDIA_DIR/cache` 에 사본으로 둡니다.
전체가 `STORAGE_CACHE_MB`(기본 2048MB)를 넘으면 오래 안 쓴 것부터 지웁니다. 쓰는 중인 사본은 지우지 않습니다.

## 바꾼 뒤 할 일

```bash
home storage check      # 연결·로그인·쓰기 확인
home service restart
home storage migrate    # 예전에 MEDIA_DIR 에 올린 원본을 원격으로 올리기
```

- `migrate` 는 같은 크기로 이미 올라간 것은 건너뛰므로 여러 번 실행해도 됩니다. 중간에 끊기면 다시 실행하면 이어집니다.
- `--delete-local` 을 붙이면 원격에 같은 크기로 있는 것을 확인한 뒤에만 이 PC 의 원본을 지웁니다.
- `migrate` 전이라도 예전 사진은 보입니다: 원격에 없으면 `MEDIA_DIR` 에서 찾아 읽습니다.
- 개발용 `.env` 로 실행 중이면 `--dotenv` 를 붙입니다.

## 저장소에 닿지 못할 때

- 서버 시작 때 연결을 확인하고, 안 되면 로그에 `photo storage is not reachable` 을 남깁니다. 서버는 그대로 뜹니다.
- 업로드·원본 보기는 `503 storage_unavailable` 로 답합니다 (웹에 "저장소에 연결하지 못했습니다" 안내).
- 삭제는 원격 원본을 먼저 지워 보고, 닿지 않으면 목록에서도 지우지 않습니다 (원격에 파일만 남는 일을 막음).

## 새 저장소 추가하기

`storage.Store` 인터페이스(`Put`, `Open`, `Delete`, `Check`)를 구현하고 `storage.Config.Build` 에 연결하면 됩니다.
`Open` 이 돌려주는 `Object` 는 `Read`·`Seek`·`ReadAt`·`Size` 를 지원해야 영상 Range 요청과 EXIF 읽기가 됩니다.
`storage_test.go` 의 `TestStoreContract` 에 넣으면 같은 시험을 그대로 돌립니다.
