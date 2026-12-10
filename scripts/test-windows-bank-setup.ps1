#requires -Version 5.1
# Runs the launcher in a disposable directory with deliberately synthetic engine/API responses.
# Real compose rendering and full Windows/Desktop and database tests are separate checks.
$ErrorActionPreference = 'Stop'
$tmp = Join-Path ([IO.Path]::GetTempPath()) ("kxz-setup-" + [guid]::NewGuid().ToString('N'))
$null = New-Item (Join-Path $tmp 'scripts') -ItemType Directory -Force
$launcher = Join-Path (Join-Path $tmp 'scripts') 'windows-selftest.ps1'
Copy-Item (Join-Path $PSScriptRoot 'windows-selftest.ps1') $launcher
$global:KxzStage = 'first_admin'
$global:KxzHasVolumes = $false
$global:KxzHost = 'npipe://localhost/test'
$global:KxzDockerArgs = @()
$global:KxzTestPassed = 0
function Assert([bool]$Condition,[string]$Description) {
    if (!$Condition) { throw $Description }
    $global:KxzTestPassed++
}
function git { $global:LASTEXITCODE = 0; 'fixtureabcdef' }
function docker {
    $global:LASTEXITCODE = 0
    $line = $args -join ' '
    $global:KxzDockerArgs += $line
    switch -Wildcard ($line) {
        'context show'    { 'desktop-linux' }
        'context inspect*'{ $global:KxzHost }
        'info --format*'  { 'linux' }
        'volume ls*'      { if ($global:KxzHasVolumes) { 'old-project-volume' } }
    }
}
function Invoke-WebRequest { return @{ StatusCode = 200; Content = '<div id="app"></div>' } }
function Invoke-RestMethod { return @{success=$true;registration_mode='self_serve';bank_registration=@{stage=$global:KxzStage}} }
try {
    $output = (& $launcher 6>&1) -join "`n"
    $oldfile = Join-Path $tmp '.env.selftest'
    $initial = @(Get-Content -LiteralPath $oldfile)
    Assert ($initial.Count -eq 5 -and (($initial -join "`n") -notmatch 'EMAIL')) 'An email or extra key was generated.'
    Assert ($output -match 'first administrator' -and $output -notmatch '@example') 'Invalid first-admin guidance.'
    Assert (($global:KxzDockerArgs -join "`n") -match '--project-name kxz-selftest --env-file') 'Original project name changed.'
    Add-Content -LiteralPath $oldfile -Value 'KXZ_ADMIN_EMAIL=legacy@example.invalid'
    $oldHash = (Get-FileHash -LiteralPath $oldfile).Hash
    $global:KxzStage = 'employee'
    $output = (& $launcher 6>&1) -join "`n"
    Assert ((Get-FileHash -LiteralPath $oldfile).Hash -eq $oldHash) 'Legacy secrets changed.'
    Assert ($output -match 'wait for approval' -and $output -notmatch 'legacy@example.invalid') 'Legacy address was used.'
    $global:KxzStage = 'setup_locked'
    $output = (& $launcher -Instance bank-review -Port 17861 6>&1) -join "`n"
    $newfile = Join-Path $tmp '.env.selftest.bank-review'
    Assert ((Test-Path $newfile) -and ($output -match '127.0.0.1:17861') -and ($output -match 'First registration is locked')) 'Named test used incorrect stage, port or environment file.'
    Assert (((Get-Content -LiteralPath $newfile)[0] -ne $initial[0]) -and (Get-FileHash $oldfile).Hash -eq $oldHash) 'Named instance reused secrets or modified legacy instance.'
    $global:KxzStage = 'unrecognised'
    $rejected = $false
    try { $null = & $launcher 6>&1 } catch { $rejected = $_ -match 'expected bank registration flow' }
    Assert $rejected 'Stale API accepted.'
    $global:KxzHasVolumes = $true
    $rejected = $false
    try { $null = & $launcher -Instance no-keys 6>&1 } catch { $rejected = $_ -match 'Existing self-test data found' }
    Assert ($rejected -and !(Test-Path (Join-Path $tmp '.env.selftest.no-keys'))) 'Keys replaced for orphaned project volumes.'
    $before = $global:KxzDockerArgs.Count
    $null = & $launcher -Instance bank-review -Action stop 6>&1
    Assert (($global:KxzDockerArgs[-1] -match '--project-name kxz-selftest-bank-review .* stop$') -and ($global:KxzDockerArgs.Count -gt $before)) 'Stop targeted wrong stack.'
    Assert (($global:KxzDockerArgs -join "`n") -notmatch 'down -v|volume prune|system prune') 'Destructive Docker command observed.'
    $global:KxzHost = 'tcp://non-local.invalid:2375'
    $rejected = $false
    try { $null = & $launcher -Instance wrong-host 6>&1 } catch { $rejected = $_ -match 'not a remote Docker daemon' }
    Assert ($rejected -and !(Test-Path (Join-Path $tmp '.env.selftest.wrong-host'))) 'Remote daemon allowed.'
    Write-Host "PASS: $global:KxzTestPassed launcher checks (synthetic Docker and HTTP)."
} finally {
    Remove-Item -LiteralPath $tmp -Recurse -Force
}
