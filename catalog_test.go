package main

import (
	"context"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/beilunyang/openhongguo/sdk/model"
)

func TestSeriesDetailPreservesUnavailableEpisodes(t *testing.T) {
	d, err := toDetail(model.SeriesDetail{Series: &model.Series{SeriesSummary: model.SeriesSummary{ID: "7710503618658454553", Title: "Test", CoverURL: "https://images.test/a.jpg", EpisodeCount: 2}, Status: model.SeriesEnd}, Episodes: []model.Episode{{ID: "7710505564828093465", Number: 1, Playable: true}, {ID: "7710505564828093466", Number: 2, Playable: false}}})
	if err != nil {
		t.Fatal(err)
	}
	if d.Episodes[0].State != "listed" || d.Episodes[1].State != "unavailable" || d.Status != "finished" {
		t.Fatalf("access flags changed: %+v", d)
	}
	if _, err := toDetail(model.SeriesDetail{}); err == nil {
		t.Fatal("missing details accepted")
	}
}
func TestCatalogRequestValidationAndCache(t *testing.T) {
	a := newAdapter()
	a.profileID = "test"
	h := newHandler(a, 17890)
	for _, c := range []struct {
		method, path string
		status       int
	}{{"GET", "/api/catalog?category=unknown", 400}, {"GET", "/api/series?id=invalid", 400}, {"POST", "/api/catalog", 405}, {"POST", "/api/series?id=7710503618658454553", 405}} {
		r := httptest.NewRequest(c.method, "http://127.0.0.1:17890"+c.path, nil)
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)
		if w.Code != c.status {
			t.Fatalf("%s: %d", c.path, w.Code)
		}
	}
	a.cacheCatalog("series:7710503618658454553", map[string]string{"title": "cached real response"})
	r := httptest.NewRequest("GET", "http://127.0.0.1:17890/api/series?id=7710503618658454553", nil)
	w := httptest.NewRecorder()
	h.ServeHTTP(w, r)
	if w.Code != 200 || w.Body.String() != `{"title":"cached real response"}` {
		t.Fatal(w.Code, w.Body.String())
	}
	a.catalogCache["expired"] = catalogCacheEntry{Data: []byte("old"), Until: time.Now().Add(-time.Second)}
	if _, ok := a.cachedCatalog("expired"); ok {
		t.Fatal("expired metadata returned")
	}
	for i := 0; i < 100; i++ {
		a.cacheCatalog(time.Unix(int64(i), 0).String(), i)
	}
	if len(a.catalogCache) > 40 {
		t.Fatal("metadata cache unbounded")
	}
}
func TestCancelledPlaybackDoesNotStartQueuedWork(t *testing.T) {
	a := newAdapter()
	a.profileID = "test"
	a.playOnce.Do(func() { a.playSlot = make(chan struct{}, 1) })
	a.playSlot <- struct{}{}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err := a.inspectGuestContext(ctx, "7710503618658454553", 6); err != context.Canceled {
		t.Fatalf("cancelled request returned %v", err)
	}
}
func TestLocalAppAndVerificationRoutes(t *testing.T) {
	h := newHandler(newAdapter(), 17890)
	for _, path := range []string{"/", "/verify/", "/style.css", "/app.js"} {
		r := httptest.NewRequest("GET", "http://127.0.0.1:17890"+path, nil)
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)
		if w.Code != 200 {
			t.Fatalf("%s -> %d", path, w.Code)
		}
	}
}

func TestOfficialHEICCoverUsesMatchingWebRendition(t *testing.T) {
	got := safeCover("https://p3-reading-sign.fqnovelpic.com/novel-pic/18e67144b8587c33180c80f3cdfa19e8~tplv-aifit:400:0.heic?x-signature=private")
	want := "https://p3-novel.byteimg.com/novel-pic/18e67144b8587c33180c80f3cdfa19e8~tplv-shrink:640:0.image"
	if got != want {
		t.Fatal(got)
	}
	if safeCover("javascript:alert(1)") != "" {
		t.Fatal("unsafe cover accepted")
	}
}
