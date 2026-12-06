## Purpose

让个人用户在本机浏览器以 ArtPlayer 观看已接入的红果视频，并完成可访问分集切换、连续播放、倍速、收藏与观看进度恢复，保持刷新后的个人记录以及真实可靠的加载和错误状态。

## ADDED Requirements

### Requirement: Watch with explicit state
The system SHALL use ArtPlayer to play backend-prepared local media with episode selection, playback speed, fullscreen, and a configurable next-episode action.

#### Scenario: Episode prepares successfully
- **WHEN** the user starts an available episode
- **THEN** the page shows preparation until the backend returns media and then presents a playable ArtPlayer instance.

#### Scenario: Stale request or failure
- **WHEN** the user switches episodes or the upstream rejects playback
- **THEN** a stale response cannot replace the current selection and the page offers a bounded manual retry on failure.

### Requirement: Persist personal favorites and progress
The system SHALL save favorites and viewing progress locally, storing stable drama and episode identities rather than temporary media URLs.

#### Scenario: Resume after reload
- **WHEN** a user returns to a previously watched drama
- **THEN** the system selects the saved episode and restores its saved playback time after media metadata is available.

#### Scenario: Empty or unavailable storage
- **WHEN** no records exist or local storage is unavailable
- **THEN** the page shows an honest empty state or persistence warning while preserving basic browsing and playback.

### Requirement: Preserve verification tool
The system SHALL retain the first-stage source verification page independently of the main viewing interface.

#### Scenario: Open diagnostic route
- **WHEN** the user visits /verify/
- **THEN** the existing source input and verification workflow remain available.
