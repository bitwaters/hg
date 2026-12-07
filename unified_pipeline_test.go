package main

import (
	"bytes"
	"context"
	"encoding/json"
	"github.com/beilunyang/openhongguo/sdk/model"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

func updatePlayback(t *testing.T, a *adapter, in playbackSessionUpdate) map[string]any {
	t.Helper()
	b, _ := json.Marshal(in)
	w := httptest.NewRecorder()
	a.servePlaybackSession(w, httptest.NewRequest("POST", "/api/playback/session", bytes.NewReader(b)))
	if w.Code != 200 {
		t.Fatalf("session %d: %s", w.Code, w.Body.String())
	}
	var out map[string]any
	_ = json.Unmarshal(w.Body.Bytes(), &out)
	return out
}
func TestUnifiedSessionVersionAndSharedDemand(t *testing.T) {
	a, b := newAdapter(), newAdapter()
	a.profileID = strings.Repeat("a", 40)
	b.profileID = strings.Repeat("b", 40)
	m := a.mediaCoordinator()
	b.coordinator = m
	var cancelled atomic.Int32
	e := &cachedMedia{owner: a, token: "current", path: t.TempDir(), record: &packageRecord{Asset: "official/1080p/h264/hls-v3", Result: inspection{SeriesID: "7710503618658454553", CurrentEpisode: 1, Quality: "1080p"}}, active: true, managed: true, cancel: func() { cancelled.Add(1) }, grants: map[*adapter]bool{b: true}}
	m.files[e.token] = e
	session := strings.Repeat("c", 40)
	in := playbackSessionUpdate{Session: session, Series: e.record.Result.SeriesID, Quality: "best", Episode: 1, Sequence: 1, Media: "/api/media/current/index.m3u8"}
	updatePlayback(t, a, in)
	updatePlayback(t, b, in)
	in.Sequence = 3
	in.Episode = 2
	in.Media = ""
	updatePlayback(t, a, in)
	if cancelled.Load() != 0 {
		t.Fatal("switch cancelled another browser's producer")
	}
	in.Sequence = 2
	in.Episode = 1
	if updatePlayback(t, a, in)["stale"] != true {
		t.Fatal("late update was accepted")
	}
	in.Sequence = 4
	in.Release = true
	updatePlayback(t, b, in)
	if cancelled.Load() == 0 {
		t.Fatal("unowned old producer continued")
	}
	if !e.abandoned {
		t.Fatal("interrupted output was not marked retainable")
	}
	in.Sequence = 3
	in.Release = false
	if updatePlayback(t, b, in)["stale"] != true {
		t.Fatal("late heartbeat resurrected released demand")
	}
}
func TestSetupQueueReservesForegroundCapacity(t *testing.T) {
	q := newResourceQueue(2, 1)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	bg, err := q.acquire(ctx, func() int { return 2 })
	if err != nil {
		t.Fatal(err)
	}
	defer bg()
	blocked := make(chan struct{})
	go func() {
		r, e := q.acquire(ctx, func() int { return 1 })
		if e == nil {
			close(blocked)
			r()
		}
	}()
	fg, err := q.acquire(ctx, func() int { return 0 })
	if err != nil {
		t.Fatal(err)
	}
	fg()
	select {
	case <-blocked:
		t.Fatal("two background tasks occupied setup capacity")
	case <-time.After(20 * time.Millisecond):
	}
	bg()
	select {
	case <-blocked:
	case <-time.After(time.Second):
		t.Fatal("background queue did not resume")
	}
}
func TestReadablePreviewPrecedesServerSafeResult(t *testing.T) {
	a := newAdapter()
	m := a.mediaCoordinator()
	e := &cachedMedia{record: &packageRecord{Result: inspection{MediaURL: "/api/media/a/index.m3u8", State: "media_ready"}}, readable: make(chan struct{}), ready: make(chan struct{}), done: make(chan struct{}), active: true}
	preview := make(chan preparationProgress, 1)
	ctx := context.WithValue(context.Background(), progressContextKey{}, progressCallback(func(p preparationProgress) { preview <- p }))
	done := make(chan error, 1)
	go func() { _, err := a.waitStream(ctx, e); done <- err }()
	m.Lock()
	e.produced = 2
	signalReadable(e)
	m.Unlock()
	select {
	case p := <-preview:
		if p.Media == nil || p.Media.StartupSafe == nil || *p.Media.StartupSafe {
			t.Fatal("preview was not explicitly unsafe")
		}
	case <-time.After(time.Second):
		t.Fatal("missing readable event")
	}
	select {
	case <-done:
		t.Fatal("readable incorrectly meant startup-safe")
	default:
	}
	close(e.ready)
	if err := <-done; err != nil {
		t.Fatal(err)
	}
}
func TestNonRangeSourceDownloadsOnce(t *testing.T) {
	data := bytes.Repeat([]byte("0123456789"), 100000)
	var calls atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		w.Header().Set("Content-Length", "1000000")
		_, _ = w.Write(data)
	}))
	defer server.Close()
	input := &rangeInput{ctx: context.Background(), client: server.Client(), source: server.URL, dir: t.TempDir(), size: int64(len(data)), network: make(chan struct{}, 4)}
	for _, i := range []int64{0, 1, 0} {
		b, err := input.block(i)
		if err != nil || !bytes.Equal(b, data[i*inputBlockSize:min(int64(len(data)), (i+1)*inputBlockSize)]) {
			t.Fatal("invalid shared source bytes", err)
		}
	}
	if calls.Load() != 1 {
		t.Fatal("whole source downloaded repeatedly", calls.Load())
	}
}
func TestHighestQualityIsNotSilentlySizeFiltered(t *testing.T) {
	pb := &model.Playback{DurationSeconds: 601, Streams: []model.Stream{{Definition: "1080p", Width: 1080, Height: 1920, Size: maxMediaBytes + 1, URL: "https://a.qznovelvod.com/a"}, {Definition: "720p", Width: 720, Height: 1280, Size: 1, URL: "https://a.qznovelvod.com/b"}}}
	stream, err := selectPlayback(pb, "best")
	if err != nil || qualityName(stream) != "1080p" {
		t.Fatal("highest quality silently changed")
	}
	if validateMediaPolicy(pb, stream) == nil {
		t.Fatal("over-limit video was accepted")
	}
	pb.DurationSeconds = 100
	if validateMediaPolicy(pb, stream) == nil {
		t.Fatal("oversized source was accepted")
	}
}
func TestDirtyFlushAndInputProtection(t *testing.T) {
	a := newAdapter()
	m := a.mediaCoordinator()
	dir := t.TempDir()
	e := &cachedMedia{path: dir, token: "dirty", record: &packageRecord{Owner: "owner"}}
	m.files[e.token] = e
	inputPath := filepath.Join(t.TempDir(), "input")
	_ = os.MkdirAll(inputPath, 0700)
	_ = os.WriteFile(filepath.Join(inputPath, "block"), []byte("cached"), 0600)
	source := &sourceEntry{path: inputPath, refs: 1, size: 6, used: time.Now().Add(-time.Hour), gate: make(chan struct{}, 1)}
	m.inputs = map[string]*sourceEntry{"input": source}
	m.Lock()
	m.persistEntryLocked(e)
	m.Unlock()
	if _, err := os.Stat(filepath.Join(dir, "record.json")); !os.IsNotExist(err) {
		t.Fatal("heartbeat wrote to disk")
	}
	m.Lock()
	m.flushDirtyLocked()
	m.cleanInputsLocked()
	m.Unlock()
	f, err := os.Open(filepath.Join(dir, "record.json"))
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	if b, _ := io.ReadAll(f); !bytes.Contains(b, []byte("owner")) {
		t.Fatal("dirty record was not flushed")
	}
	if _, err = os.Stat(inputPath); err != nil {
		t.Fatal("referenced source input was evicted")
	}
	m.Lock()
	source.refs = 0
	m.cleanInputsLocked()
	m.Unlock()
	if _, err = os.Stat(inputPath); !os.IsNotExist(err) {
		t.Fatal("expired input was retained")
	}
}

