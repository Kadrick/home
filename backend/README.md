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
| `AUTOTAG_ANALYZERS` | `builtin` | 자동 태깅 분석기 (`builtin`, `command`, `claude`를 쉼표로, `off`=끔). 아래 "자동 태깅" |
| `AUTOTAG_MIN_CONFIDENCE` | `0.5` | 이보다 확신이 낮은 태그는 버림 |
| `AUTOTAG_TIMEOUT_SEC` | `180` | 사진 한 장 분석 제한 시간 |
| `AUTOTAG_COMMAND` | | `command` 분석기로 띄울 명령 |
| `AUTOTAG_CLAUDE_MODEL` | `claude-opus-5-5` | `claude` 분석기 모델 (키는 `ANTHROPIC_API_KEY`) |

상대 경로는 실행한 폴더 기준으로 절대 경로가 되고, 시작 로그에 실제 경로가 찍힙니다.

### 자동 테스트

PR마다 GitHub Actions(`.github/workflows/backend.yml`)가 Windows와 Linux에서 `go vet`, `go test`, cgo 없는 빌드를 돌리고, Linux에서는 race 검사, gofmt, sqlc 생성 코드 최신 여부도 확인합니다.

## API

| 메서드 | 경로 | 설명 |
| --- | --- | --- |
| `GET` | `/api/health` | 상태 확인 |
| `POST` | `/api/media` | 업로드 (multipart, 필드 이름 `files`, 여러 개 가능) → `201 {"items": Media[]}` |
| `POST` | `/api/media?replace={id}[&different=1]` | 파일 하나를 올려 `{id}`를 대치 → `201 {"items": [Media], "replace": {"result", "unpublished"?}}` (아래 같은 이름 대치 참고) |
| `POST` | `/api/media/check-names` | `{"names": [...]}` 중 보관함에 이미 있는 이름 → `{"taken": [...]}` (한 번에 1000개까지) |
| `POST` | `/api/media/compare?name=&size=` | 올리기 전에 파일 앞부분(본문, 최대 128KB)을 이름이 같은 파일과 비교 → `{"media": Media\|null, "kind", "count"}` |
| `GET` | `/api/media?type=&sort=&device=&date=&from=&to=&person=&tag=&limit=&cursor=` | 최신순 목록 → `{"items": Media[], "nextCursor": string\|null}` |
| `GET` | `/api/media/devices?type=` | 촬영 기기별 묶음 → `{"items": Device[]}` |
| `GET` | `/api/media/dates?group=day\|month\|year&type=&device=&limit=&cursor=` | 날짜별 묶음 → `{"items": [{"date","count","coverId"}], "nextCursor"}` |
| `GET` | `/api/media/on-this-day?date=YYYY-MM-DD&type=&limit=` | N년 전 오늘 → `{"date", "years": [{"year","yearsAgo","items": Media[]}]}` |
| `GET` | `/api/media/{id}` | 미디어 정보 |
| `GET` | `/api/media/{id}/content` | 원본 파일. Range 지원(영상 탐색), `?download=1`이면 다운로드 |
| `DELETE` | `/api/media/{id}` | 삭제 → `204` (파생본·공개 목록에서도 지움). 내용이 똑같은 사진이 남아 있으면 편집본 연결과 배운 보정값은 그 사진으로 옮김 |
| `GET` | `/api/media/{id}/thumb.jpg` | 썸네일 (긴 변 640px). 처음 요청할 때 만들고 저장. 못 만드는 형식은 `404 no_preview` |
| `GET` | `/api/media/{id}/display.jpg` | 크게 보기용 (긴 변 2048px) |
| `GET` | `/api/media/{id}/public` | 공개 여부 → `{"public": bool, "item"?: GalleryItem}` |
| `PUT` | `/api/media/{id}/public` | 공개 (파생본을 이때 만듦, 큰 사진은 1초쯤). 사진이 아니면 `422 not_publishable` |
| `DELETE` | `/api/media/{id}/public` | 공개 취소 |
| `GET` | `/api/gallery?limit=&cursor=` | 공개한 사진 목록 (최근 촬영 순, 촬영 시각이 없으면 업로드 시각, 기본 30·최대 100개) → `{"items": GalleryItem[], "nextCursor"}` |
| `GET` | `/api/gallery/{id}` | 공개한 사진 하나 |
| `GET` | `/api/gallery/{id}/thumb.jpg`, `/display.jpg` | 공개한 사진의 파생본 |
| `GET` | `/api/site` | `{"mode": "admin"}` (공개 서버는 `"public"`). 웹 화면이 어떤 화면을 보일지 정할 때 씀 |
| `GET` | `/api/media/{id}/auto-adjust` | 사진 자동 보정 값 계산 → `{"adjust": Adjust, "method": "auto-levels-v1"}` (파일은 안 바뀜) |
| `POST` | `/api/media/{id}/edits` | 편집본 저장 (본문: 편집 내용 JSON) → `201 Media` (새 항목, `sourceId`로 원본 연결) |
| `PUT` | `/api/media/{id}/labels` | 캡션·모델·태그를 통째로 바꿈 `{"caption", "people": [id], "tags": [id]}` → `200 Media` |
| `GET` | `/api/people?sort=name\|count\|recent` | 모델 목록 (사진 수 `mediaCount`, 최근 촬영 `lastAt`) → `{"items": Person[]}` |
| `POST` | `/api/people` | 모델 추가 `{"name", "instagram", "x", "note"}` → `201`. 같은 이름(대소문자 무시)은 `409 duplicate` |
| `GET`/`PUT`/`DELETE` | `/api/people/{id}` | 모델 하나 보기·고치기·지우기 (지워도 사진은 남음) |
| `GET` | `/api/tags?kind=` | 태그 목록 (사진 수 `mediaCount`) → `{"items": Tag[]}` |
| `POST` | `/api/tags` | 태그 추가 `{"kind", "name", "parentId"}` → 새로 만들면 `201`, 이미 있으면 `200` 으로 그 태그 |
| `PUT`/`DELETE` | `/api/tags/{id}` | 태그 이름(캐릭터면 작품도) 고치기·지우기 |
| `GET` | `/api/recommendations/random?type=&device=&exclude=&person=&tag=` | 무작위 추천 하나 → `{"item": Media, "contentUrl": string}` |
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
- `width`·`height`: 파일의 실제 픽셀 크기(방향을 바로잡기 전). JPEG·PNG·GIF·WebP 는 파일 머리에서 읽고(편집본은 EXIF 크기 값이 원본 그대로라 믿지 않음), 그 밖의 형식(HEIC·RAW)은 EXIF 값입니다. 추출 규칙이 바뀐 2판(`meta_version` 2)이라 서버를 켜면 예전 파일도 다시 읽습니다.

