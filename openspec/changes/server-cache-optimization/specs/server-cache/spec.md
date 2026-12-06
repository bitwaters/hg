## Purpose

Provide bounded, persistent, permission-checked video caching and recommendation prefix warming for a personal server, improving repeated and first-time playback while protecting active viewers and disk safety.

## ADDED Requirements

### Requirement: Bounded cache and safe cleanup
The server SHALL enforce a26GiB working ceiling, reclaim at24GiB toward21GiB, sweep expired items each minute, and protect active leases/readers/writers. It MUST credit space only after successful deletion and honor real disk free space.

#### Scenario: Low usage expiry
- **WHEN** an unused recommendation prefix is idle for30minutes with no protection
- **THEN** the minute sweep deletes it even below24GiB.

#### Scenario: Protected reader
- **WHEN** capacity pressure occurs during an active read or lease
- **THEN** cleanup retains that asset and rejects excess preparation when necessary.

### Requirement: Highest actual quality
Playback and prewarming SHALL default to highest available supported quality, preserve manual choice, and fall back to actual highest when manual quality is unavailable.

#### Scenario: Missing selected quality
- **WHEN**720p is requested but only1080p and540p are available
- **THEN**1080p is selected with a fallback notice.

### Requirement: Useful bounded recommendation warming
The homepage SHALL offer30 initial candidates and50 idle candidates with visible/hover/detail priority. Background work MUST be bounded to2 active tasks without a fixed bandwidth cap, and foreground playback MUST preempt unrelated speculation.

#### Scenario: Rapid scroll
- **WHEN** cards pass quickly through the viewport
- **THEN** transient cards do not immediately start independent downloads and pending priorities are replaced by the latest snapshot.

### Requirement: Valid prefix continuation and sharing
The server SHALL keep valid segment-boundary prefixes distinct from complete episodes, reuse verified input during promotion, and share matching actual-quality media only after each browser validates official access.

#### Scenario: Prefix opened
- **WHEN** a warmed prefix is opened
- **THEN** playback uses its existing timeline while completion is prepared without falsely advertising an ENDLIST.

#### Scenario: Foreign profile guesses media URL
- **WHEN** another browser requests a token without first validating its own official access
- **THEN** it receives no media.
