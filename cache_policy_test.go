package main

import (
	"context"
	"errors"
	"github.com/beilunyang/openhongguo/sdk/model"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func testCache(t *testing.T) (*adapter, *mediaCoordinator) {
	t.Helper()
	a := newAdapter()
	m := a.mediaCoordinator()
	m.dir = t.TempDir()
	m.freeSpace = func(string) (int64, error) { return 40 * GiB, nil }
	return a, m
}
func cacheEntry(t *testing.T, m *mediaCoordinator, token string, r packageRecord, age time.Duration) *cachedMedia {
	t.Helper()
	dir := filepath.Join(m.dir, token)
	_ = os.MkdirAll(dir, 0700)
	e := &cachedMedia{token: token, path: dir, size: 100, used: time.Now().Add(-age), record: &r}
	m.files[token] = e
	return e
}
func TestHighestQualityDefaultAndFallback(t *testing.T) {
	pb := &model.Playback{Streams: []model.Stream{{Definition: "540p", URL: "https://a.qznovelvod.com/a"}, {Definition: "1080p", URL: "https://a.qznovelvod.com/b"}, {Definition: "2160p", URL: "https://evil.test/c"}}}
	for _, q := range []string{requestedQuality(context.Background()), "720p"} {
		actual, _, fallback := playbackChoices(pb, q)
		if actual != "1080p" || fallback != (q != "best") {
			t.Fatal(actual, fallback, q)
		}
	}
	actual, _, fallback := playbackChoices(pb, "540p")
	if actual != "540p" || fallback {
		t.Fatal("manual choice lost")
	}
}
func TestTTLAndHeartbeatDoNotInventPopularity(t *testing.T) {
	a, m := testCache(t)
	e := cacheEntry(t, m, "prefix", packageRecord{PrefixSeconds: 10}, 31*time.Minute)
	e.owner = a
	testSweep(m, 0)
	if m.files[e.token] != nil {
		t.Fatal("expired below watermark retained")
	}
	e = cacheEntry(t, m, "full", packageRecord{Complete: true}, 23*time.Hour)
	e.owner = a
	before := e.used
	for i := 0; i < 3; i++ {
		w := httptest.NewRecorder()
		a.serveLease(w, httptest.NewRequest("POST", "/api/media-lease?media=full&lease="+strings.Repeat("a", 40), nil))
		if w.Code != 200 {
			t.Fatal(w.Code)
		}
	}
	if !e.used.Equal(before) || e.hits != 0 || !e.demand.IsZero() {
		t.Fatal("heartbeat created heat")
	}
	testSweep(m, 0)
	if m.files[e.token] == nil {
		t.Fatal("ordinary 24h TTL shortened")
	}
	e.leases = nil
	e.used = time.Now().Add(-25 * time.Hour)
	testSweep(m, 0)
	if m.files[e.token] != nil {
		t.Fatal("expired full retained")
	}
	hot := cacheEntry(t, m, "hot", packageRecord{Complete: true}, 48*time.Hour)
	hot.hits = 3
	testSweep(m, 0)
	if m.files[hot.token] == nil {
		t.Fatal("hot 72h cache expired early")
	}
	partial := cacheEntry(t, m, "partial", packageRecord{}, 61*time.Minute)
	testSweep(m, 0)
	if m.files[partial.token] != nil {
		t.Fatal("partial input never expires")
	}
}
func TestFailedDeletionAndReadersKeepAccounting(t *testing.T) {
	_, m := testCache(t)
	e := cacheEntry(t, m, "failed", packageRecord{Complete: true}, 25*time.Hour)
	m.removePath = func(string) error { return errors.New("disk failure") }
	testSweep(m, 0)
	if m.files[e.token] == nil || m.usageLocked() != 100 || e.evicting {
		t.Fatal("failed delete credited space")
	}
	m.removePath = nil
	e.readers = 1
	testSweep(m, 0)
	if m.files[e.token] == nil {
		t.Fatal("active reader evicted")
	}
	e.readers = 0
	testSweep(m, 0)
	if m.usageLocked() != 0 {
		t.Fatal("successful delete not credited")
	}
}
func TestPressureCleansAt24To21AndProtectsLeases(t *testing.T) {
	_, m := testCache(t)
	for _, name := range []string{"a", "b", "c", "d"} {
		e := cacheEntry(t, m, name, packageRecord{Complete: true}, time.Hour)
		e.size = 6 * GiB
	}
	m.files["a"].leases = map[string]time.Time{"active": time.Now().Add(time.Minute)}
	if !testSweep(m, 0) || m.usageLocked() > 21*GiB || m.files["a"] == nil {
		t.Fatal(m.usageLocked())
	}
}
func TestDiskAdmissionAndReservationTransfer(t *testing.T) {
	_, m := testCache(t)
	m.freeSpace = func(string) (int64, error) { return 4 * GB, nil }
	if testAdmission(m, 100, true) || !testAdmission(m, 100, false) {
		t.Fatal("4GB/3GB rules not enforced")
	}
	m.freeSpace = func(string) (int64, error) { return 2 * GiB, nil }
	if testAdmission(m, 100, false) {
		t.Fatal("critical disk admitted producer")
	}
	ticket := &reservationTicket{remaining: preparationReservation}
	m.reserved = preparationReservation
	ctx := context.WithValue(context.Background(), reservationKey{}, ticket)
	m.transferReservationLocked(ctx)
	m.transferReservationLocked(ctx)
	if m.reserved != 0 || ticket.remaining != 0 {
		t.Fatal("reservation counted twice")
	}
}
func TestPrefixContinuationRejectsChangedBytes(t *testing.T) {
	stage, dest := t.TempDir(), t.TempDir()
	manifest := "#EXTM3U\n#EXT-X-MAP:URI=\"init.mp4\"\n#EXTINF:2,\nseg000000.m4s\n"
	for _, dir := range []string{stage, dest} {
		_ = os.WriteFile(filepath.Join(dir, "index.m3u8"), []byte(manifest), 0600)
		_ = os.WriteFile(filepath.Join(dir, "init.mp4"), []byte("init"), 0600)
		_ = os.WriteFile(filepath.Join(dir, "seg000000.m4s"), []byte("one"), 0600)
	}
	_ = os.WriteFile(filepath.Join(stage, "seg000001.m4s"), []byte("two"), 0600)
	_ = os.WriteFile(filepath.Join(stage, "index.m3u8"), []byte(manifest+"#EXTINF:2,\nseg000001.m4s\n"), 0600)
	if _, err := publishSegments(stage, dest, map[string]bool{}); err != nil {
		t.Fatal(err)
	}
	old := readPlaylist(dest)
	_ = os.WriteFile(filepath.Join(stage, "seg000000.m4s"), []byte("changed"), 0600)
	if _, err := publishSegments(stage, dest, map[string]bool{}); err == nil {
		t.Fatal("incompatible timeline accepted")
	}
	if readPlaylist(dest) != old {
		t.Fatal("invalid generation published")
	}
}
func TestOfficialResolvedAssetCanGrantAnotherBrowser(t *testing.T) {
	a, m := testCache(t)
	a.profileID = strings.Repeat("a", 40)
	b := newAdapter()
	b.profileID = strings.Repeat("b", 40)
	b.coordinator = m
	pb := &model.Playback{EpisodeID: "7710505564828093465", VideoID: "official-video", Streams: []model.Stream{{Definition: "1080p", Codec: "h264", URL: "https://a.qznovelvod.com/media"}}}
	e := cacheEntry(t, m, "shared", packageRecord{Asset: canonicalMediaKey(pb.VideoID, pb.EpisodeID, "1080p", "h264"), Complete: true, Result: inspection{MediaURL: "/api/media/shared/index.m3u8"}}, 0)
	e.owner = a
	_ = os.WriteFile(filepath.Join(e.path, "index.m3u8"), []byte("#EXTM3U\n#EXTINF:2,\nseg000000.m4s\n#EXT-X-ENDLIST\n"), 0600)
	for _, name := range []string{"init.mp4", "seg000000.m4s"} {
		_ = os.WriteFile(filepath.Join(e.path, name), []byte("media"), 0600)
	}
	w := httptest.NewRecorder()
	b.serveSegment(w, httptest.NewRequest("GET", "/api/media/shared/index.m3u8", nil), "shared", "index.m3u8")
	if w.Code != 404 {
		t.Fatal("access before validation")
	}
	ctx := context.WithValue(context.Background(), mediaIdentityKey{}, mediaIdentity{"7710503618658454553", 1})
	url, err := b.prepareStream(ctx, pb)
	if err != nil || url != "/api/media/shared/index.m3u8" || m.metrics.SharedHits != 1 {
		t.Fatal(url, err)
	}
	w = httptest.NewRecorder()
	b.serveSegment(w, httptest.NewRequest("GET", url, nil), "shared", "index.m3u8")
	if w.Code != 200 {
		t.Fatal("validated grant denied", w.Code)
	}
}

func TestWarmPrefixReturnsBeforeContinuationCompletes(t *testing.T) {
	a, m := testCache(t)
	a.profileID = "test"
	e := cacheEntry(t, m, "warm", packageRecord{PrefixSeconds: 10}, time.Minute)
	e.owner = a
	a.mediaFiles = map[string]string{"warm": e.path}
	a.guestResults = map[string]*inspection{"7710503618658454553/1/best": {State: "media_ready", MediaURL: "/api/media/warm/index.m3u8"}}
	entered, release := make(chan struct{}), make(chan struct{})
	e.resume = func(context.Context) error { close(entered); <-release; return nil }
	defer close(release)
	result, err := a.inspectGuestContext(context.Background(), "7710503618658454553", 1)
	if err != nil || result == nil || !result.CacheHit {
		t.Fatal(result, err)
	}
	select {
	case <-entered:
	case <-time.After(time.Second):
		t.Fatal("continuation not scheduled")
	}
	m.Lock()
	if m.usageLocked() != e.size || m.reserved != 0 {
		t.Fatal("waiting continuation reserved output bytes", m.usageLocked())
	}
	m.Unlock()
}

func TestForegroundJoinsInFlightPrefixWithoutCancelling(t *testing.T) {
	a, m := testCache(t)
	a.profileID = "test"
	entered, release := make(chan struct{}), make(chan struct{})
	calls := 0
	a.prepare = func(ctx context.Context, _ string, _ int) (*inspection, error) {
		calls++
		close(entered)
		select {
		case <-release:
			return &inspection{State: "media_ready"}, nil
		case <-ctx.Done():
			return nil, ctx.Err()
		}
	}
	bg := context.WithValue(context.Background(), backgroundKey{}, true)
	bg = context.WithValue(bg, prefixKey{}, 10)
	background := make(chan error, 1)
	go func() { _, err := a.inspectGuestContext(bg, "7710503618658454553", 1); background <- err }()
	<-entered
	foreground := make(chan error, 1)
	go func() {
		_, err := a.inspectGuestContext(context.Background(), "7710503618658454553", 1)
		foreground <- err
	}()
	deadline := time.Now().Add(time.Second)
	promoted := false
	for time.Now().Before(deadline) {
		m.Lock()
		for _, job := range m.jobs {
			promoted = !job.bg
		}
		m.Unlock()
		if promoted {
			break
		}
		time.Sleep(time.Millisecond)
	}
	close(release)
	if err := <-background; err != nil {
		t.Fatal("background was cancelled", err)
	}
	if err := <-foreground; err != nil {
		t.Fatal(err)
	}
	if !promoted || calls != 1 {
		t.Fatal("same source started twice", promoted, calls)
	}
}

func testSweep(m *mediaCoordinator, need int64) bool {
	m.Lock()
	defer m.Unlock()
	return m.cleanLocked(need)
}
func testAdmission(m *mediaCoordinator, need int64, bg bool) bool {
	m.Lock()
	defer m.Unlock()
	return m.admitLocked(need, bg)
}
