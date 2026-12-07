## Purpose
Provide bounded continuous playback that prioritizes the actively watched series, preserves prepared browser media across episode transitions, and reports readiness honestly.

## ADDED Requirements

### Requirement: Watched series priority
The system SHALL prioritize current playback above the next episode and stop speculative video warming during active viewing. Next episode preparation MUST retain its queued demand while resources are occupied.

#### Scenario: Current producer occupies CPU
- **WHEN** the next episode is requested during current production
- **THEN** access and bounded source preparation proceed and heavy processing waits without interrupting current playback

### Requirement: Prepared media handoff
The player SHALL retain the next episode video and media buffer through handoff and display readiness only after sufficient browser buffering and decoded data.

#### Scenario: Buffered next episode
- **WHEN** autoplay reaches the end with a ready next slot
- **THEN** the same prepared video becomes active and the previous frame remains visible until the new frame is presented

### Requirement: Bounded cache lifecycle
The system SHALL protect active and next episode leases, bound memory to two media slots, and reclaim unused speculative media before recent watched media under disk pressure.

#### Scenario: Cache pressure during playback
- **WHEN** cache usage reaches the high watermark
- **THEN** unprotected media are removed towards the low watermark and failed deletions remain charged
