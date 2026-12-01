param([ValidateSet('run','build','test','test-cover','lint','fmt','swagger','token','docker-up','docker-down')][string]$Task = 'run')
$ErrorActionPreference = 'Stop'
. (Join-Path $PSScriptRoot 'env.ps1')
Push-Location (Join-Path $PSScriptRoot '..')
try {
    switch ($Task) {
        'run' { go run ./cmd/api }
        'build' { go build -o bin/micro_anime.exe ./cmd/api }
        'test' { go test ./... }
        'test-cover' { go test ./... '-coverprofile=coverage.out'; if ($LASTEXITCODE -eq 0) { go tool cover '-func=coverage.out' } }
        'lint' { golangci-lint run }
        'fmt' { gofmt -w cmd internal api tests }
        'swagger' { go test ./tests/contract }
        'token' { go run ./cmd/token }
        'docker-up' { docker compose up --build -d }
        'docker-down' { docker compose down }
    }
    if ($LASTEXITCODE -ne 0) { throw "Task $Task gagal: $LASTEXITCODE" }
} finally { Pop-Location }
