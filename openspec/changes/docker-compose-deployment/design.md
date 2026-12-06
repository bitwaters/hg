## Context

See proposal.md. Backend embeds Vite output; writable state is restricted to .cache. Existing HTTP checks assume a localhost port, and cannot yet accept a configured HTTPS reverse proxy.

## Goals / Non-Goals

Goals: one-command personal Compose startup, preserved device/media data, constrained 2C4G resources, exact trusted origin checks, reproducible builds and clean Git publication. Non-goals: deploying to an unspecified remote server or changing ownership/licensing of content.

## Decisions

- Build Node frontend and static Go binary in separate stages; Debian runtime installs distro FFmpeg/libx264 and CA certificates. Runtime UID10001 owns /app/.cache, mounted as a named volume. Root filesystem is read-only, temporary files use bounded tmpfs.
- Container listens on0.0.0.0 while Compose publishes127.0.0.1 by default. Explicit public URL config determines accepted Host and Origin, with no trust in arbitrary forwarded headers. Default local host behavior stays compatible. HTTPS config enables Secure cookies.
- A built-in healthcheck command sends only a health GET, using the configured public Host; it never initializes an anonymous profile. Compose limits CPU2, memory3GiB, PID count and rotated logs, retaining headroom on4GiB host.
- Commit source, generated public frontend and dependency locks. Exclude caches/devices, node_modules, .env and build/test artifacts. Push initial main only after checking remote emptiness and local staged files.

## Risks / Trade-offs

- Runtime FFmpeg versions vary with Debian security updates -> verify codecs in built image and provide rebuild commands.
- Named volume is not a30GiB filesystem quota -> existing26GiB application accounting/free-disk rules remain; document storage sizing and avoid simultaneous replicas.
- Public exposure requires TLS/access controls -> loopback publication default, documented authenticated reverse proxy.

## Migration Plan

Fresh clone -> docker compose up -d --build. Normal rebuild/down preserve named volume; backup cold .cache before host migration. No existing local browser identity is copied into an image or repository.
