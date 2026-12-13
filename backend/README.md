# backend

Go로 작성한 메인 API 서버입니다. 업로드한 미디어 원본은 디스크에, 파일 정보(메타데이터)는 SQLite에 저장합니다.
웹(React) 빌드 결과를 바이너리에 내장해서 실행 파일 하나로 API와 웹 화면을 함께 제공합니다.

## 로컬에서 실행하기

필요한 것: Go 1.26 이상, (웹 화면까지 보려면) Node.js 22 이상. cgo나 C 컴파일러는 필요 없어서 Windows/Linux/macOS 모두 같은 명령으로 됩니다.
아래 명령은 Windows PowerShell과 Linux/macOS 터미널에서 똑같이 동작합니다.

### 1. 테스트

```bash
cd backend
go test ./...
```

### 2. 개발 모드 (웹 화면을 고치면서 볼 때)

터미널 두 개를 엽니다.

```bash
# 터미널 1: API 서버 (http://localhost:8080)
cd backend
go run ./cmd/server
```

```bash
# 터미널 2: 웹 개발 서버 (http://localhost:5173, /api 는 8080 으로 프록시)
cd web
npm ci
npm run dev
```

브라우저에서 http://localhost:5173 을 열어 업로드하고 확인합니다. 올린 파일은 `backend/media`, DB는 `backend/data/media.db`에 생기며 git에는 올라가지 않습니다.

### 3. 실행 파일 하나로 (실제로 쓸 때와 같은 모양)

```bash
cd backend
go generate ./internal/webui      # web 에서 npm ci + npm run build 후 결과를 내장용 폴더로 복사
go build -o bin/ ./cmd/server     # Windows 는 bin/server.exe, 그 외는 bin/server
./bin/server                      # Windows PowerShell: .\bin\server.exe
```

http://localhost:8080 에서 웹 화면과 API가 함께 열립니다. 웹을 빌드하지 않고 실행하면 API만 동작하고 화면에는 빌드 안내가 나옵니다.

- `go generate`는 `npm ci`로 `web/node_modules`를 새로 깔기 때문에, Windows에서는 `npm run dev`를 끈 다음에 실행하세요 (켜 둔 상태면 파일이 잠겨서 실패합니다).
- 이미 웹을 빌드해 뒀다면 `SYNCWEB_SKIP_BUILD=1`로 복사만 할 수 있습니다. PowerShell: `$env:SYNCWEB_SKIP_BUILD=1; go generate ./internal/webui`

### 설정

환경 변수로 하고, 실행 폴더에 `.env`가 있으면 함께 읽습니다 (이미 설정된 환경 변수가 우선). 항목은 저장소 루트의 [.env.example](../.env.example)을 참고하세요.

| 변수 | 기본값 | 설명 |
| --- | --- | --- |
| `SERVER_PORT` | `8080` | 서버 포트 |
| `MEDIA_DIR` | `./media` | 원본 파일 저장 폴더 |
| `DATA_DIR` | `./data` | SQLite DB(`media.db`) 폴더 |
| `MAX_UPLOAD_MB` | `4096` | 업로드 요청 하나의 최대 크기 |

상대 경로는 실행한 폴더 기준으로 절대 경로가 되고, 시작 로그에 실제 경로가 찍힙니다.

### 자동 테스트

PR마다 GitHub Actions(`.github/workflows/backend.yml`)가 Windows와 Linux에서 `go vet`, `go test`, cgo 없는 빌드를 돌리고, Linux에서는 race 검사, gofmt, sqlc 생성 코드 최신 여부도 확인합니다.

## API

| 메서드 | 경로 | 설명 |
| --- | --- | --- |
| `GET` | `/api/health` | 상태 확인 |
| `POST` | `/api/media` | 업로드 (multipart, 필드 이름 `files`, 여러 개 가능) → `201 {"items": Media[]}` |
| `GET` | `/api/media?type=&sort=&device=&date=&from=&to=&limit=&cursor=` | 최신순 목록 → `{"items": Media[], "nextCursor": string\|null}` |
| `GET` | `/api/media/devices?type=` | 촬영 기기별 묶음 → `{"items": Device[]}` |
| `GET` | `/api/media/dates?group=day\|month\|year&type=&device=&limit=&cursor=` | 날짜별 묶음 → `{"items": [{"date","count","coverId"}], "nextCursor"}` |
| `GET` | `/api/media/on-this-day?date=YYYY-MM-DD&type=&limit=` | N년 전 오늘 → `{"date", "years": [{"year","yearsAgo","items": Media[]}]}` |
| `GET` | `/api/media/{id}` | 미디어 정보 |
| `GET` | `/api/media/{id}/content` | 원본 파일. Range 지원(영상 탐색), `?download=1`이면 다운로드 |
| `DELETE` | `/api/media/{id}` | 삭제 → `204` |
| `GET` | `/api/media/{id}/auto-adjust` | 사진 자동 보정 값 계산 → `{"adjust": Adjust, "method": "auto-levels-v1"}` (파일은 안 바뀜) |
| `POST` | `/api/media/{id}/edits` | 편집본 저장 (본문: 편집 내용 JSON) → `201 Media` (새 항목, `sourceId`로 원본 연결) |
| `GET` | `/api/recommendations/random?type=&device=&exclude=` | 무작위 추천 하나 → `{"item": Media, "contentUrl": string}` |
| `GET` | `/api/recommendations/random/content?type=&device=` | 무작위 추천의 원본으로 `302` 이동 (`<img src>`에 바로 사용) |

