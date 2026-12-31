## ADDED Requirements
### Requirement: Crash-safe native client upgrade
The Windows client SHALL preserve its canonical executable path throughout staged upgrade and rollback. A temporary helper SHALL accept only a same-directory canonical executable matching its own bytes and SHALL independently verify the original signed package, target identity, architecture, digest, validity and embedded configuration before replacement. The helper SHALL wait for the current native agent to exit before performing single-operation same-volume replacement. Backup and rollback SHALL NOT require moving the canonical executable out of its path before replacement.

#### Scenario: Interrupted update
- **WHEN** execution stops before the formal replacement
- **THEN** the canonical executable remains the old binary
- **WHEN** execution stops after replacement
- **THEN** the canonical executable remains the new binary and the backup is retained until the new client initializes

#### Scenario: Launch or rollback failure
- **WHEN** the replaced executable cannot be launched
- **THEN** restore the backup with one same-volume replacement and attempt to launch the canonical executable; if rollback fails preserve the backup and canonical path

#### Scenario: Invalid or altered staging inputs
- **WHEN** the helper observes an invalid signature, altered digest, wrong target, expired plan, wrong architecture, or a nonmatching existing canonical executable
- **THEN** it SHALL NOT replace that executable

#### Scenario: Helper handoff is not installation confirmation
- **WHEN** the helper is started but replacement is not yet confirmed
- **THEN** the source client reports `staged`, exits, and SHALL NOT report `applied`
- **AND** only a later trusted registration matching the target version and identity can confirm installation

#### Scenario: Bounded gateway download concurrency
- **WHEN** the gateway temporarily returns HTTP 429 while downloading the signed package
- **THEN** the client SHALL retry after a bounded Retry-After delay plus jitter, respecting the original 60-second download deadline and cancellation
- **AND** non-429 authentication/download errors and package verification errors SHALL NOT be retried by this rate-limit path
