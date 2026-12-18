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
| `GET` | `/api/media?type=&sort=&device=&date=&from=&to=&limit=&cursor=` | 최신순 목록 → `{"items": Media[], "nextCursor": string\|null}` |
| `GET` | `/api/media/devices?type=` | 촬영 기기별 묶음 → `{"items": Device[]}` |
| `GET` | `/api/media/dates?group=day\|month\|year&type=&device=&limit=&cursor=` | 날짜별 묶음 → `{"items": [{"date","count","coverId"}], "nextCursor"}` |
| `GET` | `/api/media/on-this-day?date=YYYY-MM-DD&type=&limit=` | N년 전 오늘 → `{"date", "years": [{"year","yearsAgo","items": Media[]}]}` |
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

### 사진 편집

원본은 절대 바꾸지 않고, 편집 결과를 새 미디어로 저장합니다 (`sourceId` = 편집에 쓴 원본 id, 원본을 지우면 연결만 끊기고 편집본은 남음).

```json
{
  "rotate": 90,
  "flipH": false,
  "crop": { "x": 0.1, "y": 0, "width": 0.8, "height": 1 },
  "adjust": { "brightness": 0.1, "contrast": 0.2, "saturation": 0.1, "warmth": -0.05 },
  "frame": { "background": "white", "position": "bottom", "align": "center", "padding": 1, "camera": "Sony ILCE-7M4", "lens": "FE 24-70mm F2.8 GM II", "settings": "35mm  f/2.8  1/250s  ISO 200", "font": "barlow", "textScale": 1 }
}
```

- 적용 순서: EXIF 방향 바로잡기 → 시계 방향 회전(`0/90/180/270`) → 좌우 반전 → 자르기(회전·반전한 이미지 기준 0~1 비율) → 색 보정 → EXIF 프레임.
- `frame`(선택): 사진 둘레에 테두리를 두고 촬영 정보를 적습니다.
  - `background`(프레임 종류): `white`, `black`, `none`. `none`은 테두리 없이 사진 가장자리를 살짝 어둡게 하고 그 위에 흰 글자를 얹습니다.
  - `position`(정보 위치): `bottom`(기본, 사진 아래 띠), `top`(사진 위 띠), `none`(글자 없이 테두리만). 테두리도 글자도 없는 조합은 `invalid_edit`입니다.
  - `align`(정렬): `center`(기본), `left`, `right`, `split`(왼쪽 카메라·렌즈, 오른쪽 촬영 값). 예전 `style`(`classic`=center, `split`)도 `align`이 없을 때 읽습니다.
  - `padding`(테두리 두께 배율): `0~3`, 기본 1(사진 긴 변의 3%). 0이면 테두리 없이 글자 띠만 붙습니다.
  - `font`는 `barlow`(기본)·`serif`(Crimson Text)·`mono`(IBM Plex Mono)·`go`, `textScale`은 글자 크기 배율 `0.5~2`(기본 1, 글자는 사진 긴 변의 1.6%·1.25%이고 띠 높이도 같이 바뀜).
  - 글자는 웹이 사진의 EXIF로 채워 보내고 사용자가 고칠 수 있습니다. 글꼴 파일은 `internal/imageedit/fonts/`와 `web/src/assets/fonts/`에 같은 파일이 있고(테스트로 확인), 영문·숫자·기호만 찍히고 한글 등은 빠집니다. 배치 계산은 `web/src/lib/edit/frame.ts`와 같습니다.
- `adjust` 값은 모두 `-1~1`, `0`이면 그대로. 색 계산식은 웹 미리보기(`web/src/lib/edit/colorMatrix.ts`)와 같아서 미리보기와 저장 결과의 색이 같습니다.
- JPEG·PNG·WebP만 편집할 수 있습니다 (그 외 `415 unsupported_image`). PNG는 PNG(투명도 유지)로, 나머지는 JPEG(품질 92)로 저장합니다.
- 원본이 JPEG면 EXIF(촬영일, 카메라)와 색 프로필을 편집본에 그대로 옮기고 방향 값만 1로 바꿉니다.
- 자동 보정(`auto-levels-v1`)은 히스토그램 분석입니다: 색 틀어짐(회색 세계 가정) → 색온도, 밝기 분포 양 끝 펴기 → 대비·밝기, 흐린 색 → 채도. 아래 학습기를 켜면 이 값에 "내가 보통 더 고치는 만큼"을 더합니다.
- 큰 사진은 한 장에 수백 MB 메모리를 쓰므로 편집은 동시에 2개까지만 돌립니다. 1억 2천만 화소가 넘으면 `413 image_too_large`.

#### 내 편집을 배우는 자동 보정 (`AUTOADJUST=command`)

`GET /api/media/{id}/auto-adjust` → `{"adjust":{...},"method":"personal-v1","samples":42}` (`Cache-Control: no-store`)