```json
{ "id": "UUIDv7", "name": "여행.mp4", "mimeType": "video/mp4", "type": "video", "size": 1048576, "createdAt": "2026-12-13T07:00:00Z" }
```

- `sourceId`: 편집본일 때만 있음 (아래 사진 편집 참고).
- `type`: `video` · `image` · `audio` · `other`. MIME은 확장자와 파일 앞부분으로 서버가 판단합니다.
- 사진이면 업로드할 때 EXIF를 읽어 아래 값이 함께 나옵니다. 모르는 값은 `null`입니다.
  JPEG, PNG, HEIC/HEIF(아이폰), TIFF 기반 RAW(Sony ARW, DNG, NEF 등)를 읽습니다. RAW는 `image`로 분류되지만 브라우저가 바로 보여 주지는 못합니다.

```json
{
  "takenAt": "2024-05-01T13:45:10+09:00",
  "camera": { "deviceId": "sony-ilce-7m4", "label": "Sony ILCE-7M4", "make": "SONY", "model": "ILCE-7M4" },
  "width": 7008, "height": 4672, "orientation": 1,
  "exif": { "lens": "FE 35mm F1.8", "iso": 400, "exposureTime": "1/250", "fNumber": 2.8, "focalLength": 35 },
  "location": { "lat": 37.56, "lon": 126.98 }
}
```

- `takenAt`: 카메라에 설정된 현지 시각. 카메라가 시간대를 기록했으면 `+09:00` 같은 시간대가 붙고, 아니면 시간대 없이 옵니다.
- `orientation`: EXIF 회전 값(1~8). 6, 8이면 세로 사진입니다.

### 사진 정리 (목록 옵션과 묶음)

- `sort=uploaded`(기본): 업로드 최신순. `sort=taken`: 촬영 최신순, 촬영 시각이 없는 파일은 업로드 시각을 씁니다.
- `device=`: `/api/media/devices`의 `id`. 기기를 모르는 파일은 `device=unknown`.
- `date=2024`, `date=2024-05`, `date=2024-05-01`: 그 연·월·일. `from=`/`to=`로 범위(양 끝 포함)도 됩니다. `/api/media/dates`의 `date`를 그대로 넣으면 됩니다.
- 날짜 묶음·필터의 기준은 촬영 시각(없으면 업로드 시각을 서버 시간대로 바꾼 값)입니다.
- `coverId`는 묶음의 대표 미디어(가장 최근 사진, 사진이 없으면 가장 최근 미디어)입니다.
- `on-this-day`는 지난 해들의 같은 날(월-일)에 찍은 미디어를 최근 해부터 묶어 줍니다. `date`를 빼면 서버 기준 오늘입니다.
- 이 기능 전에 올린 파일은 서버를 시작할 때 백그라운드로 촬영 정보를 채웁니다.
- 오류는 `{"error": {"code": "...", "message": "..."}}` 모양이고, 업로드 크기 초과는 `413`입니다.
- 한 요청에 여러 파일을 올리다 실패하면 그 요청에서 저장한 파일은 모두 되돌립니다.

### 사진 편집

원본은 절대 바꾸지 않고, 편집 결과를 새 미디어로 저장합니다 (`sourceId` = 편집에 쓴 원본 id, 원본을 지우면 연결만 끊기고 편집본은 남음).

```json
{
  "rotate": 90,
  "flipH": false,
  "crop": { "x": 0.1, "y": 0, "width": 0.8, "height": 1 },
  "adjust": { "brightness": 0.1, "contrast": 0.2, "saturation": 0.1, "warmth": -0.05 },
  "frame": { "style": "classic", "background": "white", "camera": "Sony ILCE-7M4", "lens": "FE 24-70mm F2.8 GM II", "settings": "35mm  f/2.8  1/250s  ISO 200" }
}
```

