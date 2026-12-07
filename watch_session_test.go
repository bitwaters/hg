package main

import (
	"context"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

func waitQueue(t *testing.T, q *priorityQueue, n int) {
	t.Helper()
	deadline := time.Now().Add(time.Second)
	for time.Now().Before(deadline) {
		q.Lock()
		size := len(q.waiting)
		q.Unlock()
		if size == n {
			return
		}
		time.Sleep(time.Millisecond)
	}
	t.Fatal("queue failed to settle")
}
func TestPriorityQueueCurrentBeforeNextBeforeSpeculation(t *testing.T) {
	q := newPriorityQueue()
	release, err := q.acquire(context.Background(), func() int { return 0 })
	if err != nil {
		t.Fatal(err)
	}
	got := make(chan int, 3)
	unblock := make(chan struct{}, 3)
	for i, rank := range []int{2, 1, 0} {
		r := rank
		go func() {
			done, e := q.acquire(context.Background(), func() int { return r })
			if e != nil {
				return
			}
			got <- r
			<-unblock
			done()
		}()
		waitQueue(t, q, i+1)
	}
	release()
	for _, want := range []int{0, 1, 2} {
		select {
		case rank := <-got:
			if rank != want {
				t.Fatalf("priority got %d want %d", rank, want)
			}
			unblock <- struct{}{}
		case <-time.After(time.Second):
			t.Fatal("queue not woken")
		}
	}
}
func TestPriorityQueueCancellationReleasesWaiter(t *testing.T) {
	q := newPriorityQueue()
	release, _ := q.acquire(context.Background(), func() int { return 0 })
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan error, 1)
	go func() { _, e := q.acquire(ctx, func() int { return 1 }); done <- e }()
	waitQueue(t, q, 1)
	cancel()
	if <-done != context.Canceled {
		t.Fatal("cancel not propagated")
	}
	waitQueue(t, q, 0)
	release()
	again, e := q.acquire(context.Background(), func() int { return 0 })
	if e != nil {
		t.Fatal(e)
	}
	again()
}
func TestViewingSessionPrioritizesOnlyItsOwnNextEpisode(t *testing.T) {
	a, m := testCache(t)
	a.profileID = strings.Repeat("b", 40)
	sid := strings.Repeat("c", 40)
	series := "7710503618658454553"
	w := httptest.NewRecorder()
	a.serveWatchSession(w, httptest.NewRequest("POST", "/api/watch-session", strings.NewReader(`{"session":"`+sid+`","series":"`+series+`","episode":1,"next":2}`)))
	if w.Code != 200 {
		t.Fatal(w.Code, w.Body.String())
	}
	page, _ := canonicalPage(series)
	m.Lock()
	if m.backgroundAllowedLocked() || !m.isNextLocked(a, sid, page, 2) || m.isNextLocked(a, sid, page, 3) || m.isNextLocked(&adapter{profileID: "other"}, sid, page, 2) {
		t.Fatal("incorrect viewing admission")
	}
	m.Unlock()
	a.prepare = func(ctx context.Context, _ string, n int) (*inspection, error) {
		if !nextDemand(ctx) {
			t.Error("next role lost across worker context")
		}
		return &inspection{State: "media_ready"}, nil
	}
	r := httptest.NewRequest("GET", "/api/inspect?prefetch=1&watch="+sid, nil)
	if _, e := a.inspectGuestContext(playbackRequestContext(r), series, 2); e != nil {
		t.Fatal(e)
	}
	if _, e := a.inspectGuestContext(playbackRequestContext(r), series, 3); e == nil {
		t.Fatal("speculation admitted while watching")
	}
}
func TestBufferingDoesNotCancelConfirmedNext(t *testing.T) {
	a, m := testCache(t)
	e := cacheEntry(t, m, "current", packageRecord{}, 0)
	e.owner = a
	next := cacheEntry(t, m, "next", packageRecord{}, 0)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	next.background = true
	next.nextDemand = true
	next.active = true
	next.cancel = cancel
	next.pin = time.Now().Add(time.Minute)
	w := httptest.NewRecorder()
	a.serveLease(w, httptest.NewRequest("POST", "/api/media-lease?media=current&purpose=watch&buffering=1&lease="+strings.Repeat("a", 40), nil))
	if w.Code != 200 || ctx.Err() != nil {
		t.Fatal("buffering discarded next demand")
	}
}

func TestSharedNextDemandSurvivesOneBrowserLeaving(t *testing.T) {
	a, m := testCache(t)
	b := &adapter{profileID: "browser-b"}
	series := "7710503618658454553"
	e := cacheEntry(t, m, "shared", packageRecord{Result: inspection{SeriesID: series, CurrentEpisode: 2}}, 0)
	e.owner = a
	e.grants = map[*adapter]bool{b: true}
	m.watching = map[string]*watchSession{"a": {owner: a, series: series, episode: 1, next: 2, until: time.Now().Add(time.Minute)}, "b": {owner: b, series: series, episode: 1, next: 2, until: time.Now().Add(time.Minute)}}
	delete(m.watching, "a")
	if !m.entryDemandLocked(e) {
		t.Fatal("remaining authorized viewer lost shared next")
	}
	delete(m.watching, "b")
	if m.entryDemandLocked(e) {
		t.Fatal("released next still counted as demand")
	}
	m.watching["foreign"] = &watchSession{owner: &adapter{}, series: series, episode: 1, next: 2, until: time.Now().Add(time.Minute)}
	if m.entryDemandLocked(e) {
		t.Fatal("unauthorized viewer protected foreign media")
	}
}

func TestQueuedNextRemainsProtectedBeyondInitialPin(t *testing.T) {
	a, m := testCache(t)
	series := "7710503618658454553"
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	e := cacheEntry(t, m, "queued-next", packageRecord{Result: inspection{SeriesID: series, CurrentEpisode: 2}}, 0)
	e.owner = a
	e.active = true
	e.background = true
	e.nextDemand = true
	e.cancel = cancel
	e.pin = time.Now().Add(-time.Minute)
	m.watching = map[string]*watchSession{"live": {owner: a, series: series, episode: 1, next: 2, until: time.Now().Add(time.Minute)}}
	m.cleanLocked(0)
	if ctx.Err() != nil {
		t.Fatal("live queued next canceled when startup pin expired")
	}
	delete(m.watching, "live")
	m.cleanLocked(0)
	if ctx.Err() == nil {
		t.Fatal("abandoned producer did not cancel")
	}
}
