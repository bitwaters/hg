package main

import (
	"context"
	"errors"
	"fmt"
	"github.com/beilunyang/openhongguo/sdk/model"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"
)

type qualityKey struct{}
type backgroundKey struct{}
type deliveryKey struct{}
type watchKey struct{}
type nextDemandKey struct{}

func nextDemand(ctx context.Context) bool { v, _ := ctx.Value(nextDemandKey{}).(bool); return v }

func mp4Delivery(ctx context.Context) bool { v, _ := ctx.Value(deliveryKey{}).(bool); return v }
func playbackCacheQuality(ctx context.Context) string {
	q := requestedQuality(ctx)
	if hevcDelivery(ctx) {
		q += "~hevc2"
	}
	if mp4Delivery(ctx) {
		q += "~mp4"
	}
	return q
}

func requestedQuality(ctx context.Context) string {
	q, _ := ctx.Value(qualityKey{}).(string)
	if q == "" {
		return "best"
	}
	return q
}
func playbackRequestContext(r *http.Request) context.Context {
	q := r.URL.Query().Get("quality")
	if q == "" {
		q = "best"
	}
	ctx := context.WithValue(r.Context(), qualityKey{}, q)
	ctx = context.WithValue(ctx, deliveryKey{}, r.URL.Query().Get("delivery") == "mp4")
	ctx = context.WithValue(ctx, codecPolicyKey{}, r.URL.Query().Get("codec") == "hevc-main")
	if r.URL.Query().Get("scope") == "prefix" {
		n, _ := strconv.Atoi(r.URL.Query().Get("seconds"))
		if n < 8 {
			n = 8
		}
		if n > 15 {
			n = 15
		}
		ctx = context.WithValue(ctx, prefixKey{}, n)
	}
	ctx = context.WithValue(ctx, watchKey{}, r.URL.Query().Get("watch"))
	return context.WithValue(ctx, backgroundKey{}, r.URL.Query().Get("prefetch") == "1")
}
func playableStreams(pb *model.Playback) *model.Playback {
	v := *pb
	v.Streams = nil
	for _, s := range pb.Streams {
		u, e := url.Parse(s.URL)
		if e == nil && allowedCDN(u) && !s.HLS && !s.Dash && pb.AudioURL == "" {
			v.Streams = append(v.Streams, s)
		}
	}
	return &v
}
func qualityName(s model.Stream) string {
	if s.Definition != "" {
		return s.Definition
	}
	return s.Quality
}
func selectPlayback(pb *model.Playback, q string) (model.Stream, error) {
	p := playableStreams(pb)
	s, e := p.Select(q)
	if e != nil {
		s, e = p.Select("best")
	}
	return s, e
}
func playbackChoices(pb *model.Playback, q string) (string, []string, bool) {
	s, _ := selectPlayback(pb, q)
	names := []string{}
	seen := map[string]bool{}
	for _, v := range playableStreams(pb).Streams {
		n := qualityName(v)
		if n != "" && !seen[n] {
			seen[n] = true
			names = append(names, n)
		}
	}
	sort.Slice(names, func(i, j int) bool {
		a, _ := strconv.Atoi(strings.TrimSuffix(names[i], "p"))
		b, _ := strconv.Atoi(strings.TrimSuffix(names[j], "p"))
		return a > b
	})
	return qualityName(s), names, q != "best" && qualityName(s) != q
}

