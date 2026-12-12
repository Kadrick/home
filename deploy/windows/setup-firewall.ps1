<#
.SYNOPSIS
  Allow the media server port through Windows Firewall, only from the home LAN and Tailscale.

.DESCRIPTION
  Creates an inbound TCP rule named "Home Media Server" that accepts connections only from:
    - LocalSubnet       (devices on the same home network)
    - 100.64.0.0/10     (Tailscale addresses)
  Anything else (the open internet) stays blocked, even if the router forwards the port.
  When you later open the server publicly behind a reverse proxy, open 80/443 for the proxy
  instead and keep this rule as is. See docs/server-setup.md.

.PARAMETER Port
  Server port. Default 8080 (same as SERVER_PORT in .env).

.PARAMETER Remove
  Delete the rule.

.EXAMPLE
  # Run in an elevated (Administrator) PowerShell
  powershell -ExecutionPolicy Bypass -File .\deploy\windows\setup-firewall.ps1 -Port 8080
#>
param(
    [int]$Port = 8080,
    [switch]$Remove
)

$ErrorActionPreference = 'Stop'
$ruleName = 'Home Media Server'

$isAdmin = ([Security.Principal.WindowsPrincipal][Security.Principal.WindowsIdentity]::GetCurrent()).IsInRole(
    [Security.Principal.WindowsBuiltInRole]::Administrator)
if (-not $isAdmin) {
    Write-Error 'Please run this script in an Administrator PowerShell.'
    exit 1
}

# Remove any existing rule so re-running the script just updates it.
Get-NetFirewallRule -DisplayName $ruleName -ErrorAction SilentlyContinue | Remove-NetFirewallRule

if ($Remove) {
    Write-Host "Removed firewall rule '$ruleName'."
    exit 0
}

New-NetFirewallRule `
    -DisplayName $ruleName `
    -Description 'Home media server: allow LAN and Tailscale only' `
    -Direction Inbound `
    -Action Allow `
    -Protocol TCP `
    -LocalPort $Port `
    -RemoteAddress @('LocalSubnet', '100.64.0.0/10') `
    -Profile Any | Out-Null

Write-Host "Added firewall rule '$ruleName': TCP $Port from LAN and Tailscale (100.64.0.0/10)."
