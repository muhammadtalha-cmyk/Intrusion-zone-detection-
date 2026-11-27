param([string]$Config = '')
$ErrorActionPreference = 'Stop'
Set-Location (Join-Path $PSScriptRoot '..')
& ./scripts/build.ps1
$detector = $null
try {
 if ($env:DETECTOR_TYPE -ne 'mock') {
  if (!(Test-Path .venv/Scripts/python.exe)) { throw 'Create .venv and install requirements first; see RUN.md.' }
  $detector = Start-Process -FilePath '.venv/Scripts/python.exe' -ArgumentList 'detector/service.py' -NoNewWindow -PassThru
  Start-Sleep -Seconds 1
  if ($detector.HasExited) { throw 'Detector exited; inspect its error above.' }
 }
 if ($Config) { & ./bin/intrusionguard.exe -config $Config } else { & ./bin/intrusionguard.exe }
} finally {
 if ($detector -and !$detector.HasExited) { Stop-Process -Id $detector.Id }
}
