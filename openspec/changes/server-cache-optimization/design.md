## Context

See proposal.md. Existing HLS event output already uses verified Range blocks; browser profiles own metadata and SDK sessions. Cache management is process-wide and protected by a filesystem lock.

## Goals / Non-Goals

Goals: bounded disk and CPU, highest available quality, useful visible-card coverage, reusable media without sharing user recommendations. Non-goals: guarantee instant cold starts or expose the local service publicly without TLS/authentication.

## Decisions

- Keep file-backed metadata; budget physical bytes plus unused active reservations, never count one producer twice. Work ceiling 26GiB, pressure 24GiB -> target 21GiB. Soft classes: full18/prefix3/input3/temp2GiB. Real free space 5/3GiB controls background/foreground admission.
- Actual foreground demand has separate timestamps/hits from leases and speculative reads. Full idle24h, frequently reused72h; prefix30min or6h for frequent actual hits; interrupted inputs1h. Viewer release grants a2h recent-view priority. Every-minute TTL sweep operates below capacity too.
- Eviction excludes live leases/readers/writers, marks eviction before physical removal, and removes indexes/credits only on success. Completion removes duplicate source blocks after producer shutdown.
- Media reuse occurs only after this browser resolves the official playable source. Canonical identity includes episode/video, actual quality, and pipeline version. Grants are in memory; persisted owner can rebind its own completed packages.
- Prefix production stops after an atomically published, fully closed segment boundary. Full promotion reuses validated Range blocks, regenerates into staging, verifies immutable published prefix bytes and init before appending to the same event timeline. Incompatible generations fail safely, rather than mixing codecs/timestamps.
- Browser supplies bounded session snapshots, 30 candidates then50 at idle, with visibility/hover/detail priorities. Server queue is bounded and expires detached sessions; max2 background tasks,4 network slots,1 transcode+1 copy slot. Foreground cancels unrelated speculative work. No byte-rate limiter.
- Highest is represented by `best`; explicit user quality remains stable, missing quality falls back to actual best. Prefix requests never use full-file MP4 fallback.

## Risks / Trade-offs

- Range/decryption/FFmpeg cold start remains dependent on upstream latency -> collect measurements and distinguish warm/cold.
- Regenerating a prefix for promotion costs some CPU -> reuse input and verify output, bounded processing concurrency.
- Physical disk can be consumed externally -> check statfs at admission and minute maintenance.

## Migration Plan

Read legacy records and retain safe packages within TTL, add optional fields with defaults, never persist signed URLs/keys. Rebuild frontend before restart. Rollback can clear the dedicated media cache; browser library and device identities remain separate.