### 같은 이름 대치

카메라 파일 이름은 번호가 한 바퀴 돌면 다시 나오므로, 이름이 같아도 같은 사진인지 따로 봅니다. 한글 이름은 합쳐 쓴 것과 풀어 쓴 것(macOS)을 같은 이름으로 봅니다.

| `kind` | 뜻 | 대치하면 |
| --- | --- | --- |
| `same` | 내용이 같은 파일 | 있던 것을 그대로 둠 (`result: "identical"`) |
| `sameShot` | 촬영 시각과 기기가 같은 사진 | 캡션·모델·태그, 공개, 편집본 연결을 새 파일로 옮김. 자동 보정이 배우던 보정값은 두 사진의 색도 거의 같을 때만 옮김 |
| `unknown` | 촬영 정보가 없어 모름 | 캡션·모델·태그만 옮기고 비공개로 바꿈 |
| `different` | 촬영 시각이나 기기가 다른 사진 | `different=1`일 때만 옛 사진을 지우고, 아무것도 옮기지 않음. 없으면 둘 다 둠 (`result: "kept"`) |

- 대치한 미디어는 `id`와 업로드 시각이 새로 정해집니다. 새 파일을 다 저장한 뒤에 옛 파일을 지우므로, 올리다 끊겨도 옛 파일은 남습니다.
- 이어받지 못하는 편집본과 보정값은, 옛 사진과 내용이 똑같은 사진이 보관함에 또 있으면 그 사진으로 옮깁니다.
- `unpublished: true`면 공개 중이던 사진이 비공개로 바뀐 것입니다.
- 웹은 올리기 전에 `check-names`와 `compare`로 확인해 대치·둘 다 두기·건너뛰기를 묻습니다. 최종 판단은 파일 전체를 받은 서버가 다시 합니다.

### 사진 정리 (목록 옵션과 묶음)

- `sort=uploaded`(기본): 업로드 최신순. `sort=taken`: 촬영 최신순, 촬영 시각이 없는 파일은 업로드 시각을 씁니다.
- `device=`: `/api/media/devices`의 `id`. 기기를 모르는 파일은 `device=unknown`.
- `date=2024`, `date=2024-05`, `date=2024-05-01`: 그 연·월·일. `from=`/`to=`로 범위(양 끝 포함)도 됩니다. `/api/media/dates`의 `date`를 그대로 넣으면 됩니다.
- 날짜 묶음·필터의 기준은 촬영 시각(없으면 업로드 시각을 서버 시간대로 바꾼 값)입니다.
- `coverId`는 묶음의 대표 미디어(가장 최근 사진, 사진이 없으면 가장 최근 미디어)입니다.
- `on-this-day`는 지난 해들의 같은 날(월-일)에 찍은 미디어를 최근 해부터 묶어 줍니다. `date`를 빼면 서버 기준 오늘입니다.
- 이 기능 전에 올린 파일은 서버를 시작할 때 백그라운드로 촬영 정보를 채웁니다.
- 편집본은 원본의 촬영 시각을 그대로 갖습니다. EXIF 가 빠지는 PNG·WebP 로 저장해도 같고, 예전에 저장한 편집본은 서버를 시작할 때 채웁니다.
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
- 다른 사이트(블로그 등)의 스크립트에서도 `fetch`로 부를 수 있게 `/api/gallery/...` 응답에 `Access-Control-Allow-Origin: *` 를 붙입니다. 관리용 서버에는 붙이지 않습니다.
- 시간 제한을 짧게 둡니다 (헤더 5초, 요청 10초, 응답 2분).
- 웹 화면도 같은 빌드를 내보냅니다. 웹은 `/api/site` 의 `mode` 로 보기 전용 화면을 고르면 됩니다.

파생본은 `MEDIA_DIR/derived/<id>/v<버전>-thumb.jpg`, `-display.jpg` 에 있습니다. 지워도 다시 만들어지므로 백업할 필요는 없습니다.
지금 만들 수 있는 형식은 JPEG, PNG, WebP, GIF(첫 장면)입니다. RAW(ARW 등)·HEIC 는 아직 안 되고, 해당 사진은 공개할 수 없습니다 (`422`).
24MP 사진 한 장에 CPU 1개로 약 1초가 걸리며, 동시에 최대 2장까지만 만듭니다.

