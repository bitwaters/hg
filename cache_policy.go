package main

import (
	"context"
	"fmt"
	"math"
	"net/http"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"syscall"
	"time"
)

const GiB int64 = 1 << 30
const GB int64 = 1000 * 1000 * 1000
const pipelineVersion = "hls-v3"

type prefixKey struct{}
type expectedAssetKey struct{}
type reservationKey struct{}
type reservationTicket struct{ remaining int64 }

func prefixSeconds(ctx context.Context) int { n, _ := ctx.Value(prefixKey{}).(int); return n }

type cachePolicy struct {
	Hard, High, Low, Full, Prefix, Input, Temp int64
	PrefixCount                                int
}

func (m *mediaCoordinator) limits() cachePolicy {
	if m.policy.Hard > 0 {
		return m.policy
	}
	return cachePolicy{26 * GB, 24 * GB, 21 * GB, 22 * GB, 1 * GB, 3 * GB, 3 * GB, 1000}
}

type cacheMetrics struct {
	RemuxStarts, TranscodeStarts, CompletedProductions, ProductionMS, ProducedMediaMS, QueueWaitMS, QueueStarted, QueueRejected, CompleteCacheHits, PlaybackRequests int64
	Evictions, DeletionErrors, Hits, SharedHits, PrefixReady, Promotions, ProductionErrors                                                                           int64
	PrefixConsumed, PrefixExpired, PrefixWasteBytes, InputDownloadedBytes, InputReusedBytes                                                                          int64
}

func diskAvailable(path string) (int64, error) {
	var s syscall.Statfs_t
	err := syscall.Statfs(path, &s)
	if os.IsNotExist(err) {
		return math.MaxInt64, nil
	}
	return int64(s.Bavail) * int64(s.Bsize), err
}
func (m *mediaCoordinator) freeLocked() int64 {
	f := m.freeSpace
	if f == nil {
		f = diskAvailable
	}
	n, e := f(m.dir)
	if e != nil {
		return 0
	}
	return n
}
func (e *cachedMedia) authorized(a *adapter) bool { return e.owner == a || e.grants[a] }
func (e *cachedMedia) protected(now time.Time) bool {
	for id, t := range e.leases {
		if !t.After(now) {
			if !e.demand.IsZero() {
				e.recentUntil = now.Add(2 * time.Hour)
			}
			delete(e.leases, id)
		}
	}
	return e.active || e.readers > 0 || len(e.leases) > 0 || now.Before(e.pin)
}
func (e *cachedMedia) ttl() time.Duration {
	if e.record == nil {
		return 24 * time.Hour
	}
	if e.record.Complete {
		if e.hits >= 3 {
			return 72 * time.Hour
		}
		return 24 * time.Hour
	}
	if e.record.PrefixSeconds > 0 {
		if e.hits >= 3 {
			return 6 * time.Hour
		}
		return 30 * time.Minute
	}
	return time.Hour
}
func (e *cachedMedia) lastDemand() time.Time {
	if !e.demand.IsZero() {
		return e.demand
	}
	return e.used
}
func (m *mediaCoordinator) markDemandLocked(e *cachedMedia, a *adapter) {
	if m.recent == nil {
		m.recent = map[*adapter][]string{}
	}
	previous := m.recent[a]
	list := []string{e.token}
	for _, t := range previous {
		if t != e.token {
			list = append(list, t)
		}
	}
	if len(list) > 3 {
		list = list[:3]
	}
	m.recent[a] = list
	for _, token := range previous {
		kept := false
		for _, tokens := range m.recent {
			for _, t := range tokens {
				if t == token {
					kept = true
				}
			}
		}
		if !kept {
			if old := m.files[token]; old != nil {
				old.recentUntil = time.Time{}
				m.persistEntryLocked(old)
			}
		}
	}

	now := time.Now()
	if e.demand.IsZero() && e.record != nil && e.record.PrefixSeconds > 0 {
		m.metrics.PrefixConsumed++
	}
	if e.demand.IsZero() || now.Sub(e.demand) > time.Minute {
		e.hits++
	}
	e.demand = now
	e.recentUntil = now.Add(2 * time.Hour)
	m.metrics.Hits++

	m.persistEntryLocked(e)
}
func (m *mediaCoordinator) persistEntryLocked(e *cachedMedia) {
	if e.record != nil {
		e.record.Used = e.used
		e.record.Demand = e.demand
		e.record.Hits = e.hits
		e.record.RecentUntil = e.recentUntil
		e.dirty = true
	}
}

