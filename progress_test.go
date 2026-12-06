package main

import (
	"context"
	"encoding/json"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestStreamAndJSONInspectionRemainCompatible(t *testing.T) {
	a := newAdapter()
	a.profileID = "test"
	a.mediaFiles = map[string]string{"cached": "test-existing-cache"}
	a.guestResults = map[string]*inspection{"7710503618658454553/6/best": {Title: "cached metadata", State: "media_ready", MediaURL: "/api/media/cached"}}
	h := newHandler(a, 17890)
	for _, stream := range []bool{false, true} {
		r := httptest.NewRequest("GET", "http://127.0.0.1:17890/api/inspect?mode=guest&input=7710503618658454553&episode=6", nil)
		if stream {
			r.Header.Set("Accept", "application/x-ndjson")
		}
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)
		if w.Code != 200 {
			t.Fatal(w.Code)
		}
		if !stream {
			var got inspection
			if json.Unmarshal(w.Body.Bytes(), &got) != nil || got.State != "media_ready" {
				t.Fatal(w.Body.String())
			}
			continue
		}
		if !w.Flushed || !strings.Contains(w.Header().Get("Content-Type"), "application/x-ndjson") {
			t.Fatal("stream not flushed")
		}
		lines := strings.Split(strings.TrimSpace(w.Body.String()), "\n")
		if len(lines) != 3 || !strings.Contains(lines[0], `"stage":"queued"`) || !strings.Contains(lines[1], `"stage":"ready"`) || !strings.Contains(lines[2], `"type":"result"`) {
			t.Fatal(w.Body.String())
		}
	}
}
func TestProgressCountsAreRealAndCancelledCallbacksStop(t *testing.T) {
	var events []preparationProgress
	ctx, cancel := context.WithCancel(context.WithValue(context.Background(), progressContextKey{}, progressCallback(func(p preparationProgress) { events = append(events, p) })))
	p := &downloadCounter{ctx: ctx, total: 10}
	_, _ = p.Write([]byte("12345"))
	p.report()
	last := events[len(events)-1]
	if last.Downloaded != 5 || last.Total != 10 || last.Stage != "downloading" {
		t.Fatal(last)
	}
	p.total = -1
	p.report()
	if events[len(events)-1].Total != 0 {
		t.Fatal("unknown size fabricated")
	}
	n := len(events)
	cancel()
	reportPreparation(ctx, "ready")
	if len(events) != n {
		t.Fatal("reported after cancellation")
	}
}
