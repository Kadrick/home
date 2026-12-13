# deploy

Windows/Linux/macOS에서 서버를 한 번에 설치하고 계속 실행되게 하는 배포 설정을 둡니다.

설계는 [docs/deployment.md](../docs/deployment.md)를 참고하세요. 단일 실행 파일 + 서비스 등록을 기본으로 하고, 설정은 설치 후 웹 첫 실행 마법사에서 받습니다. Docker compose는 보조 경로입니다.

## windows/

홈 서버 PC 설정용 PowerShell 스크립트입니다. 관리자 PowerShell에서 실행합니다.
사용법은 [docs/server-setup.md](../docs/server-setup.md)를 참고하세요.

| 스크립트 | 하는 일 |
| --- | --- |
| `setup-power.ps1` | 절전·최대 절전·디스크 절전 끄기 (`-Revert`로 되돌리기) |
| `setup-firewall.ps1` | 서버 포트를 집 내부망 + Tailscale에서만 허용 (`-Remove`로 제거) |
