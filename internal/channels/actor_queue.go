package channels

import "sync"

// SessionActorQueue serializes async work per session key while allowing
// unrelated keys to run concurrently. It implements the actor-mailbox pattern:
// each session gets a FIFO queue of tasks, and tasks for the same key execute
// one at a time in order.
//
// This prevents concurrent agent runs from racing on the same session's state
// (message list, binding, chat context) when multiple IM messages arrive at
// once from different platforms or in quick succession.
type SessionActorQueue struct {
	mu    sync.Mutex
	tails map[string]chan struct{} // per-key tail signal: closed when the last task finishes
}

func NewSessionActorQueue() *SessionActorQueue {
	return &SessionActorQueue{
		tails: make(map[string]chan struct{}),
	}
}

// Enqueue submits a task for the given key. The task runs after all previously
// enqueued tasks for the same key have completed. Tasks for different keys run
// concurrently. The returned done channel is closed when the task completes
// (success or failure).
func (q *SessionActorQueue) Enqueue(key string, task func() error) <-chan struct{} {
	done := make(chan struct{})

	q.mu.Lock()
	prev, exists := q.tails[key]
	next := make(chan struct{})
	q.tails[key] = next
	q.mu.Unlock()

	go func() {
		defer close(done)

		// Wait for the previous task in this key's queue to finish.
		if exists {
			<-prev
		}

		// Run our task. Whether it succeeds or fails, signal the next waiter.
		_ = task()

		q.mu.Lock()
		// Only clean up if we are still the tail. A newer task may have been
		// enqueued while we were running; it holds the new tail slot.
		if q.tails[key] == next {
			delete(q.tails, key)
		}
		q.mu.Unlock()

		// Signal the next waiter. Must close unconditionally: even if a newer
		// task was enqueued while we ran, it is waiting on <-next.
		close(next)
	}()

	return done
}

// PendingCount returns the number of keys that have at least one task waiting
// or running. Useful for observability / readiness checks.
func (q *SessionActorQueue) PendingCount() int {
	q.mu.Lock()
	defer q.mu.Unlock()
	return len(q.tails)
}

// Drain blocks until all currently-enqueued tasks for the given key have
// completed. It enqueues a no-op sentinel that only runs after all preceding
// tasks for the same key have finished.
func (q *SessionActorQueue) Drain(key string) {
	done := q.Enqueue(key, func() error { return nil })
	<-done
}