type preparationJob struct {
	ctx      context.Context
	key      string
	done     chan struct{}
	notify   chan struct{}
	cancel   context.CancelFunc
	bg       bool
	next     bool
	watch    string
	episode  int
	page     string
	waiters  int
	progress preparationProgress
	result   *inspection
	err      error
}
type cachedMedia struct {
	queued         bool
	queuedAt       time.Time
	hasLegacyInput bool
	writeMu        sync.Mutex
	owner         *adapter
	token, path   string
	used, pin     time.Time
	record        *packageRecord
	active        bool
	managed       bool
	abandoned     bool
	produced      float64
	readable      chan struct{}
	dirty         bool
	background    bool
	nextDemand    bool
	watch         string
	requestKey    string
	cancel        context.CancelFunc
	done          chan struct{}
	streamErr     error
	leases        map[string]time.Time
	viewers       map[string]time.Time
	size          int64
	ready         chan struct{}
	resume        func(context.Context) error
	promoting     bool
	readers       int
	evicting      bool
	grants        map[*adapter]bool
	wantFull      bool
	demand        time.Time
	hits          int
	recentUntil   time.Time
	interestUntil time.Time
}
type mediaCoordinator struct {
	sync.Mutex
	bgCtx           context.Context
	bgCancel        context.CancelFunc
	jobs            map[string]*preparationJob
	setupQueue      *priorityQueue
	remuxQueue      *priorityQueue
	files           map[string]*cachedMedia
	inputs          map[string]*sourceEntry
	conversions     map[string]*sourceEntry
	reserved        int64
	dir             string
	network         chan struct{}
	policy          cachePolicy
	freeSpace       func(string) (int64, error)
	removePath      func(string) error
	warming         map[string]*warmSession
	watching        map[string]*watchSession
	sessionVersions map[string]sessionVersion
	processingQueue *priorityQueue
	popularActive   bool
	warmActive      int
	foregroundUntil time.Time
	recent          map[*adapter][]string
	events          []playbackEvent
	samples         []playbackSample
	metrics         cacheMetrics
}

const mediaBudget int64 = 26 * GB
const preparationReservation int64 = 96 << 20

