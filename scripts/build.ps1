$ErrorActionPreference = 'Stop'
Set-Location (Join-Path $PSScriptRoot '..')
New-Item -ItemType Directory -Force bin | Out-Null
$env:CGO_ENABLED = '0'
go build -buildvcs=false -mod=vendor -trimpath -o bin/intrusionguard.exe ./cmd/intrusionguard
if ($LASTEXITCODE -ne 0) { throw 'Go build failed' }
