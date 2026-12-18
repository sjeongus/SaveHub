# Builds the SaveHub Windows installer: out\SaveHub-Setup-<version>.exe
#   pwsh packaging/windows/build.ps1 [-Version 0.2.0] [-SyncthingVersion v2.2.0] [-SkipUI]
param(
  [string]$Version = "0.0.0-dev",
  [string]$SyncthingVersion = "v2.2.0",
  [switch]$SkipUI
)
$ErrorActionPreference = "Stop"
$here = $PSScriptRoot
$root = Resolve-Path "$here\..\.."
$out = "$here\out"
New-Item -ItemType Directory -Force "$out\bin", "$out\licenses", "$out\cache" | Out-Null

if (-not $SkipUI) {
  Push-Location "$root\web\ui"
  npm ci --no-audit --no-fund
  npm run build
  Pop-Location
}

# Go binaries.
$go = (Get-Command go -ErrorAction SilentlyContinue).Source
if (-not $go) { $go = "$HOME\sdk\go\bin\go.exe" }
$env:CGO_ENABLED = "0"; $env:GOOS = "windows"; $env:GOARCH = "amd64"
Push-Location $root
& $go build -trimpath -ldflags "-s -w -X main.version=$Version" -o "$out\bin\savehub-server.exe" ./cmd/savehub
if ($LASTEXITCODE) { throw "go build savehub failed" }
& $go build -trimpath -ldflags "-s -w -H windowsgui" -o "$out\bin\SaveHub.exe" ./cmd/savehub-tray
if ($LASTEXITCODE) { throw "go build savehub-tray failed" }
Pop-Location

# Official Syncthing, verified against the release's checksums.
$zipName = "syncthing-windows-amd64-$SyncthingVersion.zip"
$zip = "$out\cache\$zipName"
$base = "https://github.com/syncthing/syncthing/releases/download/$SyncthingVersion"
if (-not (Test-Path $zip)) {
  Invoke-WebRequest "$base/$zipName" -OutFile $zip
}
$sums = (Invoke-WebRequest "$base/sha256sum.txt.asc").Content
if ($sums -is [byte[]]) { $sums = [Text.Encoding]::UTF8.GetString($sums) }
$want = ($sums -split "`n" | Where-Object { $_ -match [regex]::Escape($zipName) } | Select-Object -First 1) -replace '\s.*$', ''
$got = (Get-FileHash $zip -Algorithm SHA256).Hash.ToLower()
if (-not $want -or $want.ToLower() -ne $got) { Remove-Item $zip; throw "Syncthing checksum mismatch ($got vs $want)" }
$tmp = "$out\cache\syncthing"
Remove-Item -Recurse -Force $tmp -ErrorAction SilentlyContinue
Expand-Archive $zip -DestinationPath $tmp
$dir = Get-ChildItem $tmp -Directory | Select-Object -First 1
Copy-Item "$($dir.FullName)\syncthing.exe" "$out\bin\syncthing.exe" -Force
Copy-Item "$($dir.FullName)\LICENSE.txt" "$out\licenses\Syncthing-LICENSE.txt" -Force
Copy-Item "$root\LICENSE*" "$out\licenses\" -Force -ErrorAction SilentlyContinue

# Installer.
$iscc = (Get-Command iscc -ErrorAction SilentlyContinue).Source
foreach ($c in @("$env:LOCALAPPDATA\Programs\Inno Setup 6\ISCC.exe", "${env:ProgramFiles(x86)}\Inno Setup 6\ISCC.exe", "$env:ProgramFiles\Inno Setup 6\ISCC.exe")) {
  if (-not $iscc -and (Test-Path $c)) { $iscc = $c }
}
if (-not $iscc) { throw "Inno Setup 6 not found (winget install JRSoftware.InnoSetup)" }
$clean = $Version -replace '^v', ''
& $iscc "/DVersion=$clean" "/DSyncthingVersion=$SyncthingVersion" "$here\savehub.iss"
if ($LASTEXITCODE) { throw "ISCC failed" }
Get-Item "$out\SaveHub-Setup-$clean.exe"