func (a *adapter) mediaCoordinator() *mediaCoordinator {
	a.coordinatorOnce.Do(func() {
		if a.coordinator == nil {
			bgCtx, bgCancel := context.WithCancel(context.Background())
			a.coordinator = &mediaCoordinator{bgCtx: bgCtx, bgCancel: bgCancel, jobs: map[string]*preparationJob{}, files: map[string]*cachedMedia{}, dir: filepath.Join(".cache", "media"), network: make(chan struct{}, 4)}
		}
	})
	return a.coordinator
}
func (a *adapter) inspectGuestContext(ctx context.Context, input string, n int) (*inspection, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if len(requestedQuality(ctx)) > 24 {
		return nil, errors.New("清晰度无效")
	}
	page, e := canonicalPage(input)
	if e != nil {
		return nil, e
	}
	key := fmt.Sprintf("%s/%s/%d/%s", a.profileID, page, n, playbackCacheQuality(ctx))
	bg, _ := ctx.Value(backgroundKey{}).(bool)
	if prefixSeconds(ctx) > 0 {
		key += "/prefix"
	}
	reportPreparation(ctx, "queued")
	m := a.mediaCoordinator()
	m.Lock()
	if !bg {
		m.metrics.PlaybackRequests++
	}
	watch, _ := ctx.Value(watchKey{}).(string)
	if !bg && profilePattern.MatchString(watch) {
		m.ensureIntentLocked(a, watch, page, n, requestedQuality(ctx))
	}
	next := bg && m.isNextLocked(a, watch, page, n)
	ctx = context.WithValue(ctx, nextDemandKey{}, next)
	if !bg {
		m.foregroundUntil = time.Now().Add(3 * time.Second)
	}
	if !bg || next {
		targetToken := ""
		u, _ := url.Parse(page)
		ids := pagePath.FindStringSubmatch(u.Path)
		if len(ids) > 1 {
			a.mediaMu.Lock()
			if r := a.guestResults[fmt.Sprintf("%s/%d/%s", ids[1], n, playbackCacheQuality(ctx))]; r != nil {
				targetToken = mediaToken(r.MediaURL)
			}
			a.mediaMu.Unlock()
		}
		for _, entry := range m.files {
			if entry.active && entry.background && !entry.watched(time.Now()) && entry.cancel != nil {
				if entry.requestKey == key || targetToken != "" && entry.token == targetToken {
					entry.background = false
					entry.wantFull = true
					continue
				}
				if !entry.nextDemand {
					entry.abandoned = true
					entry.cancel()
				}
			}
		}
		for k, j := range m.jobs {
			if k == key+"/prefix" {
				j.bg = false
				continue
			}
			if k != key && j.bg && !j.next {
				j.cancel()
			}
		}
	}
	if cached := a.cachedPlaybackContextLocked(ctx, page, n, playbackCacheQuality(ctx)); cached != nil {
		if !bg {
			token := strings.Split(strings.TrimPrefix(cached.MediaURL, "/api/media/"), "/")[0]
			if entry := m.files[token]; entry != nil {
				entry.background = false
				if entry.record != nil && entry.record.Complete {
					m.metrics.CompleteCacheHits++
				}
			}
		}
		m.Unlock()
		reportPreparation(ctx, "ready")
		return cached, nil
	}

	j := m.jobs[key]
	if j == nil && !bg {
		j = m.jobs[key+"/prefix"]
	}
	if j != nil && j.ctx.Err() != nil {
		j = nil
	}
	if j == nil {
		if len(m.jobs) >= sessionCapacity()*2 {
			m.Unlock()
			return nil, &capacityError{"queue_full", "视频准备请求较多，请稍后重试"}
		}
		if bg && !next && !m.backgroundAllowedLocked() {
			m.Unlock()
			return nil, errors.New("后台预热暂缓")
		}

		worker, cancel := context.WithTimeout(context.Background(), 360*time.Second)
		worker = context.WithValue(worker, qualityKey{}, requestedQuality(ctx))
		worker = context.WithValue(worker, backgroundKey{}, bg)
		worker = context.WithValue(worker, nextDemandKey{}, next)
		worker = context.WithValue(worker, watchKey{}, watch)
		worker = context.WithValue(worker, deliveryKey{}, mp4Delivery(ctx))
		worker = context.WithValue(worker, codecPolicyKey{}, hevcDelivery(ctx))
		worker = context.WithValue(worker, popularKey{}, popularDelivery(ctx))
		worker = context.WithValue(worker, prefixKey{}, prefixSeconds(ctx))
		reservation := &reservationTicket{}
		worker = context.WithValue(worker, reservationKey{}, reservation)
		j = &preparationJob{ctx: worker, key: key, done: make(chan struct{}), notify: make(chan struct{}), cancel: cancel, bg: bg, next: next, watch: watch, episode: n, page: page, progress: preparationProgress{Stage: "queued"}}
		m.jobs[key] = j
		job := j
		go func() {
			start := time.Now()
			var result *inspection
			var err error
			release, setupErr := m.acquireSetup(worker, func() int { m.Lock(); defer m.Unlock(); return m.jobPriorityLocked(a, job) })
			if setupErr != nil {
				err = setupErr
			} else {
				if worker.Err() != nil {
					err = worker.Err()
				} else {
					m.Lock()
					result = a.cachedPlaybackContextLocked(worker, page, n, playbackCacheQuality(worker))
					ok := worker.Err() == nil
					m.Unlock()
					if !ok {
						err = errors.New("媒体缓存空间不足，请关闭其他播放页面后重试")
					} else if result == nil {
						work := context.WithValue(worker, setupReleaseKey{}, release)
						work = context.WithValue(work, progressContextKey{}, progressCallback(func(p preparationProgress) {
							m.Lock()
							if p != job.progress {
								job.progress = p
								close(job.notify)
								job.notify = make(chan struct{})
							}
							m.Unlock()
						}))
						if a.prepare != nil {
							result, err = a.prepare(work, input, n)
						} else {
							result, err = a.inspectGuestRaw(work, input, n)
						}
						m.Lock()
						m.reserved -= reservation.remaining
						reservation.remaining = 0
						m.Unlock()
					}
				}
				release()
			}

			if result != nil {
				copy := *result
				copy.PreparationMS = time.Since(start).Milliseconds()
				result = &copy
			}
			m.Lock()
			job.result, job.err = result, err
			if m.jobs[key] == job {
				delete(m.jobs, key)
			}
			close(job.done)
			m.Unlock()
			cancel()
		}()
	} else if !bg {
		j.bg = false
	}
	j.waiters++
	m.Unlock()
	m.notifyQueues()
	defer func() {
		m.Lock()
		j.waiters--
		if j.waiters == 0 {
			if bg && prefixSeconds(ctx) > 0 && j.ctx.Err() == nil {
				// Detail/home unmount can arrive just before the foreground
				// request. Give only prefix work a bounded handoff window.
				time.AfterFunc(1500*time.Millisecond, func() {
					m.Lock()
					defer m.Unlock()
					if m.jobs[j.key] == j && j.waiters == 0 && !m.currentJobDemandLocked(a, j) {
						j.cancel()
					}
				})
			} else {
				j.cancel()
			}
		}
		m.Unlock()
	}()
	last := preparationProgress{Stage: "queued"}
	for {
		m.Lock()
		p := j.progress
		notify := j.notify
		m.Unlock()
		if p != last {
			reportDownload(ctx, p)
			last = p
		}
		select {
		case <-ctx.Done():
			return nil, ctx.Err()
		case <-notify:
		case <-j.done:
			m.Lock()
			p, r, err := j.progress, j.result, j.err
			if !bg && r != nil {
				if entry := m.files[mediaToken(r.MediaURL)]; entry != nil {
					entry.background = false
					entry.wantFull = true
					m.markDemandLocked(entry, a)
				}
			}
			m.Unlock()
			if p != last {
				reportDownload(ctx, p)
			}
			return r, err
		}
	}
}
func (a *adapter) registerMedia(token, path string) error {
	stat, e := os.Stat(path)
	if e != nil {
		return e
	}
	m := a.mediaCoordinator()
	m.Lock()
	defer m.Unlock()
	a.mediaMu.Lock()
	if a.mediaFiles == nil {
		a.mediaFiles = map[string]string{}
	}
	a.mediaFiles[token] = path
	a.mediaMu.Unlock()
	m.files[token] = &cachedMedia{owner: a, token: token, path: path, size: stat.Size(), used: time.Now(), pin: time.Now().Add(90 * time.Second)}
	return nil
}
func (a *adapter) serveLease(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeJSON(w, 405, map[string]string{"error": "只支持 POST"})
		return
	}
	lease := r.URL.Query().Get("lease")
	if !profilePattern.MatchString(lease) {
		writeJSON(w, 400, map[string]string{"error": "播放器租约标识无效"})
		return
	}
	token := strings.Split(strings.TrimPrefix(r.URL.Query().Get("media"), "/api/media/"), "/")[0]
	m := a.mediaCoordinator()
	m.Lock()
	defer m.Unlock()
	e := m.files[token]
	if e == nil || !e.authorized(a) || e.evicting {
		writeJSON(w, 404, map[string]string{"error": "缓存不存在"})
		return
	}
	if e.leases == nil {
		e.leases = map[string]time.Time{}
	}
	if r.URL.Query().Get("release") == "1" {
		delete(e.leases, a.profileID+"/"+lease)
		delete(e.viewers, a.profileID+"/"+lease)
		if len(e.leases) == 0 && !e.demand.IsZero() {
			e.recentUntil = time.Now().Add(2 * time.Hour)
		}
		if len(e.leases) == 0 && e.active && e.background && !m.entryDemandLocked(e) && e.cancel != nil {
			e.cancel()
		}
	} else {
		e.leases[a.profileID+"/"+lease] = time.Now().Add(90 * time.Second)
		if r.URL.Query().Get("purpose") == "watch" {
			if e.viewers == nil {
				e.viewers = map[string]time.Time{}
			}
			e.viewers[a.profileID+"/"+lease] = time.Now().Add(90 * time.Second)
			if e.background {
				m.markDemandLocked(e, a)
			}
			e.background = false
			e.wantFull = true
		}
		if r.URL.Query().Get("buffering") == "1" {
			m.foregroundUntil = time.Now().Add(10 * time.Second)
			for _, other := range m.files {
				if other != e && other.active && other.background && !other.nextDemand && !other.watched(time.Now()) && other.cancel != nil {
					other.cancel()
				}
			}
		}
	}
	m.persistEntryLocked(e)
	writeJSON(w, 200, map[string]bool{"ok": true})
}

