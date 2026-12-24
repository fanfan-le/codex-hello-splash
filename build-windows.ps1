param(
  [switch]$Zip
)

$ErrorActionPreference = 'Stop'
$root = Split-Path -Parent $MyInvocation.MyCommand.Path
Set-Location $root

$distDir = Join-Path $root 'dist'
New-Item -ItemType Directory -Force -Path $distDir | Out-Null

$exePath = Join-Path $distDir 'Hello-Huahai-Codex.exe'

Write-Host '[1/2] Building Windows native tray app (pure Go + transparent WebView2)...'
$env:GOOS = 'windows'
$env:GOARCH = 'amd64'
$env:CGO_ENABLED = '0'
go build -trimpath -ldflags='-s -w -H=windowsgui' -o $exePath .

Write-Host "Built: $exePath ($([math]::Round((Get-Item $exePath).Length / 1MB, 2)) MB)"

if ($Zip) {
  Write-Host '[2/2] Packaging Hello-Huahai-Codex-Windows.zip...'
  $zipPath = Join-Path $distDir 'Hello-Huahai-Codex-Windows.zip'
  if (Test-Path $zipPath) { Remove-Item $zipPath -Force }
  $stage = Join-Path $distDir 'windows-stage'
  if (Test-Path $stage) { Remove-Item $stage -Recurse -Force }
  New-Item -ItemType Directory -Force -Path $stage | Out-Null
  Copy-Item $exePath (Join-Path $stage 'Hello-Huahai-Codex.exe')
  Copy-Item (Join-Path $root 'Hello-Huahai-Preview.html') (Join-Path $stage 'Hello-Huahai-Preview.html')
  Copy-Item (Join-Path $root 'README.md') (Join-Path $stage 'README.md')
  Compress-Archive -Path (Join-Path $stage '*') -DestinationPath $zipPath -Force
  Remove-Item $stage -Recurse -Force
  Write-Host "Packaged: $zipPath"
}
