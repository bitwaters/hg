## 1. Demand and scheduling
- [x] 1.1 Implement versioned unified sessions, shared demand reconciliation, exit/switch cancellation and priority setup queues.
- [x] 1.2 Move SDK serialization to model resolution and cover shared viewers, stale requests and queued promotion.

## 2. Asset storage and maintenance
- [x] 2.1 Share source input/probes and serialize asset production across HLS/MP4; retain compatible cache recovery.
- [x] 2.2 Validate media limits, dynamic reservations, slim playback responses and output integrity.
- [x] 2.3 Decimal budgets, bounded input cleanup, dirty flushing, profile touch throttling and cached routes/static assets.

## 3. Browser controller
- [x] 3.1 Stream early readable metadata, gate server/client safety separately and expose production state.
- [x] 3.2 Extract playback controller, use one session heartbeat, native capabilities and bounded two-slot handoff.

## 4. Verification and delivery
- [x] 4.1 Run Go race/vet, unit and browser regressions including lifecycle, native fallback and five-episode playback.
- [x] 4.2 Document behavior and limits, publish tested changes and deploy through GitHub/Compose, verify cloud playback.
