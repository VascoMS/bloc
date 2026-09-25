package be

import (
	"errors"
	"fmt"
	"runtime"
	"sync"
	"sync/atomic"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestEffectiveDecodeWorkers(t *testing.T) {
	previous := runtime.GOMAXPROCS(2)
	t.Cleanup(func() { runtime.GOMAXPROCS(previous) })

	tests := []struct {
		name, wantErr                                          string
		configured, ciphertexts, wantConfigured, wantEffective int
	}{
		{"omitted", "", 0, 512, 1, 1},
		{"negative", "max decode workers must be non-negative", -1, 512, 0, 0},
		{"input-bound", "", 8, 1, 8, 1},
		{"cpu-bound", "", 8, 512, 8, 2},
		{"empty", "", 2, 0, 2, 0},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			configured, effective, err := effectiveDecodeWorkers(test.configured, test.ciphertexts)
			if test.wantErr != "" {
				require.EqualError(t, err, test.wantErr)
				return
			}
			require.NoError(t, err)
			require.Equal(t, test.wantConfigured, configured)
			require.Equal(t, test.wantEffective, effective)
		})
	}
}

func TestRunDecodeJobsBoundsConcurrencyAndIndexesOutcomes(t *testing.T) {
	encoded := [][]byte{{0}, {1}, {2}, {3}}
	started := make(chan int, len(encoded))
	release := make(chan struct{}, len(encoded))
	var active atomic.Int32
	var peak atomic.Int32

	decode := func(index int, raw []byte) (Ciphertext, error) {
		current := active.Add(1)
		defer active.Add(-1)
		for {
			observed := peak.Load()
			if current <= observed || peak.CompareAndSwap(observed, current) {
				break
			}
		}
		started <- index
		<-release
		return Ciphertext{EncryptedTx: append([]byte(nil), raw...)}, nil
	}

	var (
		outcomes []decodeOutcome
		err      error
	)
	done := make(chan struct{})
	go func() {
		defer close(done)
		outcomes, err = runDecodeJobs(2, encoded, decode)
	}()

	for range 2 {
		<-started
	}
	require.Equal(t, int32(2), peak.Load())
	release <- struct{}{}
	release <- struct{}{}
	for range 2 {
		<-started
	}
	release <- struct{}{}
	release <- struct{}{}
	<-done

	require.NoError(t, err)
	require.Equal(t, int32(0), active.Load())
	require.Len(t, outcomes, len(encoded))
	for index, outcome := range outcomes {
		require.Equal(t, index, outcome.index)
		require.NoError(t, outcome.err)
		require.Equal(t, []byte{byte(index)}, outcome.ciphertext.EncryptedTx)
	}
}

func TestRunDecodeJobsStopsAdmissionAndDrainsAfterPublishedError(t *testing.T) {
	encoded := [][]byte{{0}, {1}, {2}, {3}}
	started := make(chan int, len(encoded))
	releaseSuccess := make(chan struct{})
	releaseFailure := make(chan struct{})
	failurePublished := make(chan struct{})
	var active atomic.Int32

	decode := func(index int, _ []byte) (Ciphertext, error) {
		active.Add(1)
		defer active.Add(-1)
		started <- index
		switch index {
		case 0:
			<-releaseSuccess
			return Ciphertext{}, nil
		case 1:
			<-releaseFailure
			return Ciphertext{}, errors.New("decode index 1")
		default:
			return Ciphertext{}, nil
		}
	}

	var (
		outcomes []decodeOutcome
		err      error
	)
	done := make(chan struct{})
	go func() {
		defer close(done)
		outcomes, err = runDecodeJobsWithHooks(2, encoded, decode, decodeJobHooks{
			afterFailurePublished: func() { failurePublished <- struct{}{} },
		})
	}()

	initial := map[int]bool{}
	for range 2 {
		initial[<-started] = true
	}
	require.Equal(t, map[int]bool{0: true, 1: true}, initial)
	releaseFailure <- struct{}{}
	<-failurePublished
	releaseSuccess <- struct{}{}
	<-done

	require.NoError(t, err)
	require.Equal(t, int32(0), active.Load())
	require.Len(t, outcomes, 2)
	require.Equal(t, 0, outcomes[0].index)
	require.Equal(t, 1, outcomes[1].index)
	require.ErrorContains(t, outcomes[1].err, "decode index 1")
	select {
	case index := <-started:
		t.Fatalf("decode started index %d after index 1 failed", index)
	default:
	}
}

