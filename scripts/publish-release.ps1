# Đăng bản mới lên GitHub Releases — người dùng sẽ thấy nút "Cập nhật" trong app.
#   powershell -ExecutionPolicy Bypass -File scripts\publish-release.ps1 -Version 0.2.0 -Notes "Sửa lỗi ..."
# Cần: đã commit + push code, gh đã đăng nhập, cùng các thứ build-release.ps1 cần.
param(
    [Parameter(Mandatory = $true)][string]$Version,
    [string]$Notes = "",
    [string]$FFmpeg = ""
)
$ErrorActionPreference = 'Stop'
$root = Split-Path -Parent $PSScriptRoot
Set-Location $root
$Version = $Version.TrimStart('v')
if ($Version -notmatch '^\d+\.\d+\.\d+$') { throw "Version phải dạng 0.2.0" }

# Code phải sạch và đã đẩy lên, để bản phát hành khớp đúng code trên GitHub.
$dirty = git status --porcelain
if ($dirty) { throw "Còn thay đổi chưa commit:`n$dirty" }
git fetch -q origin
$ahead = git rev-list --count origin/main..HEAD
if ([int]$ahead -gt 0) { throw "Còn $ahead commit chưa push lên GitHub" }

& (Join-Path $PSScriptRoot 'build-release.ps1') -Version $Version -FFmpeg $FFmpeg

$exe = Join-Path $root 'build\bin\RobloxLive.exe'
$sha = "$exe.sha256"
$hash = (Get-FileHash $exe -Algorithm SHA256).Hash.ToLower()
[IO.File]::WriteAllText($sha, "$hash  RobloxLive.exe`n")

if (-not $Notes) { $Notes = "Bản $Version" }
$ErrorActionPreference = 'Continue'
gh release create "v$Version" $exe $sha --target main --title "RobloxLive v$Version" --notes $Notes
$code = $LASTEXITCODE
$ErrorActionPreference = 'Stop'
if ($code -ne 0) { throw "gh release create lỗi" }
Write-Host "Đã đăng v$Version. App của người dùng sẽ hiện nút Cập nhật."
