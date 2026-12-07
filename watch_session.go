package main

import (
	"context"
	"encoding/json"
	"net/http"
	"strings"
	"time"
)

type watchSession struct {
	owner           *adapter
	series, quality string
	episode, next   int
	until           time.Time
	version         uint64
	assets          map[string]bool
	resolved        map[int]string
}
type sessionVersion struct {
	version uint64
	until   time.Time
}
type playbackSessionUpdate struct {
	Session, Series, Quality string
	Episode, Next            int
	Sequence                 uint64
	Media, NextMedia         string
	Release                  bool
	Playing                  bool
	BufferSeconds, Speed     float64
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
func baseAsset(s string) string { return strings.TrimSuffix(s, "/mp4") }
func (m *mediaCoordinator) sessionMatches(s *watchSession, e *cachedMedia, n int) bool {
	if e.record == nil || !e.authorized(s.owner) || !time.Now().Before(s.until) || s.series != e.record.Result.SeriesID || n != e.record.Result.CurrentEpisode {
		return false
	}
	if asset := s.resolved[n]; asset != "" {
		return baseAsset(asset) == baseAsset(e.record.Asset)
	}
	return s.quality == "" || s.quality == "best" || s.quality == e.record.Result.Quality || strings.HasSuffix(e.requestKey, "/"+s.quality)
}
func (m *mediaCoordinator) entryPriorityLocked(e *cachedMedia) int {
	rank := 2
	for _, s := range m.watching {
		if m.sessionMatches(s, e, s.episode) {
			return 0
		}
		if s.next > 0 && m.sessionMatches(s, e, s.next) {
			rank = 1
		}
	}
	if e.watched(time.Now()) && !e.managed {
		return 0
	}
	if !e.managed && !e.background {
		return 0
	}
	return rank
}
func (m *mediaCoordinator) entryDemandLocked(e *cachedMedia) bool {
	for _, s := range m.watching {
		if m.sessionMatches(s, e, s.episode) || s.next > 0 && m.sessionMatches(s, e, s.next) {
			return true
		}
	}
	return e.watched(time.Now())
}
func (m *mediaCoordinator) confirmNextLocked(e *cachedMedia, ctx context.Context) {
	if nextDemand(ctx) {
		e.nextDemand = true
		e.watch, _ = ctx.Value(watchKey{}).(string)
		e.pin = time.Now().Add(90 * time.Second)
	}
}
func (m *mediaCoordinator) confirmDemandLocked(e *cachedMedia, a *adapter, ctx context.Context) {
	m.confirmNextLocked(e, ctx)
	watch, _ := ctx.Value(watchKey{}).(string)
	s := m.watching[a.profileID+"/"+watch]
	if s != nil && e.record != nil && s.series == e.record.Result.SeriesID && (s.episode == e.record.Result.CurrentEpisode || s.next == e.record.Result.CurrentEpisode) {
		if s.resolved == nil {
			s.resolved = map[int]string{}
		}
		s.resolved[e.record.Result.CurrentEpisode] = baseAsset(e.record.Asset)
		e.managed = true
	}
}
func (m *mediaCoordinator) currentJobDemandLocked(a *adapter, j *preparationJob) bool {
	if !strings.HasPrefix(j.key, a.profileID+"/") {
		return false
	}
	for _, s := range m.watching {
		q := s.quality
		if q == "" {
			q = "best"
		}
		if s.owner == a && time.Now().Before(s.until) && j.episode == s.episode && strings.HasSuffix(j.page, "/player/"+s.series) && requestedQuality(j.ctx) == q {
			return true
		}
	}
	return false
}
func (m *mediaCoordinator) jobPriorityLocked(a *adapter, j *preparationJob) int {
	if m.currentJobDemandLocked(a, j) {
		return 0
	}
	if !j.bg {
		return 0
	}
	if j.next && m.isNextLocked(a, j.watch, j.page, j.episode) {
		return 1
	}
	return 2
}

// A prepare request can register its own current intent without waiting for an
// extra heartbeat round trip. Updates with a higher client version remain final.
func (m *mediaCoordinator) ensureIntentLocked(a *adapter, watch, page string, n int, q string) {
	if m.watching == nil {
		m.watching = map[string]*watchSession{}
	}
	key := a.profileID + "/" + watch
	if m.watching[key] != nil || len(m.watching) >= sessionCapacity() {
		return
	}
	if v := m.sessionVersions[key]; v.version > 0 && time.Now().Before(v.until) {
		return
	}
	series := strings.TrimPrefix(page, officialOrigin+"/player/")
	m.watching[key] = &watchSession{owner: a, series: series, episode: n, quality: q, until: time.Now().Add(90 * time.Second)}
}
func (m *mediaCoordinator) reconcileDemandsLocked() {
	now := time.Now()
	for key, s := range m.watching {
		if now.After(s.until) {
			m.dropSessionLeasesLocked(key, s)
			delete(m.watching, key)
		}
	}
	for _, e := range m.files {
		if !e.active || e.cancel == nil || e.record == nil {
			continue
		}
		rank := m.entryPriorityLocked(e)
		if rank < 2 {
			if rank == 0 && e.background {
				m.markDemandLocked(e, e.owner)
			}
			e.background = rank != 0
			e.nextDemand = rank == 1
			e.wantFull = true
			for _, s := range m.watching {
				if m.sessionMatches(s, e, s.episode) || s.next > 0 && m.sessionMatches(s, e, s.next) {
					e.managed = true
					break
				}
			}
			continue
		}
		if e.managed {
			e.abandoned = true
			e.cancel()
		} else if e.background && m.foregroundWorkLocked() {
			e.abandoned = true
			e.cancel()
		}
	}
}
func (m *mediaCoordinator) dropSessionLeasesLocked(key string, s *watchSession) {
	for token := range s.assets {
		if e := m.files[token]; e != nil {
			delete(e.leases, key)
			delete(e.viewers, key)
			if !e.demand.IsZero() {
				e.recentUntil = time.Now().Add(2 * time.Hour)
				m.persistEntryLocked(e)
			}
		}
	}
}
func (a *adapter) serveWatchSession(w http.ResponseWriter, r *http.Request) {
	a.serveSession(w, r, false)
}
func (a *adapter) servePlaybackSession(w http.ResponseWriter, r *http.Request) {
	a.serveSession(w, r, true)
}
func (a *adapter) serveSession(w http.ResponseWriter, r *http.Request, unified bool) {
	if r.Method != http.MethodPost {
		w.WriteHeader(405)
		return
	}
	var in playbackSessionUpdate
	if json.NewDecoder(http.MaxBytesReader(w, r.Body, 4096)).Decode(&in) != nil || !profilePattern.MatchString(in.Session) {
		writeJSON(w, 400, map[string]string{"error": "观看会话无效"})
		return
	}
	if in.Quality == "" {
		in.Quality = "best"
	}
	if len(in.Quality) > 24 || in.Sequence > 1<<53 {
		writeJSON(w, 400, map[string]string{"error": "观看参数无效"})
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
	if m.watching == nil {
		m.watching = map[string]*watchSession{}
	}
	if m.sessionVersions == nil {
		m.sessionVersions = map[string]sessionVersion{}
	}
	now := time.Now()
	for k, v := range m.sessionVersions {
		if now.After(v.until) {
			delete(m.sessionVersions, k)
		}
	}
	key := a.profileID + "/" + in.Session
	previous := m.watching[key]
	version := m.sessionVersions[key]
	if unified && in.Sequence == 0 {
		m.Unlock()
		writeJSON(w, 400, map[string]string{"error": "缺少会话版本"})
		return
	}
	if unified && in.Sequence <= version.version {
		m.Unlock()
		writeJSON(w, 200, map[string]any{"ok": true, "stale": true})
		return
	}
	if !in.Release && previous == nil && len(m.watching) >= sessionCapacity() {
		m.Unlock()
		writeJSON(w, 429, map[string]string{"code": "session_full", "error": "观看会话已满"})
		return
	}
	if unified && version.version == 0 && len(m.sessionVersions) >= sessionCapacity()*2 {
		m.Unlock()
		writeJSON(w, 429, map[string]string{"error": "会话版本记录已满"})
		return
	}
	if previous != nil {
		m.dropSessionLeasesLocked(key, previous)
	}
	if in.Release {
		delete(m.watching, key)
	} else {
		s := &watchSession{owner: a, series: in.Series, quality: in.Quality, episode: in.Episode, next: in.Next, until: now.Add(90 * time.Second), version: in.Sequence, assets: map[string]bool{}, resolved: map[int]string{}}
		if previous != nil && previous.series == s.series && previous.quality == s.quality {
			for n, asset := range previous.resolved {
				if n == s.episode || n == s.next {
					s.resolved[n] = asset
				}
			}
		}
		if s.resolved == nil {
			s.resolved = map[int]string{}
		}
		m.watching[key] = s
		for _, raw := range []string{in.Media, in.NextMedia} {
			token := mediaToken(raw)
			e := m.files[token]
			if e == nil || !e.authorized(a) || e.evicting {
				continue
			}
			s.assets[token] = true
			if e.leases == nil {
				e.leases = map[string]time.Time{}
			}
			e.leases[key] = now.Add(90 * time.Second)
			if m.sessionMatches(s, e, s.episode) {
				if e.viewers == nil {
					e.viewers = map[string]time.Time{}
				}
				e.viewers[key] = now.Add(90 * time.Second)
			}
		}
	}
	if unified {
		m.sessionVersions[key] = sessionVersion{in.Sequence, now.Add(90 * time.Second)}
	}
	// Cancel obsolete setup work as well as active producers. Promoted setup
	// tasks are dynamically ranked by the same live demand snapshot.
	for _, j := range m.jobs {
		if m.currentJobDemandLocked(a, j) {
			j.bg = false
			continue
		}
		if strings.HasPrefix(j.key, a.profileID+"/") && j.watch == in.Session && (in.Release || !m.isNextLocked(a, j.watch, j.page, j.episode)) {
			j.cancel()
		}
		if j.bg && !j.next && !in.Release {
			j.cancel()
		}
	}
	m.reconcileDemandsLocked()
	status := map[string]any{"ok": true}
	if s := m.watching[key]; s != nil {
		for name, raw := range map[string]string{"current": in.Media, "next": in.NextMedia} {
			if e := m.files[mediaToken(raw)]; e != nil && e.authorized(a) && e.record != nil {
				safe := e.record.Complete
				if e.active && e.ready != nil {
					select {
					case <-e.ready:
						safe = true
					default:
					}
				}
				status[name] = map[string]any{"startupSafe": safe, "complete": e.record.Complete, "producedSeconds": e.produced, "active": e.active, "failed": e.streamErr != nil}
			}
		}
	}
	m.Unlock()
	m.notifyQueues()
	writeJSON(w, 200, status)
}
func (m *mediaCoordinator) notifyQueues() {
	m.Lock()
	qs := []*priorityQueue{m.setupQueue, m.processingQueue, m.remuxQueue}
	m.Unlock()
	for _, q := range qs {
		if q != nil {
			q.notify()
		}
	}
}
func (m *mediaCoordinator) acquireSetup(ctx context.Context, rank func() int) (func(), error) {
	m.Lock()
	if m.setupQueue == nil {
		m.setupQueue = newResourceQueue(2, 1)
	}
	q := m.setupQueue
	m.Unlock()
	return q.acquire(ctx, rank)
}
func (m *mediaCoordinator) acquireProcessing(ctx context.Context, remux bool, rank func() int) (func(), error) {
	m.Lock()
	p := &m.processingQueue
	if remux {
		p = &m.remuxQueue
	}
	if *p == nil {
		*p = newPriorityQueue()
	}
	q := *p
	m.Unlock()
	return q.acquire(ctx, rank)
}