func TestRunDecodeJobsLinearizesFailurePublicationAndAdmission(t *testing.T) {
	encoded := [][]byte{{0}, {1}, {2}}
	started := make(chan int, len(encoded))
	releaseSuccess := make(chan struct{})
	releaseFailure := make(chan struct{})
	failureReturned := make(chan struct{})
	failurePublished := make(chan struct{})
	admissionChecked := make(chan struct{})
	allowAdmission := make(chan struct{})

	decode := func(index int, _ []byte) (Ciphertext, error) {
		started <- index
		switch index {
		case 0:
			<-releaseSuccess
			return Ciphertext{}, nil
		case 1:
			<-releaseFailure
			failureReturned <- struct{}{}
			return Ciphertext{}, errors.New("decode index 1")
		default:
			return Ciphertext{}, nil
		}
	}

	var (
		outcomes []decodeOutcome
		err      error
	)
	done := make(chan struct{})
	go func() {
		defer close(done)
		outcomes, err = runDecodeJobsWithHooks(2, encoded, decode, decodeJobHooks{
			afterAdmissionCheck: func(index int) {
				if index == 2 {
					admissionChecked <- struct{}{}
					<-allowAdmission
				}
			},
			afterFailurePublished: func() { failurePublished <- struct{}{} },
		})
	}()

	initial := map[int]bool{}
	for range 2 {
		initial[<-started] = true
	}
	require.Equal(t, map[int]bool{0: true, 1: true}, initial)
	releaseSuccess <- struct{}{}
	<-admissionChecked
	releaseFailure <- struct{}{}
	<-failureReturned
	select {
	case <-failurePublished:
		t.Fatal("failure published while admission check/send held its linearization lock")
	default:
	}
	close(allowAdmission)
	require.Equal(t, 2, <-started)
	<-failurePublished
	<-done

	require.NoError(t, err)
	require.Len(t, outcomes, 3)
	require.NoError(t, outcomes[0].err)
	require.ErrorContains(t, outcomes[1].err, "decode index 1")
	require.NoError(t, outcomes[2].err)
}

func TestRunDecodeJobsSelectsLowestStartedError(t *testing.T) {
	encoded := [][]byte{{0}, {1}, {2}}
	started := make(chan int, len(encoded))
	returned := make(chan int, len(encoded))
	release := make([]chan struct{}, len(encoded))
	for index := range release {
		release[index] = make(chan struct{})
	}

	decode := func(index int, _ []byte) (Ciphertext, error) {
		started <- index
		<-release[index]
		returned <- index
		if index == 0 || index == 2 {
			return Ciphertext{}, fmt.Errorf("decode index %d", index)
		}
		return Ciphertext{}, nil
	}

	var outcomes []decodeOutcome
	var runErr error
	done := make(chan struct{})
	go func() {
		defer close(done)
		outcomes, runErr = runDecodeJobs(3, encoded, decode)
	}()
	for range encoded {
		<-started
	}
	close(release[2])
	require.Equal(t, 2, <-returned)
	close(release[1])
	require.Equal(t, 1, <-returned)
	close(release[0])
	require.Equal(t, 0, <-returned)
	<-done
	require.NoError(t, runErr)

	var firstErr error
	for _, outcome := range outcomes {
		if outcome.err != nil {
			firstErr = outcome.err
			break
		}
	}
	require.EqualError(t, firstErr, "decode index 0")
}

func TestRunDecodeJobsRejectsInvalidArguments(t *testing.T) {
	encoded := [][]byte{{0}}
	called := false
	decode := func(int, []byte) (Ciphertext, error) {
		called = true
		return Ciphertext{}, nil
	}

	for _, test := range []struct {
		name    string
		workers int
		decoder decodeFunc
		wantErr string
	}{
		{"zero workers", 0, decode, "decode worker count must be positive when ciphertexts exist"},
		{"negative workers", -1, decode, "decode worker count must be non-negative"},
		{"nil decoder", 1, nil, "decode function is required"},
	} {
		t.Run(test.name, func(t *testing.T) {
			_, err := runDecodeJobs(test.workers, encoded, test.decoder)
			require.EqualError(t, err, test.wantErr)
			require.False(t, called)
		})
	}
}

func TestDecodeBatchBoundedMatchesSerialOrderAndBatchID(t *testing.T) {
	cluster := newTestCluster(t, 8, 10, 5)
	encoded := encodeDecodeBatch(t, cluster, 8)
	serial, err := cluster.DecodeBatch(encoded)
	require.NoError(t, err)
	serialPlan, err := cluster.PlanDecodedBatch(serial)
	require.NoError(t, err)

	for _, workers := range []int{1, 4} {
		t.Run(fmt.Sprintf("workers-%d", workers), func(t *testing.T) {
			decoded, stats, err := cluster.DecodeBatchBounded(encoded, DecodeOptions{MaxWorkers: workers})
			require.NoError(t, err)
			require.Equal(t, workers, stats.ConfiguredWorkers)
			require.Equal(t, serial.Len(), decoded.Len())
			require.Equal(t, marshalDecodedBatch(t, serial), marshalDecodedBatch(t, decoded))
			plan, err := cluster.PlanDecodedBatch(decoded)
			require.NoError(t, err)
			require.Equal(t, serialPlan.BatchID, plan.BatchID)
		})
	}
}

