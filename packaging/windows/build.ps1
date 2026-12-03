param([string]$Version = '1.0.0')
$ErrorActionPreference = 'Stop'
$here = Split-Path -Parent $MyInvocation.MyCommand.Path
$stage = Resolve-Path (Join-Path $here '..\stage\windows-amd64')
$out = Join-Path $here '..\out'
New-Item -ItemType Directory -Force $out | Out-Null
$iscc = (Get-Command iscc.exe -ErrorAction SilentlyContinue).Source
if (-not $iscc) { throw 'iscc.exe not found (install Inno Setup 6)' }
& $iscc "/DStageDir=$stage" "/DAppVersion=$Version" "/DOutDir=$(Resolve-Path $out)" (Join-Path $here 'tubbyfish-link.iss')
if ($LASTEXITCODE -ne 0) { throw "iscc failed: $LASTEXITCODE" }
