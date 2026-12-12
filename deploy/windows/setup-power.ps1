<#
.SYNOPSIS
  Keep this PC awake so the media server stays reachable (plugged-in / AC power only).

.DESCRIPTION
  - Disables sleep (standby) and hibernate timeouts on AC power
  - Disables hard disk spin-down on AC power
  - Leaves monitor timeout alone (the screen may still turn off)
  Battery (DC) settings are not changed.
  See docs/server-setup.md for details.

.PARAMETER Revert
  Restore Windows default-like timeouts (sleep 30 min, disk 20 min).

.EXAMPLE
  # Run in an elevated (Administrator) PowerShell
  powershell -ExecutionPolicy Bypass -File .\deploy\windows\setup-power.ps1
#>
param(
    [switch]$Revert
)

$ErrorActionPreference = 'Stop'

$isAdmin = ([Security.Principal.WindowsPrincipal][Security.Principal.WindowsIdentity]::GetCurrent()).IsInRole(
    [Security.Principal.WindowsBuiltInRole]::Administrator)
if (-not $isAdmin) {
    Write-Error 'Please run this script in an Administrator PowerShell.'
    exit 1
}

if ($Revert) {
    powercfg /change standby-timeout-ac 30
    powercfg /change hibernate-timeout-ac 0
    powercfg /change disk-timeout-ac 20
    Write-Host 'Restored: sleep after 30 min, disk off after 20 min (AC power).'
    exit 0
}

powercfg /change standby-timeout-ac 0     # never sleep
powercfg /change hibernate-timeout-ac 0   # never hibernate
powercfg /change disk-timeout-ac 0        # never spin down disks

Write-Host 'Done. On AC power this PC will no longer sleep, hibernate or spin down disks.'
Write-Host ''
Write-Host 'Current plan (check "Sleep after" / "Turn off hard disk after"):'
powercfg /query SCHEME_CURRENT SUB_SLEEP STANDBYIDLE | Select-String 'AC Power Setting'
