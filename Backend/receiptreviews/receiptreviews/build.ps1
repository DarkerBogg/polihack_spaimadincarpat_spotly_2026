# Windows build script: builds the server for all six OS/CPU targets into bin\.
# Usage:  powershell -ExecutionPolicy Bypass -File build.ps1
$ErrorActionPreference = "Stop"
$targets = @("linux/amd64","linux/arm64","darwin/amd64","darwin/arm64","windows/amd64","windows/arm64")
$env:CGO_ENABLED = "0"
foreach ($t in $targets) {
    $os, $arch = $t.Split("/")
    $ext = if ($os -eq "windows") { ".exe" } else { "" }
    Write-Host "building $t"
    $env:GOOS = $os; $env:GOARCH = $arch
    go build -trimpath -ldflags "-s -w" -o "bin/server-$os-$arch$ext" ./cmd/server
    if ($LASTEXITCODE -ne 0) { exit 1 }
}
Remove-Item Env:GOOS, Env:GOARCH
