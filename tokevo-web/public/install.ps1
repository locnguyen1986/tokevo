#Requires -Version 5.1
<#
.SYNOPSIS
    Tokevo CLI Installer for Windows

.DESCRIPTION
    Downloads the compiled Tokevo CLI binary, verifies its SHA-256 against the
    release manifest, installs it, and runs initial authentication.

    The binary comes from the "release source": a URL that serves manifest.json
    and the tokevo-windows-x64.exe binary. In order: -ReleasesUrl, the
    TOKEVO_RELEASES_URL environment variable (also read by `tokevo update`),
    then the latest GitHub Release of locnguyen1986/tokevo.

.PARAMETER ReleasesUrl
    Override the release source (a mirror or an internal server)

.PARAMETER ApiUrl
    API to sign in to (e.g., http://localhost:8080); the default is the CLI's
    built-in local stack

.PARAMETER CommandName
    Another name for the command, such as your company's: acme gives
    `acme launch claude`. tokevo keeps working. The TOKEVO_CLI_COMMAND
    environment variable does the same.

.PARAMETER NoPathUpdate
    Install without changing the Windows user PATH.

.EXAMPLE
    iwr -useb https://raw.githubusercontent.com/locnguyen1986/tokevo/main/tokevo-web/public/install.ps1 | iex

.EXAMPLE
    # A mirror, via environment variable
    $env:TOKEVO_RELEASES_URL="https://mirror.example.com/tokevo"; iwr -useb https://raw.githubusercontent.com/locnguyen1986/tokevo/main/tokevo-web/public/install.ps1 | iex

.EXAMPLE
    # Local script with parameters
    .\install.ps1 -ReleasesUrl "http://localhost:3001/cli" -ApiUrl "http://localhost:8080"
#>

[CmdletBinding()]
param(
    [Parameter(Mandatory = $false)]
    [string]$ReleasesUrl,

    [Parameter(Mandatory = $false)]
    [string]$ApiUrl = "", # TOKEVO_INSTALLER_DEFAULT_API_URL
    [Parameter(Mandatory = $false)]
    [string]$CommandName = $env:TOKEVO_CLI_COMMAND,
    [switch]$NoPathUpdate
)

[Net.ServicePointManager]::SecurityProtocol = [Net.SecurityProtocolType]::Tls12

function Write-Banner {
    Write-Host ""
    Write-Host "tokevo" -ForegroundColor White
    Write-Host ""
}

function Copy-CommandNames {
    param([string]$From, [string]$To)
    Get-ChildItem -Path (Join-Path $From "*.cmd") -File -ErrorAction SilentlyContinue |
        Where-Object { (Get-Content -LiteralPath $_.FullName -TotalCount 1) -like "@rem Another name for Tokevo*" } |
        ForEach-Object { Copy-Item -LiteralPath $_.FullName -Destination $To -Force }
}

function Write-Info    { param([string]$Message); Write-Host "[i] $Message" -ForegroundColor Blue }
function Write-Success { param([string]$Message); Write-Host "[+] $Message" -ForegroundColor Green }
function Write-Warn    { param([string]$Message); Write-Host "[!] $Message" -ForegroundColor Yellow }
function Write-ErrorMsg { param([string]$Message); Write-Host "[-] $Message" -ForegroundColor Red }
function Write-Detail  { param([string]$Message); if ($env:TOKEVO_DEBUG) { Write-Host "    $Message" -ForegroundColor DarkGray } }

function Get-ReleasesUrl {
    if ($ReleasesUrl) { return $ReleasesUrl.TrimEnd('/') }
    if ($env:TOKEVO_RELEASES_URL) { return $env:TOKEVO_RELEASES_URL.TrimEnd('/') }
    return "https://github.com/locnguyen1986/tokevo/releases/latest/download" # TOKEVO_INSTALLER_DEFAULT_URL
}

function Lock-Install {
    param([string]$Path)
    for ($i = 0; $i -lt 240; $i++) {
        try {
            $stream = [System.IO.File]::Open($Path, 'OpenOrCreate', 'ReadWrite', 'ReadWrite')
            try {
                $stream.Lock(0, 1)
                return $stream
            }
            catch {
                $stream.Dispose()
            }
        }
        catch { }
        Start-Sleep -Milliseconds 250
    }
    return $null
}

function Get-ReleaseNumber {
    param([string]$Value)
    return ($Value.Trim() -replace '^tokevo-(prod-|stag-|dev-)?', '' -replace '^[vV]', '')
}

function Get-ReleaseDirName {
    param([string]$Version, [long]$Stamp)
    if ($Version -and $Version -match '^[A-Za-z0-9_+-][A-Za-z0-9._+-]*$') { return $Version.Trim() }
    return "unversioned-$Stamp"
}

function Test-ReleaseBinary {
    param([string]$Exe, [string]$Expected)
    $hadSkip = Test-Path Env:\TOKEVO_SKIP_AUTO_UPDATE
    $previousSkip = $env:TOKEVO_SKIP_AUTO_UPDATE
    $env:TOKEVO_SKIP_AUTO_UPDATE = "1"
    try {
        $output = (& $Exe --version 2>$null | Out-String).Trim()
        $exitCode = $LASTEXITCODE
    }
    catch {
        return "$_"
    }
    finally {
        if ($hadSkip) { $env:TOKEVO_SKIP_AUTO_UPDATE = $previousSkip }
        else { Remove-Item Env:\TOKEVO_SKIP_AUTO_UPDATE -ErrorAction SilentlyContinue }
    }
    if ($exitCode -ne 0) { return "exit code $exitCode" }
    if (-not $output) { return "no version output" }
    $reported = ($output -split '\s+')[-1]
    if ($Expected -and ((Get-ReleaseNumber $reported) -ne (Get-ReleaseNumber $Expected))) {
        return "it reports $reported, expected $Expected"
    }
    return $null
}

function Get-BinLinkType {
    if ($null -ne $IsWindows -and -not $IsWindows) { return "SymbolicLink" }
    return "Junction"
}

function Test-IsJunction {
    param([string]$Path)
    $item = Get-Item -LiteralPath $Path -Force -ErrorAction SilentlyContinue
    return [bool]($item -and ($item.Attributes -band [IO.FileAttributes]::ReparsePoint))
}

function Set-JunctionTarget {
    param([string]$Link, [string]$Target)
    if (-not ([System.Management.Automation.PSTypeName]'TokevoInstaller.Junction').Type) {
        Add-Type -TypeDefinition @"
using System;
using System.ComponentModel;
using System.IO;
using System.Runtime.InteropServices;
using System.Text;
using Microsoft.Win32.SafeHandles;

namespace TokevoInstaller {
    public static class Junction {
        [DllImport("kernel32.dll", SetLastError = true, CharSet = CharSet.Unicode)]
        static extern SafeFileHandle CreateFileW(string name, uint access, uint share, IntPtr security,
            uint disposition, uint flags, IntPtr template);

        [DllImport("kernel32.dll", SetLastError = true)]
        static extern bool DeviceIoControl(SafeFileHandle device, uint code, byte[] input, int inputSize,
            IntPtr output, int outputSize, out int returned, IntPtr overlapped);

        public static void SetTarget(string link, string target) {
            string full = Path.GetFullPath(target).TrimEnd('\\');
            if (full.StartsWith(@"\\?\")) { full = full.Substring(4); }
            byte[] substitute = Encoding.Unicode.GetBytes(@"\??\" + full);
            byte[] print = Encoding.Unicode.GetBytes(full);
            // Both names are NUL-terminated inside the path buffer.
            int dataLength = 8 + substitute.Length + 2 + print.Length + 2;
            if (8 + dataLength > 16 * 1024) { throw new ArgumentException("Junction target path is too long."); }
            byte[] buffer = new byte[8 + dataLength];
            BitConverter.GetBytes(0xA0000003u).CopyTo(buffer, 0);            // IO_REPARSE_TAG_MOUNT_POINT
            BitConverter.GetBytes((ushort)dataLength).CopyTo(buffer, 4);
            BitConverter.GetBytes((ushort)0).CopyTo(buffer, 8);              // SubstituteNameOffset
            BitConverter.GetBytes((ushort)substitute.Length).CopyTo(buffer, 10);
            BitConverter.GetBytes((ushort)(substitute.Length + 2)).CopyTo(buffer, 12); // PrintNameOffset
            BitConverter.GetBytes((ushort)print.Length).CopyTo(buffer, 14);
            substitute.CopyTo(buffer, 16);
            print.CopyTo(buffer, 16 + substitute.Length + 2);

            // GENERIC_WRITE, share all, OPEN_EXISTING,
            // FILE_FLAG_BACKUP_SEMANTICS | FILE_FLAG_OPEN_REPARSE_POINT.
            using (SafeFileHandle handle = CreateFileW(link, 0x40000000, 7, IntPtr.Zero, 3, 0x02200000, IntPtr.Zero)) {
                if (handle.IsInvalid) { throw new Win32Exception(Marshal.GetLastWin32Error()); }
                int returned;
                if (!DeviceIoControl(handle, 0x000900A4, buffer, buffer.Length, IntPtr.Zero, 0, out returned, IntPtr.Zero)) {
                    throw new Win32Exception(Marshal.GetLastWin32Error());
                }
            }
        }
    }
}
"@
    }
    [TokevoInstaller.Junction]::SetTarget($Link, $Target)
}

function Test-IsInstallFile {
    param([string]$Name, [string]$ExeName)
    $stem = [IO.Path]::GetFileNameWithoutExtension($ExeName)
    return ($Name -ieq $ExeName) -or $Name.StartsWith("$ExeName.", [StringComparison]::OrdinalIgnoreCase) -or
        ($Name -ieq "$stem.ps1") -or ($Name -ieq "$stem.cmd")
}

function Switch-BinDirectory {
    param([string]$BinDir, [string]$ReleaseDir, [string]$VersionsDir, [string]$ExeName, [long]$Stamp)

    if (Test-IsJunction $BinDir) {
        if ((Get-BinLinkType) -eq "Junction") {
            try {
                Set-JunctionTarget $BinDir $ReleaseDir
                return $true
            }
            catch {
                Write-Warn "Could not switch $BinDir : $_"
                return $false
            }
        }
        [System.IO.Directory]::Delete($BinDir)
        New-Item -ItemType SymbolicLink -Path $BinDir -Target $ReleaseDir | Out-Null
        return $true
    }

    if (-not (Test-Path -LiteralPath $BinDir)) {
        try {
            New-Item -ItemType (Get-BinLinkType) -Path $BinDir -Target $ReleaseDir -ErrorAction Stop | Out-Null
            return $true
        }
        catch {
            Write-Warn "Could not create $BinDir : $_"
            return $false
        }
    }

    $children = @(Get-ChildItem -LiteralPath $BinDir -Force)
    $ours = @($children | Where-Object { -not $_.PSIsContainer -and (Test-IsInstallFile $_.Name $ExeName) })
    if ($ours.Count -eq $children.Count) {
        $legacyDir = Join-Path $VersionsDir "legacy-$Stamp"
        New-Item -ItemType Directory -Path $legacyDir -Force | Out-Null
        $moved = @()
        try {
            foreach ($file in $ours) {
                Move-Item -LiteralPath $file.FullName -Destination (Join-Path $legacyDir $file.Name) -ErrorAction Stop
                $moved += $file.Name
            }
            Remove-Item -LiteralPath $BinDir -Force -ErrorAction Stop
            New-Item -ItemType (Get-BinLinkType) -Path $BinDir -Target $ReleaseDir -ErrorAction Stop | Out-Null
            return $true
        }
        catch {
            New-Item -ItemType Directory -Path $BinDir -Force | Out-Null
            foreach ($name in $moved) {
                Move-Item -LiteralPath (Join-Path $legacyDir $name) -Destination (Join-Path $BinDir $name) -ErrorAction SilentlyContinue
            }
            if (-not (Get-ChildItem -LiteralPath $legacyDir -Force)) {
                Remove-Item -LiteralPath $legacyDir -Force -ErrorAction SilentlyContinue
            }
        }
    }

    $target = Join-Path $BinDir $ExeName
    $aside = "$target.old-$Stamp"
    $movedAside = $false
    try {
        if (Test-Path -LiteralPath $target) {
            Move-Item -LiteralPath $target -Destination $aside -ErrorAction Stop
            $movedAside = $true
        }
        Copy-Item -LiteralPath (Join-Path $ReleaseDir $ExeName) -Destination $target -ErrorAction Stop
    }
    catch {
        if ($movedAside) {
            Remove-Item -LiteralPath $target -Force -ErrorAction SilentlyContinue
            Move-Item -LiteralPath $aside -Destination $target -ErrorAction SilentlyContinue
        }
        Write-Warn "Could not replace $target : $_"
        return $false
    }
    Remove-Item -LiteralPath $aside -Force -ErrorAction SilentlyContinue
    $stem = [IO.Path]::GetFileNameWithoutExtension($ExeName)
    foreach ($ext in @(".ps1", ".cmd")) {
        $stale = Join-Path $BinDir "$stem$ext"
        if (Test-Path -LiteralPath $stale) {
            Remove-Item -LiteralPath $stale -Force -ErrorAction SilentlyContinue
            Write-Info "Removed old wrapper: $stem$ext"
        }
    }
    return $true
}

function Remove-UnusedReleases {
    param([string]$VersionsDir, [string]$KeepDir)
    foreach ($dir in @(Get-ChildItem -LiteralPath $VersionsDir -Directory -Force)) {
        if ($dir.FullName -ieq $KeepDir) { continue }
        Remove-Item -LiteralPath $dir.FullName -Recurse -Force -ErrorAction SilentlyContinue
    }
}

function Main {
    Write-Banner

    $releasesUrl = Get-ReleasesUrl
    Write-Detail "Release source: $releasesUrl"

    $cliName = "tokevo"
    $configDirName = ".tokevo"
    $label = ""
    $defaultBand = "" # TOKEVO_INSTALLER_DEFAULT_BAND
    $band = if ($env:TOKEVO_BAND) { $env:TOKEVO_BAND } else { $defaultBand }
    switch -Regex ($band) {
        '^(dev|development)$' { $cliName = "tokevo-dev"; $configDirName = ".tokevo-dev"; $label = " (development)" }
        '^(stag|staging|stg)$' { $cliName = "tokevo-stag"; $configDirName = ".tokevo-stag"; $label = " (staging)" }
    }

    $binaryName = "$cliName-windows-x64.exe"
    $manifestUrl = "$releasesUrl/manifest.json"

    Write-Info "Installing Tokevo$label..."

    try {
        $manifest = Invoke-RestMethod -Uri $manifestUrl -UseBasicParsing
    }
    catch {
        Write-ErrorMsg "Failed to download the release manifest from $manifestUrl : $_"
        return
    }

    $expectedHash = $manifest."sha256_$binaryName"
    if (-not $expectedHash) {
        Write-ErrorMsg "No CLI binary available for Windows at $manifestUrl"
        return
    }

    $installRoot = Join-Path $env:USERPROFILE $configDirName
    $binDir = Join-Path $installRoot "bin"
    $versionsDir = Join-Path $installRoot "versions"
    $exeName = "$cliName.exe"
    $installPath = Join-Path $binDir $exeName
    New-Item -ItemType Directory -Path $versionsDir -Force | Out-Null

    $lock = Lock-Install (Join-Path $installRoot "update.lock")
    if (-not $lock) {
        Write-ErrorMsg "Another Tokevo update is still running; try again when it finishes."
        return
    }
    try {
        $stamp = [DateTimeOffset]::UtcNow.ToUnixTimeMilliseconds()
        $stagingDir = Join-Path $versionsDir ".staging-$PID-$stamp"
        New-Item -ItemType Directory -Path $stagingDir -Force | Out-Null
        $tmpPath = Join-Path $stagingDir $exeName
        $binaryUrl = "$releasesUrl/$binaryName"
        try {
            Write-Detail "Downloading $binaryUrl"
            Invoke-WebRequest -Uri $binaryUrl -UseBasicParsing -OutFile $tmpPath
        }
        catch {
            Remove-Item -LiteralPath $stagingDir -Recurse -Force -ErrorAction SilentlyContinue
            Write-ErrorMsg "Failed to download CLI binary: $_"
            return
        }

        $actualHash = (Get-FileHash -Path $tmpPath -Algorithm SHA256).Hash
        if ($actualHash -ne $expectedHash) {
            Remove-Item -LiteralPath $stagingDir -Recurse -Force -ErrorAction SilentlyContinue
            Write-ErrorMsg "Downloaded binary failed checksum verification."
            Write-Host "  expected sha256 $expectedHash"
            Write-Host "  got      sha256 $actualHash"
            return
        }
        Write-Detail "sha256 $actualHash"
        Write-Success "Downloaded and verified"

        $releaseName = Get-ReleaseDirName $manifest.version $stamp
        $releaseDir = Join-Path $versionsDir $releaseName
        if (Test-Path -LiteralPath $releaseDir) { $releaseDir = "$releaseDir.$stamp" }
        Move-Item -LiteralPath $stagingDir -Destination $releaseDir -ErrorAction Stop
        $releaseExe = Join-Path $releaseDir $exeName
        if ((Get-BinLinkType) -eq "SymbolicLink") { & chmod +x $releaseExe }

        $probeError = Test-ReleaseBinary $releaseExe $manifest.version
        if ($probeError) {
            Remove-Item -LiteralPath $releaseDir -Recurse -Force -ErrorAction SilentlyContinue
            Write-ErrorMsg "The downloaded binary did not start correctly: $probeError"
            return
        }

        Copy-CommandNames $binDir $releaseDir
        if (-not (Switch-BinDirectory $binDir $releaseDir $versionsDir $exeName $stamp)) {
            Write-ErrorMsg "Could not install $cliName into $binDir."
            return
        }
        Remove-UnusedReleases $versionsDir $releaseDir

        Write-Success "Installed $cliName ($installPath)"
    }
    finally {
        $lock.Dispose()
    }

    $currentPath = [Environment]::GetEnvironmentVariable("PATH", "User")
    if (-not $NoPathUpdate -and (-not $currentPath -or $currentPath -notlike "*$binDir*")) {
        if ($currentPath) {
            [Environment]::SetEnvironmentVariable("PATH", "$binDir;$currentPath", "User")
        }
        else {
            [Environment]::SetEnvironmentVariable("PATH", "$binDir", "User")
        }
        $env:PATH = "$binDir;$env:PATH"
        Write-Success "Added $binDir to your PATH"
        Write-Info "'$cliName' works here now; terminals that were already open need a restart."
    }

    Write-Host ""

    if ($CommandName -and $CommandName -ne $cliName) {
        & $installPath alias $CommandName
        if ($LASTEXITCODE -ne 0) { Write-Warn "Use '$cliName' instead of '$CommandName'." }
    }

    if ($env:TOKEVO_SKIP_AUTH -eq "1") {
        Write-Host "Installed. Run '$cliName auth' to sign in." -ForegroundColor Green
        Write-Host ""
        return
    }

    Write-Info "Signing in..."
    Write-Host ""

    $authArgs = @("auth")
    if ($ApiUrl) {
        $authArgs += "--api-url"
        $authArgs += $ApiUrl
    }
    & $installPath @authArgs

    Write-Host ""
    Write-Host "Setup complete!" -ForegroundColor Green
    Write-Host ""
}

try {
    Main
}
catch {
    Write-Host ""
    Write-Host "[-] Unexpected error: $_" -ForegroundColor Red
    Write-Host ""
}
