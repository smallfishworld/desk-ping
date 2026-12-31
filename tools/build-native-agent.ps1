[CmdletBinding()]
param(
    [Parameter(Mandatory)][string]$GatewayHost,
    [ValidateRange(1,65535)][int]$GatewayPort = 3303,
    [Parameter(Mandatory)][switch]$AllowPlaintext,
    [ValidateSet("x86","x64")][string]$Architecture = "x64",
    [ValidateRange(3,60)][int]$DurationSec = 60,
    [switch]$Sound,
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
if (-not $AllowPlaintext) { throw 'This builds an unencrypted WS client. Use -AllowPlaintext on trusted LAN only.' }
$ip = $null
if ([Net.IPAddress]::TryParse($GatewayHost, [ref]$ip)) {
    $bytes = $ip.GetAddressBytes()
    $privateAddress = $bytes.Length -eq 4 -and (
        $bytes[0] -eq 127 -or $bytes[0] -eq 10 -or
        ($bytes[0] -eq 172 -and $bytes[1] -ge 16 -and $bytes[1] -le 31) -or
        ($bytes[0] -eq 192 -and $bytes[1] -eq 168)
    )
    if (-not $privateAddress -or $GatewayHost -cne $ip.ToString()) {
        throw 'GatewayHost must use canonical dotted-decimal IPv4 on the trusted local network.'
    }
}
$destination = $ExecutionContext.SessionState.Path.GetUnresolvedProviderPathFromPSPath($OutputDirectory)
$output = Join-Path $destination 'DeskPingNative.exe'
if ((Test-Path -LiteralPath $output) -and -not $Force) { throw "Already exists: $output (or use -Force)." }
$json = [ordered]@{
    host = $GatewayHost; port = $GatewayPort
    durationSec = $DurationSec; sound = $Sound.IsPresent
} | ConvertTo-Json -Compress
$embedded = [Convert]::ToBase64String([Text.Encoding]::UTF8.GetBytes($json))
$prior = @{}
foreach ($name in @('GOOS', 'GOARCH', 'CGO_ENABLED')) { $prior[$name] = [Environment]::GetEnvironmentVariable($name,'Process') }
$null = [IO.Directory]::CreateDirectory($destination)
$temp = Join-Path $destination ('DeskPingNative-' + [Guid]::NewGuid().ToString('N') + '.exe')
$verFile = Join-Path $PSScriptRoot '..\.github\preview-version'
$agentVer = 'dev'
if (Test-Path -LiteralPath $verFile) {
    $rawVer = (Get-Content -LiteralPath $verFile -Raw).Trim()
    if ($rawVer -match '^[vV]([0-9].*)$') { $rawVer = $Matches[1] }
    if ($rawVer) { $agentVer = $rawVer }
}
Push-Location (Join-Path $PSScriptRoot '..\agent-native')
try {
    $env:GOOS = 'windows'
    $env:GOARCH = if ($Architecture -eq 'x86') { '386' } else { 'amd64' }
    $env:CGO_ENABLED = '0'
    & go build -mod=readonly -trimpath -ldflags "-H=windowsgui -s -w -X main.agentVersion=$agentVer" -o $temp .
    if ($LASTEXITCODE -ne 0) { throw "Go build failed ($LASTEXITCODE)." }
    Move-Item -LiteralPath $temp -Destination $output -Force:$Force
    Get-FileHash -Algorithm SHA256 -LiteralPath $output
} finally {
    Pop-Location
    foreach ($name in $prior.Keys) { [Environment]::SetEnvironmentVariable($name,$prior[$name],'Process') }
    if (Test-Path -LiteralPath $temp) { Remove-Item -LiteralPath $temp }
}
