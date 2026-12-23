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
        Abort-Install "could not resolve the current validated version ($($_.Exception.Message))"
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
try {
    $resp = Invoke-WebRequest -Uri $digestUrl -UseBasicParsing -TimeoutSec 30 -MaximumRedirection 0
    $expected = ([string]$resp.Content).Trim().ToLower()
} catch {
    # Only a 404 says that the registry has no digest.
    if ([int]$_.Exception.Response.StatusCode -ne 404) {
        Abort-Install "could not read the validated digest of $tag ($($_.Exception.Message))"
    }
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
$tmpDir = Join-Path $env:TEMP ("runos-install-" + [guid]::NewGuid().ToString("N"))
New-Item -ItemType Directory -Path $tmpDir -Force | Out-Null
$archivePath = Join-Path $tmpDir "runos.zip"

Write-Host "Downloading RunOS CLI $tag from GitHub..." -ForegroundColor Yellow
Write-Host "  Source: $archiveUrl"
Write-Host "  View source code: https://github.com/runos-official/cli"
Write-Host ""
# No answer in a minute, or a transfer that stops for a minute, ends with an error. Only newer versions of
# PowerShell have the second limit. Windows PowerShell 5.1 gives up by itself after 5 minutes.
$download = @{ Uri = $archiveUrl; OutFile = $archivePath; UseBasicParsing = $true; TimeoutSec = 60 }
if ((Get-Command Invoke-WebRequest).Parameters.ContainsKey("OperationTimeoutSeconds")) { $download.OperationTimeoutSeconds = 60 }
try {
    Invoke-WebRequest @download
} catch {
    $cause = $_.Exception.Message
    Remove-Item -Recurse -Force $tmpDir -ErrorAction SilentlyContinue
    Abort-Install "could not download the release archive for $tag ($cause)"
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
        'Proxy Authentication Required', 'error connecting to', 'dial tcp', 'read tcp', 'write tcp', 'proxyconnect tcp', 'no such host', 'connection refused', 'connection reset by peer',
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

# Verified: write the new files beside the old ones, and give them their names when they are complete. A
# full disk then leaves the old runos, or none, and never a broken one.

# Move-WithRetry: a program such as a virus scanner can hold a new file for a moment.
function Move-WithRetry([string]$from, [string]$to) {
    for ($try = 1; ; $try++) {
        try { Move-Item -LiteralPath $from -Destination $to; return } catch { if ($try -ge 5) { throw } }
        Start-Sleep -Milliseconds 300
    }
}

# Install-File gives a complete new file its name. Windows cannot overwrite a program that runs, but it can
# rename one, so the old file first goes aside, as in `runos update`. When the new file cannot take its
# place, the old one goes back. When that fails too, both files stay and the text names them.
function Install-File([string]$new, [string]$name) {
    $place = Join-Path $installDir $name
    $aside = $new -replace '[.]new$', '.old'
    $hadOld = Test-Path -LiteralPath $place
    try {
        if ($hadOld) { Move-WithRetry $place $aside }
        Move-WithRetry $new $place
    } catch {
        $cause = $_.Exception.Message
        if ($hadOld -and -not (Test-Path -LiteralPath $place)) {
            try { Move-WithRetry $aside $place } catch {
                Abort-Install "could not put $name in $installDir ($cause). The old file is now $aside and the new one is ${new}: rename one of them to $name"
            }
        }
        Remove-NewFiles
        Abort-Install "could not put $name in $installDir ($cause)"
    }
    # Windows keeps the old file while it runs. The next install removes it.
    Remove-Item -LiteralPath $aside -Force -ErrorAction SilentlyContinue
}

function Remove-NewFiles {
    foreach ($file in $newFiles.Values) { Remove-Item -LiteralPath $file -Force -ErrorAction SilentlyContinue }
}

if (Test-Path -LiteralPath $target -PathType Container) { Abort-Install "$target is a folder" }
$newFiles = @{}
try {
    Expand-Archive -Path $archivePath -DestinationPath $tmpDir -Force
    # The VPN needs wintun.dll beside runos.exe. The first releases do not have it.
    foreach ($name in "runos.exe", "wintun.dll") {
        $unpacked = Join-Path $tmpDir $name
        if ($name -ne "runos.exe" -and -not (Test-Path -LiteralPath $unpacked)) {
            Write-Host "RunOS CLI $tag has no $name, so the VPN of runos does not work with it." -ForegroundColor Yellow
            continue
        }
        $newFiles[$name] = Join-Path $installDir (".$name." + [guid]::NewGuid().ToString("N") + ".new")
        Copy-Item $unpacked $newFiles[$name]
        $size = (Get-Item -LiteralPath $newFiles[$name] -Force).Length
        if ($size -eq 0 -or $size -ne (Get-Item -LiteralPath $unpacked).Length) { throw "the file is not complete" }
    }
} catch {
    $cause = $_.Exception.Message
    Remove-NewFiles
    Remove-Item -Recurse -Force $tmpDir -ErrorAction SilentlyContinue
    Abort-Install "could not write runos.exe to $installDir ($cause)"
}
Remove-Item -Recurse -Force $tmpDir -ErrorAction SilentlyContinue

# runos.exe comes last: a new runos.exe without its driver would have no VPN.
if ($newFiles["wintun.dll"]) { Install-File $newFiles["wintun.dll"] "wintun.dll" }
Install-File $newFiles["runos.exe"] "runos.exe"
# What a stopped install left goes too.
Get-ChildItem -LiteralPath $installDir -Force |
    Where-Object { $_.Name -match '^[.](runos[.]exe|wintun[.]dll)[.][0-9a-f]{32}[.](old|new)$' } |
    Remove-Item -Force -ErrorAction SilentlyContinue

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