func TestStoppedPrefixIsReadableButNotStartupSafe(t *testing.T) {
	a := newAdapter()
	m := a.mediaCoordinator()
	ready := make(chan struct{})
	close(ready)
	e := &cachedMedia{token: "prefix", record: &packageRecord{PrefixSeconds: 12, Result: inspection{MediaURL: "/api/media/prefix/index.m3u8", State: "media_ready"}}, ready: ready}
	m.files[e.token] = e
	if r := a.playbackStatus(&e.record.Result); r.StartupSafe == nil || *r.StartupSafe {
		t.Fatal("stopped prefix advertised as safe full playback")
	}
	e.active = true
	e.ready = make(chan struct{})
	if *a.playbackStatus(&e.record.Result).StartupSafe {
		t.Fatal("resumed prefix skipped new runway")
	}
	close(e.ready)
	if !*a.playbackStatus(&e.record.Result).StartupSafe {
		t.Fatal("ready resumed output was blocked")
	}
}

func TestGlobalPressureReclaimsIdleSourceBeforePlayableOutput(t *testing.T) {
	_, m := testCache(t)
	m.policy = cachePolicy{Hard: 100, High: 90, Low: 80, Full: 100, Input: 30, Prefix: 10, Temp: 100, PrefixCount: 1000}
	output := cacheEntry(t, m, "playable", packageRecord{Complete: true}, 0)
	output.size = 70
	path := filepath.Join(t.TempDir(), "source")
	_ = os.MkdirAll(path, 0700)
	_ = os.WriteFile(filepath.Join(path, "block"), []byte("source"), 0600)
	m.inputs = map[string]*sourceEntry{"idle": {path: path, gate: make(chan struct{}, 1), size: 20, used: time.Now()}}
	m.Lock()
	ok := m.cleanLocked(0)
	remaining := m.usageLocked()
	m.Unlock()
	if !ok || m.files["playable"] == nil || remaining != 70 {
		t.Fatal("idle source displaced playable output", ok, remaining)
	}
	if _, err := os.Stat(path); !os.IsNotExist(err) {
		t.Fatal("idle source was not reclaimed under global pressure")
	}
}
