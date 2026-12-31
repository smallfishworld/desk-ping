## ADDED Requirements

### Requirement: Failure isolation
The gateway SHALL validate JSON object shapes, contain temporary persistence failures at HTTP, WebSocket and timer boundaries, return an actionable failure (503 for unavailable storage) without acknowledging uncommitted state, and permit subsequent healthy requests.

### Requirement: Bounded network resources
The gateway SHALL bound queued work and buffered output per WS and SSE connection; a slow/disconnected consumer SHALL NOT retain unbounded data or prevent another consumer from receiving messages. ACK from one connected device SHALL commit user-level delivery once without cancelling the initial delivery opportunity of another still-connected device. A retry SHALL NOT extend notification expiry.

### Requirement: Upgrade storage and streaming
The gateway SHALL keep staged files coherent with committed asset metadata; failed registration SHALL clean newly staged, unreferenced files. Upgrade downloads SHALL have bounded concurrent resource use, timeout stalled streams, and release resources on disconnect and shutdown.

### Requirement: Virtual inbox feedback
The virtual inbox SHALL report a failed clear operation without claiming success or losing the current visible state.

### Requirement: Upgrade handoff is not completion
An upgrade report of staged (or an old process reporting applied) SHALL be displayed as pending connection confirmation. Success requires subsequent enrolled registration with the reported plan's normalized UID, machine, architecture, and target version. Failed reports SHALL NOT be converted into successes merely because the current version matches.
