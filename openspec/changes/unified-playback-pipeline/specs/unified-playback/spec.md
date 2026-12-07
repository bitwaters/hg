## Purpose
Coordinate media access, production, browser buffering and cache retention using explicit viewing demand while preserving independent browser identities and bounded resource usage.

## ADDED Requirements

### Requirement: Demand owned production
The system SHALL stop unneeded production after exit or episode replacement while retaining valid files and production required by another authorized viewer. Priorities MUST update while a task is queued.

#### Scenario: Switch during heavy production
- **WHEN** a viewer replaces a partially produced episode
- **THEN** the abandoned producer releases resources and the new current episode takes priority without deleting the old displayed frame

#### Scenario: Shared viewing
- **WHEN** one of two authorized viewers exits
- **THEN** production required by the remaining viewer continues

### Requirement: Shared input and output integrity
The system SHALL reuse verified source input between HLS and MP4, validate limits explicitly, and never advertise silently clipped output as complete.

#### Scenario: MP4 recovery
- **WHEN** an authorized browser needs MP4 for an existing asset
- **THEN** existing compatible output or verified input is reused before downloading or transcoding again

### Requirement: Parallel startup
The system SHALL expose a readable preview before safe-start readiness and SHALL gate autoplay on both server and browser safety conditions.

#### Scenario: Early segment
- **WHEN** the first valid segment exists while production continues
- **THEN** the browser can buffer it without waiting for the server runway and cannot autoplay before safety conditions hold

### Requirement: Bounded maintenance
The system SHALL keep media heartbeats free of synchronous full-cache sweeps and per-request profile writes, preserve failed-deletion charges, and enforce decimal disk budgets and bounded browser slots.

#### Scenario: Cache pressure
- **WHEN** the high watermark is reached
- **THEN** maintenance removes unprotected assets towards the low watermark without deleting active inputs, readers or leases

### Requirement: Native stream capability
The browser SHALL avoid hidden native-stream preloading when network loading cannot be suspended and SHALL preserve a frame until the replacement is presented.

#### Scenario: Native playback
- **WHEN** the browser uses native media loading
- **THEN** next episode warming stays on the server until handoff rather than competing with current browser downloads
