package be

import (
	"errors"
	"runtime"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestMakeSharesBoundedMatchesSerialSharesInOrder(t *testing.T) {
	previous := runtime.GOMAXPROCS(4)
	t.Cleanup(func() { runtime.GOMAXPROCS(previous) })
	cluster, plan, _, _ := newParallelCombineFixture(t, "shares", 3, true)
	for _, workers := range []int{0, 1, 4, 64} {
		var got []DecryptionShare
		stats, err := cluster.MakeSharesBounded(cluster.Shares[1], plan, workers, func(share DecryptionShare) error {
			got = append(got, share)
			return nil
		})
		require.NoError(t, err)
		require.Len(t, got, len(plan.SubBatches))
		require.Equal(t, ShareStats{ConfiguredWorkers: max(1, workers), EffectiveWorkers: max(1, min(workers, 4))}, stats)
		for id, share := range got {
			want, err := cluster.MakeShare(cluster.Shares[1], plan, id)
			require.NoError(t, err)
			require.Equal(t, id, share.SubBatchID)
			require.Equal(t, want.OperatorID, share.OperatorID)
			require.Equal(t, want.BatchID, share.BatchID)
			require.Equal(t, want.Share.I, share.Share.I)
			require.True(t, want.Share.V.Equal(share.Share.V))
		}
	}
}

func TestMakeSharesBoundedReportsLowestInvalidSubBatch(t *testing.T) {
	previous := runtime.GOMAXPROCS(4)
	t.Cleanup(func() { runtime.GOMAXPROCS(previous) })
	cluster, plan, _, _ := newParallelCombineFixture(t, "invalid-share", 3, false)
	for _, id := range []int{2, 4} {
		item := &plan.SubBatches[id][0]
		item.Ciphertext.Capsule.Gamma = cluster.btd.suite.GT().Point().Add(item.Ciphertext.Capsule.Gamma, item.Ciphertext.Capsule.Gamma)
	}
	for _, workers := range []int{1, 4} {
		var emitted []int
		_, err := cluster.MakeSharesBounded(cluster.Shares[0], plan, workers, func(share DecryptionShare) error {
			emitted = append(emitted, share.SubBatchID)
			return nil
		})
		require.ErrorContains(t, err, "make share 2:")
		require.Equal(t, []int{0, 1}, emitted)
	}
}

func TestMakeSharesBoundedStopsWhenEmitFails(t *testing.T) {
	cluster, plan, _, _ := newParallelCombineFixture(t, "emit", 3, false)
	want := errors.New("rejected")
	calls := 0
	_, err := cluster.MakeSharesBounded(cluster.Shares[0], plan, 2, func(DecryptionShare) error {
		calls++
		return want
	})
	require.ErrorIs(t, err, want)
	require.Equal(t, 1, calls)
}

func TestMakeSharesBoundedRejectsNegativeWorkers(t *testing.T) {
	cluster, plan, _, _ := newParallelCombineFixture(t, "negative", 3, false)
	_, err := cluster.MakeSharesBounded(cluster.Shares[0], plan, -1, func(DecryptionShare) error { return nil })
	require.ErrorContains(t, err, "max share workers")
}

// Peers can start on early shares only if they are released before the whole
// batch is finished.
func TestRunOrderedJobsEmitsBeforeLaterJobsFinish(t *testing.T) {
	emitted := make(chan struct{})
	err := runOrderedJobs(2, 2, func(id int) (int, error) {
		if id == 1 {
			<-emitted
		}
		return id, nil
	}, func(id int) error {
		if id == 0 {
			close(emitted)
		}
		return nil
	})
	require.NoError(t, err)
}