// Old process tokens are unusable after restart; only remove media files in our dedicated directory.
func (a *adapter) cleanOrphanMedia() { a.restorePackages() }

// Maintenance also runs when the browser is closed and no API requests arrive.
func (a *adapter) startCacheMaintenance(contexts ...context.Context) {
	a.sdkPoolOnce.Do(func() {
		if a.sdkPool == nil {
			a.sdkPool = &runtimePool{entries: map[*adapter]*sdkRuntime{}}
		}
	})
	m := a.mediaCoordinator()
	ctx := m.bgCtx
	if ctx == nil {
		ctx = context.Background()
	}
	if len(contexts) > 0 && contexts[0] != nil {
		var cancel context.CancelFunc
		ctx, cancel = context.WithCancel(ctx)
		stop := context.AfterFunc(contexts[0], cancel)
		go func() {
			<-ctx.Done()
			stop()
			cancel()
		}()
	}
	go func() {
		ticker := time.NewTicker(30 * time.Second)
		defer ticker.Stop()
		for {
			select {
			case <-ctx.Done():
				return
			case <-ticker.C:
				a.sdkPool.Lock()
				for a.sdkPool.reclaimLocked(time.Now(), false) {
				}
				a.sdkPool.Unlock()
				m.Lock()
				m.reconcileDemandsLocked()
				m.cleanLocked(0)
				m.flushDirtyLocked()
				m.Unlock()
				m.notifyQueues()
			}
		}
	}()
}