### 사진 편집

원본은 절대 바꾸지 않고, 편집 결과를 새 미디어로 저장합니다 (`sourceId` = 편집에 쓴 원본 id, 원본을 지우면 연결만 끊기고 편집본은 남음).

```json
{
  "rotate": 90,
  "flipH": false,
  "crop": { "x": 0.1, "y": 0, "width": 0.8, "height": 1 },
  "adjust": { "brightness": 0.1, "contrast": 0.2, "saturation": 0.1, "warmth": -0.05 },
  "frame": { "background": "white", "position": "bottom", "align": "center", "padding": 1, "camera": "Sony ILCE-7M4", "lens": "FE 24-70mm F2.8 GM II", "settings": "35mm  f/2.8  1/250s  ISO 200", "font": "barlow", "textScale": 1 },
  "resize": { "width": 1080, "height": 1350 },
  "output": { "format": "webp", "quality": 85 }
}
```

- 적용 순서: EXIF 방향 바로잡기 → 리터치(`retouch`) → 배경 정리(`background`) → 시계 방향 회전(`0/90/180/270`) → 좌우 반전 → 자르기(회전·반전한 이미지 기준 0~1 비율) → 크기 바꾸기 → 전문 보정(`grade`) → 색 보정(`adjust`) → EXIF 프레임.
- `resize`(선택): 자른 사진을 정확히 이 픽셀 크기로 바꿉니다(Catmull-Rom, 키우기도 됨). 한 변 1~16000, 전체 1억 2천만 화소까지. 프레임은 바꾼 사진 바깥에 둘러지므로 최종 크기는 프레임만큼 큽니다. 비율이 자른 영역과 다르면 늘어나므로 웹은 비율을 맞춰서 보냅니다("픽셀 크기로 자르기", "긴 변 맞추기").
- `output`(선택): 저장 형식 `jpeg`·`png`·`webp`, `quality` 1~100(0·생략은 기본값 JPEG 92, WebP 90, PNG 는 무시). 없으면 예전처럼 PNG 는 PNG, 나머지는 JPEG 92. WebP 는 libwebp 를 Go 로 옮긴 `github.com/gen2brain/webp`로 만들고(cgo 없음, 시스템에 libwebp 가 있으면 그걸 씀), PNG·WebP 에는 EXIF·색 프로필이 들어가지 않습니다. 투명한 PNG 를 JPEG 로 바꾸면 흰 바탕에 얹습니다. 형식이나 크기만 바꿔도(색·자르기 없이) 새 편집본이 됩니다.
- `frame`(선택): 사진 둘레에 테두리를 두고 촬영 정보를 적습니다.
  - `background`(프레임 종류): `white`, `black`, `none`. `none`은 테두리 없이 사진 가장자리를 살짝 어둡게 하고 그 위에 흰 글자를 얹습니다.
  - `position`(정보 위치): `bottom`(기본, 사진 아래 띠), `top`(사진 위 띠), `none`(글자 없이 테두리만). 테두리도 글자도 없는 조합은 `invalid_edit`입니다.
  - `align`(정렬): `center`(기본), `left`, `right`, `split`(왼쪽 카메라·렌즈, 오른쪽 촬영 값). 예전 `style`(`classic`=center, `split`)도 `align`이 없을 때 읽습니다.
  - `padding`(테두리 두께 배율): `0~3`, 기본 1(사진 긴 변의 3%). 0이면 테두리 없이 글자 띠만 붙습니다.
  - `font`는 `barlow`(기본)·`serif`(Crimson Text)·`mono`(IBM Plex Mono)·`go`, `textScale`은 글자 크기 배율 `0.5~2`(기본 1, 글자는 사진 긴 변의 1.6%·1.25%이고 띠 높이도 같이 바뀜).
  - 글자는 웹이 사진의 EXIF로 채워 보내고 사용자가 고칠 수 있습니다. 글꼴 파일은 `internal/imageedit/fonts/`와 `web/src/assets/fonts/`에 같은 파일이 있고(테스트로 확인), 영문·숫자·기호만 찍히고 한글 등은 빠집니다. 배치 계산은 `web/src/lib/edit/frame.ts`와 같습니다.
- `adjust` 값은 모두 `-1~1`, `0`이면 그대로. 색 계산식은 웹 미리보기(`web/src/lib/edit/colorMatrix.ts`)와 같아서 미리보기와 저장 결과의 색이 같습니다.
- `grade`(선택): 전문 보정. 슬라이더는 `-1~1`이고 생략하면 `0`입니다. `adjust`와 따로 두어서 예전 편집본의 네 값은 뜻이 바뀌지 않습니다. 자동 보정 학습기는 `grade`도 함께 배웁니다.
  - 빛: `exposure`(1 = +2 EV), `highlights`, `shadows`, `whites`, `blacks`. 색: `tint`(+ 자홍, - 초록), `vibrance`. 디테일: `texture`(피부결), `clarity`, `sharpness`(`0~1`), `vignette`(- 어둡게).
  - `curves`: `rgb`·`r`·`g`·`b` 톤 곡선. 각각 `{"x","y"}`(0~1) 점 2~16개, `x`가 커지는 순서.
  - `mixer`: 색상별 `{"hue","saturation","luminance"}`. 키는 `red`·`orange`·`yellow`·`green`·`aqua`·`blue`·`purple`·`magenta`. 피부색은 대부분 `orange`입니다.
  - 계산식은 `internal/imageedit/grade.go`와 `web/src/lib/edit/grade.ts`가 같아야 하고, 두 쪽 테스트가 `internal/imageedit/testdata/grade.json`의 같은 정답을 확인합니다. 식을 바꾸면 `go test ./internal/imageedit -run Shared -update-grade`로 정답을 다시 만듭니다.
