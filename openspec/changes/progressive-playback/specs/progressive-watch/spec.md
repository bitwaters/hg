## Purpose

Reduce first-frame and episode-transition waiting through incremental playable segments, early next-episode preparation and browser warming, while retaining bounded resources, cancellation and trustworthy playback errors.

## ADDED Requirements

### Requirement: Progressive first segment delivery
The system SHALL allow playback after a valid first segment exists while later segments are still being produced, and preserve an MP4 fallback before streaming starts.

#### Scenario: Slow full preparation
- **WHEN** the first segment is ready and the full episode is incomplete
- **THEN** playback starts without waiting for the whole episode

### Requirement: Early bounded preloading
The player SHALL prepare at most the next episode after stable buffered playback regardless of autoplay preference, account for playback speed and measured preparation latency, and warm only a bounded initial browser buffer.

#### Scenario: Manual next episode
- **WHEN** autoplay is off and stable playback has sufficient buffer
- **THEN** next-episode preparation and bounded warming are allowed without automatic switching

### Requirement: Recoverable bounded cache
The service SHALL preserve verified completed media across restarts, reuse only validated input chunks, bound total media to 512MiB and isolate ownership, with active producers and viewer leases protected from eviction.

#### Scenario: Interrupted preparation
- **WHEN** the service restarts after partial preparation
- **THEN** incomplete output is not advertised as complete and only validated reusable input can survive
