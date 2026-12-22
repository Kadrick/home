# Home Media Server

집에 있는 PC를 직접 만든 미디어 서버로 운영하기 위한 프로젝트입니다.
기존 솔루션(Jellyfin 등)을 쓰지 않고 처음부터 직접 구현합니다.

## 목표

1. **홈 서버 구축**: 집의 Windows 데스크톱에서 상시 실행되는 미디어 서버
2. **미디어 편집 기능**: 업로드한 미디어를 웹에서 편집
3. **공유 및 추천 기능**: 다른 사람과 미디어 공유, 추천

## 기술 스택

| 영역 | 기술 |
| --- | --- |
| 백엔드 | Go |
| 웹 | React + TypeScript |
| 배포 | Docker Compose 또는 단일 설치 파일 (Windows / Linux) |

배포 목표는 명령 한 번(또는 설치 파일 하나)으로 서버가 실행되고, 재부팅 후에도 자동으로 다시 실행되어 유지되는 것입니다.

## 디렉터리 구조

```
.
├── dev.sh        # 개발용 명령 (macOS / Linux)
├── dev.cmd       # 개발용 명령 (Windows)
├── backend/      # Go API 서버 (cmd/server 가 진입점, tools/dev 가 dev.sh·dev.cmd 의 본체)
├── web/          # React + TypeScript 웹 페이지
├── deploy/       # docker compose, 설치 파일, 서비스 등록 스크립트
├── docs/         # 설계 문서, 기능 명세 (원본 저장소 설정: docs/storage.md)
├── .env.example  # 환경 변수 예시 (복사해서 .env 로 사용)
└── README.md
```

## 개발 환경: clone 하고 명령 한 번

macOS·Linux 는 `./dev.sh`, Windows 는 `dev.cmd`(PowerShell 에서는 `.\dev.cmd`) 하나로 웹 빌드부터 서버 실행까지 합니다.
두 파일은 같은 Go 프로그램(`backend/tools/dev`)을 부르기만 해서 어느 OS 에서든 똑같이 동작합니다.

필요한 것: [Go](https://go.dev/dl/) 1.26 이상, [Node.js](https://nodejs.org/) 22 이상. C 컴파일러나 Docker, make 는 필요 없습니다.

```bash
git clone https://github.com/Kadrick/home.git
cd home
./dev.sh doctor   # Go·Node.js 버전 확인 (Windows: .\dev.cmd doctor)
./dev.sh          # 웹 빌드 → 서버 빌드 → http://localhost:8080 실행
```

| 명령 | 하는 일 |
| --- | --- |
| `run` (기본) | 웹 의존성 설치(필요할 때만) → 웹 빌드 → 서버에 내장 → `backend/bin/home` 빌드 → 실행 (http://localhost:8080). `--skip-web`, `--port 9000` |
| `dev` | API 서버(8080) + 웹 개발 서버(5173)를 함께 실행. 웹을 고치면 바로 반영되고, Ctrl+C 한 번에 둘 다 꺼짐 |
| `mock` | 서버 없이 가짜 데이터로 웹 화면만 (http://localhost:5173) |
| `build` | 실행 파일만 만들기 (`backend/bin/home`, Windows 는 `home.exe`) |
| `test` | CI 와 같은 검사: `go vet`, `go test`, 웹 typecheck·lint·format·test. 하나가 실패해도 끝까지 돌리고 결과를 모아 보여 줌. `--go`, `--web` |
| `smoke` | 빌드한 실행 파일을 임시 폴더·빈 포트로 띄워 화면 열기 → 업로드 → 목록 → 원본 → 삭제까지 확인 |
| `check` | `test` + `build` + `smoke`. PR 올리기 전이나 다른 PC 에서 처음 받았을 때 한 번 |
| `doctor` | 필요한 도구와 버전 확인, 없으면 설치 방법 안내 |
| `clean` | 빌드 결과만 지우기 (올린 미디어와 DB 는 그대로) |

- 설정은 `backend/.env` 에서 읽습니다 ([.env.example](.env.example) 참고). 올린 파일은 `backend/media`, DB 는 `backend/data` 에 생기고 git 에는 올라가지 않습니다.
- Windows 에서 `dev`(웹 개발 서버)를 켜 둔 채 다른 창에서 `run`/`build` 를 하면 `npm ci` 가 `node_modules` 파일 잠금으로 실패할 수 있습니다. 의존성이 바뀌었을 때만 `npm ci` 를 하므로 보통은 괜찮지만, 그럴 땐 `dev` 를 끄고 다시 실행하세요.
- GitHub Actions(`.github/workflows/dev-scripts.yml`)가 Linux·Windows 에서 `check` 를 돌려 스크립트가 되는지 확인합니다. macOS 는 CI 에서 검사하지 않으니, 맥에서는 `./dev.sh check` 로 직접 확인하세요.
- 웹·백엔드를 따로 다루는 자세한 방법은 [backend/README.md](backend/README.md) 를 참고하세요.

## 첫 번째 기능: 미디어 업로드 및 확인

가장 먼저 구현할 기능입니다.

- 웹 페이지에서 영상/이미지 등 미디어 파일 업로드
- 업로드된 미디어 목록 보기
- 업로드된 미디어를 웹에서 확인(재생/보기)

트랜스코딩 등 무거운 기능은 이후 단계에서 추가합니다.

## 진행 방식

작업은 영역별로 나누어 진행합니다.

- 백엔드 (Go API)
- 웹 (React + TypeScript)
- 배포 (docker compose / 설치 파일)
- 서버 설정 (Windows 홈 서버 환경)

## 환경 변수와 보안

이 저장소는 공개(public) 저장소입니다. 비밀번호, 토큰, 키 같은 비밀값은 절대 커밋하지 않습니다.

```bash
cp .env.example .env   # 값을 채워서 사용, .env 는 .gitignore 로 제외됨
```

업로드된 미디어와 서버 데이터(`media/`, `uploads/`, `data/` 등)도 저장소에 포함되지 않습니다.

## 라이선스

[MIT](LICENSE)