- `retouch`(선택): 리터치 브러시 획의 목록(순서대로 적용). 한 획은 `{"tool":"heal","points":[[0.41,0.32]],"radius":0.007,"strength":1,"offset":[0.03,-0.01]}` 모양입니다.
  - `tool`: `heal`(잡티 지우기. 깨끗한 곳의 결을 옮기고 색은 둘레에 맞춤), `clone`(복제 도장. 그대로 옮김), `smooth`(피부 부드럽게. 가는 결과 뚜렷한 경계는 두고 얼룩만 고르게 함). AI 모델은 쓰지 않습니다.
  - 좌표는 회전하기 전 원본의 0~1 비율이라 나중에 돌리거나 잘라도 어긋나지 않습니다. `radius`는 긴 변에 대한 비율(최대 0.15), `strength`는 0 초과 1 이하, `offset`은 `heal`·`clone`이 픽셀을 가져올 거리입니다. `heal`의 `offset`은 웹이 자동으로 찾아 보냅니다.
  - 획 1000개, 한 획에 점 500개, 모두 합쳐 점 20000개까지입니다. 자동 보정 학습기는 `retouch`를 보지 않습니다.
  - 계산식은 `internal/imageedit/retouch.go`와 `web/src/lib/edit/retouch.ts`가 같아야 하고, 두 쪽 테스트가 `testdata/retouch.json`의 같은 정답을 확인합니다. 식을 바꾸면 `go test ./internal/imageedit -run Shared -update-retouch`로 다시 만듭니다.
- `background`(선택): 인물은 그대로 두고 배경만 바꿉니다. `{"mask":"<base64 PNG>","blur":0.5,"mute":0.5,"brightness":0}` 모양이고, `blur`(흐리기)·`mute`(색 누르기, 튀는 색일수록 많이)는 0~1, `brightness`는 -1~1 입니다.
  - `mask`는 회전하기 전 사진 전체를 덮는 PNG(한 변 2048 픽셀까지, 사진과 크기가 달라도 됨)로 빨강이 인물, 초록이 지울 자리입니다. 지울 자리는 둘레 배경 색으로 메웁니다.
  - `mask`는 사본의 편집 기록에 남기지 않습니다(목록을 읽을 때마다 딸려 오는 수백 KB를 피하려고). 세 값은 남습니다.
  - 계산식은 `internal/imageedit/background.go`와 `web/src/lib/edit/background.ts`가 같아야 하고, 두 쪽 테스트가 `testdata/background.json`의 같은 정답을 확인합니다. 식을 바꾸면 `go test ./internal/imageedit -run Shared -update-background`로 다시 만드세요.
- `GET /api/media/{id}/subject.png`: 사진에서 인물이 흰색인 흑백 PNG를 만듭니다. 웹이 `background.mask`를 만들 때 씁니다. 설치하지 않았으면 `409 cutout_off`, 너무 오래 걸리면 `504 cutout_timeout`, 실패하면 `502 cutout_failed` 입니다.
  - `home cutout install`이 `tools/cutout/`(Python + onnxruntime)을 설치하고 `CUTOUT_COMMAND`를 채웁니다. Windows 는 DirectML 로 그래픽카드를 쓰고, 못 쓰면 CPU 로 돕니다. `CUTOUT_DEVICE=cpu`면 늘 CPU 입니다 (웹 서버 화면의 "연산 장치"에서도 고름).
  - 모델은 첫 사진 때 메모리에 올리고, 5분 쉬면 내려서 그래픽 메모리를 비웁니다.
- JPEG·PNG·WebP만 편집할 수 있습니다 (그 외 `415 unsupported_image`). `output`이 없으면 PNG는 PNG(투명도 유지)로, 나머지는 JPEG(품질 92)로 저장합니다.
- 원본이 JPEG면 EXIF(촬영일, 카메라)와 색 프로필을 편집본에 그대로 옮기고 방향 값만 1로 바꿉니다.
- 자동 보정(`auto-levels-v1`)은 히스토그램 분석입니다: 색 틀어짐(회색 세계 가정) → 색온도, 밝기 분포 양 끝 펴기 → 대비·밝기, 흐린 색 → 채도. 아래 학습기를 켜면 이 값에 "내가 보통 더 고치는 만큼"을 더합니다.
- 큰 사진은 한 장에 수백 MB 메모리를 쓰므로 편집은 동시에 2개까지만 돌립니다. 1억 2천만 화소가 넘으면 `413 image_too_large`.

#### 내 편집을 배우는 자동 보정 (`AUTOADJUST=command`)

`GET /api/media/{id}/auto-adjust` → `{"adjust":{...},"method":"personal-v1","samples":42}` (`Cache-Control: no-store`)

