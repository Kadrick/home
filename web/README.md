# web

홈 미디어 서버의 웹 화면입니다. React + TypeScript + Vite로 만들고, 빌드 결과는 Go 서버에 넣어 한 번에 배포합니다.

## 화면

| 주소         | 화면                                                                                   |
| ------------ | -------------------------------------------------------------------------------------- |
| `/`          | 보관함: 올린 미디어 목록, 종류별 보기(영상/사진/오디오/기타), 더 보기                  |
| `/upload`    | 올리기: 끌어다 놓기 또는 파일 고르기, 여러 파일 동시 업로드와 진행률, 취소/다시 올리기 |
| `/media/:id` | 상세 보기: 영상/사진/오디오 재생, 파일 정보, 원본 받기, 삭제                           |

## 실행

Node.js 22 이상이 필요합니다.

```bash
cd web
npm install

npm run dev:mock   # 서버 없이 예시 데이터로 화면 확인 (http://localhost:5173)
npm run dev        # Go 서버(기본 http://localhost:8080)의 /api 를 프록시해서 실제 데이터로 실행
```

Go 서버가 다른 주소에 있으면 `API_TARGET=http://192.168.0.10:8080 npm run dev` 처럼 지정합니다.

목업 모드는 브라우저 안에서만 동작합니다. 직접 올린 파일도 재생해 볼 수 있지만 새로고침하면 처음 상태로 돌아갑니다.

## 확인

```bash
npm run typecheck     # 타입 검사
npm run lint          # oxlint
npm run format:check  # prettier
npm test              # vitest
```

## 빌드

```bash
npm run build          # web/dist 에 정적 파일 생성 (Go 서버에 넣는 용도)
npm run build:preview  # web/dist-preview: 목업 + 해시 주소로 만든 정적 미리보기
```

- `web/dist` 는 빌드할 때 `backend/internal/webui/dist` 로 복사해서 Go 바이너리에 embed 합니다.
  Go 서버는 `/api` 이외의 경로에 정적 파일을 주고, 없는 경로는 `index.html` 로 돌려줍니다(SPA fallback).
- 폰트(Pretendard, Hahmlet)는 `@fontsource-variable` 로 빌드에 포함해서 인터넷 없이도 보입니다.
  미리보기 빌드는 파일 수를 줄이려고 같은 폰트를 CDN 에서 불러옵니다.
- 목업 데이터와 샘플 영상/오디오(`src/api/mock-assets`)는 목업/미리보기 모드에서만 들어가고 실제 서버용 빌드에는 빠집니다.

## 백엔드 API

백엔드 쓰레드와 맞춘 모양입니다. 타입은 [`src/api/types.ts`](src/api/types.ts) 에 있습니다.

| 요청                                  | 설명                                                      |
| ------------------------------------- | --------------------------------------------------------- |
| `GET /api/media?type=&limit=&cursor=` | 목록. `{ items: Media[], nextCursor: string \| null }`    |
| `POST /api/media`                     | multipart `files` 필드로 업로드. `201 { items: Media[] }` |
| `GET /api/media/{id}`                 | 단건 정보                                                 |
| `GET /api/media/{id}/content`         | 원본 파일 (Range 지원, 재생 주소로 바로 사용)             |
| `DELETE /api/media/{id}`              | 삭제. `204`                                               |

`Media` 는 `{ id, name, mimeType, type: 'video' | 'image' | 'audio' | 'other', size, createdAt }` 입니다.
오류는 `{ error: { code, message } }` 이고, 업로드 한도 초과는 `413` 입니다.

## 구조

```
src/
├── api/          # API 타입, 실제 HTTP 클라이언트, 목업 API
├── components/   # 레이아웃, 대표 미디어, 업로드 영역, 미디어 카드, 뷰어 등
├── pages/        # 보관함, 올리기, 상세 보기
├── upload-queue/ # 업로드 대기열 (화면을 옮겨도 계속 올라가도록 React 바깥에 둠)
├── lib/          # 날짜/크기 표시 등 작은 도구
└── styles/       # 색, 글꼴, 버튼 같은 공통 스타일
```

## 디자인

어두운 영화관 스타일입니다. 불을 끈 거실에서 화면만 빛나는 느낌으로, 짙은 가지색 바탕 위에 미디어가 가장 밝게 보이도록 했습니다.

- 보관함 맨 위에는 가장 최근 영상(없으면 사진)을 화면 가득 크게 띄웁니다.
- 아래 목록은 최근 7일, 그 이전은 달별로 묶어 16:9 썸네일로 보여줍니다.
- 상세 보기는 사진 색이 뒤로 은은하게 번지는 상영관 화면입니다.
- 제목은 Hahmlet, 나머지 글자는 Pretendard 입니다. 색과 글자 크기는 `src/styles/global.css` 에 모여 있습니다.
