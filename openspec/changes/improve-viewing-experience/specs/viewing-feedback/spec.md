## Purpose

提高本机短剧网站的首屏内容密度与横排导航可发现性，让用户更容易读清剧名并识别观看进度，同时在视频准备期间获得真实处理阶段、已知下载进度与已用时间，不误认为卡死或已成功播放。

## ADDED Requirements

### Requirement: Compact and navigable library
The interface SHALL expose the first poster row within representative 1366×768 desktop and 390×844 mobile first viewports and provide keyboard-accessible horizontal row navigation when content overflows.

#### Scenario: Overflowing poster row
- **WHEN** more dramas exist than fit in one horizontal row
- **THEN** users can navigate forward and backward with buttons whose availability reflects scroll position.

### Requirement: Informative drama cards
The interface SHALL show up to two lines of a drama title with access to its full title, and display actual episode counts, viewing progress or saved status instead of repeated promotional captions.

#### Scenario: Long title and viewing history
- **WHEN** a drama has a long title and saved viewing progress
- **THEN** the card exposes the full title and shows its saved episode number.

### Requirement: Honest preparation feedback
The interface SHALL display actual preparation stages and elapsed request time, showing byte progress only when the upstream total size is known.

#### Scenario: Streamed preparation succeeds
- **WHEN** the server downloads and prepares a video
- **THEN** the interface updates from reported stages and only starts playback after the final successful result.

#### Scenario: Cancellation or interrupted stream
- **WHEN** an episode changes, playback closes, or the response ends without a result
- **THEN** outdated updates cannot replace the current selection, resources are cleaned up and interruption is reported rather than treated as success.

#### Scenario: Existing JSON client
- **WHEN** the client requests the existing JSON format
- **THEN** the API continues to return its existing final response.
