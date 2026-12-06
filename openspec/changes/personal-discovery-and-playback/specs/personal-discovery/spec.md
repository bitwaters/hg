## Purpose

Provide each browser with persistent independent guest discovery, meaningful title search and verified drama metadata, while preserving official recommendation order and accurately stating upstream limitations.

## ADDED Requirements

### Requirement: Independent persistent browser profile
The service SHALL persist a distinct guest identity per browser profile, reuse it on refresh and isolate personalized feeds without changing existing local favorites.

#### Scenario: Browser separation
- **WHEN** two fresh browser profiles access recommendations
- **THEN** they receive independent guest profiles and cannot reuse each other's feed cursor or media token

### Requirement: Honest search and relationships
The site SHALL separate title matches from related search results and expose real tags, confirmed season relationships and official related dramas, without treating novels as dramas.

#### Scenario: Search has no title match
- **WHEN** upstream only returns related entries
- **THEN** the site states there is no matching title and labels related entries separately

### Requirement: Bounded continuous official feed
The site SHALL load additional official feed pages near the list end, preserve upstream order, stop stalled cursors, bound DOM growth and offer a new recommendation session without replacing the visible list unexpectedly.

#### Scenario: Refresh and pagination
- **WHEN** a user requests a new batch
- **THEN** a new profile-bound feed session is used and older cursors cannot be attached to it
