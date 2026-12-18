[CmdletBinding()]
param(
    [Parameter(Mandatory)][string]$GatewayHost,
    [ValidateRange(1, 65535)][int]$GatewayPort = 8443,
    [Parameter(Mandatory)][string]$Fingerprint,
    [ValidateRange(3, 60)][int]$DurationSec = 8,
    [ValidateRange(0, 65535)][int]$DiscoveryPort = 49321,
    [switch]$Sound,
    [switch]$AllowManagedNotifications,
    [ValidateSet("AnyCPU", "x86", "x64")][string]$Architecture = "AnyCPU",
    [string]$OutputDirectory = (Join-Path $PSScriptRoot '..\dist\deskping-agent'),
    [switch]$Force
)

$ErrorActionPreference = 'Stop'
$GatewayHost = $GatewayHost.Trim()
if ([Uri]::CheckHostName($GatewayHost) -eq [UriHostNameType]::Unknown) {
    throw 'GatewayHost must be a DNS hostname or IP address, not a URL.'
}
$pin = ($Fingerprint -replace '[: -]', '').ToUpperInvariant()
if ($pin -notmatch '\A[0-9A-F]{64}\z') {
    throw 'Fingerprint must be the gateway leaf certificate SHA-256 (64 hex digits).'
}
$destination = $ExecutionContext.SessionState.Path.GetUnresolvedProviderPathFromPSPath($OutputDirectory)
$output = Join-Path $destination 'DeskPing.exe'
if ((Test-Path -LiteralPath $output) -and -not $Force) {
    throw "Output already exists: $output (choose another directory or use -Force)."
}
$work = Join-Path ([IO.Path]::GetTempPath()) ('DeskPing-build-' + [Guid]::NewGuid().ToString('N'))
$null = [IO.Directory]::CreateDirectory($work)
try {
    $defaults = Join-Path $work 'gateway-defaults.json'
    $built = Join-Path $work 'bin'
    $json = [ordered]@{
        host = $GatewayHost
        port = $GatewayPort
        useTls = $true
        fingerprint = $pin
        durationSec = $DurationSec
        sound = $Sound.IsPresent
        discoveryPort = $DiscoveryPort
        allowManagedNotifications = $AllowManagedNotifications.IsPresent
    } | ConvertTo-Json -Compress
    [IO.File]::WriteAllText($defaults, $json, (New-Object System.Text.UTF8Encoding($false)))
    $project = Join-Path $PSScriptRoot '..\agent\DeskPingAgent.csproj'
    & dotnet build $project -c Release --no-incremental -o $built "-p:DeskPingGatewayDefaults=$defaults" "-p:PlatformTarget=$Architecture"
    if ($LASTEXITCODE -ne 0) { throw "DeskPing agent build failed ($LASTEXITCODE)." }
    $null = [IO.Directory]::CreateDirectory($destination)
    Copy-Item -LiteralPath (Join-Path $built 'DeskPing.exe') -Destination $output -Force:$Force
    Get-FileHash -Algorithm SHA256 -LiteralPath $output
} finally {
    Remove-Item -LiteralPath $work -Recurse -Force
}
