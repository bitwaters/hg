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

### Requirement: Measured first playback startup
The player SHALL use sustained measured buffer growth to shorten startup when safe, retain conservative buffering on slow or unknown connections, and reuse fresh detail metadata. Preparation SHALL preserve the poster until a decoded frame appears and expose technical stages only on request.

#### Scenario: Safe rapid download
- **WHEN** sustained media buffer growth exceeds consumption with a safety margin
- **THEN** playback begins with a smaller speed-aware buffer without weakening the server production safeguard

#### Scenario: Selected episode already warming
- **WHEN** the browser opens the player for its warming episode
- **THEN** watch registration promotes that episode instead of canceling it as unrelated speculation
