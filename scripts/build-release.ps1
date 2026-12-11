# Build bản phát hành: 1 file RobloxLive.exe có nhúng sẵn ffmpeg.
# Cần: Go, Node.js, Wails CLI, và 1 ffmpeg.exe (mặc định lấy ffmpeg trong PATH).
#   powershell -ExecutionPolicy Bypass -File scripts\build-release.ps1
#   powershell -ExecutionPolicy Bypass -File scripts\build-release.ps1 -FFmpeg D:\ffmpeg\bin\ffmpeg.exe
param(
    [string]$FFmpeg = "",
    [string]$Version = "dev"   # vd 0.2.0 — gắn vào exe để app biết đường tự cập nhật
)
$ErrorActionPreference = 'Stop'
$root = Split-Path -Parent $PSScriptRoot
Set-Location $root

if (-not $FFmpeg) {
    $cmd = Get-Command ffmpeg -ErrorAction SilentlyContinue
    if (-not $cmd) { throw "Không tìm thấy ffmpeg trong PATH; truyền -FFmpeg <đường dẫn ffmpeg.exe>" }
    $FFmpeg = $cmd.Source
}
Write-Host "ffmpeg: $FFmpeg"

# 1) Nén ffmpeg vào internal\capture\ffbin\ffmpeg.exe.gz
$outDir = Join-Path $root 'internal\capture\ffbin'
New-Item -ItemType Directory -Force $outDir | Out-Null
$gz = Join-Path $outDir 'ffmpeg.exe.gz'
$in = [IO.File]::OpenRead($FFmpeg)
$out = [IO.File]::Create($gz)
$z = New-Object IO.Compression.GZipStream($out, [IO.Compression.CompressionLevel]::Optimal)
$in.CopyTo($z)
$z.Dispose(); $out.Dispose(); $in.Dispose()
Write-Host ("đã nén: {0:N0} MB" -f ((Get-Item $gz).Length / 1MB))

# 2) Build với tag bundle
# PowerShell 5.1 coi chữ wails in ra stderr là lỗi khi Stop, nên tạm tắt.
$ErrorActionPreference = 'Continue'
wails build -clean -tags bundle -ldflags "-s -w -X main.Version=$Version"
$ErrorActionPreference = 'Stop'
if ($LASTEXITCODE -ne 0) { throw "wails build lỗi" }

$exe = Join-Path $root 'build\bin\RobloxLive.exe'
Write-Host ("xong: {0} bản {2} ({1:N0} MB)" -f $exe, ((Get-Item $exe).Length / 1MB), $Version)