- 학습 재료는 이미 저장된 편집본입니다: 원본 사진 → 내가 저장한 최종 슬라이더 값. 원본마다 가장 최근 편집 하나만 쓰고, 색을 바꾸지 않은 편집(자르기·프레임만)은 뺍니다.
- 모델(`tools/autoadjust/`, Python + numpy·Pillow)은 자동 레벨을 적용한 사진의 밝기·색·피부색 통계 25개로 "자동 레벨 값에서 얼마나 더 고치는지"를 배웁니다. ridge 회귀 + 비슷한 사진(kNN)이고, 편집이 3장 미만이면 자동 레벨 그대로, 적을수록 학습 값을 덜 믿습니다. 학습은 CPU 로 수백 장에 몇 초입니다.
- 전문 보정(`grade`)도 배웁니다. 서버가 노출·하이라이트·색상별·곡선 등을 이름 붙은 숫자로 펴서(`internal/imageedit/gradevector.go`) 넘기고, 편집 3장 이상에서 쓴 항목만 출력에 넣습니다. 추천에 있으면 응답에 `grade`가 붙습니다. 슬라이더를 새로 만들면 `sliderFields`에 한 줄만 더하면 됩니다.
- 배경 정리 값(`background` 의 `blur`·`mute`·`brightness`)도 같은 방식으로 배우고, 0.05 이상일 때만 응답에 `background`가 붙습니다. 인물 마스크는 사진마다 달라서 배우지 않습니다. 웹은 추천을 받으면 인물을 찾아 배경까지 정리하고, 이미 배경을 손보고 있으면 건드리지 않습니다. 색은 그대로 두고 배경만 정리한 편집은 배우지 않습니다.
- 기본 성향 `skin-bright`는 전문 보정으로 피부(주황·빨강·노랑)를 밝고 맑게 합니다. 피부가 보이는 사진에만 걸리고, 편집이 쌓일수록 내 취향으로 바뀝니다.
- 사진 태그(자동 분류·캐릭터·작품·행사·일반)와 모델 이름도 함께 배웁니다. 예: 코스프레는 밝게, 풍경은 진하게. 편집이 10장 이상이고, 붙은 편집과 안 붙은 편집이 각각 3장 이상인 태그만 후보입니다. 색만 본 모델과 교차 검증으로 비교해 오차가 3% 넘게 줄 때만 쓰고, 태그가 없는 사진은 색만으로 추천합니다. 쓰고 있는 태그는 status 의 `tags`, 색만 봤을 때의 오차는 `metrics.colorMae` 에 나옵니다.
- 사진의 주제는 자동 분류 태그로 나눠 따로 배웁니다: 인물(`portrait`·`group`·`cosplay`, 모델이나 캐릭터를 단 사진), 풍경(`landscape`·`cityscape`·`architecture`), `food`, `animal`, `plant`, `vehicle`. 편집이 3장 미만인 주제에는 배운 값도 기본 성향도 쓰지 않고 자동 레벨만 씁니다(인물은 기본 성향까지). 그래서 인물 사진만 배운 상태에서 풍경 사진에 피부 보정을 권하지 않습니다. 주제를 알 수 없는 편집은 모든 주제에 함께 쓰고, 주제를 알 수 없는 사진은 전체 편집에서 배운 값으로 추천합니다. 주제별 편집 수는 status 의 `subjects`(`{"people":13}`)에 나옵니다.
- 배운 사진의 태그가 나중에 붙거나 바뀌면 1분 안에 저절로 다시 배웁니다(자동 분류가 업로드보다 늦게 끝나므로).
- 색을 바꾼 편집을 `AUTOADJUST_RETRAIN_EVERY`(기본 5)개 저장할 때마다, 그리고 서버를 켰을 때 못 배운 편집이 있으면 뒤에서 다시 학습합니다.
- `GET /api/auto-adjust/status`: `{"mode","method","samples"(배운 편집 수),"available"(지금 쓸 수 있는 편집 수),"training","trainedAt","metrics":{"folds","baselineMae","modelMae"}}`. `metrics`는 편집 6장부터 나오는 교차 검증 결과로, 처음 보는 사진에서 자동 레벨과 학습한 추천이 내 최종값과 평균 얼마나 다른지(슬라이더 -1~1 기준, 화면 값은 ×100)입니다. `modelMae`가 `baselineMae`보다 작으면 학습이 도움이 되고 있다는 뜻입니다.
- `POST /api/auto-adjust/train`: 바로 다시 학습하고 상태를 돌려줍니다. 학습 중이면 `409 training`, 학습기가 꺼져 있으면 `409 autoadjust_builtin`.
- 학습기가 없거나 죽거나 `AUTOADJUST_TIMEOUT_SEC`(기본 30초) 안에 답하지 않으면 자동 레벨 값을 그대로 돌려줍니다. 모델 파일은 `DATA_DIR/autoadjust/model.json`(JSON, 지우면 처음부터 다시 배움)이고 사진은 서버 밖으로 나가지 않습니다.
- 켜는 법: 서비스로 설치한 PC에서는 관리자 터미널에서 `home autoadjust install` 한 번이면 Python 환경·설정까지 끝나고, 이미 저장한 편집부터 배웁니다. 개발용은 `pip install -r backend/tools/autoadjust/requirements.txt` 후 `.env`에 `AUTOADJUST=command`, `AUTOADJUST_COMMAND=py backend/tools/autoadjust/autoadjust.py`(Linux는 `python3 ...`).

##### 처음 정답을 Claude 에게 받기 (`AUTOADJUST_TEACHER=claude`)

사진 몇 장을 Claude 에게 맡겨 "이렇게 보정하면 좋겠다"는 슬라이더 값을 받아 처음 정답(시드)으로 배웁니다. 편집 화면에 "Claude에게 10장 맡기기" 버튼이 생깁니다. 이미 편집한 사진이 있어도 쓸 수 있고, 정답을 한 번 받으면 사라집니다.

