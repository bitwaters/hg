package main

import (
	"context"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/beilunyang/openhongguo/sdk/model"
)

func TestPublishSegmentsSkipsUnchangedManifest(t *testing.T) {
	stage, dest := t.TempDir(), t.TempDir()
	playlist := "#EXTM3U\n#EXT-X-TARGETDURATION:2\n#EXTINF:2.000000,\nseg000000.m4s\n"
	_ = os.WriteFile(filepath.Join(stage, "init.mp4"), []byte("init"), 0600)
	_ = os.WriteFile(filepath.Join(stage, "seg000000.m4s"), []byte("seg0"), 0600)
	_ = os.WriteFile(filepath.Join(stage, "index.m3u8"), []byte(playlist), 0600)

	verified := map[string]bool{}
	if _, err := publishSegments(stage, dest, verified); err != nil {
		t.Fatal(err)
	}
	past := time.Now().Add(-10 * time.Second).Truncate(time.Second)
	destManifest := filepath.Join(dest, "index.m3u8")
	if err := os.Chtimes(destManifest, past, past); err != nil {
		t.Fatal(err)
	}
	if _, err := publishSegments(stage, dest, verified); err != nil {
		t.Fatal(err)
	}
	stat, err := os.Stat(destManifest)
	if err != nil {
		t.Fatal(err)
	}
	if !stat.ModTime().Equal(past) {
		t.Fatalf("unchanged playlist rewrote manifest on disk: got %v, want %v", stat.ModTime(), past)
	}
	// Adding a new segment must publish and update ModTime.
	_ = os.WriteFile(filepath.Join(stage, "seg000001.m4s"), []byte("seg1"), 0600)
	_ = os.WriteFile(filepath.Join(stage, "index.m3u8"), []byte(playlist+"#EXTINF:2.000000,\nseg000001.m4s\n"), 0600)
	if _, err := publishSegments(stage, dest, verified); err != nil {
		t.Fatal(err)
	}
	stat2, _ := os.Stat(destManifest)
	if stat2.ModTime().Equal(past) {
		t.Fatal("updated playlist did not publish new manifest")
	}
}

type countingBatchReader struct {
	requested [][]string
	details   []model.SeriesDetail
}

func (c *countingBatchReader) GetSeriesBatch(_ context.Context, ids []string) ([]model.SeriesDetail, error) {
	cp := append([]string(nil), ids...)
	c.requested = append(c.requested, cp)
	return c.details, nil
}

func TestHydrateDramasReusesPublicMetadata(t *testing.T) {
	a := newAdapter()
	cachedID := "9910503618658454551"
	freshID := "9910503618658454552"
	rememberMetadata(drama{ID: cachedID, ContentType: "comic", Tags: []string{"玄幻"}, SeasonIndex: 2})

	reader := &countingBatchReader{
		details: []model.SeriesDetail{{
			Series: &model.Series{
				SeriesSummary: model.SeriesSummary{ID: freshID, Title: "新剧", EpisodeCount: 20},
				ContentType:   model.ContentShortSeries,
			},
		}},
	}
	got, err := a.hydrateDramas(context.Background(), reader, []drama{
		{ID: cachedID, Title: "已缓存漫剧", Cover: "https://example.com/a.jpg", EpisodeCount: 50},
		{ID: freshID, Title: "新剧原名", EpisodeCount: 10},
	})
	if err != nil {
		t.Fatal(err)
	}
	if len(reader.requested) != 1 || len(reader.requested[0]) != 1 || reader.requested[0][0] != freshID {
		t.Fatalf("expected only missing ID requested, got %+v", reader.requested)
	}
	if len(got) != 2 || got[0].ID != cachedID || got[0].ContentType != "comic" || got[0].Title != "已缓存漫剧" || got[0].EpisodeCount != 50 {
		t.Fatalf("cached metadata merge mismatch: %+v", got)
	}
	if got[1].ID != freshID || got[1].ContentType != "live" || got[1].EpisodeCount != 20 {
		t.Fatalf("fresh metadata merge mismatch: %+v", got)
	}
}

func TestSharedOfficialHomeCachesAcrossAdapters(t *testing.T) {
	sharedOfficialHome.Lock()
	origData, origUntil := sharedOfficialHome.data, sharedOfficialHome.until
	sharedOfficialHome.data = []byte(`{"sections":[{"title":"热播","items":[]}],"source":"shared"}`)
	sharedOfficialHome.until = time.Now().Add(time.Minute)
	sharedOfficialHome.Unlock()
	defer func() {
		sharedOfficialHome.Lock()
		sharedOfficialHome.data, sharedOfficialHome.until = origData, origUntil
		sharedOfficialHome.Unlock()
	}()

	a, b := newAdapter(), newAdapter()
	for _, ad := range []*adapter{a, b} {
		w := httptest.NewRecorder()
		ad.serveOfficialHome(w, httptest.NewRequest("GET", "http://127.0.0.1:17890/api/official-home", nil))
		if w.Code != 200 || !strings.Contains(w.Body.String(), `"shared"`) {
			t.Fatalf("expected shared official home cache hit, got %d %s", w.Code, w.Body.String())
		}
	}
}

func TestStopMediaWorkCancelsBackgroundLoops(t *testing.T) {
	a := newAdapter()
	m := a.mediaCoordinator()
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	a.startCacheMaintenance(ctx)
	a.stopMediaWork()
	select {
	case <-m.bgCtx.Done():
	case <-time.After(time.Second):
		t.Fatal("bgCtx was not cancelled by stopMediaWork")
	}
}

func TestSourceStoreConcurrentCleanInvariant(t *testing.T) {
	a := newAdapter()
	m := a.mediaCoordinator()
	m.dir = t.TempDir()
	path := filepath.Join(m.dir, "_inputs", strings.Repeat("a", 40))
	_ = os.MkdirAll(path, 0700)
	_ = os.WriteFile(filepath.Join(path, "000000.chunk"), []byte("data"), 0600)
	e := &sourceEntry{gate: make(chan struct{}, 1), path: path, size: 4, used: time.Now().Add(-time.Hour)}
	m.inputs = map[string]*sourceEntry{strings.Repeat("a", 40): e}

	var wg sync.WaitGroup
	for i := 0; i < 4; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for j := 0; j < 20; j++ {
				m.Lock()
				m.cleanInputsLocked()
				m.Unlock()
			}
		}()
	}
	wg.Wait()
	if _, err := os.Stat(path); !os.IsNotExist(err) {
		t.Fatal("expired unreferenced input was not cleaned")
	}
}

func TestIdleDeadlineWriterExtendsDeadline(t *testing.T) {
	rec := httptest.NewRecorder()
	iw := newIdleDeadlineWriter(rec, 30*time.Second)
	if iw.Unwrap() != rec {
		t.Fatal("Unwrap did not return inner ResponseWriter")
	}
	n, err := iw.Write([]byte("hello"))
	if err != nil || n != 5 || rec.Body.String() != "hello" {
		t.Fatalf("unexpected write result: %d %v %q", n, err, rec.Body.String())
	}
}

func TestVerifyRouteServesBuiltVerifyPage(t *testing.T) {
	h := newHandler(newAdapter(), 17890)
	r := httptest.NewRequest(http.MethodGet, "http://127.0.0.1:17890/verify/", nil)
	w := httptest.NewRecorder()
	h.ServeHTTP(w, r)
	if w.Code != 200 || !strings.Contains(w.Body.String(), "cancel-button") {
		t.Fatalf("expected built verify page with cancel button, got %d", w.Code)
	}
}
