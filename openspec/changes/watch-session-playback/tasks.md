## 1. Server scheduling and cache
- [x] 1.1 Add bounded viewing sessions, next-demand admission and speculative cancellation.
- [x] 1.2 Add priority processing queue and verified next input preparation.
- [x] 1.3 Adjust disk soft budgets and eviction order with regression tests.

## 2. Browser playback
- [x] 2.1 Implement reusable two-slot media lifecycle and true readiness.
- [x] 2.2 Implement stable-play scheduling, low-buffer hysteresis, cancellation and handoff.
- [x] 2.3 Preserve quality, speed, pause, fullscreen, focus and leases.

## 3. Validation and deployment
- [x] 3.1 Run Go race/vet and frontend unit/browser regressions including transitions.
- [x] 3.2 Run five consecutive episodes with autoplay and preload enabled, record boundary measurements.
- [x] 3.3 Update docs, push tested code and deploy through server git pull and Compose.

## 4. Smooth startup follow-up
- [x] 4.1 Add measured startup buffering and reuse supplied detail without redundant lookup.
- [x] 4.2 Preserve selected-episode prewarm on watch registration and use a unified poster preparation surface.
- [ ] 4.3 Validate fast/slow startup, existing playback regressions, push and deploy.
