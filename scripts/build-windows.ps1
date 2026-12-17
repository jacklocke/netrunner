# Compila NetRunner per Windows in dist\windows\ e apre la cartella con l'eseguibile.
# Le varianti sono compilate in parallelo:
#   dist\windows\netrunner.exe         con console, senza dipendenze in piu'
#   dist\windows\netrunner-tray.exe    icona nella tray, nessuna console (-tags tray)
#   dist\windows\netrunner-desktop.exe finestra desktop HUD, nessuna console (-tags desktop)
#
# Uso (da PowerShell, in qualunque cartella):
#   .\scripts\build-windows.ps1                    # tutte, architettura di questo PC
#   .\scripts\build-windows.ps1 -Variant desktop   # all | both (console + tray) | console | tray | desktop
#   .\scripts\build-windows.ps1 -Arch arm64        # amd64 | arm64 | 386
#   .\scripts\build-windows.ps1 -Test              # esegue prima i test
#   .\scripts\build-windows.ps1 -NoOpen            # non apre Esplora file
#
# Oppure doppio click su build-windows.bat.
# L icona e' gia' nei file rsrc_windows_*.syso: "go build" la incorpora da solo.

param(
    [ValidateSet("all", "both", "console", "tray", "desktop")]
    [string]$Variant = "all",
    [ValidateSet("", "amd64", "arm64", "386")]
    [string]$Arch = "",
    [switch]$Test,
    [switch]$NoOpen
)

$ErrorActionPreference = "Stop"
$root = Split-Path -Parent $PSScriptRoot
Set-Location $root

if (-not (Get-Command go -ErrorAction SilentlyContinue)) {
    Write-Host "Go non trovato nel PATH. Installalo da https://go.dev/dl/ e riapri il terminale." -ForegroundColor Red
    exit 1
}

if ($Arch -eq "") { $Arch = (& go env GOARCH).Trim() }

# Ereditate dai processi "go build" avviati sotto.
$env:CGO_ENABLED = "0"
$env:GOOS = "windows"
$env:GOARCH = $Arch

if ($Test) {
    Write-Host "Test in corso..." -ForegroundColor Cyan
    & go test ./...
    if ($LASTEXITCODE -ne 0) { Write-Host "Test falliti: compilazione annullata." -ForegroundColor Red; exit 1 }
}

$dist = Join-Path $root "dist\windows"
New-Item -ItemType Directory -Force -Path $dist | Out-Null

# Avvia "go build" in background; stderr finisce in un file temporaneo.
function Start-GoBuild([string]$Out, [string]$Tags, [string]$Ldflags) {
    # Le varianti sono indipendenti: se una fallisce le altre restano. Un exe
    # di una compilazione precedente va tolto, altrimenti sembrerebbe nuovo.
    Remove-Item $Out -ErrorAction SilentlyContinue
    $argLine = "build -trimpath"
    if ($Tags) { $argLine += " -tags $Tags" }
    $argLine += " -ldflags `"$Ldflags`" -o `"$Out`" ."
    $log = [System.IO.Path]::GetTempFileName()
    $p = Start-Process -FilePath "go" -ArgumentList $argLine -NoNewWindow -PassThru -RedirectStandardError $log
    $null = $p.Handle # senza questo, in PowerShell 5.1 ExitCode resta vuoto
    return [pscustomobject]@{ Out = $Out; Proc = $p; Log = $log }
}

$builds = @()
if (@("all", "both", "console") -contains $Variant) {
    $builds += Start-GoBuild (Join-Path $dist "netrunner.exe") "" "-s -w"
}
if (@("all", "both", "tray") -contains $Variant) {
    $builds += Start-GoBuild (Join-Path $dist "netrunner-tray.exe") "tray" "-s -w -H=windowsgui"
}
if (@("all", "desktop") -contains $Variant) {
    # Ebitengine su Windows non usa cgo: basta Go.
    $builds += Start-GoBuild (Join-Path $dist "netrunner-desktop.exe") "desktop" "-s -w -H=windowsgui"
}
Write-Host "Compilo $($builds.Count) variante/i in parallelo (windows/$Arch)..." -ForegroundColor Cyan

$failed = $false
$last = $null
$done = @()
$fails = @()
foreach ($b in $builds) {
    $b.Proc.WaitForExit()
    $errText = Get-Content $b.Log -Raw
    Remove-Item $b.Log -ErrorAction SilentlyContinue
    if ($b.Proc.ExitCode -ne 0) {
        Write-Host "Compilazione di $(Split-Path -Leaf $b.Out) fallita:" -ForegroundColor Red
        Write-Host $errText
        Write-Host "(Se l'eseguibile e' in esecuzione, chiudilo e riprova.)" -ForegroundColor Yellow
        $failed = $true
        $fails += Split-Path -Leaf $b.Out
    } else {
        $size = "{0:N1} MB" -f ((Get-Item $b.Out).Length / 1MB)
        Write-Host "Fatto: $($b.Out) ($size)" -ForegroundColor Green
        $last = $b.Out
        $done += Split-Path -Leaf $b.Out
    }
}

# Apre Esplora file con l'eseguibile selezionato.
if ($last -and -not $NoOpen) { Start-Process explorer.exe -ArgumentList "/select,`"$last`"" }
if ($failed) {
    $ok = if ($done.Count) { $done -join ", " } else { "nessuna" }
    Write-Host "Riuscite: $ok - Fallite: $($fails -join ', ')" -ForegroundColor Yellow
    exit 1
}
