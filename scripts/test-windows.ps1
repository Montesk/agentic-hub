# Run in a fresh PowerShell process. All paths and environment changes are local to this test.
param([Parameter(Mandatory)][string]$Commit)
$ErrorActionPreference = 'Stop'
$dist = Join-Path $PSScriptRoot '../build/dist'
$archive = 'hub_windows_amd64.tar.gz'
$file = Join-Path $dist $archive
$hash = (Get-FileHash $file -Algorithm SHA256).Hash
if (!(Select-String -Path "$dist/checksums.txt" -Pattern "^$hash [ *]$([regex]::Escape($archive))$")) {
    throw 'Windows archive checksum mismatch'
}

$env:USERPROFILE = Join-Path $env:TEMP "hub test $([guid]::NewGuid())"
$env:HOME = $env:USERPROFILE
$env:HUB_HOME = $null
$env:HUB_ENV = $null
$bin = Join-Path $env:USERPROFILE '.local\bin'
New-Item -ItemType Directory -Path $bin | Out-Null
tar.exe -xzf $file -C $bin hub.exe
if ($LASTEXITCODE -ne 0) { throw 'Extraction failed' }
$env:Path = "$bin;$env:Path"
Set-Location -LiteralPath $env:USERPROFILE
if ((Get-Command hub).Source -ne "$bin\hub.exe") { throw 'Wrong executable' }
$version = hub version
if ($version -notlike "*($Commit)*windows/amd64") { throw "Unexpected version $version" }
hub init
if ($LASTEXITCODE -ne 0) { throw 'Initialization failed' }
hub skill install --user --agent all
if ($LASTEXITCODE -ne 0) { throw 'Skill installation failed' }
foreach ($agent in '.agents', '.claude') {
    $skill = Get-Content -Raw "$agent/skills/agentic-hub/SKILL.md"
    if (!$skill.Contains('& "' + $bin.Replace('\', '/') + '/hub.exe" --home')) { throw "Wrong invocation for $agent" }
}
$bashVersion = & "$env:ProgramFiles\Git\bin\bash.exe" --noprofile --norc -c 'hub version'
if ($LASTEXITCODE -ne 0 -or $bashVersion -ne $version) { throw 'Git Bash version mismatch' }
Write-Output "Verified $version in PowerShell and Git Bash"