- 학습 재료는 이미 저장된 편집본입니다: 원본 사진 → 내가 저장한 최종 슬라이더 값. 원본마다 가장 최근 편집 하나만 쓰고, 색을 바꾸지 않은 편집(자르기·프레임만)은 뺍니다.
- 모델(`tools/autoadjust/`, Python + numpy·Pillow)은 자동 레벨을 적용한 사진의 밝기·색·피부색 통계 25개로 "자동 레벨 값에서 얼마나 더 고치는지"를 배웁니다. ridge 회귀 + 비슷한 사진(kNN)이고, 편집이 3장 미만이면 자동 레벨 그대로, 적을수록 학습 값을 덜 믿습니다. 학습은 CPU 로 수백 장에 몇 초입니다.
- 색을 바꾼 편집을 `AUTOADJUST_RETRAIN_EVERY`(기본 5)개 저장할 때마다, 그리고 서버를 켰을 때 못 배운 편집이 있으면 뒤에서 다시 학습합니다.
- `GET /api/auto-adjust/status`: `{"mode","method","samples"(배운 편집 수),"available"(지금 쓸 수 있는 편집 수),"training","trainedAt","metrics":{"folds","baselineMae","modelMae"}}`. `metrics`는 편집 6장부터 나오는 교차 검증 결과로, 처음 보는 사진에서 자동 레벨과 학습한 추천이 내 최종값과 평균 얼마나 다른지(슬라이더 -1~1 기준, 화면 값은 ×100)입니다. `modelMae`가 `baselineMae`보다 작으면 학습이 도움이 되고 있다는 뜻입니다.
- `POST /api/auto-adjust/train`: 바로 다시 학습하고 상태를 돌려줍니다. 학습 중이면 `409 training`, 학습기가 꺼져 있으면 `409 autoadjust_builtin`.
- 학습기가 없거나 죽거나 `AUTOADJUST_TIMEOUT_SEC`(기본 30초) 안에 답하지 않으면 자동 레벨 값을 그대로 돌려줍니다. 모델 파일은 `DATA_DIR/autoadjust/model.json`(JSON, 지우면 처음부터 다시 배움)이고 사진은 서버 밖으로 나가지 않습니다.
- 켜는 법: `pip install -r backend/tools/autoadjust/requirements.txt` 후 `.env`에 `AUTOADJUST=command`, `AUTOADJUST_COMMAND=py backend/tools/autoadjust/autoadjust.py`(Linux는 `python3 ...`).

##### 처음 정답을 Claude 에게 받기 (`AUTOADJUST_TEACHER=claude`)

편집 기록이 없을 때, 사진 몇 장을 Claude 에게 맡겨 "이렇게 보정하면 좋겠다"는 슬라이더 값을 받아 처음 정답(시드)으로 배웁니다. 편집 화면에 "Claude에게 10장 맡기기" 버튼이 생깁니다(배운 편집이 3장 미만일 때).

- `POST /api/auto-adjust/bootstrap` 본문(선택) `{"count":10}`(최대 50) 또는 `{"ids":["..."]}` → `202` 진행 상황. 뒤에서 돌고, 진행은 status 의 `bootstrap`(`running`, `total`, `done`, `failed`, `error`)에 있습니다. 끝나면 바로 학습합니다.
- 고르는 사진: 촬영순 최근 300장 중 아직 편집하지도 정답을 받지도 않은 JPEG·PNG·WebP 원본에서 고르게 띄엄띄엄 (한 행사에 몰리지 않게).
- Claude 에게는 공개 갤러리와 같은 EXIF(위치 등)를 지운 파생본(긴 변 2048px)과 자동 레벨 값, 슬라이더 식, 내 취향(`AUTOADJUST_TEACHER_STYLE`)을 보내고, 구조화된 JSON(4개 값 + 한 줄 이유)을 받습니다. 모델은 `AUTOADJUST_TEACHER_MODEL`(기본 `claude-opus-5-5`), 거절되면 서버 쪽 대체 모델로 다시 처리합니다.
- 정답은 `DATA_DIR/autoadjust/seeds.json`에 남습니다. `GET /api/auto-adjust/seeds`로 보고(`sourceId`, `name`, `adjust`, `baseline`, `reason`, `origin`), 마음에 안 들면 `DELETE /api/auto-adjust/seeds/{id}`로 지웁니다(다음 학습부터 빠짐). 같은 사진을 내가 편집하면 내 편집이 이깁니다.
- 학습기가 꺼져 있으면 `409 autoadjust_builtin`, Claude 가 꺼져 있으면 `409 no_teacher`, 이미 도는 중이면 `409 bootstrapping`, 고를 사진이 없으면 `409 no_candidates`.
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
internal/preview/    사진 파생본 생성 (줄이기, 방향 적용, EXIF 제거) — Go 만 사용
internal/gallery/    파생본 저장·캐시, 공개 목록 (public_media 테이블)
internal/imageedit/  사진 편집(회전·자르기·색 보정, EXIF 방향) + 자동 보정 분석
internal/autoadjust/ 자동 보정 추천: 자동 레벨 또는 내 편집을 배우는 Python 학습기 연결(command)·재학습
internal/httpapi/    chi 라우터, /api 핸들러 (관리용 New, 공개용 NewPublic)
internal/recommend/  추천(지금은 기기별 최근 기록을 피하는 무작위)
internal/webui/      내장 웹 화면 + SPA fallback
tools/syncweb/       웹 빌드 결과를 internal/webui/dist 로 복사
tools/autoadjust/    자동 보정 학습기 (Python: 색 통계 특징 + ridge·kNN, 모델은 JSON)
```

저장 위치: `MEDIA_DIR/originals/YYYY/MM/<id>.<확장자>`. 업로드는 `MEDIA_DIR/tmp`에 먼저 쓰고 끝나면 옮기므로 중간에 끊겨도 깨진 파일이 남지 않습니다.

쿼리를 바꿨다면 `queries/*.sql`을 고친 뒤 [sqlc](https://docs.sqlc.dev/en/latest/overview/install.html)(v1.31 이상)를 설치하고 `go generate ./internal/db`로 `dbq` 코드를 다시 만듭니다. 쿼리가 SQL 파일에 모여 있어서 나중에 PostgreSQL 등으로 옮길 때 이 부분만 바꾸면 됩니다.
