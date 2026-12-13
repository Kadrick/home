@echo off
rem Windows development helper: run from the repository root as  dev.cmd [command]  (PowerShell: .\dev.cmd)
rem See  dev.cmd help . The real work is done by backend\tools\dev (Go), same as dev.sh on macOS/Linux.
setlocal
where go >nul 2>nul
if errorlevel 1 (
  echo Go is required: https://go.dev/dl/  or  winget install GoLang.Go 1>&2
  exit /b 1
)
go -C "%~dp0backend" run ./tools/dev %*
exit /b %ERRORLEVEL%
