package main

import (
	"context"
	"sync"
)

type priorityWaiter struct{ rank func() int }
type priorityQueue struct {
	sync.Mutex
	busy                      bool
	waiting                   []*priorityWaiter
	active                    map[*priorityWaiter]bool
	capacity, backgroundLimit int
	changed                   chan struct{}
}

func newPriorityQueue() *priorityQueue { return newResourceQueue(1, 1) }
func newResourceQueue(capacity, background int) *priorityQueue {
	return &priorityQueue{capacity: capacity, backgroundLimit: background, active: map[*priorityWaiter]bool{}, changed: make(chan struct{})}
}
func (q *priorityQueue) wake()   { close(q.changed); q.changed = make(chan struct{}) }
func (q *priorityQueue) notify() { q.Lock(); q.wake(); q.Unlock() }
func (q *priorityQueue) remove(w *priorityWaiter) {
	for i, v := range q.waiting {
		if v == w {
			q.waiting = append(q.waiting[:i], q.waiting[i+1:]...)
			return
		}
	}
}
func (q *priorityQueue) acquire(ctx context.Context, rank func() int) (func(), error) {
	w := &priorityWaiter{rank}
	q.Lock()
	q.waiting = append(q.waiting, w)
	q.wake()
	for {
		if err := ctx.Err(); err != nil {
			q.remove(w)
			q.wake()
			q.Unlock()
			return nil, err
		}
		background := 0
		for v := range q.active {
			if v.rank() > 0 {
				background++
			}
		}
		var first *priorityWaiter
		best := int(^uint(0) >> 1)
		for _, v := range q.waiting {
			r := v.rank()
			if r > 0 && background >= q.backgroundLimit {
				continue
			}
			if r < best {
				best = r
				first = v
			}
		}
		if len(q.active) < q.capacity && first == w {
			q.remove(w)
			q.active[w] = true
			q.busy = true
			q.wake()
			q.Unlock()
			var once sync.Once
			return func() {
				once.Do(func() { q.Lock(); delete(q.active, w); q.busy = len(q.active) > 0; q.wake(); q.Unlock() })
			}, nil
		}
		changed := q.changed
		q.Unlock()
		select {
		case <-changed:
		case <-ctx.Done():
		}
		q.Lock()
	}
}
