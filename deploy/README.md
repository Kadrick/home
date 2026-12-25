# deploy

Windows/Linux/macOS에서 서버를 한 번에 설치하고 계속 실행되게 하는 배포 설정을 둡니다.

설계는 [docs/deployment.md](../docs/deployment.md)를 참고하세요. 단일 실행 파일 + 서비스 등록을 기본으로 하고, 설정은 설치 후 웹 첫 실행 마법사에서 받습니다(마법사는 아직 없음). Docker compose는 보조 경로입니다.

## Windows 에 설치하기 (지금 되는 방법)

설치 파일(Setup.exe)과 웹 마법사가 생기기 전까지는 실행 파일 하나로 설치합니다.

1. 실행 파일 만들기: 저장소에서 `dev.cmd build` → `backend\bin\home.exe`
2. **관리자 권한 터미널**(시작 버튼 우클릭 → 터미널(관리자))에서 설치합니다.

   ```powershell
   .\backend\bin\home.exe service install --media-dir D:\media
   ```

   이 명령 하나가 하는 일:
   - 설정 파일 `C:\ProgramData\HomeMedia\home.env` 만들기 (이미 있으면 준 값만 바꿈)
   - 실행 파일을 `C:\Program Files\HomeMedia\home.exe` 로 복사
   - Windows 서비스 `HomeMedia` 등록 (자동 시작, 비정상 종료 시 10초 뒤 다시 시작) 후 시작
   - 방화벽 규칙: 집 내부망 + Tailscale 에서만 접속 허용 (`setup-firewall.ps1` 과 같은 규칙, `--no-firewall` 로 끔)
3. 브라우저에서 `http://localhost:8080` 을 엽니다. 이제 로그인하지 않아도 부팅하면 서버가 켜집니다.

### 설정 바꾸기

관리자 터미널에서 (`C:\Program Files\HomeMedia\home.exe` 를 쓰거나, 그 폴더를 PATH 에 추가):

```powershell
home config show                          # 지금 설정 보기
home config set MEDIA_DIR=E:/photos       # 값 바꾸기 (여러 개 가능: KEY=VALUE KEY=VALUE)
home config set SERVER_PORT=9000
home service restart                      # 바꾼 값 적용
```

메모장으로 `C:\ProgramData\HomeMedia\home.env` 를 직접 고쳐도 됩니다.
자동 태깅(`AUTOTAG_*`)·자동 보정(`AUTOADJUST*`)·`ANTHROPIC_API_KEY` 도 같은 파일에 넣으면 서비스에서 적용됩니다 (키 설명은 [.env.example](../.env.example)).
- 서비스는 내 계정이 아니라 시스템 계정으로, `C:\Windows\System32` 에서 실행됩니다. 그래서 `py backend/tools/...` 같은 명령(`AUTOTAG_COMMAND`, `AUTOADJUST_COMMAND`)은 자동으로 이렇게 처리합니다.
  - `home config set` / `home service install` 을 저장소 폴더에서 실행하면, `py`·`python` 을 실제 `python.exe` 전체 경로로, 스크립트 상대 경로를 절대 경로로 바꿔 저장합니다.
  - 메모장으로 고쳐서 그래도 서비스가 Python 을 못 찾으면, 시작할 때 Python 설치 위치(`C:\Users\*\AppData\Local\Programs\Python`, `C:\Program Files\Python3*`)에서 가장 새 버전을 찾아 쓰고 `server.log` 에 남깁니다.
  - 남은 상대 경로는 `C:\ProgramData\HomeMedia` 기준입니다.

### 사진 내용을 보는 자동 태깅 켜기 (무료, 이 PC에서만 처리)

관리자 터미널에서 한 번 실행합니다. Python이 없으면 winget으로 설치하고, 전용 폴더(`C:\ProgramData\HomeMedia\autotag`)에 CLIP 모델까지 받아 시험해 본 뒤 설정을 켜고 서비스를 다시 시작합니다. 2GB쯤 쓰고, 중간에 실패하면 설정은 바뀌지 않으니 다시 실행하면 됩니다.

