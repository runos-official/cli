& { # PowerShell reads up to the closing brace before it runs a line, so a download that is cut off is an error.
# The braces also keep the variables and settings of this script out of the user's session.
#
# RunOS CLI installer for Windows.
#
# This file is STATIC. The RunOS API serves it unchanged at /cli.ps1, the same file for everyone.
#
#   irm https://api.runos.com/cli.ps1 | iex
#   $RunOSRelease = 'v1.2.3'; irm https://api.runos.com/cli.ps1 | iex
#
# $env:RUNOS_VERSION does the same as $RunOSRelease. The release is checked against the release
# tag shape before anything runs. The installer downloads the exact release archive from GitHub
# Releases and installs it only when its sha256 matches the digest in the RunOS validated
# registry, which is written only after the release's build-provenance attestation is verified.
# When the GitHub CLI is there, it must confirm the signature of the archive too.
#
# The source of truth for this file is the CLI repository (installer/cli-install.ps1). The RunOS
# API ships a copy pinned at its build, and a test fails when the copy and this file differ.

$ErrorActionPreference = "Stop"

# --- The release pin: checked before anything runs ---------------------------------------------

$tagPattern = '^v[0-9]+\.[0-9]+\.[0-9]+(-[0-9A-Za-z.]+)?$'
$pin = ""
if (Get-Variable -Name RunOSRelease -ErrorAction SilentlyContinue) {
    $pin = [string]$RunOSRelease
} elseif (-not [string]::IsNullOrEmpty($env:RUNOS_VERSION)) {
    $pin = [string]$env:RUNOS_VERSION
}
if (-not [string]::IsNullOrEmpty($pin)) {
    if (-not $pin.StartsWith("v")) { $pin = "v$pin" }
    if ($pin -cnotmatch $tagPattern) {
        # Never echo the refused value.
        Write-Host "RunOS CLI installer: the release is malformed (expected a release tag such as v1.2.3)." -ForegroundColor Red
        # A throw and not an exit: see Abort-Install.
        throw "Nothing was installed."
    }
}

Write-Host "RunOS CLI Installer" -ForegroundColor Green
Write-Host ""

# The validated digest registry (public read). Only the release validator writes it.
$registryBase = "https://runoscdn.com/cli/validated"

# Detect architecture
$arch = if ([Environment]::Is64BitOperatingSystem) {
    if ($env:PROCESSOR_ARCHITECTURE -eq "ARM64") { "arm64" } else { "amd64" }
} else { "amd64" }
$platform = "windows"

# Abort fails closed: prints a clear reason and stops without installing anything. It throws, because
# `exit` in a script that came through `iex` closes the window before anybody can read the reason.
function Abort-Install([string]$message) {
    Write-Host ""
    Write-Host "Installation aborted: $message" -ForegroundColor Red
    throw "The RunOS CLI was not installed."
}

# The pointer and the digest come from the registry itself: a redirect is refused, because Windows
# PowerShell also follows one from https to http. GitHub redirects the archive; the digest guards that.

# Resolve the version (tag) to install: the pin, else the validated current.json pointer. A pin
# with no validated digest yet fails closed with "version pending verification".
$pinned = $false
$tag = ""
if (-not [string]::IsNullOrEmpty($pin)) {
    $tag = $pin
    $pinned = $true
} else {
    try {
        $current = Invoke-RestMethod -Uri "$registryBase/current.json" -TimeoutSec 30 -MaximumRedirection 0
    } catch {
        Abort-Install "could not resolve the current validated version"
    }
    $tag = [string]$current.version
    if ([string]::IsNullOrEmpty($tag)) {
        Abort-Install "could not parse the current validated version"
    }
    if ($tag -cnotmatch $tagPattern) {
        Abort-Install "the registry named a malformed version"
    }
}

# Fetch the validated digest for this exact tag + platform.
$digestUrl = "$registryBase/$tag/runos-$platform-$arch.sha256"
$expected = ""
try {
    $resp = Invoke-WebRequest -Uri $digestUrl -UseBasicParsing -TimeoutSec 30 -MaximumRedirection 0
    $expected = ([string]$resp.Content).Trim().ToLower()
} catch {
    $expected = ""
}
if ([string]::IsNullOrEmpty($expected)) {
    if ($pinned) {
        Abort-Install "version $tag is pending verification (no validated digest yet)"
    }
    Abort-Install "verification failed: no validated digest for $tag ($platform-$arch)"
}
if ($expected -cnotmatch '^[0-9a-f]{64}$') {
    Abort-Install "verification failed: the registry digest for $tag is malformed"
}

# Install directory
$installDir = Join-Path $env:LOCALAPPDATA "RunOS\bin"
$target = Join-Path $installDir "runos.exe"
if (!(Test-Path $installDir)) {
    New-Item -ItemType Directory -Path $installDir -Force | Out-Null
}

# Download the archive by EXACT tag into a temp dir (never Expand-Archive'd
# before verification).
$archiveUrl = "https://github.com/runos-official/cli/releases/download/$tag/runos-$platform-$arch.zip"
$tmpDir = Join-Path $env:TEMP "runos-install"
if (Test-Path $tmpDir) { Remove-Item -Recurse -Force $tmpDir }
New-Item -ItemType Directory -Path $tmpDir -Force | Out-Null
$archivePath = Join-Path $tmpDir "runos.zip"

Write-Host "Downloading RunOS CLI $tag from GitHub..." -ForegroundColor Yellow
Write-Host "  Source: $archiveUrl"
Write-Host "  View source code: https://github.com/runos-official/cli"
Write-Host ""
try {
    Invoke-WebRequest -Uri $archiveUrl -OutFile $archivePath -UseBasicParsing
} catch {
    Remove-Item -Recurse -Force $tmpDir -ErrorAction SilentlyContinue
    Abort-Install "could not download the release archive for $tag"
}

# Verify the download against the validated digest. Fail closed.
$computed = (Get-FileHash -Path $archivePath -Algorithm SHA256).Hash.ToLower()
if ($computed -ne $expected) {
    Write-Host "  expected: $expected" -ForegroundColor Yellow
    Write-Host "  computed: $computed" -ForegroundColor Yellow
    Remove-Item -Recurse -Force $tmpDir -ErrorAction SilentlyContinue
    Abort-Install "verification failed: archive digest does not match the validated digest"
}
Write-Host "Verified digest (sha256 matches the validated registry)." -ForegroundColor Green

# --- The signature of the archive ----------------------------------------------------------------
# The same rule as cli-install.sh. When the GitHub CLI is present, verify the ARCHIVE against its
# build-provenance attestation, pinned to the release workflow and OIDC issuer that the release
# validator enforces. Every release in the registry has one, so gh must say yes. The install goes on
# without a yes only when the check could not run: gh absent, too old or not signed in, no network, a
# rate limit, or GitHub down. The digest above already pinned this exact artifact for that case.
# Any other answer stops the install, also a text that this script does not know.
$attestRepo = "runos-official/cli"
$attestSanRegex = '^https://github\.com/runos-official/cli/\.github/workflows/[^@]+@.+$'
$attestOidcIssuer = "https://token.actions.githubusercontent.com"

function Write-SignatureWarning([string]$reason) {
    Write-Host ""
    Write-Host "Signature verification skipped: $reason" -ForegroundColor Yellow
    Write-Host "  This is the optional signature-level check. Your install is still digest-verified" -ForegroundColor Yellow
    Write-Host "  (sha256 matched the validated registry). For best security, verify by signature," -ForegroundColor Yellow
    Write-Host "  not just by SHA: install + authenticate a recent GitHub CLI" -ForegroundColor Yellow
    Write-Host "  (gh >= 2.49, then 'gh auth login'), then re-run this installer." -ForegroundColor Yellow
}

# Invoke-Gh returns the exit code of gh and all that it printed. Windows PowerShell makes an error of
# each line on stderr, and with "Stop" the first one would end the script. A gh that does not start
# is a failure of its own, never a yes.
function Invoke-Gh([string]$gh, [string[]]$ghArguments) {
    $ErrorActionPreference = "Continue"
    $PSNativeCommandUseErrorActionPreference = $false
    $userHost = $env:GH_HOST
    try {
        # Someone who works with a GitHub Enterprise server must ask github.com here.
        $env:GH_HOST = "github.com"
        $lines = & $gh @ghArguments 2>&1 | ForEach-Object {
            if ($_ -is [System.Management.Automation.ErrorRecord]) { $_.Exception.Message } else { [string]$_ }
        }
        return @{ Code = $LASTEXITCODE; Text = (@($lines) -join "`n") }
    } catch {
        return @{ Code = 1; Text = $_.Exception.Message }
    } finally {
        $env:GH_HOST = $userHost
    }
}

# True when gh could not do the check. Keep the list equal to attestation_not_run in cli-install.sh.
function Test-AttestationNotRun($check) {
    # gh ends with 4 when there is no sign-in.
    if ($check.Code -eq 4) { return $true }
    $reasons = @(
        'HTTP 401', 'HTTP 429', 'HTTP 5[0-9][0-9]', '(returned|http) status code:? 5[0-9][0-9]', 'rate limit',
        'error connecting to', 'dial tcp', 'proxyconnect tcp', 'no such host', 'connection refused', 'connection reset by peer',
        'network is unreachable', 'no route to host', 'i/o timeout', 'TLS handshake timeout', 'Client[.]Timeout exceeded',
        # gh could not load the trust roots of Sigstore, which it gets from the network.
        'no valid Sigstore verifiers could be initialized', 'public good verifier is not available'
    )
    return $check.Text -cmatch ($reasons -join '|')
}

$gh = Get-Command gh -CommandType Application -ErrorAction SilentlyContinue | Select-Object -First 1
if (-not $gh) {
    Write-SignatureWarning "the GitHub CLI ('gh') is not installed"
} else {
    # gh before 2.49 answers "unknown command". A gh that fails in another way is not "too old": it
    # goes on to the check, and that stops.
    $help = Invoke-Gh $gh.Source @("attestation", "verify", "--help")
    if ($help.Code -ne 0 -and $help.Text -cmatch "unknown command") {
        Write-SignatureWarning "this 'gh' is too old for 'attestation verify' (need gh >= 2.49)"
    } else {
        # The exit code alone is no yes: gh 2.61.0 to 2.66.1 can end with 0 without a check
        # (CVE-2025-25204). A yes is exit 0 with a verification result in the JSON.
        $check = Invoke-Gh $gh.Source @("attestation", "verify", $archivePath, "--format", "json", "--repo", $attestRepo,
            "--cert-identity-regex", $attestSanRegex, "--cert-oidc-issuer", $attestOidcIssuer)
        if ($check.Code -eq 0 -and $check.Text.Contains('"verificationResult"')) {
            Write-Host "Verified build-provenance attestation signature (gh attestation verify)." -ForegroundColor Green
        } elseif ($check.Code -ne 0 -and (Test-AttestationNotRun $check)) {
            $firstLine = $check.Text -split "`n" | Where-Object { $_.Trim() } | Select-Object -First 1
            Write-SignatureWarning "gh could not complete attestation verification ($firstLine)"
        } else {
            Write-Host $check.Text
            Remove-Item -Recurse -Force $tmpDir -ErrorAction SilentlyContinue
            Abort-Install "the GitHub CLI did not confirm that RunOS signed ${tag}; update the GitHub CLI (gh) and run this installer again, and if it stops again, do not use this release and tell RunOS support"
        }
    }
}

# Verified: write the new binary beside the old one, and give it the name when it is complete. A full
# disk then leaves the old one, or none, and never a broken one.
if (Test-Path $target -PathType Container) { Abort-Install "$target is a folder" }
$newBinary = Join-Path $installDir (".runos-new." + [guid]::NewGuid().ToString("N") + ".exe")
try {
    Expand-Archive -Path $archivePath -DestinationPath $tmpDir -Force
    $unpacked = Join-Path $tmpDir "runos.exe"
    Copy-Item $unpacked $newBinary
    $size = (Get-Item $newBinary -Force).Length
    if ($size -eq 0 -or $size -ne (Get-Item $unpacked).Length) { throw "the file is not complete" }
} catch {
    Remove-Item -Force $newBinary -ErrorAction SilentlyContinue
    Remove-Item -Recurse -Force $tmpDir -ErrorAction SilentlyContinue
    Abort-Install "could not write runos.exe to $installDir (is the disk full?)"
}
Remove-Item -Recurse -Force $tmpDir -ErrorAction SilentlyContinue
try {
    if (Test-Path $target) {
        # One step for the file system. A null backup name must be NullString, or PowerShell passes "".
        [System.IO.File]::Replace($newBinary, $target, [NullString]::Value)
    } else {
        [System.IO.File]::Move($newBinary, $target)
    }
} catch {
    Remove-Item -Force $newBinary -ErrorAction SilentlyContinue
    Abort-Install "could not put runos.exe in $installDir (does runos still run? close it and run this installer again)"
}

Write-Host "Installed to $target" -ForegroundColor Green

# Add to PATH if not already there
$userPath = [Environment]::GetEnvironmentVariable("Path", "User")
if ($userPath -notlike "*$installDir*") {
    [Environment]::SetEnvironmentVariable("Path", "$userPath;$installDir", "User")
    Write-Host "Added $installDir to PATH" -ForegroundColor Yellow
}

# Only for the text below: a problem here says nothing about the install.
$version = ""
try { $version = & $target version 2>$null } catch { $version = "" }
Write-Host ""
Write-Host "============================================================" -ForegroundColor Green
Write-Host "  RunOS CLI Installation Complete" -ForegroundColor Green
Write-Host "============================================================" -ForegroundColor Green
Write-Host ""
if ($version) {
    Write-Host "  Version:     $version" -ForegroundColor Yellow
    Write-Host ""
}
Write-Host "  Next steps:" -ForegroundColor Yellow
Write-Host "    1. Open a new terminal window"
Write-Host "    2. Run 'runos login' to sign in"
Write-Host "    3. Run 'runos mcp configure claude' in your project directory"
Write-Host ""
Write-Host "  You can close this window now." -ForegroundColor DarkGray
Write-Host ""
}
