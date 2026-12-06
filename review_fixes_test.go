package main

import (
	"context"
	"github.com/beilunyang/openhongguo/sdk/model"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

func TestIndependentPlayerLeases(t *testing.T) {
	a := newAdapter()
	m := a.mediaCoordinator()
	m.files["clip"] = &cachedMedia{owner: a, token: "clip", size: 100, used: time.Now()}
	a.mediaFiles = map[string]string{"clip": "test"}
	request := func(id string, release bool) {
		url := "/api/media-lease?media=clip&lease=" + id
		if release {
			url += "&release=1"
		}
		w := httptest.NewRecorder()
		a.serveLease(w, httptest.NewRequest("POST", url, nil))
		if w.Code != 200 {
			t.Fatal(w.Code, w.Body.String())
		}
	}
	first, second := strings.Repeat("a", 40), strings.Repeat("b", 40)
	request(first, false)
	request(second, false)
	request(first, true)
	m.Lock()
	ok := m.cleanLocked(mediaBudget)
	m.Unlock()
	if ok || m.files["clip"] == nil {
		t.Fatal("closing one viewer removed another viewer's protection")
	}
	request(second, true)
	m.Lock()
	ok = m.cleanLocked(mediaBudget)
	m.Unlock()
	if !ok || m.files["clip"] != nil {
		t.Fatal("last viewer release did not allow eviction")
	}
}
func TestCacheHitNeedsNoPreparationReservation(t *testing.T) {
	a := newAdapter()
	a.profileID = "test"
	m := a.mediaCoordinator()
	a.mediaFiles = map[string]string{"clip": "existing"}
	a.guestResults = map[string]*inspection{"7710503618658454553/6/best": {State: "media_ready", MediaURL: "/api/media/clip"}}
	m.files["clip"] = &cachedMedia{owner: a, token: "clip", path: "existing", size: 400 << 20, pin: time.Now().Add(time.Minute), used: time.Now()}
	a.prepare = func(context.Context, string, int) (*inspection, error) {
		t.Error("cache hit started preparation")
		return nil, nil
	}
	r, e := a.inspectGuestContext(context.Background(), "7710503618658454553", 6)
	if e != nil || r == nil || r.State != "media_ready" || m.reserved != 0 || m.files["clip"] == nil {
		t.Fatal(r, e)
	}
}
func TestSeasonRowsSurviveMissingOrFailedDetails(t *testing.T) {
	a := newAdapter()
	base := &model.Series{SeriesSummary: model.SeriesSummary{ID: "7710503618658454553"}}
	rows := []model.Season{{SeriesID: base.ID, Title: "First", Index: 1, EpisodeCount: 10}, {SeriesID: "7710503618658454554", Title: "Next", Index: 2}}
	evidence := map[string]model.Season{rows[0].SeriesID: rows[0], rows[1].SeriesID: rows[1]}
	for _, details := range [][]model.SeriesDetail{nil, {{Series: base}}} {
		got := a.mergeSeasons(base, rows, evidence, details)
		if len(got) != 2 || got[1].Title != "Next" || got[1].Status != "coming_soon" || !got[1].Confirmed {
			t.Fatal(got)
		}
	}
}
