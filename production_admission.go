package main

import (
	"context"
	"sort"
	"time"
)

type setupReleaseKey struct{}

// Called with the coordinator held, after official access and asset deduplication.
func (m *mediaCoordinator) enqueueMediaLocked(e *cachedMedia) error {
	waiting := 0
	for _, v := range m.files {
		if v != e && v.active && v.queued {
			waiting++
		}
	}
	if waiting >= waitingCapacity() {
		m.metrics.QueueRejected++
		return &capacityError{"queue_full", "视频准备队列已满，请稍后重试"}
	}
	e.queued = true
	e.queuedAt = time.Now()
	return nil
}
func (m *mediaCoordinator) beginProductionLocked(ctx context.Context, e *cachedMedia, bytes int64) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	if !m.admitLocked(max(int64(0), bytes-e.size), e.background) {
		return &capacityError{"space_full", "视频生产空间不足，请稍后重试"}
	}
	e.size = bytes
	if e.queued {
		m.metrics.QueueWaitMS += time.Since(e.queuedAt).Milliseconds()
		m.metrics.QueueStarted++
	}
	e.queued = false
	return nil
}
func (m *mediaCoordinator) queueProgressLocked(e *cachedMedia) preparationProgress {
	p := preparationProgress{Stage: "processing"}
	if !e.queued {
		return p
	}
	list := []*cachedMedia{}
	for _, v := range m.files {
		if v.active && v.queued {
			list = append(list, v)
		}
	}
	sort.SliceStable(list, func(i, j int) bool {
		ri, rj := m.entryPriorityLocked(list[i]), m.entryPriorityLocked(list[j])
		if ri != rj {
			return ri < rj
		}
		return list[i].queuedAt.Before(list[j].queuedAt)
	})
	p.Stage = "queued"
	for i, v := range list {
		if v == e {
			p.QueuePosition = i + 1
			break
		}
	}
	if m.metrics.CompletedProductions > 0 {
		p.EstimatedWaitSeconds = max(1, int(m.metrics.ProductionMS/m.metrics.CompletedProductions/1000)) * p.QueuePosition
	}
	return p
}
