package be

import (
	"fmt"
	"runtime"
	"sync"
	"sync/atomic"

	"go.dedis.ch/kyber/v4/share"
)

const defaultCombineWorkers = 1

type preparedSubBatch struct {
	id           int
	items        []BatchItem
	shares       []*share.PubShare
	attemptLimit int
}

type subBatchOutcome struct {
	id       int
	results  []positionedPlaintextResult
	attempts int
	err      error
}

// SubBatchError identifies the lowest failing sub-batch of a combine call.
type SubBatchError struct {
	SubBatchID int
	Err        error
}

func (e *SubBatchError) Error() string { return fmt.Sprintf("sub-batch %d: %v", e.SubBatchID, e.Err) }
func (e *SubBatchError) Unwrap() error { return e.Err }

func effectiveCombineWorkers(configured, subBatches int) (configuredWorkers, effectiveWorkers int, err error) {
	if configured < 0 {
		return 0, 0, fmt.Errorf("max combine workers must be non-negative")
	}
	if configured == 0 {
		configured = defaultCombineWorkers
	}
	if subBatches == 0 {
		return configured, 0, nil
	}
	return configured, max(1, min(configured, subBatches, runtime.GOMAXPROCS(0))), nil
}

// runSubBatchJobs runs jobs and returns outcomes indexed by ID. After a failure
// it starts no higher sub-batch, but a lower one always runs, so the lowest
// failure does not depend on completion order. Jobs that never started keep a
// zero outcome.
func runSubBatchJobs(workerCount int, jobs []preparedSubBatch, combine func(preparedSubBatch) subBatchOutcome) ([]subBatchOutcome, error) {
	if workerCount < 0 {
		return nil, fmt.Errorf("combine worker count must be non-negative")
	}
	if len(jobs) == 0 {
		return []subBatchOutcome{}, nil
	}
	if workerCount == 0 {
		return nil, fmt.Errorf("combine worker count must be positive when jobs exist")
	}
	if combine == nil {
		return nil, fmt.Errorf("combine function is required")
	}

	outcomes := make([]subBatchOutcome, len(jobs))
	seen := make([]bool, len(jobs))
	for _, job := range jobs {
		if job.id < 0 || job.id >= len(jobs) {
			return nil, fmt.Errorf("sub-batch job id out of range: %d", job.id)
		}
		if seen[job.id] {
			return nil, fmt.Errorf("duplicate sub-batch job id: %d", job.id)
		}
		seen[job.id] = true
	}

	var lowestFailed atomic.Int64
	lowestFailed.Store(int64(len(jobs)))
	jobQueue := make(chan preparedSubBatch)
	var workers sync.WaitGroup
	workers.Add(workerCount)
	for range workerCount {
		go func() {
			defer workers.Done()
			for job := range jobQueue {
				if int64(job.id) > lowestFailed.Load() {
					continue
				}
				outcome := combine(job)
				outcome.id = job.id
				outcomes[job.id] = outcome
				if outcome.err != nil {
					for lowest := lowestFailed.Load(); int64(job.id) < lowest; lowest = lowestFailed.Load() {
						if lowestFailed.CompareAndSwap(lowest, int64(job.id)) {
							break
						}
					}
				}
			}
		}()
	}
	for _, job := range jobs {
		jobQueue <- job
	}
	close(jobQueue)
	workers.Wait()
	return outcomes, nil
}

// commitSubBatchOutcomes charges every attempt that actually ran, including
// speculative work above a failure, and selects the lowest failing sub-batch.
func commitSubBatchOutcomes(outcomes []subBatchOutcome) ([]int, error) {
	attempts := make([]int, len(outcomes))
	var failure error
	for id, outcome := range outcomes {
		attempts[id] = outcome.attempts
		if outcome.err != nil && failure == nil {
			failure = &SubBatchError{SubBatchID: id, Err: outcome.err}
		}
	}
	return attempts, failure
}
