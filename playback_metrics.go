package main

import (
	"encoding/json"
	"net/http"
	"sort"
)

type playbackSample struct {
	Kind          string `json:"kind"`
	FirstFrameMS  int64  `json:"firstFrameMs"`
	PreparationMS int64  `json:"preparationMs"`
	Warm          bool   `json:"warm"`
}
type latencySummary struct {
	Count int   `json:"count"`
	P50   int64 `json:"p50Ms"`
	P95   int64 `json:"p95Ms"`
}

func (a *adapter) servePlaybackMetrics(w http.ResponseWriter, r *http.Request) {
	if r.Method != "POST" {
		w.WriteHeader(405)
		return
	}
	var s playbackSample
	if json.NewDecoder(http.MaxBytesReader(w, r.Body, 1024)).Decode(&s) != nil || s.FirstFrameMS < 1 || s.FirstFrameMS > 300000 || s.PreparationMS < 0 || s.PreparationMS > 300000 {
		w.WriteHeader(400)
		return
	}
	switch s.Kind {
	case "start", "next", "jump", "quality":
	default:
		w.WriteHeader(400)
		return
	}
	m := a.mediaCoordinator()
	m.Lock()
	m.samples = append(m.samples, s)
	if len(m.samples) > 256 {
		m.samples = m.samples[len(m.samples)-256:]
	}
	m.Unlock()
	w.WriteHeader(204)
}
func (m *mediaCoordinator) latencyLocked() map[string]latencySummary {
	groups := map[string][]int64{}
	for _, s := range m.samples {
		tag := s.Kind + "/cold"
		if s.Warm {
			tag = s.Kind + "/warm"
		}
		groups[tag] = append(groups[tag], s.FirstFrameMS)
	}
	out := map[string]latencySummary{}
	for k, v := range groups {
		sort.Slice(v, func(i, j int) bool { return v[i] < v[j] })
		out[k] = latencySummary{len(v), v[(len(v)-1)/2], v[(len(v)*95+99)/100-1]}
	}
	return out
}
