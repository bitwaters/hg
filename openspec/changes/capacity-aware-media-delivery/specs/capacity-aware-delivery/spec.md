## Purpose
Provide predictable playback capacity on the existing two-core server through codec-aware delivery, independent identity storage and bounded priority scheduling, while preserving official access validation.
## ADDED Requirements
### Requirement: Codec compatible delivery
The system SHALL preserve highest quality and remux supported HEVC Main or H264 sources; unknown or failed decoders SHALL receive one-way H264 compatibility delivery. Different outputs MUST share verified source bytes without sharing access authorization.
#### Scenario: Unsupported decoder
- **WHEN** codec support is unknown or decoding fails
- **THEN** compatibility output is requested without lowering resolution or retrying HEVC repeatedly.
#### Scenario: Tiny terminal fragment
- **WHEN** a remuxed video has a very short final fragment
- **THEN** all samples and published bytes remain intact and the browser naturally reaches ended and can advance to the next episode.

### Requirement: Independent identity capacity
The system SHALL default to 256 persistent profiles, 32 SDK runtimes and 64 active watch sessions, with configurable limits. Reclaiming an idle runtime MUST preserve its device and library.
#### Scenario: More than 32 stored profiles
- **WHEN** a 33rd browser registers with runtime capacity available
- **THEN** registration succeeds and existing identities remain unchanged.
### Requirement: Bounded prioritized production
The system SHALL release official parsing capacity before waiting for production, prioritize current then confirmed next then background, and bound distinct waiting assets to eight by default. Queue admission and capacity failures MUST NOT start duplicate MP4 work.
#### Scenario: Concurrent cold assets
- **WHEN** cold assets exceed processing capacity
- **THEN** waiting requests expose queue state and remain cancelable without unbounded storage reservation.
### Requirement: Idle popular cache
The system SHALL use up to a soft 2GB within the full-cache budget for popular complete first episodes only while foreground production demand is absent. Cached playback MUST NOT alone block warming.
#### Scenario: New foreground demand
- **WHEN** background warming is running and a new foreground asset needs production
- **THEN** background work yields while verified source and usable prefix remain reusable.
### Requirement: Capacity observability
The system SHALL expose queue wait, delivery mode counts, completion hits, production latency and speed without exposing credentials.
#### Scenario: Inspect cache status
- **WHEN** a browser requests cache status
- **THEN** bounded aggregate metrics describe bottlenecks without profile IDs or source URLs.
