package main

import (
	"bytes"
	"context"
	"fmt"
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

func TestRangeProxyReusesCompleteBlocksAndRejectsOtherPaths(t *testing.T) {
	data := bytes.Repeat([]byte("abcdefgh"), 1024)
	var calls atomic.Int32
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		w.Header().Set("Content-Range", fmt.Sprintf("bytes 0-%d/%d", len(data)-1, len(data)))
		w.WriteHeader(206)
		_, _ = w.Write(data)
	}))
	defer upstream.Close()
	input := &rangeInput{ctx: context.Background(), client: upstream.Client(), source: upstream.URL, dir: t.TempDir(), size: int64(len(data)), network: make(chan struct{}, 2)}
	proxy := input.server()
	defer proxy.Close()
	for i := 0; i < 2; i++ {
		req, _ := http.NewRequest("GET", proxy.URL, nil)
		req.Header.Set("Range", "bytes=10-30")
		res, e := http.DefaultClient.Do(req)
		if e != nil {
			t.Fatal(e)
		}
		b, _ := io.ReadAll(res.Body)
		res.Body.Close()
		if res.StatusCode != 206 || !bytes.Equal(b, data[10:31]) {
			t.Fatal(res.StatusCode, string(b))
		}
	}
	if calls.Load() != 1 {
		t.Fatal("input cache downloaded the same block twice", calls.Load())
	}
	res, e := http.Get(strings.TrimSuffix(proxy.URL, filepath.Base(proxy.URL)) + "wrong")
	if e != nil {
		t.Fatal(e)
	}
	res.Body.Close()
	if res.StatusCode != 404 {
		t.Fatal("proxy accepted unrelated path")
	}
}
func TestSegmentRouteRejectsPrivateFilesAndCrossOwner(t *testing.T) {
	a, b := newAdapter(), newAdapter()
	m := a.mediaCoordinator()
	b.coordinator = m
	dir := t.TempDir()
	_ = os.WriteFile(filepath.Join(dir, "index.m3u8"), []byte("#EXTM3U"), 0600)
	m.files["token"] = &cachedMedia{owner: a, path: dir, record: &packageRecord{Complete: true}}
	for _, c := range []struct {
		owner  *adapter
		name   string
		status int
	}{{a, "index.m3u8", 200}, {a, "record.json", 404}, {a, "../input/validator", 404}, {b, "index.m3u8", 404}} {
		w := httptest.NewRecorder()
		c.owner.serveSegment(w, httptest.NewRequest("GET", "http://localhost/api/media/token/"+c.name, nil), "token", c.name)
		if w.Code != c.status {
			t.Fatal(c.name, w.Code)
		}
	}
}
func TestCompletedPackageRestoresAndPartialInputSurvives(t *testing.T) {
	root := newAdapter()
	m := root.mediaCoordinator()
	m.dir = t.TempDir()
	owner := strings.Repeat("a", 40)
	for i, complete := range []bool{true, false} {
		token := strings.Repeat(fmt.Sprint(i+1), 40)
		dir := filepath.Join(m.dir, token)
		_ = os.MkdirAll(filepath.Join(dir, "input"), 0700)
		_ = os.WriteFile(filepath.Join(dir, "input", "000000.chunk"), []byte("verified input"), 0600)
		r := packageRecord{Owner: owner, Key: "7710503618658454553/6/540p", Complete: complete, Used: time.Now(), Result: inspection{SeriesID: "7710503618658454553", CurrentEpisode: 6, MediaURL: "/api/media/" + token + "/index.m3u8", State: "media_ready"}}
		_ = writePackage(dir, r)
		if complete {
			_ = os.WriteFile(filepath.Join(dir, "index.m3u8"), []byte("#EXTM3U\n#EXTINF:2,\nseg000000.m4s\n#EXT-X-ENDLIST\n"), 0600)
			for _, f := range []string{"init.mp4", "seg000000.m4s"} {
				_ = os.WriteFile(filepath.Join(dir, f), []byte("media"), 0600)
			}
		}
	}
	root.restorePackages()
	if len(m.files) != 2 {
		t.Fatal("packages not restored", len(m.files))
	}
	viewer := newAdapter()
	viewer.profileID = owner
	viewer.coordinator = m
	viewer.bindPackages()
	if len(viewer.guestResults) != 1 {
		t.Fatal("incomplete package advertised as complete")
	}
	for _, e := range m.files {
		_, err := os.Stat(filepath.Join(e.path, "input", "000000.chunk"))
		if e.record.Complete {
			if !os.IsNotExist(err) {
				t.Fatal("duplicate completed input retained")
			}
		} else if err != nil {
			t.Fatal("reusable partial input lost")
		}
	}
}

func TestPlaybackReusesOnlyOwnValidOfficialDirectory(t *testing.T) {
	a := newAdapter()
	a.cacheCatalog("series:7710503618658454553", dramaDetail{drama: drama{ID: "7710503618658454553", Title: "Official", EpisodeCount: 2}, Episodes: []episode{{ID: "7710505564828093465", Number: 1, State: "listed"}, {ID: "7710505564828093466", Number: 2, State: "unavailable"}}})
	rows, e := a.playbackMetadata(context.Background(), batchFixture{err: fmt.Errorf("unexpected upstream call")}, "7710503618658454553")
	if e != nil || len(rows) != 1 || !rows[0].Episodes[0].Playable || rows[0].Episodes[1].Playable {
		t.Fatal(rows, e)
	}
	b := newAdapter()
	if _, e = b.playbackMetadata(context.Background(), batchFixture{err: fmt.Errorf("no cache")}, "7710503618658454553"); e == nil {
		t.Fatal("cross profile metadata reused")
	}
}

func TestForegroundPreemptsWarmProducerButPromotesSameTarget(t *testing.T) {
	for _, same := range []bool{false, true} {
		a := newAdapter()
		a.profileID = "test"
		m := a.mediaCoordinator()
		ctx, cancel := context.WithCancel(context.Background())
		key := "other"
		if same {
			key = "test/https://hongguoduanju.com/player/7710503618658454553/6/best"
		}
		m.files["warm"] = &cachedMedia{owner: a, active: true, background: true, requestKey: key, cancel: cancel, used: time.Now(), leases: map[string]time.Time{"viewer": time.Now().Add(time.Minute)}}
		a.prepare = func(context.Context, string, int) (*inspection, error) { return &inspection{State: "media_ready"}, nil }
		if _, e := a.inspectGuestContext(context.Background(), "7710503618658454553", 6); e != nil {
			t.Fatal(e)
		}
		if same && ctx.Err() != nil {
			t.Fatal("same target cancelled")
		}
		if !same && ctx.Err() == nil {
			t.Fatal("warm lease prevented foreground preemption")
		}
		cancel()
	}
}
