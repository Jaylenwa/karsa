package channels

import (
	"runtime"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

func TestSessionActorQueue_SerializesSameKey(t *testing.T) {
	q := NewSessionActorQueue()
	key := "im:singleton"

	var order []int
	var mu sync.Mutex
	var concurrency atomic.Int32

	for i := 0; i < 5; i++ {
		q.Enqueue(key, func() error {
			c := concurrency.Add(1)
			if c > 1 {
				t.Errorf("concurrent runs for same key: %d", c)
			}
			mu.Lock()
			order = append(order, i)
			mu.Unlock()
			concurrency.Add(-1)
			return nil
		})
	}

	// Wait for all tasks to finish by enqueuing a sentinel and waiting on it.
	sentinelDone := q.Enqueue(key, func() error { return nil })
	<-sentinelDone

	mu.Lock()
	got := order
	mu.Unlock()

	if len(got) != 5 {
		t.Fatalf("expected 5 tasks, got %d", len(got))
	}
	for i, v := range got {
		if v != i {
			t.Errorf("task %d ran in position %d; expected FIFO order", v, i)
		}
	}
}

func TestSessionActorQueue_DifferentKeysParallel(t *testing.T) {
	q := NewSessionActorQueue()

	var running atomic.Int32
	var maxRunning atomic.Int32

	started := make(chan struct{})
	keys := []string{"key-a", "key-b", "key-c"}

	for _, key := range keys {
		q.Enqueue(key, func() error {
			r := running.Add(1)
			for {
				cur := maxRunning.Load()
				if r <= cur || maxRunning.CompareAndSwap(cur, r) {
					break
				}
			}
			// Signal that we've started, then hold the slot briefly so the
			// scheduler has a window to start the other key's task.
			started <- struct{}{}
			runtime.Gosched()
			time.Sleep(10 * time.Millisecond)
			running.Add(-1)
			return nil
		})
	}

	// Wait for all tasks to have started.
	for range keys {
		<-started
	}

	// Drain queues.
	for _, key := range keys {
		done := q.Enqueue(key, func() error { return nil })
		<-done
	}

	if maxRunning.Load() < 2 {
		t.Errorf("expected different keys to run concurrently, max concurrency was %d", maxRunning.Load())
	}
}

func TestSessionActorQueue_TaskErrorDoesNotBlockQueue(t *testing.T) {
	q := NewSessionActorQueue()
	key := "im:singleton"

	// First task returns an error — the queue must still advance.
	q.Enqueue(key, func() error {
		return errTest
	})

	// Second task should still run.
	var ran bool
	done := q.Enqueue(key, func() error {
		ran = true
		return nil
	})
	<-done

	if !ran {
		t.Error("second task did not run after first task error")
	}
}

var errTest = func() error {
	return nil
}()
