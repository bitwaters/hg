## Purpose

让个人用户通过真实官方内容发现、搜索及查看红果短剧，在电脑网页完成从浏览到选剧的过程，并在目录、网络、图片或访问失败时获得清晰反馈，不用模拟数据代替真实剧集。

## ADDED Requirements

### Requirement: Browse and search real content
The system SHALL show official drama cards and let the user search titles or browse labeled content categories, with pagination when provided by the source.

#### Scenario: Catalog loads
- **WHEN** the official source returns dramas
- **THEN** the homepage displays real titles, covers and a featured drama with details and watch actions.

#### Scenario: Search or source failure
- **WHEN** a query has no results or the upstream fails
- **THEN** the page distinguishes no results from failure and offers an appropriate retry or new search.

### Requirement: Inspect drama details without starting media processing
The system SHALL display a selected drama's description and episodes before playback without downloading or transcoding video.

#### Scenario: Open details
- **WHEN** a user selects a drama card
- **THEN** a keyboard-accessible detail dialog displays official metadata, episode availability and a watch action.