```powershell
& "C:\Program Files\HomeMedia\home.exe" autotag install
```

전에 올린 사진은 웹 서버 화면에서 "전체 다시 분석"을 누르면 새로 태그가 붙습니다. 서버를 업데이트하면 이 분석 프로그램도 함께 바뀝니다.

**GPU로 돌리기 (NVIDIA).** 그래픽카드가 있으면 위 명령이 GPU용으로 설치합니다 (몇 GB 더 받고, GPU에서 안 되면 CPU용으로 설치). 이미 CPU용으로 설치했다면 웹 서버 화면 → AI 모델에서 "GPU용으로 설치"를 누르면 됩니다. 디스크에 10GB 이상 비어 있어야 합니다.

- 지금 CPU와 GPU 중 어디서 도는지, 왜 GPU를 못 쓰는지도 같은 카드에 나옵니다. 장치는 아래 설정의 "연산 장치"에서 고릅니다 (`AUTOTAG_DEVICE=auto|cpu|gpu`).
- GPU용은 `autotag\venv-gpu`에 따로 설치하고, GPU에서 시험에 성공해야 바꿔 씁니다. GPU로 잘 돌면 예전 CPU용 폴더는 아래 "설치된 파일 정리"에서 지워도 됩니다.
- 게임이 GPU 메모리를 다 쓰는 등으로 GPU에서 오류가 나면 CPU로 이어서 돌고, 30분이 지난 뒤 분석할 때 GPU를 다시 써 봅니다.

### 안 쓰는 모델과 Python 환경 지우기

웹 서버 화면 → AI 모델 → "설치된 파일 정리"에서 설치된 Python 환경과 모델의 크기, 쓰는지, 서버가 실행할 수 있는지를 보고 골라서 지웁니다.

- 설정이 쓰는 것은 고를 수 없습니다. 다만 서버가 실행하지 못하는 환경("고장")은 지울 수 있고, 지운 뒤 그 기능의 `install` 명령을 다시 실행하면 됩니다.
- 10분 안에 바뀐 것은 설치하는 중일 수 있어 지우지 않습니다.
- 사진, 배운 보정값, PC에 설치한 Python 자체는 지우지 않습니다.
- 쓰고 있는 기능을 통째로 지우려면 먼저 연결을 끊고 서비스를 다시 시작합니다: `home config set CUTOUT_COMMAND=` (태깅은 `AUTOTAG_ANALYZERS=builtin AUTOTAG_COMMAND=`, 보정은 `AUTOADJUST=builtin AUTOADJUST_COMMAND=`).

### 내 편집을 배우는 자동 보정 켜기 (무료, 이 PC에서만 처리)

관리자 터미널에서 한 번 실행합니다. 전용 폴더(`C:\ProgramData\HomeMedia\autoadjust`)에 학습기를 설치하고, 시험으로 배우고 추천받아 본 뒤 설정을 켜고 서비스를 다시 시작합니다. 100MB쯤 쓰고, 모델 내려받기나 GPU는 필요 없습니다. Python이 없으면 winget으로 설치하고, 중간에 실패하면 설정은 바뀌지 않습니다.

```powershell
& "C:\Program Files\HomeMedia\home.exe" autoadjust install
```

- 이미 저장한 편집부터 배웁니다. 색을 바꾼 편집이 3장 이상이면 배운 값을 쓰고, 5장 쌓일 때마다 저절로 다시 배웁니다. 상태는 웹 서버 화면의 "자동 보정" 카드에 나옵니다.
- 처음 설치할 때 기본 성향을 "피부를 밝고 맑게"로 켭니다. 배운 편집이 적을 때만 쓰이고, 웹 설정에서 "없음"으로 바꿀 수 있습니다 (다시 설치해도 유지).
- 배운 모델은 `DATA_DIR/autoadjust/model.json` 에 있습니다. 서버를 업데이트하면 학습기도 함께 바뀝니다.

### 배경 정리용 인물 찾기 켜기

