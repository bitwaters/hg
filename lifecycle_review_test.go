package main

import (
	"context"
	"errors"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestRestoreUsesDemandAndClassTTL(t *testing.T) {
	a, m := testCache(t)
	for i, age := range []time.Duration{0, 25 * time.Hour} {
		token := strings.Repeat(string(rune('a'+i)), 40)
		dir := filepath.Join(m.dir, token)
		os.MkdirAll(dir, 0700)
		r := packageRecord{Owner: strings.Repeat("f", 40), Complete: true, Used: time.Now().Add(-96 * time.Hour), Demand: time.Now().Add(-age), Result: inspection{SeriesID: "7710503618658454553", CurrentEpisode: 1, MediaURL: "/api/media/" + token + "/index.m3u8"}}
		writePackage(dir, r)
		os.WriteFile(filepath.Join(dir, "index.m3u8"), []byte("#EXTM3U\n#EXTINF:2,\nseg000000.m4s\n#EXT-X-ENDLIST\n"), 0600)
		for _, name := range []string{"init.mp4", "seg000000.m4s"} {
			os.WriteFile(filepath.Join(dir, name), []byte("media"), 0600)
		}
	}
	a.restorePackages()
	if len(m.files) != 1 || m.files[strings.Repeat("a", 40)] == nil {
		t.Fatal("restore did not apply last-demand TTL", len(m.files))
	}
}
func TestWatchLeasePreventsOtherForegroundPreemption(t *testing.T) {
	a, m := testCache(t)
	a.profileID = "test"
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	entry := cacheEntry(t, m, "watch", packageRecord{}, 0)
	entry.owner = a
	entry.active = true
	entry.background = true
	entry.cancel = cancel
	request := "/api/media-lease?media=watch&purpose=watch&lease=" + strings.Repeat("c", 40)
	w := httptest.NewRecorder()
	a.serveLease(w, httptest.NewRequest("POST", request, nil))
	if w.Code != 200 || entry.background || !entry.watched(time.Now()) {
		t.Fatal("watch not promoted")
	}
	a.prepare = func(context.Context, string, int) (*inspection, error) { return &inspection{State: "media_ready"}, nil }
	if _, err := a.inspectGuestContext(context.Background(), "7710503618658454553", 2); err != nil {
		t.Fatal(err)
	}
	if ctx.Err() != nil {
		t.Fatal("actual viewer cancelled by another start")
	}
}
func TestWarmRetryBackoffAndCancellation(t *testing.T) {
	s := &warmSession{done: map[string]bool{}}
	now := time.Now()
	s.finish("a", false, false, now)
	if s.done["a"] || s.retryable("a", now) || !s.retryable("a", now.Add(time.Minute)) {
		t.Fatal("retry not backed off")
	}
	s.finish("a", false, true, now)
	if s.retries["a"].Attempts != 1 {
		t.Fatal("preemption consumed failure allowance")
	}
	s.finish("a", false, false, now)
	s.finish("a", false, false, now)
	if s.retryable("a", now.Add(time.Hour)) {
		t.Fatal("retry bound ignored")
	}
	s.finish("a", true, false, now)
	if !s.done["a"] {
		t.Fatal("successful item not completed")
	}
}
func TestContinuationRefreshesAndRejectsChangedAsset(t *testing.T) {
	a := newAdapter()
	called := 0
	a.prepare = func(ctx context.Context, id string, n int) (*inspection, error) {
		called++
		if ctx.Value(expectedAssetKey{}) != "asset" || requestedQuality(ctx) != "1080p" {
			t.Fatal("identity guard lost")
		}
		return &inspection{State: "media_ready", MediaURL: "/api/media/current/index.m3u8"}, nil
	}
	identity := mediaIdentity{"7710503618658454553", 1}
	if err := a.resumeOfficial(context.Background(), identity, "asset", "/api/media/current/index.m3u8", "1080p"); err != nil || called != 1 {
		t.Fatal("fresh resolution skipped", err)
	}
	if err := a.resumeOfficial(context.Background(), identity, "asset", "/api/media/old/index.m3u8", "1080p"); err == nil {
		t.Fatal("changed timeline accepted")
	}
	a.prepare = func(context.Context, string, int) (*inspection, error) {
		return nil, errors.New("official access denied")
	}
	if err := a.resumeOfficial(context.Background(), identity, "asset", "url", "1080p"); err == nil {
		t.Fatal("official failure hidden")
	}
}

func TestActualQualityAliasPromotesSameWarmAsset(t *testing.T) {
	a, m := testCache(t)
	a.profileID = "test"
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	e := cacheEntry(t, m, "same", packageRecord{}, 0)
	e.owner = a
	e.active = true
	e.background = true
	e.cancel = cancel
	e.requestKey = "test/https://hongguoduanju.com/player/7710503618658454553/1/1080p"
	a.mediaFiles = map[string]string{"same": e.path}
	a.guestResults = map[string]*inspection{"7710503618658454553/1/best": {State: "media_ready", MediaURL: "/api/media/same/index.m3u8"}}
	a.prepare = func(context.Context, string, int) (*inspection, error) {
		t.Fatal("cached alias re-resolved")
		return nil, nil
	}
	if _, err := a.inspectGuestContext(context.Background(), "7710503618658454553", 1); err != nil {
		t.Fatal(err)
	}
	if ctx.Err() != nil || e.background || !e.wantFull {
		t.Fatal("same media cancelled due to requested/actual quality alias")
	}
}