- `POST /api/auto-adjust/bootstrap` 본문(선택) `{"count":10}`(최대 50) 또는 `{"ids":["..."]}` → `202` 진행 상황. 뒤에서 돌고, 진행은 status 의 `bootstrap`(`running`, `total`, `done`, `failed`, `error`)에 있습니다. 끝나면 바로 학습합니다.
- 고르는 사진: 촬영순 최근 300장 중 아직 편집하지도 정답을 받지도 않은 JPEG·PNG·WebP 원본에서 고르게 띄엄띄엄 (한 행사에 몰리지 않게).
- Claude 에게는 공개 갤러리와 같은 EXIF(위치 등)를 지운 파생본(긴 변 2048px)과 자동 레벨 값, 슬라이더 식, 내 취향(`AUTOADJUST_TEACHER_STYLE`)을 보내고, 구조화된 JSON(기본 보정 4개 값 + 전문 보정 `grade` + 한 줄 이유)을 받습니다. 모델은 `AUTOADJUST_TEACHER_MODEL`(기본 `claude-opus-5-5`), 거절되면 서버 쪽 대체 모델로 다시 처리합니다.
- 정답은 `DATA_DIR/autoadjust/seeds.json`에 남습니다. `GET /api/auto-adjust/seeds`로 보고(`sourceId`, `name`, `adjust`, `grade`, `baseline`, `reason`, `origin`), 마음에 안 들면 `DELETE /api/auto-adjust/seeds/{id}`로 지웁니다(다음 학습부터 빠짐). 같은 사진을 내가 편집하면 내 편집이 이깁니다.
- 보정값 파일(JSON): `GET /api/auto-adjust/answers`는 내가 저장한 편집(사진마다 가장 최근 것)과 처음 정답의 보정값을 모두 내려주고, `POST /api/auto-adjust/answers`는 그 파일을 처음 정답으로 가져옵니다(최대 5000장). 웹에서는 올리기 화면의 "보정값 올리기"(사진과 함께 놓으면 사진을 다 올린 뒤에 넣음)나 서버 화면 → 자동 보정의 "보정값 내보내기"·"보정값 가져오기"이고, 편집 화면에서는 사진 한 장의 값을 같은 형식으로 저장하고 불러옵니다. 모양은 `{"items":[{"mediaId","name","sha256","look","adjust","grade","background","reason","origin"}]}`입니다. Claude 와의 대화에 사진을 올려 받은 값도 이렇게 넣을 수 있습니다(`AUTOADJUST_TEACHER` 없이도 됨).
- 가져올 때 서버에 있는 같은 사진을 사진 id → 파일 내용(`sha256`) → 이름과 생김새 → 생김새(`look`: 8×8칸 평균 RGB, base64) 순으로 찾습니다. 사진을 먼저 올려 두어야 하고, 못 찾은 것은 응답의 `missing`에 이름이 나옵니다.
- 학습기가 꺼져 있으면 `409 autoadjust_builtin`(보정값 가져오기는 저장만 해 두고 설치한 뒤에 배움), Claude 가 꺼져 있으면 `409 no_teacher`, 이미 도는 중이면 `409 bootstrapping`, 고를 사진이 없으면 `409 no_candidates`.
### 무작위 추천 (벽걸이 디스플레이 등)

- `type` 기본값은 `image`. 이미지는 브라우저가 바로 띄울 수 있는 형식(JPEG, PNG, WebP, GIF, AVIF, BMP)만 고르고 RAW, HEIC, SVG는 뺍니다. `device`(영문·숫자·`.`·`_`·`-`, 64자 이하)를 주면 그 기기에 최근 보낸 20개는 다시 주지 않고,
  다 돌면 기록을 비우고 직전 것만 피해서 새 바퀴를 시작합니다. 사진이 적어도 같은 사진이 연달아 나오지 않습니다(한 장뿐일 때 제외).
- 기기별 기록은 메모리에만 있어 서버를 다시 켜면 사라집니다. 서버에 기록을 두기 싫으면 `exclude=id1,id2`(최대 100개)로 직접 빼도 됩니다.
- 응답은 `Cache-Control: no-store`. 추천할 미디어가 없으면 `404 no_media`.
- 가장 단순한 디스플레이 쪽 사용: `<img src="/api/recommendations/random/content?device=wall">`를 일정 간격으로 다시 불러오기.

### 자동 태깅

사진을 올리면 백그라운드에서 분석해 `portrait`, `landscape`, `cosplay` 같은 기본 분류 태그를 붙입니다. 결과는 태그 목록에 `kind=category`, `source=auto` 로 들어가고(다시 분석하면 자동 태그만 새 결과로 바뀜, 직접 단 태그·지운 자동 태그는 그대로), 분석 원본 결과는 `/analysis` 로 볼 수 있습니다. 큐는 DB(`media_analysis`)에 있어서 서버를 껐다 켜도 이어서 하고, 처음 켤 때 예전 사진도 분석합니다. 실패한 사진은 서버를 다시 켤 때 3번까지 다시 시도합니다.

