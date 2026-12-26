// Package queue runs ticket jobs on a fixed number of workers, with a limit on
// how many new tickets may wait. It holds only ids: the tickets table is the
// durable record, and unfinished tickets are queued again after a restart.
package queue

import (
	"context"
	"sync"
)

// Queue is safe for concurrent use.
type Queue struct {
	mu       sync.Mutex
	ready    *sync.Cond
	items    []string
	reserved int
	limit    int
	stopped  bool
}

// New returns a queue that admits at most limit waiting tickets.
func New(limit int) *Queue {
	q := &Queue{limit: limit}
	q.ready = sync.NewCond(&q.mu)
	return q
}

// Reserve holds a place for a new ticket, so that a full queue is detected
// before the ticket is created. Follow it with Fill or Release.
func (q *Queue) Reserve() bool {
	q.mu.Lock()
	defer q.mu.Unlock()
	if len(q.items)+q.reserved >= q.limit {
		return false
	}
	q.reserved++
	return true
}

// Release gives up a reserved place.
func (q *Queue) Release() {
	q.mu.Lock()
	defer q.mu.Unlock()
	q.reserved--
}

// Fill uses a reserved place.
func (q *Queue) Fill(id string) {
	q.Release()
	q.Push(id)
}

// Push queues work that was already accepted, such as a decision or a recovered
// ticket. It ignores the limit, so accepted work is never dropped.
func (q *Queue) Push(id string) {
	q.mu.Lock()
	defer q.mu.Unlock()
	q.items = append(q.items, id)
	q.ready.Signal()
}

// Depth is the number of tickets waiting for a worker.
func (q *Queue) Depth() int {
	q.mu.Lock()
	defer q.mu.Unlock()
	return len(q.items)
}

func (q *Queue) next() (string, bool) {
	q.mu.Lock()
	defer q.mu.Unlock()
	for len(q.items) == 0 && !q.stopped {
		q.ready.Wait()
	}
	if q.stopped {
		return "", false
	}
	id := q.items[0]
	q.items = q.items[1:]
	return id, true
}

// Run processes the queue with the given number of workers until ctx is done,
// then waits for the jobs in progress.
func (q *Queue) Run(ctx context.Context, workers int, handle func(context.Context, string)) {
	stop := context.AfterFunc(ctx, func() {
		q.mu.Lock()
		defer q.mu.Unlock()
		q.stopped = true
		q.ready.Broadcast()
	})
	defer stop()

	var wg sync.WaitGroup
	for range max(workers, 1) {
		wg.Go(func() {
			for id, ok := q.next(); ok; id, ok = q.next() {
				handle(ctx, id)
			}
		})
	}
	wg.Wait()
}
