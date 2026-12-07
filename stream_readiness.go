package main

import (
	"context"
	"errors"
	"time"
)

func signalReadable(e *cachedMedia) {
	if e.readable == nil {
		return
	}
	select {
	case <-e.readable:
	default:
		close(e.readable)
	}
}

// Safe playback and readable bytes are separate: the client can download while
// the producer builds runway, without starting a fragile near-live timeline.
func (a *adapter) waitStream(ctx context.Context, e *cachedMedia) (string, error) {
	m := a.mediaCoordinator()
	m.Lock()
	url, ready, readable, done := e.record.Result.MediaURL, e.ready, e.readable, e.done
	complete := e.record.Complete
	m.Unlock()
	if complete {
		return url, nil
	}
	ticker := time.NewTicker(500 * time.Millisecond)
	defer ticker.Stop()
	for {
		select {
		case <-ticker.C:
			m.Lock()
			p := m.queueProgressLocked(e)
			m.Unlock()
			reportDownload(ctx, p)
		case <-readable:
			m.Lock()
			preview := *playbackTicket(&e.record.Result)
			safe := false
			preview.StartupSafe = &safe
			preview.ProducedSeconds = e.produced
			m.Unlock()
			reportDownload(ctx, preparationProgress{Stage: "processing", Media: &preview})
			readable = nil
		case <-ready:
			return url, nil
		case <-done:
			m.Lock()
			err := e.streamErr
			complete = e.record.Complete
			m.Unlock()
			if err != nil {
				return "", err
			}
			if complete || validFirstSegment(e.path) {
				return url, nil
			}
			return "", errors.New("共享视频准备失败")
		case <-ctx.Done():
			return "", ctx.Err()
		}
	}
}

func (a *adapter) playbackStatus(r *inspection) *inspection {
	if r == nil {
		return nil
	}
	result := playbackTicket(r)
	m := a.mediaCoordinator()
	m.Lock()
	defer m.Unlock()
	if e := m.files[mediaToken(r.MediaURL)]; e != nil && e.record != nil {
		safe := e.record.Complete
		if !safe && e.active && e.ready != nil {
			select {
			case <-e.ready:
				safe = true
			default:
			}
		}
		result.OutputCodec = e.record.Result.OutputCodec
		result.StartupSafe = &safe
		result.ProductionComplete = e.record.Complete
		result.ProducedSeconds = e.produced
	}
	return result
}
