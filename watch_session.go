package main

import (
	"context"
	"encoding/json"
	"net/http"
	"strings"
	"time"
)

// Viewing demand is short lived and scoped to the requesting browser. It grants
// scheduling priority, never permission to read media from another browser.
type watchSession struct {
	owner         *adapter
	series        string
	quality       string
	episode, next int
	until         time.Time
}

func (m *mediaCoordinator) hasWatchLocked() bool {
	now := time.Now()
	for key, s := range m.watching {
		if now.Before(s.until) {
			return true
		}
		delete(m.watching, key)
	}
	for _, e := range m.files {
		if e.watched(now) {
			return true
		}
	}
	return false
}
func (m *mediaCoordinator) isNextLocked(a *adapter, session, page string, n int) bool {
	s := m.watching[a.profileID+"/"+session]
	return s != nil && s.owner == a && time.Now().Before(s.until) && s.next == n && strings.HasSuffix(page, "/player/"+s.series)
}

// Shared producers survive one browser leaving if another independently
// authorized viewing window still needs this episode.
func (m *mediaCoordinator) entryDemandLocked(e *cachedMedia) bool {
	if e.record == nil {
		return false
	}
	now := time.Now()
	for _, s := range m.watching {
		if now.Before(s.until) && e.authorized(s.owner) && s.series == e.record.Result.SeriesID && (s.episode == e.record.Result.CurrentEpisode || s.next == e.record.Result.CurrentEpisode) {
			return true
		}
	}
	return false
}
func (m *mediaCoordinator) confirmNextLocked(e *cachedMedia, ctx context.Context) {
	if nextDemand(ctx) {
		e.nextDemand = true
		e.watch, _ = ctx.Value(watchKey{}).(string)
		e.pin = time.Now().Add(90 * time.Second)
	}
}
func (m *mediaCoordinator) currentJobDemandLocked(a *adapter, j *preparationJob) bool {
	if !strings.HasPrefix(j.key, a.profileID+"/") {
		return false
	}
	for _, s := range m.watching {
		quality := s.quality
		if quality == "" {
			quality = "best"
		}
		if s.owner == a && time.Now().Before(s.until) && j.episode == s.episode && strings.HasSuffix(j.page, "/player/"+s.series) && requestedQuality(j.ctx) == quality {
			return true
		}
	}
	return false
}
func (a *adapter) serveWatchSession(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		w.WriteHeader(405)
		return
	}
	var in struct {
		Session, Series, Quality string
		Episode, Next            int
		Release                  bool
	}
	if json.NewDecoder(http.MaxBytesReader(w, r.Body, 2048)).Decode(&in) != nil || !profilePattern.MatchString(in.Session) {
		writeJSON(w, 400, map[string]string{"error": "观看会话无效"})
		return
	}
	if in.Quality == "" {
		in.Quality = "best"
	}
	if len(in.Quality) > 24 {
		writeJSON(w, 400, map[string]string{"error": "清晰度无效"})
		return
	}
	if !in.Release {
		page, err := canonicalPage(in.Series)
		if err != nil || !strings.HasSuffix(page, "/player/"+in.Series) || in.Episode < 1 || in.Episode > 5000 || in.Next < 0 || in.Next > 5000 || in.Next != 0 && in.Next != in.Episode+1 {
			writeJSON(w, 400, map[string]string{"error": "剧集窗口无效"})
			return
		}
	}
	m := a.mediaCoordinator()
	m.Lock()
	defer m.Unlock()
	if m.watching == nil {
		m.watching = map[string]*watchSession{}
	}
	now := time.Now()
	for k, s := range m.watching {
		if now.After(s.until) {
			delete(m.watching, k)
		}
	}
	key := a.profileID + "/" + in.Session
	if !in.Release && m.watching[key] == nil && len(m.watching) >= 64 {
		writeJSON(w, 429, map[string]string{"error": "观看会话已满"})
		return
	}
	if in.Release {
		delete(m.watching, key)
	} else {
		m.watching[key] = &watchSession{owner: a, series: in.Series, quality: in.Quality, episode: in.Episode, next: in.Next, until: now.Add(25 * time.Second)}
	}
	for _, e := range m.files {
		if !e.active || !e.background || e.watched(now) || e.cancel == nil {
			continue
		}
		if !in.Release && e.authorized(a) && e.record != nil && e.record.Result.SeriesID == in.Series && e.record.Result.CurrentEpisode == in.Episode && (in.Quality == "best" || in.Quality == e.record.Result.Quality || strings.HasSuffix(e.requestKey, "/"+in.Quality)) {
			e.background = false
			e.wantFull = true
			m.markDemandLocked(e, a)
			continue
		}
		if !e.nextDemand {
			if !in.Release {
				e.cancel()
			}
			continue
		}
		if !m.entryDemandLocked(e) {
			e.cancel()
		}
	}
	for _, j := range m.jobs {
		if m.currentJobDemandLocked(a, j) {
			j.bg = false
			continue
		}
		if j.waiters == 0 && strings.HasPrefix(j.key, a.profileID+"/") {
			j.cancel()
			continue
		}
		if j.bg && !j.next && !in.Release {
			j.cancel()
		}
		if j.next && strings.HasPrefix(j.key, a.profileID+"/") && j.watch == in.Session && (in.Release || !strings.HasSuffix(j.page, "/player/"+in.Series) || j.episode != in.Episode && j.episode != in.Next) {
			j.cancel()
		}
	}
	writeJSON(w, 200, map[string]bool{"ok": true})
}

// A resource release wakes all queued contenders; only the highest-priority
// oldest demand can take the next slot. No polling or detached retry requests.
func (m *mediaCoordinator) acquireProcessing(ctx context.Context, remux bool, rank func() int) (func(), error) {
	if remux {
		select {
		case m.remux <- struct{}{}:
			return func() { <-m.remux }, nil
		case <-ctx.Done():
			return nil, ctx.Err()
		}
	}
	m.Lock()
	if m.processingQueue == nil {
		m.processingQueue = newPriorityQueue()
	}
	q := m.processingQueue
	m.Unlock()
	return q.acquire(ctx, rank)
}