// A single maintenance path writes dirty snapshots; heartbeat/read handlers
// only touch memory. Entry-level serialization also protects eviction.
func (m *mediaCoordinator) flushDirtyLocked() {
	list := []*cachedMedia{}
	for _, e := range m.files {
		if e.dirty && e.record != nil && !e.evicting {
			list = append(list, e)
		}
	}
	m.Unlock()
	for _, e := range list {
		e.writeMu.Lock()
		m.Lock()
		if m.files[e.token] != e || e.evicting {
			m.Unlock()
			e.writeMu.Unlock()
			continue
		}
		record := *e.record
		e.dirty = false
		m.Unlock()
		err := writePackage(e.path, record)
		if err != nil {
			m.Lock()
			if m.files[e.token] == e {
				e.dirty = true
			}
			m.Unlock()
		}
		e.writeMu.Unlock()
	}
	m.Lock()
}

// The coordinator lock closes the admission/eviction race. Active workers and readers
// are never removed. Failed deletion leaves the index and its full charge intact.
func (m *mediaCoordinator) removeLocked(e *cachedMedia) bool {
	if e.evicting || m.files[e.token] != e || e.protected(time.Now()) {
		return false
	}
	e.evicting = true
	remove := m.removePath
	if remove == nil {
		remove = os.RemoveAll
	}
	if e.path != "" {
		m.Unlock()
		e.writeMu.Lock()
		err := remove(e.path)
		e.writeMu.Unlock()
		m.Lock()
		if err != nil {
			e.evicting = false
			m.metrics.DeletionErrors++
			return false
		}
	}
	if e.record != nil && e.record.PrefixSeconds > 0 && e.demand.IsZero() {
		m.metrics.PrefixExpired++
		m.metrics.PrefixWasteBytes += e.size
	}
	delete(m.files, e.token)
	m.metrics.Evictions++
	owners := map[*adapter]bool{}
	if e.owner != nil {
		owners[e.owner] = true
	}
	for a := range e.grants {
		owners[a] = true
	}
	for a := range owners {
		a.mediaMu.Lock()
		delete(a.mediaFiles, e.token)
		for k, v := range a.guestResults {
			if strings.Contains(v.MediaURL, "/"+e.token+"/") || strings.HasSuffix(v.MediaURL, "/"+e.token) {
				delete(a.guestResults, k)
			}
		}
		a.mediaMu.Unlock()
	}
	return true
}
func (m *mediaCoordinator) usageLocked() int64 {
	n := m.reserved
	for _, e := range m.inputs {
		n += e.size
	}
	for _, e := range m.files {
		n += e.size
	}
	return n
}
func (m *mediaCoordinator) cleanLocked(need int64) bool {
	m.cleanInputsLocked(need)
	m.cleanLegacyInputsLocked()
	now := time.Now()
	p := m.limits()
	list := []*cachedMedia{}
	for _, e := range m.files {
		protected := e.protected(now)
		if e.active && now.After(e.pin) && len(e.leases) == 0 && e.background && e.cancel != nil && !(e.nextDemand && m.entryDemandLocked(e)) {
			e.cancel()
		}
		if protected {
			continue
		}
		if now.Sub(e.lastDemand()) > e.ttl() && (e.record == nil || e.record.PrefixSeconds == 0 || !now.Before(e.interestUntil)) {
			if m.removeLocked(e) {
				continue
			}
		}
		list = append(list, e)
	}
	// Retained input and staging directories are charged to the same physical total.
	// Full/prefix soft targets guide eviction; they are not rigid partitions.
	var full, prefix, input int64
	count := 0
	for _, e := range m.files {
		if e.record != nil && e.record.Complete {
			full += e.size
		} else if e.record != nil && e.record.PrefixSeconds > 0 {
			prefix += e.size
			count++
		} else {
			input += e.size
		}
	}
	usage := m.usageLocked()
	free := m.freeLocked()
	target := p.Hard
	pressure := usage+need >= p.High || free < 4*GB
	if pressure {
		target = p.Low
	}
	sort.SliceStable(list, func(i, j int) bool {
		rank := func(e *cachedMedia) int {
			if e.record == nil || !e.record.Complete && e.record.PrefixSeconds == 0 {
				return 1
			}
			if e.record.PrefixSeconds > 0 && e.demand.IsZero() {
				return 0
			}
			if now.Before(e.recentUntil) {
				return 4
			}
			if e.hits >= 3 {
				return 3
			}
			return 2
		}
		ri, rj := rank(list[i]), rank(list[j])
		if ri != rj {
			return ri < rj
		}
		return list[i].lastDemand().Before(list[j].lastDemand())
	})
	for _, e := range list {
		classOver := e.record != nil && (e.record.Complete && full > p.Full || e.record.PrefixSeconds > 0 && (prefix > p.Prefix || count > p.PrefixCount) || !e.record.Complete && e.record.PrefixSeconds == 0 && input > p.Input)
		if usage+need <= target && free >= 4*GB && !classOver {
			continue
		}
		if m.removeLocked(e) {
			usage = m.usageLocked()
			free = m.freeLocked()
			if e.record != nil && e.record.Complete {
				full -= e.size
			} else if e.record != nil && e.record.PrefixSeconds > 0 {
				prefix -= e.size
				count--
			} else {
				input -= e.size
			}
		}
	}
	return m.usageLocked()+need <= p.Hard
}
func (m *mediaCoordinator) backgroundAllowedLocked() bool {
	if time.Now().Before(m.foregroundUntil) || m.freeLocked() < 4*GB {
		return false
	}
	if m.unreadyWatchLocked() {
		return false
	}
	active := 0
	for _, e := range m.files {
		if (e.active || e.promoting) && !e.background && e.record != nil && !e.record.Complete {
			return false
		}
		if e.active && e.background {
			active++
		}
	}
	for _, j := range m.jobs {
		if !j.bg || j.next {
			return false
		}
		if j.bg {
			active++
		}
	}
	return active < 2
}
func (m *mediaCoordinator) admitLocked(need int64, bg bool) bool {
	if !m.cleanLocked(need) {
		return false
	}
	working := m.reserved
	for _, entry := range m.files {
		if entry.active {
			working += entry.size
		}
	}
	if working+need > m.limits().Temp {
		return false
	}
	free := m.freeLocked()
	if bg {
		return free-need >= 4*GB
	}
	return free-need >= 3*GB
}
func (m *mediaCoordinator) transferReservationLocked(ctx context.Context) {
	if r, _ := ctx.Value(reservationKey{}).(*reservationTicket); r != nil && r.remaining > 0 {
		m.reserved -= r.remaining
		r.remaining = 0
	}
}
func (a *adapter) serveCacheStatus(w http.ResponseWriter, r *http.Request) {
	if r.Method != "GET" {
		w.WriteHeader(405)
		return
	}
	resources := processResources()
	if a.sdkPool != nil {
		a.sdkPool.Lock()
		resources["sdkRuntimes"] = len(a.sdkPool.entries)
		users := 0
		for _, r := range a.sdkPool.entries {
			users += r.users
		}
		resources["sdkLeases"] = users
		a.sdkPool.Unlock()
	}
	m := a.mediaCoordinator()
	m.Lock()
	defer m.Unlock()
	p := m.limits()
	classes := map[string]int64{"source": 0, "complete": 0, "prefix": 0, "input": 0, "active": 0}
	for _, e := range m.files {
		k := "input"
		if e.active {
			k = "active"
		} else if e.record != nil && e.record.Complete {
			k = "complete"
		} else if e.record != nil && e.record.PrefixSeconds > 0 {
			k = "prefix"
		}
		classes[k] += e.size
	}
	for _, e := range m.inputs {
		classes["source"] += e.size
	}
	queued := map[string]int{"current": 0, "next": 0, "background": 0}
	active := map[string]int{"current": 0, "next": 0, "background": 0}
	var popularBytes int64
	for _, e := range m.files {
		if e.record != nil && e.record.Popular {
			popularBytes += e.size
		}
		if !e.active {
			continue
		}
		role := "current"
		switch m.entryPriorityLocked(e) {
		case 1:
			role = "next"
		case 2:
			role = "background"
		}
		if e.queued {
			queued[role]++
		} else {
			active[role]++
		}
	}
	var hitRate, productionSpeed, averageWait float64
	if m.metrics.PlaybackRequests > 0 {
		hitRate = float64(m.metrics.CompleteCacheHits) / float64(m.metrics.PlaybackRequests)
	}
	if m.metrics.ProductionMS > 0 {
		productionSpeed = float64(m.metrics.ProducedMediaMS) / float64(m.metrics.ProductionMS)
	}
	if m.metrics.QueueStarted > 0 {
		averageWait = float64(m.metrics.QueueWaitMS) / float64(m.metrics.QueueStarted)
	}
	writeJSON(w, 200, map[string]any{"resources": resources, "queue": queued, "activeProduction": active, "waitingAssetLimit": waitingCapacity(), "profileLimit": profileCapacity(), "runtimeLimit": runtimeCapacity(), "sessionLimit": sessionCapacity(), "popularBytes": popularBytes, "popularSoftBudget": min(popularBudget, p.Full), "completeHitRate": hitRate, "productionSpeed": productionSpeed, "averageQueueWaitMs": averageWait, "budget": p, "chargedBytes": m.usageLocked(), "reservationBytes": m.reserved, "freeDiskBytes": m.freeLocked(), "items": len(m.files), "classes": classes, "metrics": m.metrics, "firstFrameLatency": m.latencyLocked(), "playbackEvents": m.events, "backgroundBandwidthLimit": 0, "networkConcurrency": 4, "backgroundConcurrency": 2, "transcodeConcurrency": 1, "remuxConcurrency": 1})
}
func canonicalMediaKey(video, episode, q, codec string) string {
	if video == "" {
		video = episode
	}
	return fmt.Sprintf("%s/%s/%s/%s", video, q, strings.ToLower(codec), pipelineVersion)
}
func (m *mediaCoordinator) grantLocked(e *cachedMedia, a *adapter) {
	if e.grants == nil {
		e.grants = map[*adapter]bool{}
	}
	e.grants[a] = true
	a.mediaMu.Lock()
	if a.mediaFiles == nil {
		a.mediaFiles = map[string]string{}
	}
	path := e.path
	if e.record != nil && e.record.Result.MediaType == "mp4" {
		path = filepath.Join(e.path, "output.mp4")
	}
	a.mediaFiles[e.token] = path
	a.mediaMu.Unlock()
}
func removeInput(dir string) error { return os.RemoveAll(filepath.Join(dir, "input")) }

// Remove migrated legacy per-package input directories outside the coordinator mutex.
func (m *mediaCoordinator) cleanLegacyInputsLocked() {
	var targets []*cachedMedia
	for _, e := range m.files {
		if !e.hasLegacyInput || e.evicting || e.active || e.readers > 0 || e.record == nil || !e.record.Complete {
			continue
		}
		e.readers++
		targets = append(targets, e)
	}
	if len(targets) == 0 {
		return
	}
	m.Unlock()
	for _, e := range targets {
		e.writeMu.Lock()
		err := removeInput(e.path)
		var size int64
		if err == nil {
			size = packageSize(e.path)
		}
		e.writeMu.Unlock()
		m.Lock()
		e.readers--
		if err == nil {
			e.hasLegacyInput = false
			e.size = size
		} else {
			m.metrics.DeletionErrors++
		}
		m.Unlock()
	}
	m.Lock()
}

func (e *cachedMedia) watched(now time.Time) bool {
	for id, until := range e.viewers {
		if until.After(now) {
			return true
		}
		delete(e.viewers, id)
	}
	return false
}
