package be

import (
	"fmt"
	"runtime"
	"sync"
	"sync/atomic"
)

const defaultDecodeWorkers = 1

func effectiveDecodeWorkers(configured, ciphertexts int) (configuredWorkers, effectiveWorkers int, err error) {
	if configured < 0 {
		return 0, 0, fmt.Errorf("max decode workers must be non-negative")
	}
	if configured == 0 {
		configured = defaultDecodeWorkers
	}
	if ciphertexts == 0 {
		return configured, 0, nil
	}
	return configured, max(1, min(configured, ciphertexts, runtime.GOMAXPROCS(0))), nil
}

type decodeFunc func(index int, raw []byte) (Ciphertext, error)

type decodeJob struct {
	index int
	raw   []byte
}

type decodeOutcome struct {
	index      int
	ciphertext Ciphertext
	err        error
}

func runDecodeJobs(workerCount int, encoded [][]byte, decode decodeFunc) ([]decodeOutcome, error) {
	if workerCount < 0 {
		return nil, fmt.Errorf("decode worker count must be non-negative")
	}
	if len(encoded) == 0 {
		return []decodeOutcome{}, nil
	}
	if workerCount == 0 {
		return nil, fmt.Errorf("decode worker count must be positive when ciphertexts exist")
	}
	if decode == nil {
		return nil, fmt.Errorf("decode function is required")
	}

	jobs := make(chan decodeJob)
	results := make(chan decodeOutcome, workerCount)
	var failed atomic.Bool
	var workers sync.WaitGroup
	workers.Add(workerCount)
	for range workerCount {
		go func() {
			defer workers.Done()
			for job := range jobs {
				ciphertext, err := decode(job.index, job.raw)
				if err != nil {
					failed.Store(true)
				}
				results <- decodeOutcome{index: job.index, ciphertext: ciphertext, err: err}
			}
		}()
	}

	outcomes := make([]decodeOutcome, len(encoded))
	next := 0
	active := 0
	closed := false
	for next < workerCount && next < len(encoded) {
		jobs <- decodeJob{index: next, raw: encoded[next]}
		next++
		active++
	}
	for active > 0 {
		outcome := <-results
		outcomes[outcome.index] = outcome
		active--
		if (outcome.err != nil || failed.Load()) && !closed {
			close(jobs)
			closed = true
		}
		if !closed && next < len(encoded) {
			jobs <- decodeJob{index: next, raw: encoded[next]}
			next++
			active++
		}
	}
	if !closed {
		close(jobs)
	}
	workers.Wait()
	return outcomes[:next], nil
}
