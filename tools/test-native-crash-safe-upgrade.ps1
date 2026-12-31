# Run only synthetic file/crypto/interruption tests. No registered client, gateway, or startup keys are touched.
param([Parameter(Mandatory=$true)][string]$TestExe)
$ErrorActionPreference = 'Stop'
$exe = (Resolve-Path -LiteralPath $TestExe).Path
& $exe '-test.v' '-test.run=^(TestPreparedUpgradeKeepsCanonicalPath|TestPreparedUpgradeAbruptExit|TestStagedUpgradeRechecksSignatureAndDigest|TestUpgradeHelperPathReserved)$'
if ($LASTEXITCODE -ne 0) { throw "Crash-safe upgrade test failed: $LASTEXITCODE" }
Write-Output 'PASS: native filesystem replacement, boundary process interruption, and signed artifact validation.'
