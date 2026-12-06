package main

import (
	"context"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestStartupNeedsRunway(t *testing.T) {
	if startupReady(2, 1, 103, false) || startupReady(12, 15, 103, false) {
		t.Fatal("unsafe startup")
	}
	if !startupReady(12, 5, 103, false) || !startupReady(20, 17, 103, false) || !startupReady(3, 5, 3, true) {
		t.Fatal("ready content withheld")
	}
}
func TestForegroundProductionBlocksBackground(t *testing.T) {
	_, m := testCache(t)
	e := cacheEntry(t, m, "playing", packageRecord{}, 0)
	e.active = true
	e.background = false
	if m.backgroundAllowedLocked() {
		t.Fatal("foreground competes with speculation")
	}
	e.active = false
	if !m.backgroundAllowedLocked() {
		t.Fatal("background did not resume")
	}
}
func TestDeliveryNamespacesAndDuration(t *testing.T) {
	ctx := context.WithValue(context.Background(), deliveryKey{}, true)
	if playbackCacheQuality(ctx) == requestedQuality(ctx) {
		t.Fatal("fallback reuses broken HLS")
	}
	if completeMP4Duration("Duration: 00:00:30.00", 100) || !completeMP4Duration("Duration: 00:01:40.00", 100) {
		t.Fatal("truncated MP4 accepted")
	}
}
func TestCompletedManifestIsVOD(t *testing.T) {
	a, m := testCache(t)
	e := cacheEntry(t, m, "vod", packageRecord{Complete: true}, time.Minute)
	e.owner = a
	os.WriteFile(filepath.Join(e.path, "index.m3u8"), []byte("#EXTM3U\n#EXT-X-PLAYLIST-TYPE:EVENT\n#EXT-X-ENDLIST\n"), 0600)
	w := httptest.NewRecorder()
	a.serveSegment(w, httptest.NewRequest("GET", "/api/media/vod/index.m3u8", nil), "vod", "index.m3u8")
	if w.Code != 200 || !strings.Contains(w.Body.String(), "TYPE:VOD") {
		t.Fatal(w.Code, w.Body.String())
	}
}

func TestInterruptedManifestCannotWaitForever(t *testing.T) {
	a, m := testCache(t)
	e := cacheEntry(t, m, "interrupted", packageRecord{PrefixSeconds: 12}, 0)
	e.owner = a
	os.WriteFile(filepath.Join(e.path, "index.m3u8"), []byte("#EXTM3U\n#EXT-X-PLAYLIST-TYPE:EVENT\n"), 0600)
	w := httptest.NewRecorder()
	a.serveSegment(w, httptest.NewRequest("GET", "/api/media/interrupted/index.m3u8", nil), "interrupted", "index.m3u8")
	if w.Code != 503 {
		t.Fatal("dead producer advertised healthy manifest", w.Code)
	}
	e.background = true
	w = httptest.NewRecorder()
	a.serveSegment(w, httptest.NewRequest("GET", "/api/media/interrupted/index.m3u8", nil), "interrupted", "index.m3u8")
	if w.Code != 200 {
		t.Fatal("intentional warm prefix rejected", w.Code)
	}
}