- 태그 목록(고정 영어 slug, 화면 이름은 웹이 번역): `portrait` `group` `cosplay` `landscape` `cityscape` `architecture` `food` `animal` `plant` `vehicle` `indoor` `outdoor` `night` `monochrome` (`internal/autotag/vocab.go`)
- 분석기(어댑터)는 `autotag.Analyzer` 인터페이스(`Name`, `Analyze`)만 구현하면 붙습니다. 여러 개를 켜면 결과를 합치고 같은 태그는 확신이 높은 쪽을 씁니다.
  - `builtin`: 순수 Go 색 통계로 `monochrome`, `night`만. 기본값.
  - `command`: 로컬 프로그램을 한 번 띄워 두고 JSON 한 줄씩 주고받습니다. 기본 제공 [tools/autotag/clip_tagger.py](tools/autotag/clip_tagger.py)는 CLIP 제로샷 분류로 인물·풍경 등을 고르고, 직접 고친 태그를 배웁니다. 서비스로 설치한 PC에서는 관리자 터미널에서 `home autotag install` 한 번이면 Python 환경·모델·설정까지 끝납니다 (개발용은 `pip install -r tools/autotag/requirements.txt`). 프로토콜은 `internal/autotag/command.go` 주석 참고.
  - `claude`: Claude API 로 사진을 보내 분류합니다 (구조화 출력으로 태그 목록 안에서만 답함). 사진 한 장마다 요금이 듭니다.
- **직접 고친 태그 배우기** (`command`, [tools/autotag/learn.py](tools/autotag/learn.py)): 직접 단 분류 태그는 정답 1, 지운 자동 태그는 0으로 씁니다. CLIP은 그대로 두고 태그마다 CLIP 판단에 더할 보정값(로지스틱 회귀)만 배우며, 정답 일부를 숨기고 시험해서 CLIP보다 나아진 태그만 씁니다. 태그마다 정답이 4개는 있어야 합니다. 정답이 10개 바뀔 때마다, 그리고 서버를 켤 때 바뀐 것이 있으면 저절로 다시 배웁니다. 결과는 `DATA_DIR/autotag/learned.json`, 다시 계산하지 않으려고 저장하는 사진 특징은 `learned-vectors.npz`에 둡니다 (둘 다 지워도 DB의 태그로 다시 만들어짐).
- 배운 결과는 새로 올린 사진부터 쓰입니다. 예전 사진은 웹 서버 화면의 "전체 다시 분석"으로 다시 붙입니다.
- 일부 분석기만 실패하면 되는 분석기의 태그는 붙이고 `failed`로 남깁니다. 이전 자동 태그는 지우지 않습니다.
- 분석에는 원본이 아니라 EXIF(GPS 포함)를 지운 크게 보기용 파생본을 씁니다. 외부 API 로 위치 정보가 나가지 않습니다.
- 브라우저용 파생본을 못 만드는 형식(RAW, HEIC 등)은 `skipped`.

| 메서드 | 경로 | 설명 |
| --- | --- | --- |
| GET | `/api/ai` | AI 모델 상태: `{gpu{name,memoryMB,driver} 또는 null, models[{id, state(off·idle·loading·ready·error), setting, choice, runtime{device, deviceName, reason(cpu_build·no_gpu·gpu_failed), detail, library, model, photoMs}, error}], canSetupGpu, setup{running, step, error}, canClean}` |
| POST | `/api/ai/gpu` | `home autotag install`로 설치한 태깅 AI를 GPU용으로 바꾸기 → `202`. 시험까지 성공하면 설정을 바꾸고 서버가 다시 시작됨. `409`: `no_gpu`, `autotag_not_installed`, `disk_space`, `gpu_setup_running` |
| GET | `/api/ai/files` | `home … install`로 설치한 Python 환경과 AI 모델: `{items[{id, tool, kind(env·model·leftover), path, bytes, used, broken, recent, removable, python, pythonHome}]}`. 크기를 재고 실행해 보므로 몇 초 걸릴 수 있음 |
| POST | `/api/ai/files/remove` | `{"ids":["autotag/venv"]}` 지우기 → `{"freed": 바이트}`. 쓰는 중이거나 10분 안에 바뀐 것이 섞여 있으면 아무것도 지우지 않음. `409`: `ai_files_changed`, `ai_files_failed`, `gpu_setup_running`, `ai_files_off` |
| GET | `/api/autotag` | `{enabled, analyzer, vocabulary, counts{pending,done,failed,skipped}, lastError, learning{supported, training, labels, learned{labels, tags, trainedAt, metrics{tested,before,after}}, error}}` |
| POST | `/api/autotag/reanalyze` | 모든 사진을 다시 분석 → `202 {"queued": n}` (꺼져 있으면 `409 autotag_disabled`) |
| POST | `/api/autotag/train` | 직접 고친 태그를 지금 배우기 → `202` (`409 autotag_no_learner`: command 분석기 꺼짐, `409 autotag_no_labels`: 정답 없음) |
| GET | `/api/media/{id}/analysis` | `{mediaId, status(none\|pending\|done\|failed\|skipped), analyzer, labels[{tag,confidence,analyzer}], error, updatedAt}` |
| POST | `/api/media/{id}/analysis` | 다시 분석 → `202` (사진이 아니면 `400 not_image`, 꺼져 있으면 `409 autotag_disabled`) |

### 모델·캡션·태그 (사진 정리 라벨)

