package main

import (
	"context"
	"encoding/json"
	"github.com/beilunyang/openhongguo/sdk/model"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

func TestProfilesPersistAndSeparateWithoutRegisteringOnRefresh(t *testing.T) {
	root := newAdapter()
	root.profiles = &profileRegistry{entries: map[string]*browserProfile{}, dir: t.TempDir()}
	root.profilesOnce.Do(func() {})
	request := func(cookie *http.Cookie) *httptest.ResponseRecorder {
		r := httptest.NewRequest("GET", "http://127.0.0.1:17890/api/profile", nil)
		if cookie != nil {
			r.AddCookie(cookie)
		}
		w := httptest.NewRecorder()
		newHandler(root, 17890).ServeHTTP(w, r)
		return w
	}
	a, b := request(nil), request(nil)
	ca, cb := a.Result().Cookies()[0], b.Result().Cookies()[0]
	if ca.Value == cb.Value || !ca.HttpOnly || ca.SameSite != http.SameSiteStrictMode {
		t.Fatal("profile isolation or cookie flags")
	}
	again := request(ca)
	if again.Result().Cookies()[0].Value != ca.Value {
		t.Fatal("refresh rotated identity")
	}
	pa, pb := root.profiles.entries[ca.Value].Adapter, root.profiles.entries[cb.Value].Adapter
	if pa == pb || pa.devicePath() == pb.devicePath() {
		t.Fatal("shared SDK profile")
	}
	if _, err := os.Stat(pa.devicePath()); !os.IsNotExist(err) {
		t.Fatal("profile refresh should not register device")
	}
	token := pa.makeFeedCursor("upstream", "session", "scope")
	if _, ok := pb.readFeedCursor(token, "session", "scope"); ok {
		t.Fatal("cross browser cursor accepted")
	}
	if _, ok := pa.readFeedCursor(token, "other", "scope"); ok {
		t.Fatal("cross session cursor accepted")
	}
	if up, ok := pa.readFeedCursor(token, "session", "scope"); !ok || up != "upstream" {
		t.Fatal("own cursor lost")
	}
	path := filepath.Join(root.profiles.dir, ca.Value, "profile.json")
	info, err := os.Stat(path)
	if err != nil || info.Mode().Perm() != 0600 {
		t.Fatal("profile permissions")
	}
}
func TestSearchTagsAndAvailableQualities(t *testing.T) {
	for _, c := range []struct{ title, q, want string }{{"初见玫瑰！", " 初见玫瑰 ", "exact"}, {"初见玫瑰第二季", "初见玫瑰", "title"}, {"爱情上升期", "初见玫瑰", "related"}} {
		if got := titleMatch(c.title, c.q); got != c.want {
			t.Fatal(c, got)
		}
	}
	tags := seriesTags(&model.Series{Rows: []model.InfoRow{{Kind: model.InfoCategory, Text: "爱情、都市爱情"}, {Kind: model.InfoTwoActors, Text: "演员名字"}, {Kind: model.InfoTags, Text: "爱情 日久生情"}}})
	if len(tags) != 3 || !matchesCategory(tags, "romance") || matchesCategory(tags, "costume") {
		t.Fatal(tags)
	}
	pb := &model.Playback{Streams: []model.Stream{{Definition: "540p", URL: "https://a.qznovelvod.com/a"}, {Definition: "720p", URL: "https://a.qznovelvod.com/b"}, {Definition: "1080p", URL: "https://evil.test/c"}}}
	q, available, fallback := playbackChoices(pb, "1080p")
	if q != "720p" || len(available) != 2 || !fallback {
		t.Fatal(q, available, fallback)
	}
}
func TestPreparationDeduplicatesAndForegroundPreempts(t *testing.T) {
	a := newAdapter()
	a.profileID = "test"
	var calls atomic.Int32
	started := make(chan int, 4)
	release := make(chan struct{})
	a.prepare = func(ctx context.Context, _ string, n int) (*inspection, error) {
		calls.Add(1)
		started <- n
		select {
		case <-release:
			return &inspection{State: "media_ready"}, nil
		case <-ctx.Done():
			return nil, ctx.Err()
		}
	}
	bg := context.WithValue(context.Background(), backgroundKey{}, true)
	bgDone := make(chan error, 1)
	go func() { _, e := a.inspectGuestContext(bg, "7710503618658454553", 1); bgDone <- e }()
	<-started
	fgDone := make(chan error, 2)
	for i := 0; i < 2; i++ {
		go func() { _, e := a.inspectGuestContext(context.Background(), "7710503618658454553", 2); fgDone <- e }()
	}
	if n := <-started; n != 2 {
		t.Fatal(n)
	}
	if err := <-bgDone; err == nil {
		t.Fatal("background not preempted")
	}
	deadline := time.Now().Add(time.Second)
	for {
		m := a.mediaCoordinator()
		m.Lock()
		joined := false
		for _, j := range m.jobs {
			if j.waiters == 2 {
				joined = true
			}
		}
		m.Unlock()
		if joined {
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("same target not joined")
		}
		time.Sleep(time.Millisecond)
	}
	close(release)
	for i := 0; i < 2; i++ {
		if e := <-fgDone; e != nil {
			t.Fatal(e)
		}
	}
	if calls.Load() != 2 {
		t.Fatal("duplicate preparation", calls.Load())
	}
}
func TestCacheBudgetExpiryAndActiveLease(t *testing.T) {
	a := newAdapter()
	m := a.mediaCoordinator()
	dir := t.TempDir()
	a.mediaFiles = map[string]string{}
	a.guestResults = map[string]*inspection{}
	for _, token := range []string{"active", "old", "idle"} {
		p := filepath.Join(dir, token+".mp4")
		_ = os.WriteFile(p, []byte("cache"), 0600)
		a.mediaFiles[token] = p
		a.guestResults[token] = &inspection{MediaURL: "/api/media/" + token}
		m.files[token] = &cachedMedia{owner: a, token: token, path: p, size: 200 << 20, used: time.Now().Add(-time.Minute)}
	}
	m.files["active"].pin = time.Now().Add(time.Minute)
	m.files["idle"].used = time.Now().Add(-25 * time.Hour)
	m.policy = cachePolicy{Hard: 512 << 20, High: 480 << 20, Low: 400 << 20, Full: 512 << 20, Prefix: 512 << 20, Input: 512 << 20, Temp: 512 << 20, PrefixCount: 1000}
	m.Lock()
	ok := m.cleanLocked(preparationReservation)
	m.Unlock()
	if !ok || m.files["active"] == nil || m.files["idle"] != nil || len(m.files) != 1 {
		t.Fatal("budget/expiry/pin", ok, len(m.files))
	}
	if len(a.guestResults) != 1 {
		t.Fatal("stale result indexes retained")
	}
}
func TestOfficialHomeOrderIsPreserved(t *testing.T) {
	body := []byte(`<script>_ROUTER_DATA = {"loaderData":{"page":{"homeSectionsSuccess":true,"homeSections":[{"tab_name":"热播","video_list":[{"series_id":"7710503618658454553","series_title":"B","episode_cnt":2},{"series_id":"7710503618658454554","series_title":"A","episode_cnt":3}]}]}}};</script>`)
	sections, e := parseOfficialHome(body)
	if e != nil || len(sections) != 1 || sections[0].Items[0].Title != "B" {
		t.Fatal(sections, e)
	}
	encoded, _ := json.Marshal(sections)
	if strings.Contains(string(encoded), "loaderData") {
		t.Fatal("raw router data leaked")
	}
}

func TestOfficialSeasonEvidenceDoesNotAcceptTitleFallback(t *testing.T) {
	rows := map[string]model.Season{}
	captureSeasonEvidence([]byte(`{"code":0,"data":[{"show_type":401,"video_data":[{"series_id":"7710503618658454553","title":"similar name"}]},{"show_type":547,"video_data":[{"series_id":"7710503618658454554","title":"Season 2","episode_cnt":0,"season_index":2}]}]}`), rows)
	if len(rows) != 1 || rows["7710503618658454554"].EpisodeCount != 0 || rows["7710503618658454554"].Index != 2 {
		t.Fatal(rows)
	}
}
func TestOneCancelledWaiterDoesNotCancelJoinedPreparation(t *testing.T) {
	a := newAdapter()
	a.profileID = "test"
	start := make(chan struct{})
	release := make(chan struct{})
	var calls atomic.Int32
	a.prepare = func(ctx context.Context, _ string, _ int) (*inspection, error) {
		calls.Add(1)
		close(start)
		select {
		case <-release:
			return &inspection{State: "media_ready"}, nil
		case <-ctx.Done():
			return nil, ctx.Err()
		}
	}
	ctx, cancel := context.WithCancel(context.Background())
	first := make(chan error, 1)
	second := make(chan error, 1)
	go func() { _, e := a.inspectGuestContext(ctx, "7710503618658454553", 1); first <- e }()
	<-start
	go func() { _, e := a.inspectGuestContext(context.Background(), "7710503618658454553", 1); second <- e }()
	deadline := time.Now().Add(time.Second)
	for {
		m := a.mediaCoordinator()
		m.Lock()
		joined := false
		for _, j := range m.jobs {
			joined = j.waiters == 2
		}
		m.Unlock()
		if joined {
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("join timed out")
		}
		time.Sleep(time.Millisecond)
	}
	cancel()
	if e := <-first; e != context.Canceled {
		t.Fatal(e)
	}
	close(release)
	if e := <-second; e != nil {
		t.Fatal(e)
	}
	if calls.Load() != 1 {
		t.Fatal(calls.Load())
	}
}

func TestDramaTypesAreBasedOnOfficialFields(t *testing.T) {
	if dramaType(model.ContentShortSeries) != "live" || dramaType(model.ContentMotionComic) != "comic" || dramaType(model.ContentUnrealShortPlay) != "unknown" {
		t.Fatal("unverified type inferred")
	}
	if !matchesCategory([]string{"玄幻仙侠"}, "fantasy") || !matchesCategory([]string{"都市爱情"}, "urban") {
		t.Fatal("expanded genres not mapped")
	}
}
