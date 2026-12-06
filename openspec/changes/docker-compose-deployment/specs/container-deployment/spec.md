## Purpose

Enable repeatable personal Docker Compose deployment with persistent anonymous profiles and media, bounded server resources, and explicitly configured trusted origins without publishing local identities or credentials.

## ADDED Requirements

### Requirement: Persistent non-root Compose service
The service SHALL build frontend/backend, include compatible FFmpeg, run as non-root, persist cache state, and provide health and restart behavior.

#### Scenario: Container restart
- **WHEN** the Compose service restarts using the same named volume
- **THEN** browser profiles and valid media remain available and health checks do not create extra profiles.

### Requirement: Exact deployment origin validation
The service SHALL retain local defaults and permit an explicitly configured HTTP/HTTPS public origin while rejecting other Host/Origin values. HTTPS deployment MUST issue Secure browser profile cookies.

#### Scenario: Trusted reverse proxy
- **WHEN** requests use the configured HTTPS public host and matching Origin
- **THEN** the backend accepts them and emits Secure cookies.

#### Scenario: Untrusted origin
- **WHEN** an unconfigured host or cross-site origin is supplied
- **THEN** the backend rejects the request before any anonymous profile is created.
