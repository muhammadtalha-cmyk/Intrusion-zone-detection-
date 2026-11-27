$ErrorActionPreference = 'Stop'
Set-Location (Join-Path $PSScriptRoot '..')
if (!(Test-Path demo.mp4)) {
 ffmpeg -hide_banner -loglevel error -y -f lavfi -i 'testsrc2=size=960x540:rate=15' -t 24 -c:v libx264 -threads 1 -pix_fmt yuv420p -g 30 -keyint_min 30 -sc_threshold 0 demo.mp4
 if ($LASTEXITCODE -ne 0) { throw 'Demo video creation failed' }
}
& ./scripts/build.ps1
$env:DEMO = 'true'
if (!$env:DATA_DIR) { $env:DATA_DIR = 'data-demo' }
if (!$env:LISTEN) { $env:LISTEN = '127.0.0.1:8080' }
Write-Host 'Demo: http://127.0.0.1:8080 | admin / Demo-Change-Me-123! (unless overridden)'
& ./bin/intrusionguard.exe
