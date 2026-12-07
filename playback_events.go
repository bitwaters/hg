package main

import (
	"encoding/json"
	"net/http"
)

type playbackEvent struct {
	Event     string `json:"event"`
	Detail    string `json:"detail"`
	Status    int    `json:"status"`
	ElapsedMS int64  `json:"elapsedMs"`
}

func (a *adapter) servePlaybackEvents(w http.ResponseWriter, r *http.Request) {
	if r.Method != "POST" {
		w.WriteHeader(405)
		return
	}
	var e playbackEvent
	if json.NewDecoder(http.MaxBytesReader(w, r.Body, 1024)).Decode(&e) != nil || len(e.Detail) > 96 || e.Status < 0 || e.Status > 599 || e.ElapsedMS < 0 || e.ElapsedMS > 86400000 {
		w.WriteHeader(400)
		return
	}
	switch e.Event {
	case "hls-error", "network-retry", "media-recovery", "codec-fallback", "stall-start", "stall-end", "mp4-fallback":
	default:
		w.WriteHeader(400)
		return
	}
	m := a.mediaCoordinator()
	m.Lock()
	m.events = append(m.events, e)
	if len(m.events) > 128 {
		m.events = m.events[len(m.events)-128:]
	}
	m.Unlock()
	w.WriteHeader(204)
}
