package main

import (
	"context"
	"github.com/beilunyang/openhongguo/sdk"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestCodecProbeAndSourceSharing(t *testing.T) {
	main := parseSourceProbe("Stream #0:0: Video: hevc (Main) (hvc1), yuv420p(tv), 1080x1920, 30 fps\nStream #0:1: Audio: aac (LC)")
	if !main.copyAllowed(true) || main.copyAllowed(false) {
		t.Fatal("HEVC opt-in decision incorrect", main)
	}
	for _, bad := range []string{"hevc (Main 10), yuv420p10le, 1080x1920, 30 fps", "hevc (Main), yuv420p, 2160x3840, 30 fps", "hevc (Main), yuv420p, 1080x1920, 120 fps", "hevc (Main), yuv420p, 1080x1920"} {
		if parseSourceProbe("Video: " + bad).copyAllowed(true) {
			t.Fatal("unsafe source accepted", bad)
		}
	}
	if !parseSourceProbe("Video: h264 (High), yuv420p(progressive), 1080x1920, 30 fps").copyAllowed(false) {
		t.Fatal("H264 remux regressed")
	}
	base := canonicalMediaKey("video", "", "1080p", "bytevc1")
	hevc := context.WithValue(context.Background(), codecPolicyKey{}, true)
	if sourceID(base+"/hevc-main-v1") != sourceID(base) || deliveryAsset(hevc, base) == base || sourceID(deliveryAsset(hevc, base)) != sourceID(base) || sourceID(base+"/mp4") != sourceID(base) {
		t.Fatal("output isolation or shared input broken")
	}
	h264 := canonicalMediaKey("video", "", "1080p", "h264")
	if deliveryAsset(hevc, h264) != h264 {
		t.Fatal("compatible H264 output duplicated")
	}
	if playbackCacheQuality(hevc) == playbackCacheQuality(context.Background()) {
		t.Fatal("codec aliases collide")
	}
}
func TestMoreThan32ProfilesWithoutSDKRegistration(t *testing.T) {
	a, m := testCache(t)
	a.profiles = &profileRegistry{entries: map[string]*browserProfile{}, dir: t.TempDir()}
	a.profilesOnce.Do(func() {})
	for i := 0; i < 33; i++ {
		w := httptest.NewRecorder()
		a.profileRequest(w, httptest.NewRequest("GET", "/api/profile", nil), 17890)
		if w.Code != 200 {
			t.Fatal(i, w.Code, w.Body.String())
		}
	}
	if len(a.profiles.entries) != 33 || len(a.sdkPool.entries) != 0 || len(m.files) != 0 {
		t.Fatal("profile creation consumed runtime or media")
	}
	for _, p := range a.profiles.entries {
		if _, err := os.Stat(p.Adapter.devicePath()); !os.IsNotExist(err) {
			t.Fatal("registration called by profile creation")
		}
	}
}
func TestRuntimeLeaseAndIdentityContinuity(t *testing.T) {
	a := newAdapter()
	a.profileID = strings.Repeat("a", 40)
	a.profilePath = filepath.Join(t.TempDir(), "device.json")
	sentinel := []byte("test-only-device-file")
	if err := os.WriteFile(a.profilePath, sentinel, 0600); err != nil {
		t.Fatal(err)
	}
	pool := &runtimePool{entries: map[*adapter]*sdkRuntime{}}
	a.sdkPool = pool
	runtime := &sdkRuntime{client: &sdk.Client{}, used: time.Now()}
	pool.entries[a] = runtime
	c, release, err := a.acquireGuest(context.Background())
	if err != nil || c != runtime.client {
		t.Fatal("runtime not leased", err)
	}
	pool.Lock()
	if pool.reclaimLocked(time.Now(), true) {
		t.Fatal("leased runtime reclaimed")
	}
	pool.Unlock()
	release()
	release() // idempotent release cannot underflow.
	pool.Lock()
	runtime.used = time.Now().Add(-11 * time.Minute)
	if !pool.reclaimLocked(time.Now(), false) {
		t.Fatal("idle runtime retained")
	}
	pool.Unlock()
	b, err := os.ReadFile(a.profilePath)
	if err != nil || string(b) != string(sentinel) || a.profileID != strings.Repeat("a", 40) {
		t.Fatal("identity changed on reclamation")
	}
}
func TestBoundedWaitingDoesNotReserveOutput(t *testing.T) {
	_, m := testCache(t)
	t.Setenv("HONGGUO_WAITING_ASSETS", "2")
	for _, token := range []string{"a", "b"} {
		e := &cachedMedia{token: token, active: true}
		if err := m.enqueueMediaLocked(e); err != nil {
			t.Fatal(err)
		}
		m.files[token] = e
	}
	if err := m.enqueueMediaLocked(&cachedMedia{}); !capacityFailure(err) {
		t.Fatal("waiting bound ignored", err)
	}
	if m.reserved != 0 || m.files["a"].size != 0 || m.files["b"].size != 0 {
		t.Fatal("queue reserved output space")
	}
}
func TestCachedWatchAllowsIdleWarmingAndNextBlocksIt(t *testing.T) {
	a, m := testCache(t)
	series := "7710503618658454553"
	e := cacheEntry(t, m, "cached", packageRecord{Complete: true, Result: inspection{SeriesID: series, CurrentEpisode: 1, Quality: "1080p"}}, 0)
	e.owner = a
	m.watching = map[string]*watchSession{"watch": {owner: a, series: series, episode: 1, quality: "best", until: time.Now().Add(time.Minute)}}
	if !m.backgroundAllowedLocked() {
		t.Fatal("cached viewer blocked idle warming")
	}
	m.jobs["next"] = &preparationJob{bg: true, next: true}
	if m.backgroundAllowedLocked() {
		t.Fatal("next demand failed to block warming")
	}
	delete(m.jobs, "next")
	e.record.Complete = false
	if m.backgroundAllowedLocked() {
		t.Fatal("unprepared current failed to block warming")
	}
}
func TestPopularBudgetAndPreemptionBackoff(t *testing.T) {
	a, m := testCache(t)
	series := "7710503618658454553"
	s := &warmSession{owner: a, quality: "best", items: []warmCandidate{{ID: series, Episode: 1, Priority: 0}}, active: map[string]context.CancelFunc{}, retries: map[string]warmRetry{}}
	m.warming = map[string]*warmSession{"s": s}
	if found, _ := m.choosePopularLocked(time.Now()); found != s {
		t.Fatal("candidate absent")
	}
	e := cacheEntry(t, m, "popular", packageRecord{Popular: true, Complete: true, Result: inspection{SeriesID: series, CurrentEpisode: 1}}, 0)
	e.size = popularBudget
	if found, _ := m.choosePopularLocked(time.Now()); found != nil {
		t.Fatal("popular soft budget ignored")
	}
	now := time.Now()
	s.finish("preempt", false, true, now)
	first := s.retries["preempt"].At
	s.finish("preempt", false, true, now)
	if !s.retries["preempt"].At.After(first) || s.retries["preempt"].Attempts != 0 {
		t.Fatal("preemption backoff not separated from failures")
	}
}

func TestParsingPermitReleasedBeforeProduction(t *testing.T) {
	a, m := testCache(t)
	a.profileID = strings.Repeat("a", 40)
	entered := make(chan int, 3)
	finish := make(chan struct{})
	a.prepare = func(ctx context.Context, _ string, n int) (*inspection, error) {
		release := ctx.Value(setupReleaseKey{}).(func())
		release()
		entered <- n
		select {
		case <-finish:
			return &inspection{State: "media_ready"}, nil
		case <-ctx.Done():
			return nil, ctx.Err()
		}
	}
	done := make(chan struct{}, 3)
	for i := 1; i <= 3; i++ {
		go func(n int) {
			defer func() { done <- struct{}{} }()
			_, _ = a.inspectGuestContext(context.Background(), "7710503618658454553", n)
		}(i)
	}
	for i := 0; i < 3; i++ {
		select {
		case <-entered:
		case <-time.After(2 * time.Second):
			close(finish)
			t.Fatal("production retained a parse slot")
		}
	}
	m.Lock()
	reserved := m.reserved
	m.Unlock()
	if reserved != 0 {
		t.Fatal("model parsing reserved media bytes")
	}
	close(finish)
	for i := 0; i < 3; i++ {
		<-done
	}
}

func TestExhaustedRuntimeCapacityReturnsTypedError(t *testing.T) {
	t.Setenv("HONGGUO_RUNTIME_LIMIT", "1")
	busy := newAdapter()
	pool := &runtimePool{entries: map[*adapter]*sdkRuntime{busy: {client: &sdk.Client{}, users: 1, used: time.Now()}}}
	a := newAdapter()
	a.sdkPool = pool
	_, release, err := a.acquireGuest(context.Background())
	release()
	code, _ := guestError(err)
	if code != "runtime_full" || !capacityFailure(err) {
		t.Fatal("capacity failure not typed", code, err)
	}
	if len(pool.entries) != 1 || pool.entries[busy].users != 1 {
		t.Fatal("active runtime evicted")
	}
}

func TestProductionGrowthDoesNotDoubleChargeExistingReservation(t *testing.T) {
	_, m := testCache(t)
	m.policy = m.limits()
	m.policy.Temp = 150 << 20
	e := &cachedMedia{token: "active", active: true, size: 100 << 20}
	m.files[e.token] = e
	if err := m.beginProductionLocked(context.Background(), e, 120<<20); err != nil {
		t.Fatal("existing active bytes double charged", err)
	}
	if e.size != 120<<20 {
		t.Fatal("reservation not updated")
	}
}

func TestCodecFallbackIsAcceptedInPlaybackTelemetry(t *testing.T) {
	a, m := testCache(t)
	w := httptest.NewRecorder()
	a.servePlaybackEvents(w, httptest.NewRequest("POST", "/api/playback-events", strings.NewReader(`{"event":"codec-fallback","detail":"","status":0,"elapsedMs":0}`)))
	if w.Code != 204 || len(m.events) != 1 || m.events[0].Event != "codec-fallback" {
		t.Fatal("fallback telemetry rejected", w.Code)
	}
}

func TestTinyHEVCTailMergedBeforePublishingWithoutChangingExistingSegments(t *testing.T) {
	stage, dest := t.TempDir(), t.TempDir()
	for name, data := range map[string]string{"init.mp4": "init", "seg000000.m4s": "a", "seg000001.m4s": "b", "seg000002.m4s": "c"} {
		if err := os.WriteFile(filepath.Join(stage, name), []byte(data), 0600); err != nil {
			t.Fatal(err)
		}
	}
	header := "#EXTM3U\n#EXT-X-TARGETDURATION:2\n#EXT-X-MAP:URI=\"init.mp4\"\n"
	partial := header + "#EXTINF:2.000000,\nseg000000.m4s\n#EXTINF:2.000000,\nseg000001.m4s\n"
	_ = os.WriteFile(filepath.Join(stage, "index.m3u8"), []byte(partial), 0600)
	verified := map[string]bool{}
	first, err := publishSegments(stage, dest, verified, true)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(first, "seg000001") || playlistSeconds(first) != 2 {
		t.Fatal("uncommitted lookbehind exposed", first)
	}
	nearEnd := partial + "#EXTINF:0.066667,\nseg000002.m4s\n"
	_ = os.WriteFile(filepath.Join(stage, "index.m3u8"), []byte(nearEnd), 0600)
	interim, e := publishSegments(stage, dest, verified, true)
	if e != nil || strings.Contains(interim, "seg000001") {
		t.Fatal("tiny tail exposed previous fragment before ENDLIST", interim, e)
	}
	complete := nearEnd + "#EXT-X-ENDLIST\n"
	_ = os.WriteFile(filepath.Join(stage, "index.m3u8"), []byte(complete), 0600)
	final, err := publishSegments(stage, dest, verified, true)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(final, "seg000002") || !strings.Contains(final, "#EXTINF:2.066667,") || !strings.Contains(final, "#EXT-X-ENDLIST") {
		t.Fatal("tiny tail not joined", final)
	}
	a, _ := os.ReadFile(filepath.Join(dest, "seg000000.m4s"))
	b, _ := os.ReadFile(filepath.Join(dest, "seg000001.m4s"))
	original, _ := os.ReadFile(filepath.Join(stage, "seg000001.m4s"))
	if string(a) != "a" || string(b) != "bc" || string(original) != "b" {
		t.Fatal("published or source bytes changed", string(a), string(b), string(original))
	}
	if _, err = publishSegments(stage, dest, map[string]bool{}, true); err != nil {
		t.Fatal("repeated publication changed bytes", err)
	}
}

func TestPopularOldFormatDemotedWithoutDeletingCompleteCache(t *testing.T) {
	a, m := testCache(t)
	series := "7710503618658454553"
	asset := canonicalMediaKey("video", "", "1080p", "bytevc1") + "/hevc-main-v1"
	e := cacheEntry(t, m, "old", packageRecord{Popular: true, Complete: true, Asset: asset, Result: inspection{SeriesID: series, CurrentEpisode: 1, Quality: "1080p", MediaType: "hls"}}, 0)
	e.size = popularBudget
	s := &warmSession{owner: a, quality: "best", codec: "hevc-main", items: []warmCandidate{{ID: series, Episode: 1}}, active: map[string]context.CancelFunc{}, retries: map[string]warmRetry{}}
	m.warming = map[string]*warmSession{"s": s}
	if candidate, _ := m.choosePopularLocked(time.Now()); candidate != s {
		t.Fatal("old format occupied speculative budget")
	}
	if e.record.Popular || m.files[e.token] != e {
		t.Fatal("old complete output deleted rather than demoted")
	}
}
