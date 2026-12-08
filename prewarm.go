package main

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"sort"
	"strconv"
	"strings"
	"time"
)

type warmCandidate struct {
	ID       string `json:"id"`
	Episode  int    `json:"episode"`
	Priority int    `json:"priority"`
	Seconds  int    `json:"seconds"`
}
type warmRetry struct {
	Attempts    int
	Preemptions int
	At          time.Time
}
type warmSession struct {
	generation uint64
	retries    map[string]warmRetry
	owner      *adapter
	updated    time.Time
	codec      string
	quality    string
	items      []warmCandidate
	done       map[string]bool
	active     map[string]context.CancelFunc
}
type warmRequest struct {
	Codec   string          `json:"codec"`
	Session string          `json:"session"`
	Quality string          `json:"quality"`
	Paused  bool            `json:"paused"`
	Items   []warmCandidate `json:"items"`
}

func warmKey(c warmCandidate) string { return c.ID + "/" + stringID(c.Episode) }
func stringID(n int) string          { return strconv.Itoa(n) }
func mediaToken(url string) string {
	return strings.Split(strings.TrimPrefix(url, "/api/media/"), "/")[0]
}
func (a *adapter) servePrewarm(w http.ResponseWriter, r *http.Request) {
	if r.Method != "POST" {
		w.WriteHeader(405)
		return
	}
	var in warmRequest
	if json.NewDecoder(http.MaxBytesReader(w, r.Body, 16<<10)).Decode(&in) != nil || !profilePattern.MatchString(in.Session) || len(in.Items) > 50 || len(in.Quality) > 24 {
		writeJSON(w, 400, map[string]string{"error": "预热参数无效"})
		return
	}
	if in.Quality == "" {
		in.Quality = "best"
	}
	for i, c := range in.Items {
		if !numericID.MatchString(c.ID) || c.Episode < 1 || c.Episode > 5000 {
			w.WriteHeader(400)
			return
		}
		in.Items[i].Priority = max(0, min(6, c.Priority))
		in.Items[i].Seconds = max(8, min(15, c.Seconds))
	}
	m := a.mediaCoordinator()
	m.Lock()
	if m.warming == nil {
		m.warming = map[string]*warmSession{}
		ctx := m.bgCtx
		if ctx == nil {
			ctx = context.Background()
		}
		go m.runWarmQueue(ctx)
	}
	key := a.profileID + "/" + in.Session
	s := m.warming[key]
	if s == nil {
		if len(m.warming) >= 64 {
			m.Unlock()
			writeJSON(w, 429, map[string]string{"error": "预热会话已满"})
			return
		}
		s = &warmSession{owner: a, done: map[string]bool{}, active: map[string]context.CancelFunc{}, retries: map[string]warmRetry{}}
		m.warming[key] = s
	}
	if s.quality != in.Quality || s.codec != in.Codec {
		for _, cancel := range s.active {
			cancel()
		}
		s.generation++
		s.done = map[string]bool{}
		s.retries = map[string]warmRetry{}
	}
	s.codec = in.Codec
	s.quality = in.Quality
	s.updated = time.Now()
	s.items = in.Items
	if in.Paused {
		s.items = nil
	}
	keep := map[string]bool{}
	for _, c := range s.items {
		keep[warmKey(c)] = true
	}
	for k, cancel := range s.active {
		if !keep[k] {
			cancel()
		}
	}
	for k := range s.retries {
		if !keep[k] {
			delete(s.retries, k)
		}
	}
	// Keep the completed snapshot bounded as recommendation sessions change.
	for k := range s.done {
		if !keep[k] {
			delete(s.done, k)
			delete(s.retries, k)
		}
	}
	for _, e := range m.files {
		if e.record != nil && e.record.PrefixSeconds > 0 {
			for _, c := range s.items {
				if e.authorized(a) && e.record.Result.SeriesID == c.ID && e.record.Result.CurrentEpisode == c.Episode {
					e.interestUntil = time.Now().Add(time.Minute)
				}
			}
		}
	}
	accepted := len(s.items)
	m.Unlock()
	writeJSON(w, 202, map[string]any{"accepted": accepted})
}
func (m *mediaCoordinator) runWarmQueue(ctx context.Context) {
	ticker := time.NewTicker(250 * time.Millisecond)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			m.Lock()
			for _, s := range m.warming {
				for _, cancel := range s.active {
					cancel()
				}
			}
			m.Unlock()
			return
		case <-ticker.C:
		}
		m.Lock()
		now := time.Now()
		for key, s := range m.warming {
			if now.Sub(s.updated) > time.Minute {
				for _, cancel := range s.active {
					cancel()
				}
				delete(m.warming, key)
			}
		}
		if m.warmActive >= 2 || !m.backgroundAllowedLocked() {
			m.Unlock()
			continue
		}
		if m.startPopularLocked(now) {
			m.Unlock()
			continue
		}
		type choice struct {
			s *warmSession
			c warmCandidate
		}
		options := []choice{}
		for _, s := range m.warming {
			for _, c := range s.items {
				key := warmKey(c)
				if !s.done[key] && s.active[key] == nil && s.retryable(key, now) {
					options = append(options, choice{s, c})
				}
			}
		}
		sort.SliceStable(options, func(i, j int) bool {
			if options[i].c.Priority == options[j].c.Priority {
				return options[i].s.updated.After(options[j].s.updated)
			}
			return options[i].c.Priority < options[j].c.Priority
		})
		if len(options) == 0 {
			m.Unlock()
			continue
		}
		pick := options[0]
		s, c := pick.s, pick.c
		key := warmKey(c)
		generation := s.generation
		ctx, cancel := context.WithTimeout(context.Background(), 160*time.Second)
		ctx = context.WithValue(ctx, qualityKey{}, s.quality)
		ctx = context.WithValue(ctx, codecPolicyKey{}, s.codec == "hevc-main")
		ctx = context.WithValue(ctx, backgroundKey{}, true)
		ctx = context.WithValue(ctx, prefixKey{}, c.Seconds)
		s.active[key] = cancel
		m.warmActive++
		m.Unlock()
		go func() {
			result, err := s.owner.inspectGuestContext(ctx, c.ID, c.Episode)
			if err == nil && result != nil && result.State == "media_ready" {
				token := mediaToken(result.MediaURL)
				m.Lock()
				entry := m.files[token]
				var done chan struct{}
				if entry != nil && entry.active {
					done = entry.done
				}
				m.Unlock()
				if done != nil {
					select {
					case <-done:
					case <-ctx.Done():
						m.Lock()
						if entry != nil && entry.active && entry.background && len(entry.leases) == 0 && entry.cancel != nil {
							entry.cancel()
						}
						m.Unlock()
					}
				}
				m.Lock()
				if entry != nil && entry.streamErr != nil {
					err = entry.streamErr
				}
				m.Unlock()
			}
			m.Lock()
			delete(s.active, key)
			m.warmActive--
			if generation == s.generation {
				s.finish(key, err == nil && ctx.Err() == nil && result != nil && result.State == "media_ready", errors.Is(err, context.Canceled) || ctx.Err() == context.Canceled, time.Now())
			}

			m.Unlock()
			cancel()
		}()
	}
}

func (s *warmSession) retryable(key string, now time.Time) bool {
	r := s.retries[key]
	return r.Attempts < 3 && !now.Before(r.At)
}
func (s *warmSession) finish(key string, success, canceled bool, now time.Time) {
	if success {
		s.done[key] = true
		delete(s.retries, key)
		return
	}
	if s.retries == nil {
		s.retries = map[string]warmRetry{}
	}
	r := s.retries[key]
	if canceled {
		r.Preemptions++
	} else {
		r.Attempts++
	}
	delay := time.Duration(1<<min(max(r.Attempts, r.Preemptions), 5)) * 5 * time.Second
	r.At = now.Add(delay)
	s.retries[key] = r
}