func TestDecodeBatchBoundedReportsLowestMalformedIndex(t *testing.T) {
	cluster := newTestCluster(t, 8, 10, 5)
	encoded := encodeDecodeBatch(t, cluster, 8)
	encoded[1][0] ^= 0xff
	encoded[6][0] ^= 0xff

	_, _, err := cluster.DecodeBatchBounded(encoded, DecodeOptions{MaxWorkers: 4})
	require.ErrorContains(t, err, "decode ciphertext 1")
	require.ErrorContains(t, err, "unsupported ciphertext version")
}

func TestDecodeBatchBoundedRejectsOversizedBeforeDecode(t *testing.T) {
	cluster := newTestCluster(t, 2, 10, 5)
	_, _, err := cluster.DecodeBatchBounded(
		[][]byte{[]byte("malformed"), []byte("malformed"), []byte("malformed")},
		DecodeOptions{MaxWorkers: 2},
	)
	require.ErrorContains(t, err, "batch size 3 exceeds BMax 2")
	require.NotContains(t, err.Error(), "decode ciphertext")
}

func TestDecodeBatchBoundedEmptyStats(t *testing.T) {
	cluster := newTestCluster(t, 8, 10, 5)
	decoded, stats, err := cluster.DecodeBatchBounded(nil, DecodeOptions{MaxWorkers: 2})
	require.NoError(t, err)
	require.Equal(t, 0, decoded.Len())
	require.Equal(t, DecodeStats{ConfiguredWorkers: 2, EffectiveWorkers: 0}, stats)
}

func TestDecodeBatchRemainsSerialCompatibilityWrapper(t *testing.T) {
	cluster := newTestCluster(t, 8, 10, 5)
	encoded := encodeDecodeBatch(t, cluster, 4)

	legacy, err := cluster.DecodeBatch(encoded)
	require.NoError(t, err)
	bounded, stats, err := cluster.DecodeBatchBounded(encoded, DecodeOptions{MaxWorkers: 1})
	require.NoError(t, err)
	require.Equal(t, DecodeStats{ConfiguredWorkers: 1, EffectiveWorkers: 1}, stats)
	require.Equal(t, marshalDecodedBatch(t, legacy), marshalDecodedBatch(t, bounded))
}

func TestDecodeBatchBoundedSameClusterStress(t *testing.T) {
	cluster := newTestCluster(t, 8, 10, 5)
	encoded := encodeDecodeBatch(t, cluster, 8)
	serial, err := cluster.DecodeBatch(encoded)
	require.NoError(t, err)
	want := marshalDecodedBatch(t, serial)

	const calls = 20
	errors := make(chan error, calls)
	var callsWG sync.WaitGroup
	callsWG.Add(calls)
	for range calls {
		go func() {
			defer callsWG.Done()
			decoded, _, err := cluster.DecodeBatchBounded(encoded, DecodeOptions{MaxWorkers: 4})
			if err != nil {
				errors <- err
				return
			}
			got, err := marshalDecodedBatchForComparison(decoded)
			if err != nil {
				errors <- err
				return
			}
			if fmt.Sprint(got) != fmt.Sprint(want) {
				errors <- fmt.Errorf("parallel decode result differs from serial oracle")
			}
		}()
	}
	callsWG.Wait()
	close(errors)
	for err := range errors {
		require.NoError(t, err)
	}
}

func encodeDecodeBatch(t testing.TB, cluster *ClusterBTE, count int) [][]byte {
	t.Helper()
	encoded := make([][]byte, count)
	for index := range encoded {
		ciphertext, err := cluster.EncryptTx([]byte(fmt.Sprintf("decode-%d", index)), index)
		require.NoError(t, err)
		encoded[index], err = ciphertext.MarshalBinary()
		require.NoError(t, err)
	}
	return encoded
}

func marshalDecodedBatch(t testing.TB, decoded DecodedBatch) [][]byte {
	t.Helper()
	encoded, err := marshalDecodedBatchForComparison(decoded)
	require.NoError(t, err)
	return encoded
}

func marshalDecodedBatchForComparison(decoded DecodedBatch) ([][]byte, error) {
	ciphertexts := decoded.Ciphertexts()
	encoded := make([][]byte, len(ciphertexts))
	for index, ciphertext := range ciphertexts {
		var err error
		encoded[index], err = ciphertext.MarshalBinary()
		if err != nil {
			return nil, err
		}
	}
	return encoded, nil
}
