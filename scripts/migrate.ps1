param([ValidateSet('up','down','status')][string]$Action = 'status')
$ErrorActionPreference = 'Stop'
. (Join-Path $PSScriptRoot 'env.ps1')
if (-not $env:DATABASE_URL) {
    throw 'Set DATABASE_URL (postgres://user:password@localhost:5432/micro_anime?sslmode=disable); URL-encode credential.'
}
& goose -dir (Join-Path $PSScriptRoot '../migrations') postgres $env:DATABASE_URL $Action
if ($LASTEXITCODE -ne 0) { throw "Migrasi gagal: $LASTEXITCODE" }
