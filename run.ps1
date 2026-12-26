# Windows equivalent of the Makefile: .\run.ps1 <target> [-Offline]
param(
    [Parameter(Mandatory)]
    [ValidateSet('seed', 'run-contractor', 'run-mcp', 'run-api', 'run-web', 'test')]
    [string]$Target,
    # Use the keyword-rule model instead of Gemini.
    [switch]$Offline
)

$backend = Join-Path $PSScriptRoot 'backend'
$frontend = Join-Path $PSScriptRoot 'frontend'
if ($Offline) { $env:LLM_MODE = 'offline' }

switch ($Target) {
    'seed'           { go -C $backend run ./cmd/mcp-civic -seed }
    'run-contractor' { go -C $backend run ./cmd/mock-contractor }
    'run-mcp'        { go -C $backend run ./cmd/mcp-civic -http 127.0.0.1:8081 }
    'run-api'        { go -C $backend run ./cmd/server }
    'run-web'        { npm --prefix $frontend install; npm --prefix $frontend run dev }
    'test' {
        go -C $backend test ./...
        if ($LASTEXITCODE -ne 0) { exit $LASTEXITCODE }
        npm --prefix $frontend install
        npm --prefix $frontend run typecheck
    }
}
exit $LASTEXITCODE
