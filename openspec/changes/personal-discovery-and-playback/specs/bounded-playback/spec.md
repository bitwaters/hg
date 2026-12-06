## Purpose

Allow viewers to choose actual available video definitions and continue episodes with carefully timed preloading while protecting active playback and imposing explicit bounds on local resources.

## ADDED Requirements

### Requirement: Actual quality choices
The player SHALL expose only supported offered definitions, preserve playback position when switching and report fallback when a preferred definition is absent.

#### Scenario: Unavailable preference
- **WHEN** the next episode lacks the preferred definition
- **THEN** playback uses an available definition and clearly indicates the fallback

### Requirement: Controlled preparation and bounded cache
The service SHALL prefer compatible track copying, deduplicate same-target preparation, limit background prefetch to one job, prioritize foreground requests and bound all media files to 512 MiB with idle expiry and orphan cleanup.

#### Scenario: Foreground interrupts unrelated prefetch
- **WHEN** a viewer selects another episode or quality
- **THEN** unrelated speculative work is cancelled and active playback files remain protected

### Requirement: Conditional next episode preload
The player SHALL preload at most the next playable episode after stable buffered playback using preparation-time estimates, cancelling speculative work when hidden, paused for an extended time, switched or closed.

#### Scenario: Browsing does not download media
- **WHEN** a user opens home or details without playback
- **THEN** no media preparation or prefetch starts
