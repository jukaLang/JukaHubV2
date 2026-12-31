# JukaHub SD-card installer (Windows)
#
# Usage:
#   .\scripts\install-sdcard.ps1 -SdCard D:\ -Package .\player\dist\JukaHub-SDCARD
param(
    [Parameter(Mandatory = $true)][string]$SdCard,
    [string]$Package = ""
)

$ErrorActionPreference = "Stop"

if (-not (Test-Path $SdCard)) { throw "SD card mount not found: $SdCard" }

if ([string]::IsNullOrWhiteSpace($Package)) {
    foreach ($cand in @("player\dist\JukaHub-SDCARD","JukaHub-SDCARD","JukaHub-Trimui")) {
        if (Test-Path (Join-Path $cand "Apps\JukaHub")) { $Package = $cand; break }
        if (Test-Path (Join-Path $cand "JukaHub")) { $Package = $cand; break }
    }
}
if ([string]::IsNullOrWhiteSpace($Package)) { throw "No package found. Pass -Package." }

$pkgDir = $Package
if (Test-Path $Package -PathType Leaf) {
    if ($Package -like "*.zip") {
        $tmp = New-TemporaryFile | ForEach-Object { Remove-Item $_; New-Item -ItemType Directory -Path $_ }
        Expand-Archive -Path $Package -DestinationPath $tmp -Force
        if (Test-Path (Join-Path $tmp "Apps\JukaHub")) { $pkgDir = $tmp }
        else {
            $found = Get-ChildItem $tmp -Recurse -Directory -Filter JukaHub | Where-Object { $_.FullName -match "Apps" } | Select-Object -First 1
            if (-not $found) { throw "Apps\JukaHub not found in archive" }
            $pkgDir = $found.Parent.Parent.FullName
        }
    } else { throw "Unsupported package file: $Package" }
}

if (Test-Path (Join-Path $pkgDir "Apps\JukaHub")) {
    $src = Join-Path $pkgDir "Apps\JukaHub"
} elseif (Test-Path (Join-Path $pkgDir "JukaHub")) {
    $src = $pkgDir
} else {
    throw "Package does not contain a JukaHub app folder"
}

$dest = Join-Path $SdCard "Apps\JukaHub"
New-Item -ItemType Directory -Force -Path (Join-Path $SdCard "Apps") | Out-Null
New-Item -ItemType Directory -Force -Path $dest | Out-Null
Copy-Item -Path (Join-Path $src "*") -Destination $dest -Recurse -Force

Write-Host "JukaHub installed into $dest"
Write-Host "Eject the card, insert it into the handheld, power on, then open Apps -> JukaHub."