- **모델**(촬영한 인물)은 태그와 따로 둡니다: 활동명, 인스타그램·X 아이디(`@아이디`나 프로필 주소를 넣어도 아이디만 저장), 메모. 사진 한 장에 여러 명(합사) 가능, 순서 유지.
- **캡션**은 사진마다 자유 글 한 칸입니다 (`Media.caption`, 2000자까지).
- **태그**는 종류(`kind`)가 있습니다: `event` 행사, `work` 작품(게임·애니), `character` 캐릭터(`parentId` 로 작품), `general` 자유 태그, `category` 자동 분류용 영어 slug(`portrait`, `landscape` ...).
- `tag=` 로 거를 때 작품 태그를 주면 그 작품의 캐릭터가 붙은 사진도 나옵니다. `person=` 과 같이 쓰면 둘 다 맞는 것만.
- 태그 출처 `source`: `manual`(직접) / `auto`(자동 태깅, `confidence`·`analyzer` 포함). 사용자가 자동 태그를 빼면 숨겨 두고(`rejected`) 분석기를 다시 돌려도 붙지 않습니다. 직접 단 태그는 분석기가 바꾸지 않습니다.
- 편집본은 원본의 캡션·모델·직접 단 태그를 이어받습니다.
- 공개 갤러리(`GalleryItem`)에는 `caption`, `people`(이름·인스타·X, 크레딧용), 행사·작품·캐릭터·일반 태그가 나갑니다. 자동 분류 태그, 출처, 모델 메모는 나가지 않습니다.

```json
// Media 에 붙는 값
{ "caption": "코믹월드 2일차 야외",
  "people": [{ "id": "...", "name": "하루", "instagram": "haru.cos", "x": "" }],
  "tags": [{ "id": "...", "kind": "character", "name": "호시노", "parentId": "...", "parentName": "블루 아카이브", "source": "manual" },
           { "id": "...", "kind": "category", "name": "portrait", "source": "auto", "confidence": 0.82, "analyzer": "heuristic" }] }
```

### 매일 백업 (`BACKUP_URL`)

메인 PC 의 DB 사본과 새 원본을 다른 PC(같은 실행 파일을 `ROLE=backup` 으로 설치)에 매일 보냅니다. 설정과 되살리기는 [docs/backup.md](../docs/backup.md).

| 메서드 | 경로 | 설명 |
|---|---|---|
| GET | `/api/backup` | `{enabled, target, schedule, running, nextRun, lastSuccess, lastRun, lastError, originals, snapshots}` |
| POST | `/api/backup/run` | 지금 백업 (202). 꺼져 있으면 409 `backup_off`, 진행 중이면 409 `backup_running` |

코드는 `internal/backup`: `Runner`(한 번 백업), `Scheduler`(매일·재시도), `Receiver`(받는 쪽 HTTP, 토큰 확인·SHA-256 확인 후 저장).

## 구조

```
cmd/server/          진입점 (설정 → DB → 라우터 → 종료 처리)
internal/config/     환경 변수 / .env
internal/db/         SQLite 연결, goose 마이그레이션(migrations/), sqlc 쿼리(queries/ → dbq/)
internal/media/      파일 저장, MIME 판별, 메타데이터 CRUD, 사진 정리(촬영순·기기별·날짜별)
internal/exifmeta/   사진 EXIF 읽기 (JPEG, PNG, HEIC, TIFF RAW). exiftest/ 는 테스트용 사진 생성기
internal/preview/    사진 파생본 생성 (줄이기, 방향 적용, EXIF 제거) — Go 만 사용
internal/gallery/    파생본 저장·캐시, 공개 목록 (public_media 테이블)
internal/imageedit/  사진 편집(회전·자르기·색 보정, EXIF 방향) + 자동 보정 분석
internal/toolfiles/  실행 파일에 담은 Python 프로그램을 폴더에 풀어 놓기 (자동 태깅·보정 공용)
internal/autoadjust/ 자동 보정 추천: 자동 레벨 또는 내 편집을 배우는 Python 학습기 연결(command)·재학습
internal/cutout/     사진에서 인물 가려내기: Python 프로그램을 필요할 때 띄우고 쉬면 끝냄
internal/httpapi/    chi 라우터, /api 핸들러 (관리용 New, 공개용 NewPublic)
internal/aidevice/   AI 모델의 연산 장치: 설정 값, NVIDIA GPU 찾기, 실행 상태
internal/autotag/    업로드 사진 자동 태깅: 분석기 어댑터(builtin·command·claude), 분석 큐(media_analysis)
internal/catalog/    모델·캡션·태그 (자동 태깅도 EnsureTag/AttachAutoTag 로 같은 표를 씀)
internal/recommend/  추천(지금은 기기별 최근 기록을 피하는 무작위)
internal/webui/      내장 웹 화면 + SPA fallback
tools/syncweb/       웹 빌드 결과를 internal/webui/dist 로 복사
tools/autotag/       자동 태깅 분석기 (Python: CLIP + 직접 고친 태그 배우기). 실행 파일에 담겨 home autotag install 이 풀어 놓음
tools/autoadjust/    자동 보정 학습기 (Python: 색 통계 특징 + ridge·kNN, 모델은 JSON). 실행 파일에 담겨 home autoadjust install 이 풀어 놓음
tools/cutout/        인물 분리 (Python: onnxruntime + BiRefNet·IS-Net). 실행 파일에 담겨 home cutout install 이 풀어 놓음
```

저장 위치: `MEDIA_DIR/originals/YYYY/MM/<id>.<확장자>`. 업로드는 `MEDIA_DIR/tmp`에 먼저 쓰고 끝나면 옮기므로 중간에 끊겨도 깨진 파일이 남지 않습니다.

쿼리를 바꿨다면 `queries/*.sql`을 고친 뒤 [sqlc](https://docs.sqlc.dev/en/latest/overview/install.html)(v1.31 이상)를 설치하고 `go generate ./internal/db`로 `dbq` 코드를 다시 만듭니다. 쿼리가 SQL 파일에 모여 있어서 나중에 PostgreSQL 등으로 옮길 때 이 부분만 바꾸면 됩니다.