편집 화면의 "배경" 탭에서 "인물 찾기" 버튼으로 인물과 배경을 나누는 기능입니다. 무료이고 사진은 이 PC 밖으로 나가지 않습니다. 관리자 터미널에서 한 번 실행합니다.

```powershell
& "C:\Program Files\HomeMedia\home.exe" cutout install
```

- 그래픽카드가 있으면 그것으로 돌고(제조사 상관없이, CUDA 설치 필요 없음), 못 쓰면 CPU 로 돕니다. 설치가 끝날 때 어느 쪽으로 도는지 알려 주고, 한 번 쓴 뒤에는 웹 서버 화면의 "AI 모델" 카드에도 나옵니다. 장치는 같은 화면 설정의 "연산 장치"에서 고릅니다 (`CUTOUT_DEVICE=auto|cpu|gpu`).
- 그래픽 메모리가 8GB 이상이면 `cutout install --model large` 로 가장 정확한 모델(1GB)을 고를 수 있습니다. 기본 모델은 220MB 입니다.
- CPU 로 돌면 메모리를 7GB 쯤 씁니다. 메모리가 적으면 가벼운 모델(`--model isnet`)로 자동으로 바꿉니다.
- 설치하지 않아도 배경 탭에서 인물을 브러시로 직접 칠해 쓸 수 있습니다.

### 설정 파일에 대해 더 알아 둘 것

- API 키는 터미널 기록에 남지 않도록 `config set` 대신 메모장으로 넣는 것을 권합니다. 바꿀 수 있는 값은 [server-setup.md](../docs/server-setup.md) 1장 표와 같습니다.
포트를 바꾸면 `home service install` 을 한 번 더 실행해 방화벽 규칙도 새 포트로 바꿉니다.

### 그 밖의 명령

| 명령 | 하는 일 |
| --- | --- |
| `home service status` | `running` / `stopped` / `not installed` |
| `home service stop` / `start` / `restart` | 서비스 멈추기·시작·다시 시작 |
| `home service install` (다시) | 업데이트: 새 `home.exe` 로 다시 실행하면 멈춤 → 파일 교체 → 다시 등록·시작. 설정은 그대로 |
| `home service uninstall` | 서비스와 방화벽 규칙 제거. **미디어·데이터·설정 파일은 지우지 않음** |
| `home autotag install` | 이 PC에서 도는 자동 태깅 AI 설치 (위 설명). `--device cpu`·`gpu`로 정할 수 있음 |
| `home autoadjust install` | 내 편집을 배우는 자동 보정 설치 (위 설명) |
| `home cutout install` | 편집 화면의 인물 찾기(배경 정리) 설치 (위 설명) |
| `home config path` | 설정 파일 위치 |

- 로그: `C:\ProgramData\HomeMedia\logs\server.log` (지난 로그는 같은 폴더에 날짜별로 두고 30일 뒤 지움. 웹 서버 화면에서 기간을 바꾸거나 바로 비울 수 있음)
- 데이터(DB, 썸네일): 따로 정하지 않으면 `C:\ProgramData\HomeMedia\data`. 백업 대상입니다.
- 서비스는 `LocalSystem` 계정으로 실행되어 어느 드라이브든 쓸 수 있습니다.
- Linux(systemd)·macOS(launchd)도 같은 명령으로 등록됩니다 (`sudo home-media service install ...`). 설정 파일은 Linux `/etc/home-media/home.env`, macOS `/Library/Application Support/HomeMedia/home.env`.

## windows/

홈 서버 PC 설정용 PowerShell 스크립트입니다. 관리자 PowerShell에서 실행합니다.
사용법은 [docs/server-setup.md](../docs/server-setup.md)를 참고하세요.

| 스크립트 | 하는 일 |
| --- | --- |
| `setup-power.ps1` | 절전·최대 절전·디스크 절전 끄기 (`-Revert`로 되돌리기) |
| `setup-firewall.ps1` | 서버 포트를 집 내부망 + Tailscale에서만 허용 (`-Remove`로 제거) |
