$ErrorActionPreference = 'Stop'

$repo = Split-Path -Parent $PSScriptRoot
$tempDirectory = Join-Path ([IO.Path]::GetTempPath()) ('nexus-corpus-compat-' + [Guid]::NewGuid().ToString('N'))
$modFile = Join-Path $tempDirectory 'compare.mod'
$sumFile = Join-Path $tempDirectory 'compare.sum'
$previousGoWork = $env:GOWORK
$corpusModule = 'github.com/nexus-scholar/scholar-corpus@v0.1.0'

Push-Location -LiteralPath $repo
try {
    $env:GOWORK = 'off'
    New-Item -ItemType Directory -Path $tempDirectory | Out-Null
    Copy-Item -LiteralPath 'go.mod' -Destination $modFile
    Copy-Item -LiteralPath 'go.sum' -Destination $sumFile

    go mod edit "-modfile=$modFile" "-require=$corpusModule"
    if ($LASTEXITCODE -ne 0) { throw 'Could not prepare the compatibility test module.' }
    go mod download "-modfile=$modFile" $corpusModule
    if ($LASTEXITCODE -ne 0) { throw 'Could not download Scholar Corpus v0.1.0.' }
    go test "-modfile=$modFile" -mod=readonly -tags=corpus_compat -count=1 -v -run '^TestResearchCorpusV010Compatibility$' ./tests/feature
    if ($LASTEXITCODE -ne 0) { throw 'The Corpus compatibility test failed.' }
} finally {
    $env:GOWORK = $previousGoWork
    Pop-Location
    foreach ($file in $modFile, $sumFile) {
        if (Test-Path -LiteralPath $file) { Remove-Item -LiteralPath $file }
    }
    if (Test-Path -LiteralPath $tempDirectory) { Remove-Item -LiteralPath $tempDirectory }
}
