package be

import (
	"fmt"
	"sync"
	"sync/atomic"
)

// ShareStats reports normalized share-generation worker counts.
type ShareStats struct {
	ConfiguredWorkers int
	EffectiveWorkers  int
}

// MakeSharesBounded generates one operator's share for every planned sub-batch
// using at most maxWorkers goroutines (zero means one). It calls emit from the
// caller's goroutine in ascending sub-batch order, as soon as each ordered share
// is ready, and stops at the lowest failing sub-batch or the first emit error.
// The caller must not mutate plan or sk until it returns.
func (c *ClusterBTE) MakeSharesBounded(sk SecretShare, plan BatchPlan, maxWorkers int, emit func(DecryptionShare) error) (ShareStats, error) {
	if maxWorkers < 0 {
		return ShareStats{}, fmt.Errorf("max share workers must be non-negative")
	}
	// Shares and combines are both bounded per planned sub-batch.
	configured, effective, err := effectiveCombineWorkers(maxWorkers, len(plan.SubBatches))
	stats := ShareStats{ConfiguredWorkers: configured, EffectiveWorkers: effective}
	if err != nil {
		return stats, err
	}
	return stats, runOrderedJobs(effective, len(plan.SubBatches), func(subBatchID int) (DecryptionShare, error) {
		made, err := c.MakeShare(sk, plan, subBatchID)
		if err != nil {
			return DecryptionShare{}, fmt.Errorf("make share %d: %w", subBatchID, err)
		}
		return made, nil
	}, emit)
}

// runOrderedJobs runs jobs 0..count-1 concurrently and emits their values in
// order. All goroutines have exited when it returns.
func runOrderedJobs[T any](workerCount, count int, run func(id int) (T, error), emit func(T) error) error {
	type outcome struct {
		value T
		err   error
	}
	// One buffered slot per job lets workers finish without waiting for emit.
	slots := make([]chan outcome, count)
	for id := range slots {
		slots[id] = make(chan outcome, 1)
	}
	var next atomic.Int64
	var stopped atomic.Bool
	var workers sync.WaitGroup
	defer workers.Wait()
	defer stopped.Store(true)
	workers.Add(workerCount)
	for range workerCount {
		go func() {
			defer workers.Done()
			// Checking before claiming guarantees that every claimed ID is
			// delivered, so all IDs below a failure reach the ordered loop.
			for !stopped.Load() {
				id := int(next.Add(1) - 1)
				if id >= count {
					return
				}
				value, err := run(id)
				if err != nil {
					stopped.Store(true)
				}
				slots[id] <- outcome{value: value, err: err}
			}
		}()
	}
	for _, slot := range slots {
		done := <-slot
		if done.err != nil {
			return done.err
		}
		if err := emit(done.value); err != nil {
			return err
		}
	}
	return nil
}
