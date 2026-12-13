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
| `GET` | `/api/media?type=&limit=&cursor=` | 최신순 목록 → `{"items": Media[], "nextCursor": string\|null}` |
| `GET` | `/api/media/{id}` | 미디어 정보 |
| `GET` | `/api/media/{id}/content` | 원본 파일. Range 지원(영상 탐색), `?download=1`이면 다운로드 |
| `DELETE` | `/api/media/{id}` | 삭제 → `204` |
| `GET` | `/api/recommendations/random?type=&device=&exclude=` | 무작위 추천 하나 → `{"item": Media, "contentUrl": string}` |
| `GET` | `/api/recommendations/random/content?type=&device=` | 무작위 추천의 원본으로 `302` 이동 (`<img src>`에 바로 사용) |

```json
{ "id": "UUIDv7", "name": "여행.mp4", "mimeType": "video/mp4", "type": "video", "size": 1048576, "createdAt": "2026-12-13T07:00:00Z" }
```

- `type`: `video` · `image` · `audio` · `other`. MIME은 확장자와 파일 앞부분으로 서버가 판단합니다.
- 오류는 `{"error": {"code": "...", "message": "..."}}` 모양이고, 업로드 크기 초과는 `413`입니다.
- 한 요청에 여러 파일을 올리다 실패하면 그 요청에서 저장한 파일은 모두 되돌립니다.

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
internal/media/      파일 저장, MIME 판별, 메타데이터 CRUD
internal/httpapi/    chi 라우터, /api 핸들러
internal/recommend/  추천(지금은 기기별 최근 기록을 피하는 무작위)
internal/webui/      내장 웹 화면 + SPA fallback
tools/syncweb/       웹 빌드 결과를 internal/webui/dist 로 복사
```

저장 위치: `MEDIA_DIR/originals/YYYY/MM/<id>.<확장자>`. 업로드는 `MEDIA_DIR/tmp`에 먼저 쓰고 끝나면 옮기므로 중간에 끊겨도 깨진 파일이 남지 않습니다.

쿼리를 바꿨다면 `queries/*.sql`을 고친 뒤 [sqlc](https://docs.sqlc.dev/en/latest/overview/install.html)(v1.31 이상)를 설치하고 `go generate ./internal/db`로 `dbq` 코드를 다시 만듭니다. 쿼리가 SQL 파일에 모여 있어서 나중에 PostgreSQL 등으로 옮길 때 이 부분만 바꾸면 됩니다.
