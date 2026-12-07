## Context
See proposal.md. Existing H264 hls-v3 caches remain valid. Source store validation remains authoritative; no credentials are persisted in probe records.
## Goals / Non-Goals
Maintain quality and device continuity; improve cold startup without increasing heavy parallelism on 2C. No upstream authorization bypass or unlimited speculative caching.
## Decisions
- HEVC is opt-in after MSE/MediaCapabilities validation; server probes Main 8-bit, dimensions and frame rate. Unknown APIs use H264. A decoding failure downgrades delivery policy once, preserving time/frame. Version HEVC outputs separately; normalize their source keys back to the existing input key.
- A shared runtime pool leases SDK clients only during official calls. Idle unleased runtimes and catalog data expire after ten minutes; stable adapters retain media grants and persistent identity files. All occupied runtime slots return a typed capacity response rather than rotate identities.
- Parse permits end at model resolution. Production has independent remux/transcode permits and a bounded waiting asset set. Queue events reuse NDJSON; waiting does not reserve output bytes. Queue and processing deadlines are separate.
- Popular candidates use observed demand and existing prewarm candidates; complete outputs consume a soft 2GB subset of 22GB. Existing 26/24/21 GB global watermarks and protected readers remain unchanged. Foreground preemption retains verified bytes and uses retry backoff.
## Risks / Trade-offs
HEVC support varies by browser/hardware → conservative capability checks and actual frame tests plus one-way fallback. Cached playback benchmark does not establish browser decoding or WAN capacity → report these separately. Preempted FFmpeg may regenerate earlier output → retain source bytes and bound retry rate.
## Migration Plan
Build frontend and run race/browser tests locally, commit and push, pull fast-forward and rebuild Compose, verify health and real playback. Roll back by deploying prior commit; no cache wipe required.

## Terminal fragment correction
Actual HEVC testing found a 66ms final fragment that hls.js reported as bufferAppendNoProgress and did not append/finish correctly. Client EOS signaling alone did not resolve it. The HEVC v2 publisher keeps one closed fragment private until its successor is known, then concatenates a final fragment shorter than250ms into the previous unpublished fMP4 file and combines EXTINF durations. A tiny fragment seen before ENDLIST keeps both fragments private. All sample bytes/timestamps and previously published files remain unchanged; source identity strips either v1 or v2 suffix. Known H264 sources keep their existing output identity. Stale popular formats are demoted into the regular full-cache class rather than deleted or occupying current speculative quota.
