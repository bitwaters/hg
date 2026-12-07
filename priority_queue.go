package main

import (
	"context"
	"sync"
)

type priorityWaiter struct{ rank func() int }
type priorityQueue struct {
	sync.Mutex
	busy    bool
	waiting []*priorityWaiter
	changed chan struct{}
}

func newPriorityQueue() *priorityQueue { return &priorityQueue{changed: make(chan struct{})} }
func (q *priorityQueue) wake()         { close(q.changed); q.changed = make(chan struct{}) }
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
	for {
		if err := ctx.Err(); err != nil {
			q.remove(w)
			q.wake()
			q.Unlock()
			return nil, err
		}
		first := w
		best := int(^uint(0) >> 1)
		for _, v := range q.waiting {
			r := v.rank()
			if r < best {
				best = r
				first = v
			}
		}
		if !q.busy && first == w {
			q.remove(w)
			q.busy = true
			q.Unlock()
			var once sync.Once
			return func() { once.Do(func() { q.Lock(); q.busy = false; q.wake(); q.Unlock() }) }, nil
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
