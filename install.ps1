$ErrorActionPreference = "Stop"
try {
    [Net.ServicePointManager]::SecurityProtocol = [Net.ServicePointManager]::SecurityProtocol -bor [Net.SecurityProtocolType]::Tls12
} catch {}

$Repo = "tangchengxiang666/DocSync"
$Version = if ($env:DOCSYNC_VERSION) { $env:DOCSYNC_VERSION } else { "latest" }
$InstallDir = if ($env:DOCSYNC_INSTALL_DIR) { $env:DOCSYNC_INSTALL_DIR } else { Join-Path $HOME ".local\bin" }

$RawArch = if ($env:PROCESSOR_ARCHITEW6432) { $env:PROCESSOR_ARCHITEW6432 } else { $env:PROCESSOR_ARCHITECTURE }
if (-not $RawArch) { $RawArch = "AMD64" }
$Arch = switch ($RawArch.ToLowerInvariant()) {
    "amd64" { "amd64" }
    "x64"   { "amd64" }
    "arm64" { "arm64" }
    default { throw "Unsupported architecture: $RawArch" }
}

if ($Version -eq "latest") {
    $release = Invoke-RestMethod -Uri "https://api.github.com/repos/$Repo/releases/latest" -Headers @{ "User-Agent" = "DocSync-Installer" }
    $Version = $release.tag_name
    if (-not $Version) {
        throw "Failed to resolve latest release tag from GitHub."
    }
}

if ($Version -notmatch '^[a-zA-Z0-9._+-]+\z') { throw "Invalid release version" }
$Archive = "docsync_${Version}_windows_${Arch}.zip"
$BaseUrl = "https://github.com/$Repo/releases/download/$Version"
$TmpDir = Join-Path ([System.IO.Path]::GetTempPath()) ("docsync-install-" + [System.Guid]::NewGuid().ToString("N"))
New-Item -ItemType Directory -Path $TmpDir | Out-Null

try {
    Write-Host "Downloading DocSync $Version (windows/$Arch)..."
    $ArchivePath = Join-Path $TmpDir $Archive
    $ChecksumsPath = Join-Path $TmpDir "checksums.txt"
    Invoke-WebRequest -Uri "$BaseUrl/$Archive" -OutFile $ArchivePath
    Invoke-WebRequest -Uri "$BaseUrl/checksums.txt" -OutFile $ChecksumsPath

    $Pattern = '^(\S+)\s+\*?' + [regex]::Escape($Archive) + '$'
    $Entries = @(Select-String -LiteralPath $ChecksumsPath -CaseSensitive -Pattern $Pattern)
    if ($Entries.Count -ne 1) {
        throw "Missing or ambiguous checksum for $Archive"
    }
    $Expected = $Entries[0].Matches[0].Groups[1].Value
    if ((Get-FileHash -LiteralPath $ArchivePath -Algorithm SHA256).Hash -ne $Expected) {
        throw "Checksum verification failed for $Archive"
    }

    Expand-Archive -Path $ArchivePath -DestinationPath $TmpDir -Force
    New-Item -ItemType Directory -Path $InstallDir -Force | Out-Null
    $TargetExe = Join-Path $InstallDir "docsync.exe"
    Copy-Item -Path (Join-Path $TmpDir "docsync.exe") -Destination $TargetExe -Force

    $UserPath = [Environment]::GetEnvironmentVariable("Path", "User")
    $Parts = @()
    if ($UserPath) { $Parts = $UserPath -split ";" }
    if ($Parts -notcontains $InstallDir) {
        $NewPath = if ($UserPath) { "$UserPath;$InstallDir" } else { $InstallDir }
        [Environment]::SetEnvironmentVariable("Path", $NewPath, "User")
        $env:Path = "$env:Path;$InstallDir"
        Write-Host "Added $InstallDir to user PATH."
    }

    Write-Host "Installed docsync $Version to $TargetExe"
    Write-Host "Run 'docsync --version' in a new terminal to verify."
} finally {
    Remove-Item -Path $TmpDir -Recurse -Force -ErrorAction SilentlyContinue
}
