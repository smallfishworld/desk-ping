[CmdletBinding()]
param(
    [Parameter(Mandatory)][string]$GatewayHost,
    [ValidateRange(1,65535)][int]$GatewayPort = 8443,
    [Parameter(Mandatory)][string]$Fingerprint,
    [ValidateSet("x86","x64")][string]$Architecture = "x64",
    [ValidateRange(3,60)][int]$DurationSec = 8,
    [ValidateRange(0,65535)][int]$DiscoveryPort = 49321,
    [switch]$Sound,
    [switch]$AllowManagedNotifications,
    [string]$OutputDirectory = (Join-Path $PSScriptRoot '..\dist\deskping-native'),
    [switch]$Force
)
$ErrorActionPreference = 'Stop'
$GatewayHost = $GatewayHost.Trim()
if ([Uri]::CheckHostName($GatewayHost) -eq [UriHostNameType]::Unknown -or $GatewayHost -match '[/@?\\%\[\]]') {
    throw 'GatewayHost must be a plain DNS hostname or IP address, not a URL.'
}
if ([Uri]::CheckHostName($GatewayHost) -eq [UriHostNameType]::Dns) {
    foreach ($label in $GatewayHost.TrimEnd('.').Split('.')) {
        if ($label -notmatch '\A[A-Za-z0-9]([A-Za-z0-9-]{0,61}[A-Za-z0-9])?\z') { throw 'Invalid DNS label.' }
    }
}
$pin = ($Fingerprint -replace '[: -]', '').ToUpperInvariant()
if ($pin -notmatch '\A[0-9A-F]{64}\z') { throw 'Fingerprint must be the gateway leaf SHA-256 (64 hex digits).' }
$destination = $ExecutionContext.SessionState.Path.GetUnresolvedProviderPathFromPSPath($OutputDirectory)
$output = Join-Path $destination 'DeskPingNative.exe'
if ((Test-Path -LiteralPath $output) -and -not $Force) { throw "Already exists: $output (or use -Force)." }
$json = [ordered]@{
    host = $GatewayHost; port = $GatewayPort; useTls = $true; fingerprint = $pin; discoveryPort = $DiscoveryPort
    durationSec = $DurationSec; sound = $Sound.IsPresent; allowManagedNotifications = $AllowManagedNotifications.IsPresent
} | ConvertTo-Json -Compress
$embedded = [Convert]::ToBase64String([Text.Encoding]::UTF8.GetBytes($json))
$prior = @{}
foreach ($name in @('GOOS', 'GOARCH', 'CGO_ENABLED')) { $prior[$name] = [Environment]::GetEnvironmentVariable($name,'Process') }
$null = [IO.Directory]::CreateDirectory($destination)
$temp = Join-Path $destination ('DeskPingNative-' + [Guid]::NewGuid().ToString('N') + '.exe')
Push-Location (Join-Path $PSScriptRoot '..\agent-native')
try {
    $env:GOOS = 'windows'
    $env:GOARCH = if ($Architecture -eq 'x86') { '386' } else { 'amd64' }
    $env:CGO_ENABLED = '0'
    & go build -mod=readonly -trimpath -ldflags "-H=windowsgui -X main.bundleDefaults=$embedded" -o $temp .
    if ($LASTEXITCODE -ne 0) { throw "Go build failed ($LASTEXITCODE)." }
    Move-Item -LiteralPath $temp -Destination $output -Force:$Force
    Get-FileHash -Algorithm SHA256 -LiteralPath $output
} finally {
    Pop-Location
    foreach ($name in $prior.Keys) { [Environment]::SetEnvironmentVariable($name,$prior[$name],'Process') }
    if (Test-Path -LiteralPath $temp) { Remove-Item -LiteralPath $temp }
}
