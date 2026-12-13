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
| `GET` | `/api/media/{id}/auto-adjust` | 사진 자동 보정 값 계산 → `{"adjust": Adjust, "method": "auto-levels-v1"}` (파일은 안 바뀜) |
| `POST` | `/api/media/{id}/edits` | 편집본 저장 (본문: 편집 내용 JSON) → `201 Media` (새 항목, `sourceId`로 원본 연결) |

```json
{ "id": "UUIDv7", "name": "여행.mp4", "mimeType": "video/mp4", "type": "video", "size": 1048576, "createdAt": "2026-12-13T07:00:00Z" }
```

- `sourceId`: 편집본일 때만 있음 (아래 사진 편집 참고).
- `type`: `video` · `image` · `audio` · `other`. MIME은 확장자와 파일 앞부분으로 서버가 판단합니다.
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

## 구조

```
cmd/server/          진입점 (설정 → DB → 라우터 → 종료 처리)
internal/config/     환경 변수 / .env
internal/db/         SQLite 연결, goose 마이그레이션(migrations/), sqlc 쿼리(queries/ → dbq/)
internal/media/      파일 저장, MIME 판별, 메타데이터 CRUD
internal/imageedit/  사진 편집(회전·자르기·색 보정, EXIF 방향) + 자동 보정 분석
internal/httpapi/    chi 라우터, /api 핸들러
internal/webui/      내장 웹 화면 + SPA fallback
tools/syncweb/       웹 빌드 결과를 internal/webui/dist 로 복사
```

저장 위치: `MEDIA_DIR/originals/YYYY/MM/<id>.<확장자>`. 업로드는 `MEDIA_DIR/tmp`에 먼저 쓰고 끝나면 옮기므로 중간에 끊겨도 깨진 파일이 남지 않습니다.

쿼리를 바꿨다면 `queries/*.sql`을 고친 뒤 [sqlc](https://docs.sqlc.dev/en/latest/overview/install.html)(v1.31 이상)를 설치하고 `go generate ./internal/db`로 `dbq` 코드를 다시 만듭니다. 쿼리가 SQL 파일에 모여 있어서 나중에 PostgreSQL 등으로 옮길 때 이 부분만 바꾸면 됩니다.
