# Run in a fresh PowerShell process. Stop at extraction so PATH stays untouched.
$ErrorActionPreference = "Stop"
$env:DOCSYNC_VERSION = "v0.0.1"
$env:PROCESSOR_ARCHITEW6432 = "AMD64"
$env:DOCSYNC_INSTALL_DIR = Join-Path ([IO.Path]::GetTempPath()) ([Guid]::NewGuid().ToString("N"))

function Invoke-WebRequest {
    param($Uri, $OutFile)
    if ($Uri.EndsWith("checksums.txt")) {
        Set-Content -LiteralPath $OutFile -Value $Manifest -Encoding ASCII
    } else {
        [IO.File]::WriteAllText($OutFile, "test")
    }
}

function Expand-Archive {
    param($Path, $DestinationPath, [switch]$Force)
    throw "Reached extraction"
}

$FileName = "docsync_v0.0.1_windows_amd64.zip"
$Hash = "9f86d081884c7d659a2feaa0c55ad015a3bf4f1b2b0b822cd15d6c15b0f00a08"
foreach ($Scenario in "missing", "duplicate", "mismatch", "suffix", "valid") {
    $Manifest = switch ($Scenario) {
        "missing"   { "" }
        "duplicate" { "$Hash  $FileName"; "$Hash  $FileName" }
        "mismatch"  { ("0" * 64) + "  $FileName" }
        "suffix"    { "$Hash  alt_$FileName" }
        "valid"     { "$Hash  $FileName" }
    }
    try {
        & "$PSScriptRoot/../install.ps1"
        throw "Unexpected installer completion"
    } catch {
        $ExpectedError = if ($Scenario -eq "valid") { "^Reached extraction$" } else { "checksum" }
        if ($_.Exception.Message -notmatch $ExpectedError) { throw }
        Write-Output "$Scenario passed"
    }
}
