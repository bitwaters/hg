package main

import (
	"context"
	"strings"
	"time"
)

const popularBudget int64 = 2 * GB

// Only a watching request that still lacks a complete current asset blocks idle
// production. Merely watching disk-cached content consumes no encoding slot.
func (m *mediaCoordinator) unreadyWatchLocked() bool {
	now := time.Now()
	for _, s := range m.watching {
		if !s.until.After(now) {
			continue
		}
		ready := false
		for _, e := range m.files {
			if e.record != nil && e.authorized(s.owner) && e.record.Complete && e.record.Result.SeriesID == s.series && e.record.Result.CurrentEpisode == s.episode && (s.quality == "" || s.quality == "best" || s.quality == e.record.Result.Quality) {
				ready = true
				break
			}
		}
		if !ready {
			return true
		}
	}
	return false
}

func (m *mediaCoordinator) foregroundWorkLocked() bool {
	if m.unreadyWatchLocked() {
		return true
	}
	for _, e := range m.files {
		if e.active && (!e.background || e.nextDemand) && e.record != nil && !e.record.Complete {
			return true
		}
	}
	for _, j := range m.jobs {
		if !j.bg || j.next {
			return true
		}
	}
	return false
}

// Uses the existing live recommendation interests; no additional recommendation
// requests or synthetic identities are generated for speculative work.
func (m *mediaCoordinator) popularInterestedLocked(e *cachedMedia) bool {
	if e.record == nil || e.record.Result.MediaType == "mp4" {
		return false
	}
	for _, s := range m.warming {
		for _, c := range s.items {
			if c.Episode == 1 && e.record.Result.SeriesID == c.ID && (s.quality == "best" || s.quality == e.record.Result.Quality) && e.record.Asset == currentDeliveryAsset(e.record.Asset, s.codec == "hevc-main") {
				return true
			}
		}
	}
	return false
}
func (m *mediaCoordinator) choosePopularLocked(now time.Time) (*warmSession, warmCandidate) {
	var used int64
	for _, e := range m.files {
		if e.record != nil && e.record.Popular && e.record.Complete && !m.popularInterestedLocked(e) {
			e.record.Popular = false
			m.persistEntryLocked(e)
		}
		if e.record != nil && e.record.Popular {
			used += max(e.size, int64(0))
		}
	}
	if used+preparationReservation > min(popularBudget, m.limits().Full) {
		return nil, warmCandidate{}
	}
	var best *warmSession
	var candidate warmCandidate
	bestScore := -1
	for _, s := range m.warming {
		for _, c := range s.items {
			if c.Episode != 1 || s.active[warmKey(c)] != nil || !s.retryable("full/"+warmKey(c), now) {
				continue
			}
			done := false
			score := 7 - c.Priority
			for _, e := range m.files {
				if e.record == nil || e.record.Result.SeriesID != c.ID || e.record.Result.CurrentEpisode != 1 {
					continue
				}
				score += e.hits * 10
				wantsHEVC := s.codec == "hevc-main"
				if e.record.Result.Quality != s.quality && s.quality != "best" {
					continue
				}
				if e.record.Result.MediaType == "mp4" || e.record.Asset != currentDeliveryAsset(e.record.Asset, wantsHEVC) {
					continue
				}
				if e.record.Complete || e.active || e.promoting {
					done = true
				}
			}
			if !done && score > bestScore {
				best = s
				candidate = c
				bestScore = score
			}
		}
	}
	return best, candidate
}
func isHEVCAsset(asset string) bool {
	return strings.HasSuffix(asset, "/hevc-main-v1") || strings.HasSuffix(asset, "/hevc-main-v2")
}

// Starts at most one popular complete producer using an existing warm slot.
// Caller holds the coordinator lock. The worker holds no lock across network I/O.
func (m *mediaCoordinator) startPopularLocked(now time.Time) bool {
	if m.popularActive || m.warmActive >= 2 || !m.backgroundAllowedLocked() {
		return false
	}
	s, c := m.choosePopularLocked(now)
	if s == nil {
		return false
	}
	key := "full/" + warmKey(c)
	ctx, cancel := context.WithTimeout(context.Background(), 360*time.Second)
	ctx = context.WithValue(ctx, qualityKey{}, s.quality)
	ctx = context.WithValue(ctx, codecPolicyKey{}, s.codec == "hevc-main")
	ctx = context.WithValue(ctx, backgroundKey{}, true)
	ctx = context.WithValue(ctx, popularKey{}, true)
	s.active[warmKey(c)] = cancel
	m.popularActive = true
	m.warmActive++
	generation := s.generation
	go func() {
		result, err := s.owner.inspectGuestContext(ctx, c.ID, 1)
		if err == nil && result != nil && result.State == "media_ready" {
			m.Lock()
			e := m.files[mediaToken(result.MediaURL)]
			var done chan struct{}
			if e != nil && e.active {
				done = e.done
			}
			m.Unlock()
			if done != nil {
				select {
				case <-done:
				case <-ctx.Done():
					m.Lock()
					if e.active && e.background && !e.watched(time.Now()) && e.cancel != nil {
						e.cancel()
					}
					m.Unlock()
				}
			}
		}
		m.Lock()
		success := false
		if result != nil {
			if e := m.files[mediaToken(result.MediaURL)]; e != nil && e.record != nil {
				success = e.record.Complete
			}
		}
		delete(s.active, warmKey(c))
		m.popularActive = false
		m.warmActive--
		if generation == s.generation {
			s.finish(key, success, ctx.Err() != nil, time.Now())
		}
		m.Unlock()
		cancel()
	}()
	return true
}

type popularKey struct{}

func popularDelivery(ctx context.Context) bool { v, _ := ctx.Value(popularKey{}).(bool); return v }
