## Context
Go service on 2C4G, 1 Gbps, 30 GB allocated media space. Browser identity and official access checks remain independent; assets and validated source bytes can be shared.

## Goals / Non-Goals
Goals: demand-owned production, common source input for both outputs, early readable notifications without unsafe autoplay, bounded disk and browser memory. No arbitrary FFmpeg checkpoint continuation or unlimited source support.

## Decisions
- One versioned playback-session snapshot owns current/next demand and cache leases. Demand priority is computed live; rendering an old frame does not authorize continued production. Legacy endpoints remain adapters.
- Priority setup queue has two permits and at most one background setup, heavy processing one, remux one, network four. SDK serialization ends after model resolution. Resource changes wake queues.
- A shared input store keyed by canonical media identity retains verified Range blocks and compatibility probes. Per-asset production serialization prevents overlapping writers; complete HLS can be copied into MP4. MP4 records use the same asset catalog/recovery rules. Non-Range transport uses one verified whole-file fallback in the source store.
- Source limits are explicit and validated before production; no silent time clipping or quality filtering by size. Reservations use source/model estimates and remain bounded by work admission.
- Readable manifest, startup-safe and complete are distinct server events. NDJSON supplies a slim preview while preparation continues; the browser buffers early but waits for server-safe and client-safe conditions.
- React display consumes a playback-controller hook. Only controllable MSE streams get browser standby loading; native streams use server warming and a bounded frozen frame during transitions. Actual fragment bytes are tracked for buffer budgets.
- 26/24/21 GB decimal total/high/low, 22/3/1 GB soft classes, physical reserve. Heartbeats update memory. Dirty records flush in batches; periodic eviction is independent from media reads/heartbeats. Input-store eviction respects active references. Static hashed assets are immutable-cacheable; dynamic and private media remain no-store.

## Risks / Trade-offs
- Process cancellation must preserve other authorized watchers: all role changes reconcile all live demands.
- Prefix already stopped may require reproducible regeneration; retain verification and do not claim free arbitrary resume.
- Native browser buffers cannot be byte-controlled: avoid loading a hidden native standby video.
- Cold sources still need SDK/network/processing time: test comparable cases and do not promise instant playback.

## Migration Plan
Restore existing HLS packages, migrate retained input lazily, retain old routes while the new client uses one endpoint. Local tests/build precede GitHub push and server fast-forward/Compose rebuild. Keep profile data, named cache volume and deployment environment. Roll back code/image without wiping cache.