- 적용 순서: EXIF 방향 바로잡기 → 시계 방향 회전(`0/90/180/270`) → 좌우 반전 → 자르기(회전·반전한 이미지 기준 0~1 비율) → 색 보정 → EXIF 프레임.
- `frame`(선택): 사진 둘레에 여백을 두고 촬영 정보를 적습니다. `style`은 `classic`(아래 가운데 두 줄) 또는 `split`(아래 띠 왼쪽 카메라·렌즈, 오른쪽 촬영 값), `background`는 `white`/`black`. 글자는 웹이 사진의 EXIF로 채워 보내고 사용자가 고칠 수 있습니다. 글꼴은 Go 글꼴(웹 미리보기도 같은 파일)이라 영문·숫자·기호만 찍히고 한글 등은 빠집니다. 배치 계산은 `web/src/lib/edit/frame.ts`와 같습니다.
- `adjust` 값은 모두 `-1~1`, `0`이면 그대로. 색 계산식은 웹 미리보기(`web/src/lib/edit/colorMatrix.ts`)와 같아서 미리보기와 저장 결과의 색이 같습니다.
- JPEG·PNG·WebP만 편집할 수 있습니다 (그 외 `415 unsupported_image`). PNG는 PNG(투명도 유지)로, 나머지는 JPEG(품질 92)로 저장합니다.
- 원본이 JPEG면 EXIF(촬영일, 카메라)와 색 프로필을 편집본에 그대로 옮기고 방향 값만 1로 바꿉니다.
- 자동 보정(`auto-levels-v1`)은 AI 모델이 아니라 히스토그램 분석입니다: 색 틀어짐(회색 세계 가정) → 색온도, 밝기 분포 양 끝 펴기 → 대비·밝기, 흐린 색 → 채도. 나중에 모델로 바꿔도 응답 모양은 그대로 둡니다.
- 큰 사진은 한 장에 수백 MB 메모리를 쓰므로 편집은 동시에 2개까지만 돌립니다. 1억 2천만 화소가 넘으면 `413 image_too_large`.

### 무작위 추천 (벽걸이 디스플레이 등)

- `type` 기본값은 `image`. 이미지는 브라우저가 바로 띄울 수 있는 형식(JPEG, PNG, WebP, GIF, AVIF, BMP)만 고르고 RAW, HEIC, SVG는 뺍니다. `device`(영문·숫자·`.`·`_`·`-`, 64자 이하)를 주면 그 기기에 최근 보낸 20개는 다시 주지 않고,
  다 돌면 기록을 비우고 직전 것만 피해서 새 바퀴를 시작합니다. 사진이 적어도 같은 사진이 연달아 나오지 않습니다(한 장뿐일 때 제외).
- 기기별 기록은 메모리에만 있어 서버를 다시 켜면 사라집니다. 서버에 기록을 두기 싫으면 `exclude=id1,id2`(최대 100개)로 직접 빼도 됩니다.
- 응답은 `Cache-Control: no-store`. 추천할 미디어가 없으면 `404 no_media`.
- 가장 단순한 디스플레이 쪽 사용: `<img src="/api/recommendations/random/content?device=wall">`를 일정 간격으로 다시 불러오기.

## 구조

```
cmd/server/          진입점 (설정 → DB → 라우터 → 종료 처리)
internal/config/     환경 변수 / .env
internal/db/         SQLite 연결, goose 마이그레이션(migrations/), sqlc 쿼리(queries/ → dbq/)
internal/media/      파일 저장, MIME 판별, 메타데이터 CRUD, 사진 정리(촬영순·기기별·날짜별)
internal/exifmeta/   사진 EXIF 읽기 (JPEG, PNG, HEIC, TIFF RAW). exiftest/ 는 테스트용 사진 생성기
internal/imageedit/  사진 편집(회전·자르기·색 보정, EXIF 방향) + 자동 보정 분석
internal/httpapi/    chi 라우터, /api 핸들러
internal/recommend/  추천(지금은 기기별 최근 기록을 피하는 무작위)
internal/webui/      내장 웹 화면 + SPA fallback
tools/syncweb/       웹 빌드 결과를 internal/webui/dist 로 복사
```

저장 위치: `MEDIA_DIR/originals/YYYY/MM/<id>.<확장자>`. 업로드는 `MEDIA_DIR/tmp`에 먼저 쓰고 끝나면 옮기므로 중간에 끊겨도 깨진 파일이 남지 않습니다.

쿼리를 바꿨다면 `queries/*.sql`을 고친 뒤 [sqlc](https://docs.sqlc.dev/en/latest/overview/install.html)(v1.31 이상)를 설치하고 `go generate ./internal/db`로 `dbq` 코드를 다시 만듭니다. 쿼리가 SQL 파일에 모여 있어서 나중에 PostgreSQL 등으로 옮길 때 이 부분만 바꾸면 됩니다.