// Caller holds the coordinator mutex, matching eviction's coordinator -> adapter lock order.
func (a *adapter) cachedPlaybackLocked(page string, n int, q string) *inspection {
	return a.cachedPlaybackContextLocked(context.Background(), page, n, q)
}
func (a *adapter) cachedPlaybackContextLocked(ctx context.Context, page string, n int, q string) *inspection {
	u, _ := url.Parse(page)
	match := pagePath.FindStringSubmatch(u.Path)
	if len(match) < 2 {
		return nil
	}
	a.mediaMu.Lock()
	r := a.guestResults[fmt.Sprintf("%s/%d/%s", match[1], n, q)]
	if r == nil {
		a.mediaMu.Unlock()
		return nil
	}
	token := strings.Split(strings.TrimPrefix(r.MediaURL, "/api/media/"), "/")[0]
	path := a.mediaFiles[token]
	a.mediaMu.Unlock()
	if path == "" {
		return nil
	}
	if e := a.coordinator.files[token]; e != nil {
		a.coordinator.confirmDemandLocked(e, a, ctx)
		if e.record != nil && !e.record.Complete && !e.active && e.record.PrefixSeconds > 0 && prefixSeconds(ctx) == 0 && e.resume != nil && e.streamErr == nil {
			e.pin = time.Now().Add(90 * time.Second)
			if !e.promoting {
				need := int64(0)
				bg, _ := ctx.Value(backgroundKey{}).(bool)
				if bg && !nextDemand(ctx) && !a.coordinator.backgroundAllowedLocked() {
					return nil
				}
				if !a.coordinator.admitLocked(need, bg) {
					return nil
				}
				a.coordinator.reserved += need
				e.promoting = true
				ticket := &reservationTicket{remaining: need}
				resume := e.resume
				go func() {
					work, cancel := context.WithTimeout(context.Background(), 360*time.Second)
					defer cancel()
					work = context.WithValue(work, backgroundKey{}, bg)
					work = context.WithValue(work, nextDemandKey{}, nextDemand(ctx))
					watch, _ := ctx.Value(watchKey{}).(string)
					work = context.WithValue(work, watchKey{}, watch)
					work = context.WithValue(work, reservationKey{}, ticket)
					err := resume(work)
					m := a.coordinator
					m.Lock()
					m.reserved -= ticket.remaining
					ticket.remaining = 0
					e.promoting = false
					if err != nil {
						e.streamErr = err
					}
					m.Unlock()
				}()
			}
		}
		if e.streamErr != nil || e.evicting || e.abandoned || e.record != nil && !e.record.Complete && (prefixSeconds(ctx) == 0 && !e.promoting && (!e.active || !e.wantFull)) {
			return nil
		}
		bg, _ := ctx.Value(backgroundKey{}).(bool)
		if !bg {
			a.coordinator.markDemandLocked(e, a)
		}
		if until := time.Now().Add(90 * time.Second); until.After(e.pin) {
			e.pin = until
		}
	}
	copy := *r
	copy.CacheHit = true
	copy.PreparationMS = 0
	return &copy
}

func (a *adapter) stopMediaWork() {
	m := a.mediaCoordinator()
	m.Lock()
	if m.bgCancel != nil {
		m.bgCancel()
	}
	var done []<-chan struct{}
	for _, j := range m.jobs {
		j.cancel()
		done = append(done, j.done)
	}
	for _, e := range m.files {
		if e.active && e.cancel != nil {
			e.cancel()
			done = append(done, e.done)
		}
	}
	m.Unlock()
	timer := time.NewTimer(4 * time.Second)
	defer timer.Stop()
	defer func() { m.Lock(); m.flushDirtyLocked(); m.Unlock() }()
	for _, ch := range done {
		select {
		case <-ch:
		case <-timer.C:
			return
		}
	}
}
