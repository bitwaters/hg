package main

import (
	"context"
	"encoding/json"
	"net/http"
	"time"
)

type preparationProgress struct {
	QueuePosition        int         `json:"queuePosition,omitempty"`
	EstimatedWaitSeconds int         `json:"estimatedWaitSeconds,omitempty"`
	Media                *inspection `json:"media,omitempty"`
	Stage                string      `json:"stage"`
	Downloaded           int64       `json:"downloadedBytes,omitempty"`
	Total                int64       `json:"totalBytes,omitempty"`
}
type progressContextKey struct{}
type progressCallback func(preparationProgress)

func reportPreparation(ctx context.Context, stage string) {
	reportDownload(ctx, preparationProgress{Stage: stage})
}
func reportDownload(ctx context.Context, p preparationProgress) {
	if callback, ok := ctx.Value(progressContextKey{}).(progressCallback); ok && ctx.Err() == nil {
		callback(p)
	}
}

// Event output is synchronous with preparation; no persistent job or device state is exposed.
func (a *adapter) streamInspection(w http.ResponseWriter, r *http.Request, input string, number int) {
	ctx, cancel := context.WithCancel(playbackRequestContext(r))
	defer cancel()
	w.Header().Set("Content-Type", "application/x-ndjson; charset=utf-8")
	w.Header().Set("X-Accel-Buffering", "no")
	encoder := json.NewEncoder(w)
	controller := http.NewResponseController(w)
	send := func(value any) {
		if ctx.Err() != nil {
			return
		}
		if err := encoder.Encode(value); err != nil {
			cancel()
			return
		}
		if err := controller.Flush(); err != nil {
			cancel()
		}
	}
	ctx = context.WithValue(ctx, progressContextKey{}, progressCallback(func(p preparationProgress) {
		send(struct {
			Type     string              `json:"type"`
			Progress preparationProgress `json:"progress"`
		}{"progress", p})
	}))
	result, err := a.inspectGuestContext(ctx, input, number)
	if err != nil {
		_, message := guestError(err)
		code, _ := guestError(err)
		send(map[string]string{"type": "error", "code": code, "error": message})
		return
	}
	send(struct {
		Type   string      `json:"type"`
		Result *inspection `json:"result"`
	}{"result", a.playbackStatus(result)})
}

type downloadCounter struct {
	ctx        context.Context
	total      int64
	downloaded int64
	last       time.Time
}

func (p *downloadCounter) Write(b []byte) (int, error) {
	p.downloaded += int64(len(b))
	if time.Since(p.last) >= 200*time.Millisecond {
		p.report()
		p.last = time.Now()
	}
	return len(b), nil
}
func (p *downloadCounter) report() {
	reportDownload(p.ctx, preparationProgress{Stage: "downloading", Downloaded: p.downloaded, Total: max(p.total, 0)})
}
