<#
.SYNOPSIS
  Build one plugin under plugins/<slug>/ into three platform archives.

.DESCRIPTION
  Produces dist/<binaryName>_<version>_<goos>_<goarch>.tar.gz with layout:
    manifest.json
    bin/<goos>_<goarch>/<binaryName>[.exe]
    web/... (if present)
    LICENSE
  With -UpdateMarket, also calls scripts/update_market.py to refresh the root
  leting-market.json (release asset URLs point to this monorepo repository).

.EXAMPLE
  powershell -ExecutionPolicy Bypass -File scripts/package.ps1 -Plugin scraper
  powershell -ExecutionPolicy Bypass -File scripts/package.ps1 -Plugin scraper -UpdateMarket
#>
param(
  [Parameter(Mandatory = $true)]
  [string]$Plugin,
  [string]$OutDir = "dist",
  [switch]$SkipTests,
  [switch]$UpdateMarket
)

$ErrorActionPreference = "Stop"
$repoRoot = Split-Path -Parent $PSScriptRoot
$pluginDir = Join-Path $repoRoot (Join-Path "plugins" $Plugin)
$manifestPath = Join-Path $pluginDir "manifest.json"
if (-not (Test-Path $manifestPath)) {
  throw "plugin manifest not found: $manifestPath"
}

$manifest = Get-Content -Raw -Encoding UTF8 $manifestPath | ConvertFrom-Json
$binaryName = $manifest.binaryName
$version = $manifest.version
$utf8 = New-Object System.Text.UTF8Encoding($false)

if (-not (Get-Command go -ErrorAction SilentlyContinue)) {
  throw "go executable not found in PATH"
}

$resolvedOut = if ([System.IO.Path]::IsPathRooted($OutDir)) { $OutDir } else { Join-Path $repoRoot $OutDir }
if (Test-Path $resolvedOut) { Remove-Item -Recurse -Force $resolvedOut }
New-Item -ItemType Directory -Force -Path $resolvedOut | Out-Null

$previousLocation = Get-Location
try {
  Set-Location $pluginDir

  if (-not $SkipTests) {
    Write-Host "== go test ./... =="
    & go test ./...
    if ($LASTEXITCODE -ne 0) { throw "go test failed" }
    Write-Host "== go vet ./... =="
    & go vet ./...
    if ($LASTEXITCODE -ne 0) { throw "go vet failed" }
  }

  $cmdPackages = @(& go list -f '{{.ImportPath}}' ./cmd/...)
  if ($LASTEXITCODE -ne 0 -or $cmdPackages.Count -ne 1) {
    throw "expected exactly one main package under ./cmd/, found: $($cmdPackages -join ', ')"
  }
  $cmdPkg = $cmdPackages[0].Trim()

  $targets = @(
    @{ goos = "linux"; goarch = "amd64" },
    @{ goos = "linux"; goarch = "arm64" },
    @{ goos = "windows"; goarch = "amd64" }
  )
  $oldCgo = $env:CGO_ENABLED
  try {
    $env:CGO_ENABLED = "0"
    foreach ($t in $targets) {
      $goos = $t.goos
      $goarch = $t.goarch
      $platform = "${goos}_${goarch}"
      $ext = if ($goos -eq "windows") { ".exe" } else { "" }
      $pkgDir = Join-Path $resolvedOut "pkg-$goos-$goarch"
      if (Test-Path $pkgDir) { Remove-Item -Recurse -Force $pkgDir }
      $binDir = Join-Path $pkgDir "bin\$platform"
      New-Item -ItemType Directory -Force -Path $binDir | Out-Null
      $binPath = Join-Path $binDir "$binaryName$ext"
      $env:GOOS = $goos
      $env:GOARCH = $goarch
      Write-Host "== build $goos/$goarch =="
      & go build -trimpath -ldflags "-s -w" -o $binPath $cmdPkg
      if ($LASTEXITCODE -ne 0) { throw "go build failed for $goos/$goarch" }
      Copy-Item (Join-Path $pluginDir "manifest.json") (Join-Path $pkgDir "manifest.json")
      if (Test-Path (Join-Path $pluginDir "LICENSE")) {
        Copy-Item (Join-Path $pluginDir "LICENSE") (Join-Path $pkgDir "LICENSE")
      } else {
        Copy-Item (Join-Path $repoRoot "LICENSE") (Join-Path $pkgDir "LICENSE")
      }
      $webDir = Join-Path $pluginDir "web"
      $tarEntries = @("manifest.json", "bin/$platform", "LICENSE")
      if (Test-Path $webDir) {
        Copy-Item -Recurse $webDir (Join-Path $pkgDir "web")
        $tarEntries += "web"
      }
      $assetName = "$($binaryName)_$($version)_$($goos)_$($goarch).tar.gz"
      $assetPath = Join-Path $resolvedOut $assetName
      & tar -czf $assetPath -C $pkgDir @tarEntries
      if ($LASTEXITCODE -ne 0) { throw "tar failed for $assetName" }
      Remove-Item -Recurse -Force $pkgDir
      $hash = (Get-FileHash -Algorithm SHA256 -Path $assetPath).Hash.ToLowerInvariant()
      $size = (Get-Item $assetPath).Length
      Write-Host ("  {0} size={1} sha256={2}" -f $assetName, $size, $hash)
    }
  } finally {
    $env:CGO_ENABLED = $oldCgo
    Remove-Item Env:GOOS -ErrorAction SilentlyContinue
    Remove-Item Env:GOARCH -ErrorAction SilentlyContinue
  }

  if ($UpdateMarket) {
    $tag = "$Plugin-v$version"
    $python = Get-Command python -ErrorAction SilentlyContinue
    if (-not $python) { $python = Get-Command python3 -ErrorAction SilentlyContinue }
    if (-not $python) { throw "python not found in PATH" }
    $marketScript = Join-Path $repoRoot "scripts\update_market.py"
    & $python.Source $marketScript --slug $Plugin --tag $tag --dist $resolvedOut
    if ($LASTEXITCODE -ne 0) { throw "update_market.py failed" }
  }
} finally {
  Set-Location $previousLocation
}

Write-Host "Done. Assets in $resolvedOut"
