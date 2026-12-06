## Purpose

提供个人使用的本地网页入口，基于红果官方页面的真实响应调查剧集目录和可用播放资源，并明确区分候选资源、访问限制与浏览器实际播放结果，避免以模拟内容误判接入可行性。

## ADDED Requirements

### Requirement: Inspect official episode pages
The system SHALL accept a numeric episode ID or an HTTPS hongguoduanju.com/player/<id> URL and display source provenance, current episode information and available episode metadata.

#### Scenario: Official page provides metadata
- **WHEN** the user submits a supported episode page
- **THEN** the interface displays metadata and the canonical official source URL.

#### Scenario: Unsupported target
- **WHEN** input names another host or a non-player path
- **THEN** the service rejects input without fetching that target.

### Requirement: Report honest playback verification
The system MUST distinguish a discovered media candidate from a browser-confirmed playback result and MUST NOT substitute demo video or claim locked episodes are available.

#### Scenario: Media is provided
- **WHEN** the official response includes a media candidate
- **THEN** the browser can attempt playback and displays actual playback or failure status.

#### Scenario: No accessible media
- **WHEN** no media is provided or the source reports restrictions
- **THEN** the interface shows the restriction or missing-source result and does not report playback success.

### Requirement: Local execution and bounded requests
The service SHALL listen only on loopback, bound upstream time and response size, and reject redirects outside the official origin.

#### Scenario: Upstream failure
- **WHEN** the upstream times out or returns an error
- **THEN** the interface displays a recoverable diagnostic distinct from an access restriction.

### Requirement: Verify anonymous device playback
The system SHALL offer a guest channel that registers and reuses one anonymous device, reports episode and playback results without silent fallback, and handles only episodes marked playable by the upstream.

#### Scenario: Later episode available
- **WHEN** the official guest API provides a playable later episode and a compatible playback model
- **THEN** the service prepares browser-compatible local media and the browser can verify actual playback.

#### Scenario: Guest restriction
- **WHEN** the guest API requires authentication, rejects the device or returns empty content
- **THEN** the service reports that condition without automatically rotating devices or presenting website previews as full playback.
