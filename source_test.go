package main

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestCanonicalPageRejectsUntrustedTargets(t *testing.T) {
	for _, s := range []string{"http://hongguoduanju.com/player/7710503618658454553", "https://hongguoduanju.com.evil.test/player/7710503618658454553", "https://user@hongguoduanju.com/player/7710503618658454553", "https://hongguoduanju.com:443/player/7710503618658454553", "https://hongguoduanju.com/api/test", "https://hongguoduanju.com/player/7710503618658454553%2Ftest", "https://127.0.0.1/player/7710503618658454553", "123"} {
		if _, err := canonicalPage(s); err == nil {
			t.Errorf("accepted untrusted input: %s", s)
		}
	}
	for _, s := range []string{"7710503618658454553", officialOrigin + "/player/7710503618658454553?tracking=x#test", officialOrigin + "/player/7710503618658454553/v1_test-abc"} {
		got, err := canonicalPage(s)
		if err != nil || !strings.HasPrefix(got, officialOrigin+"/player/") || strings.ContainsAny(got, "?#") {
			t.Errorf("input=%s got=%s err=%v", s, got, err)
		}
	}
}
func fixturePage(media string, count int) []byte {
	p := map[string]any{"protectedPlayback": true, "req": map[string]any{"pcLoginRequired": true}, "vid": "v1_a", "seriesDetail": map[string]any{"series_id": "7710503618658454553", "series_name": "测试剧集", "episode_cnt": count, "accessible_episode_cnt": 2, "vid_list": []string{"v1_a", "v1_b"}}}
	b, _ := json.Marshal(map[string]any{"loaderData": map[string]any{"player_(series_id)/page": p}})
	return []byte(`<video src="` + media + `"></video><script>_ROUTER_DATA = ` + string(b) + `;runWindowFn();</script>`)
}
func TestOfficialMetadataDoesNotInventLockedEpisodes(t *testing.T) {
	r, err := parsePage(fixturePage("/video/public/v1_a/360p.mp4", 78), officialOrigin+"/player/7710503618658454553")
	if err != nil {
		t.Fatal(err)
	}
	if r.Total != 78 || r.Accessible != 2 || r.CurrentEpisode != 1 || !r.Protected || !r.LoginRequired || r.State != "candidate" {
		t.Fatalf("unexpected result: %+v", r)
	}
	if r.MediaURL != officialOrigin+"/video/public/v1_a/360p.mp4" {
		t.Fatal(r.MediaURL)
	}
	if r.Episodes[5].PageURL != "" || r.Episodes[5].ID != "" || r.Episodes[5].State != "not_provided" {
		t.Fatal("invented locked episode")
	}
}
func TestNoMediaAndChangedPageAreNotSuccess(t *testing.T) {
	for _, media := range []string{"", "https://attacker.test/video/public/x/360p.mp4", "https://hongguoduanju.com@127.0.0.1/video/public/x.mp4", "/private/video.mp4"} {
		r, err := parsePage(fixturePage(media, 2), officialOrigin+"/player/7710503618658454553")
		if err != nil {
			t.Fatal(err)
		}
		if r.MediaURL != "" || r.State != "no_media" {
			t.Fatalf("unsafe or missing media considered playable: %s", media)
		}
	}
	if _, err := parsePage([]byte("<html>challenge</html>"), officialOrigin); err == nil {
		t.Fatal("challenge treated as success")
	}
	if _, err := parsePage(fixturePage("", 5001), officialOrigin); err == nil {
		t.Fatal("unbounded episode list")
	}
}

type roundTripFunc func(*http.Request) (*http.Response, error)

func (f roundTripFunc) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }
func TestPageSizeBoundAndInvalidInputNeverFetched(t *testing.T) {
	calls := 0
	a := newAdapter()
	a.profileID = "test"
	a.client.Transport = roundTripFunc(func(r *http.Request) (*http.Response, error) {
		calls++
		return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader(strings.Repeat("x", maxPageBytes+1))), Header: http.Header{}}, nil
	})
	if _, err := a.inspect("https://example.test/"); err == nil || calls != 0 {
		t.Fatal("fetched invalid host")
	}
	if _, err := a.get(officialOrigin + "/player/7710503618658454553"); err == nil || !strings.Contains(err.Error(), "4 MiB") {
		t.Fatalf("size limit: %v", err)
	}
}
func TestRedirectAndCDNBoundaries(t *testing.T) {
	a := newAdapter()
	a.profileID = "test"
	u, _ := url.Parse("http://127.0.0.1/private")
	if err := a.client.CheckRedirect(&http.Request{URL: u}, []*http.Request{{}}); err == nil {
		t.Fatal("redirect accepted")
	}
	for _, s := range []string{"https://v3-reading-video.qznovelvod.com/video.mp4", "https://qznovelvod.com.evil.test/video.mp4", "http://v3-reading-video.qznovelvod.com/video.mp4", "https://u@v3-reading-video.qznovelvod.com/video.mp4"} {
		u, _ := url.Parse(s)
		want := s == "https://v3-reading-video.qznovelvod.com/video.mp4"
		if allowedCDN(u) != want {
			t.Fatalf("unexpected CDN trust: %s", s)
		}
	}
}
func TestLocalHTTPBoundariesAndRange(t *testing.T) {
	path := filepath.Join(t.TempDir(), "video.mp4")
	if err := os.WriteFile(path, []byte("0123456789"), 0600); err != nil {
		t.Fatal(err)
	}
	a := newAdapter()
	a.profileID = "test"
	a.mediaFiles = map[string]string{"known": path}
	h := newHandler(a, 17890)
	for _, c := range []struct {
		host, origin string
		want         int
	}{{"evil.test:17890", "", 403}, {"127.0.0.1:17890", "https://evil.test", 403}, {"127.0.0.1:17890", "", 200}} {
		r := httptest.NewRequest("GET", "http://"+c.host+"/api/health", nil)
		r.Header.Set("Origin", c.origin)
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)
		if w.Code != c.want {
			t.Fatalf("host %s: %d", c.host, w.Code)
		}
	}
	r := httptest.NewRequest("GET", "http://127.0.0.1:17890/api/media/known", nil)
	r.Header.Set("Range", "bytes=2-5")
	w := httptest.NewRecorder()
	h.ServeHTTP(w, r)
	if w.Code != 206 || w.Body.String() != "2345" || w.Header().Get("Content-Range") != "bytes 2-5/10" {
		t.Fatalf("bad range: %d %s", w.Code, w.Body.String())
	}
	r = httptest.NewRequest("GET", "http://127.0.0.1:17890/api/media/unknown", nil)
	w = httptest.NewRecorder()
	h.ServeHTTP(w, r)
	if w.Code != 404 {
		t.Fatal(w.Code)
	}
}
