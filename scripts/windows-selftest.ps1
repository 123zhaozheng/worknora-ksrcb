#requires -Version 5.1
[CmdletBinding()]
param(
    [ValidateSet('up', 'status', 'stop')][string]$Action = 'up',
    [ValidateRange(1,65535)][int]$Port = 17860,
    [ValidatePattern('^[a-z0-9][a-z0-9-]{0,23}$')][string]$Instance
)
$ErrorActionPreference = 'Stop'
$root = Split-Path -Parent $PSScriptRoot
$project = if ($Instance) { "kxz-selftest-$Instance" } else { 'kxz-selftest' }
$envName = if ($Instance) { ".env.selftest.$Instance" } else { '.env.selftest' }
$settings = Join-Path $root $envName
$compose = @('compose', '--project-name', $project, '--env-file', $settings,
    '-f', (Join-Path $root 'compose.selftest.yml'))

function New-Hex([int]$n) {
    $bytes = New-Object byte[] $n
    $rng = [Security.Cryptography.RandomNumberGenerator]::Create()
    try { $rng.GetBytes($bytes) } finally { $rng.Dispose() }
    return [BitConverter]::ToString($bytes).Replace('-', '').ToLowerInvariant()
}

# Do not log the rendered Compose configuration: it contains test credentials.
function Invoke-Docker([string[]]$Arguments) {
    & docker @Arguments
    if ($LASTEXITCODE -ne 0) { throw "Docker exited with code $LASTEXITCODE." }
}

$oldPort = $env:KXZ_PORT
$oldRev = $env:KXZ_SOURCE_REV
Push-Location -LiteralPath $root
try {
    $context = (Invoke-Docker @('context', 'show'))
    $endpoint = if ($env:DOCKER_HOST -and !$env:DOCKER_CONTEXT) {
        $env:DOCKER_HOST
    } else {
        Invoke-Docker @('context', 'inspect', '--format', '{{.Endpoints.docker.Host}}', $context)
    }
    if ($endpoint -notmatch '^(npipe|unix)://') {
        throw 'Use a local Docker Desktop context, not a remote Docker daemon.'
    }
    $os = Invoke-Docker @('info', '--format', '{{.OSType}}')
    if ($os -ne 'linux') { throw 'Start Docker Desktop in Linux containers mode.' }
    $null = Invoke-Docker @('compose', 'version')

    # The five keys below must come from this checkout, not inherited shell variables.
    foreach ($key in @('KXZ_DB_PASSWORD','KXZ_REDIS_PASSWORD','KXZ_AES_KEY',
                        'KXZ_SIGNING_KEY','KXZ_JWT_SECRET')) {
        if ([Environment]::GetEnvironmentVariable($key)) {
            throw "Unset $key in this shell: this stack reads its own $envName."
        }
    }
    if (!(Test-Path -LiteralPath $settings -PathType Leaf)) {
        if ($Action -ne 'up') { throw "No $envName in this checkout." }
        $filter = "label=com.docker.compose.project=$project"
        $vols = @(Invoke-Docker @('volume','ls','--filter',$filter,'--quiet'))
        $boxes = @(Invoke-Docker @('ps','--all','--filter',$filter,'--quiet'))
        if ($vols.Count -or $boxes.Count) {
            throw "Existing self-test data found. Restore its original $envName; no new keys were generated."
        }
        $lines = @("KXZ_DB_PASSWORD=$(New-Hex 24)", "KXZ_REDIS_PASSWORD=$(New-Hex 24)",
            "KXZ_AES_KEY=$(New-Hex 16)", "KXZ_SIGNING_KEY=$(New-Hex 32)",
            "KXZ_JWT_SECRET=$(New-Hex 32)")
        $bytes = [Text.Encoding]::ASCII.GetBytes(($lines -join "`n") + "`n")
        $stream = [IO.File]::Open($settings, [IO.FileMode]::CreateNew, [IO.FileAccess]::Write, [IO.FileShare]::None)
        try { $stream.Write($bytes, 0, $bytes.Length) } finally { $stream.Dispose() }
    }

    $env:KXZ_PORT = "$Port"
    $env:KXZ_SOURCE_REV = (git rev-parse --short=12 HEAD)
    if ($LASTEXITCODE -ne 0) { throw 'Run this launcher from a Git checkout.' }
    Invoke-Docker ($compose + @('config','--quiet'))
    switch ($Action) {
        status { Invoke-Docker ($compose + @('ps')); break }
        stop   { Invoke-Docker ($compose + @('stop')); break }
        up {
            # Never start, stop or remove any other Compose project. Keep volumes.
            Invoke-Docker ($compose + @('up','--build','--detach','--wait','--wait-timeout','420'))
            $url = "http://127.0.0.1:$Port"
            $page = Invoke-WebRequest -UseBasicParsing -Uri "$url/" -TimeoutSec 15
            if ($page.StatusCode -ne 200 -or $page.Content -notmatch 'id="app"') {
                throw 'The frontend did not return the app shell.'
            }
            $auth = Invoke-RestMethod -Uri "$url/api/v1/auth/config" -TimeoutSec 15
            if ($auth.success -ne $true -or !$auth.registration_mode) {
                throw 'The frontend started but its nginx-to-Go API check failed.'
            }
            $stage = $auth.bank_registration.stage
            if ($stage -notin @('first_admin','employee','setup_locked')) {
                throw 'The API is not serving the expected bank registration flow. Verify the checkout and the built images.'
            }
            Write-Host "Ready: $url  |  project $project  |  source $env:KXZ_SOURCE_REV"
            switch ($stage) {
                first_admin  { Write-Host 'On this private machine only: register the first administrator with your own address. No department is required.' }
                employee     { Write-Host 'Sign in as the existing administrator. New employees choose a department and wait for approval.' }
                setup_locked { Write-Host 'First registration is locked. Check the existing database with its administrator; do not reset its volumes.' }
            }
            Write-Host 'No account or password was pre-created. Model and parser integrations are not tested by this health check.'
        }
    }
} finally {
    $env:KXZ_PORT = $oldPort
    $env:KXZ_SOURCE_REV = $oldRev
    Pop-Location
}
