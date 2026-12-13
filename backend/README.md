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
| `BIND_ADDR` | `0.0.0.0` | 관리용 서버가 받을 주소 (IP) |
| `SERVER_PORT` | `8080` | 관리용 서버 포트 (업로드·삭제 포함, 인터넷에 열지 않기) |
| `GALLERY_PORT` | `0` (끔) | 공개 갤러리 서버 포트 (읽기 전용, 인터넷에 여는 쪽) |
| `GALLERY_BIND_ADDR` | `127.0.0.1` | 공개 갤러리 서버가 받을 주소 (IP) |
| `MEDIA_DIR` | `./media` | 원본·파생본 저장 폴더 |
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
| `DELETE` | `/api/media/{id}` | 삭제 → `204` (파생본·공개 목록에서도 지움) |
| `GET` | `/api/media/{id}/thumb.jpg` | 썸네일 (긴 변 640px). 처음 요청할 때 만들고 저장. 못 만드는 형식은 `404 no_preview` |
| `GET` | `/api/media/{id}/display.jpg` | 크게 보기용 (긴 변 2048px) |
| `GET` | `/api/media/{id}/public` | 공개 여부 → `{"public": bool, "item"?: GalleryItem}` |
| `PUT` | `/api/media/{id}/public` | 공개 (파생본을 이때 만듦, 큰 사진은 1초쯤). 사진이 아니면 `422 not_publishable` |
| `DELETE` | `/api/media/{id}/public` | 공개 취소 |
| `GET` | `/api/gallery?limit=&cursor=` | 공개한 사진 목록 (최근 공개 순, 기본 30·최대 100개) → `{"items": GalleryItem[], "nextCursor"}` |
| `GET` | `/api/gallery/{id}` | 공개한 사진 하나 |
| `GET` | `/api/gallery/{id}/thumb.jpg`, `/display.jpg` | 공개한 사진의 파생본 |
| `GET` | `/api/site` | `{"mode": "admin"}` (공개 서버는 `"public"`). 웹 화면이 어떤 화면을 보일지 정할 때 씀 |

```json
{ "id": "UUIDv7", "name": "여행.mp4", "mimeType": "video/mp4", "type": "video", "size": 1048576, "createdAt": "2026-12-13T07:00:00Z" }
```

- `type`: `video` · `image` · `audio` · `other`. MIME은 확장자와 파일 앞부분으로 서버가 판단합니다.
- 오류는 `{"error": {"code": "...", "message": "..."}}` 모양이고, 업로드 크기 초과는 `413`입니다.
- 한 요청에 여러 파일을 올리다 실패하면 그 요청에서 저장한 파일은 모두 되돌립니다.

```json
// GalleryItem: 파일명·촬영 위치는 넣지 않는다. width/height 는 크게 보기용 크기(바로 세운 방향)
{ "id": "UUIDv7", "width": 1365, "height": 2048, "publishedAt": "2026-12-13T07:00:00Z",
  "thumbUrl": "/api/gallery/<id>/thumb.jpg", "imageUrl": "/api/gallery/<id>/display.jpg" }
```

### 공개 갤러리 서버 (`GALLERY_PORT`)

인터넷에는 관리용 서버 대신 이 서버만 엽니다. 로그인 없이 안전하게 공개하려고 서버를 둘로 나눴습니다.

- 라우트가 `/api/health`, `/api/site`, `/api/gallery/...` 뿐입니다. 업로드·삭제·공개 설정·전체 목록·원본(`/content`)은 **라우트 자체가 없어서** 실수로 열릴 수 없고, GET/HEAD 가 아닌 요청은 `405` 입니다.
- 공개한 사진도 원본이 아니라 **파생본만** 나갑니다. 파생본은 EXIF 를 모두 지운 JPEG 이라 촬영 위치(GPS)·기기 일련번호가 새지 않고, 방향은 픽셀에 적용하고 색 프로필(ICC)만 옮깁니다.
- 공개하지 않은 사진은 공개 서버에서 "없음"(`404`)과 구별되지 않습니다.
- 파생본은 공개할 때 만들어 두므로 공개 서버 요청이 무거운 변환을 일으키지 않습니다.
- 캐시: 파생본 `public, max-age=86400` + ETag(304), 목록 60초, 사진 정보 5분. 공개를 취소해도 브라우저·CDN 캐시에서는 최대 하루 남을 수 있습니다.
- 시간 제한을 짧게 둡니다 (헤더 5초, 요청 10초, 응답 2분).
- 웹 화면도 같은 빌드를 내보냅니다. 웹은 `/api/site` 의 `mode` 로 보기 전용 화면을 고르면 됩니다.

파생본은 `MEDIA_DIR/derived/<id>/v<버전>-thumb.jpg`, `-display.jpg` 에 있습니다. 지워도 다시 만들어지므로 백업할 필요는 없습니다.
지금 만들 수 있는 형식은 JPEG, PNG, WebP, GIF(첫 장면)입니다. RAW(ARW 등)·HEIC 는 아직 안 되고, 해당 사진은 공개할 수 없습니다 (`422`).
24MP 사진 한 장에 CPU 1개로 약 1초가 걸리며, 동시에 최대 2장까지만 만듭니다.

## 구조

```
cmd/server/          진입점 (설정 → DB → 라우터 → 종료 처리)
internal/config/     환경 변수 / .env
internal/db/         SQLite 연결, goose 마이그레이션(migrations/), sqlc 쿼리(queries/ → dbq/)
internal/media/      파일 저장, MIME 판별, 메타데이터 CRUD
internal/preview/    사진 파생본 생성 (줄이기, 방향 적용, EXIF 제거) — Go 만 사용
internal/gallery/    파생본 저장·캐시, 공개 목록 (public_media 테이블)
internal/httpapi/    chi 라우터, /api 핸들러 (관리용 New, 공개용 NewPublic)
internal/webui/      내장 웹 화면 + SPA fallback
tools/syncweb/       웹 빌드 결과를 internal/webui/dist 로 복사
```

저장 위치: `MEDIA_DIR/originals/YYYY/MM/<id>.<확장자>`. 업로드는 `MEDIA_DIR/tmp`에 먼저 쓰고 끝나면 옮기므로 중간에 끊겨도 깨진 파일이 남지 않습니다.

쿼리를 바꿨다면 `queries/*.sql`을 고친 뒤 [sqlc](https://docs.sqlc.dev/en/latest/overview/install.html)(v1.31 이상)를 설치하고 `go generate ./internal/db`로 `dbq` 코드를 다시 만듭니다. 쿼리가 SQL 파일에 모여 있어서 나중에 PostgreSQL 등으로 옮길 때 이 부분만 바꾸면 됩니다.
