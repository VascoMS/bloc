package be

import (
	"bytes"
	"fmt"
	"testing"
)

type decodeBenchmarkCase struct {
	name      string
	n         int
	threshold int
	workers   int
}

type decodeBenchmarkCommittee struct {
	name      string
	n         int
	threshold int
}

func decodeBenchmarkCommittees() []decodeBenchmarkCommittee {
	return []decodeBenchmarkCommittee{
		{name: "n4-t3", n: 4, threshold: 3},
		{name: "n7-t5", n: 7, threshold: 5},
		{name: "n10-t7", n: 10, threshold: 7},
	}
}

func decodeBenchmarkCases() []decodeBenchmarkCase {
	workers := []int{1, 2, 4, 8}
	committees := decodeBenchmarkCommittees()
	cases := make([]decodeBenchmarkCase, 0, len(committees)*len(workers))
	for _, committee := range committees {
		for _, workerCount := range workers {
			cases = append(cases, decodeBenchmarkCase{
				name:      fmt.Sprintf("%s/workers-%d", committee.name, workerCount),
				n:         committee.n,
				threshold: committee.threshold,
				workers:   workerCount,
			})
		}
	}
	return cases
}

func TestDecodeBenchmarkCasesCoverWorkerScalingMatrix(t *testing.T) {
	want := []struct {
		name      string
		n         int
		threshold int
		workers   int
	}{
		{name: "n4-t3/workers-1", n: 4, threshold: 3, workers: 1},
		{name: "n4-t3/workers-2", n: 4, threshold: 3, workers: 2},
		{name: "n4-t3/workers-4", n: 4, threshold: 3, workers: 4},
		{name: "n4-t3/workers-8", n: 4, threshold: 3, workers: 8},
		{name: "n7-t5/workers-1", n: 7, threshold: 5, workers: 1},
		{name: "n7-t5/workers-2", n: 7, threshold: 5, workers: 2},
		{name: "n7-t5/workers-4", n: 7, threshold: 5, workers: 4},
		{name: "n7-t5/workers-8", n: 7, threshold: 5, workers: 8},
		{name: "n10-t7/workers-1", n: 10, threshold: 7, workers: 1},
		{name: "n10-t7/workers-2", n: 10, threshold: 7, workers: 2},
		{name: "n10-t7/workers-4", n: 10, threshold: 7, workers: 4},
		{name: "n10-t7/workers-8", n: 10, threshold: 7, workers: 8},
	}

	got := decodeBenchmarkCases()
	if len(got) != len(want) {
		t.Fatalf("benchmark matrix has %d leaf cases, want %d", len(got), len(want))
	}
	for i := range want {
		if got[i].name != want[i].name || got[i].n != want[i].n || got[i].threshold != want[i].threshold || got[i].workers != want[i].workers {
			t.Fatalf("benchmark case %d = %#v, want %#v", i, got[i], want[i])
		}
	}
}

type decodeBenchmarkFixture struct {
	cluster       *ClusterBTE
	encoded       [][]byte
	serial        DecodedBatch
	serialBatchID [32]byte
}

func newDecodeBenchmarkFixture(b *testing.B, batchSize, n, threshold int) decodeBenchmarkFixture {
	b.Helper()
	cluster := newTestCluster(b, batchSize, n, threshold)
	encoded := make([][]byte, batchSize)
	for i := range encoded {
		ciphertext, err := cluster.EncryptTx([]byte(fmt.Sprintf("decode benchmark transaction %d", i)), i)
		if err != nil {
			b.Fatalf("encrypt transaction %d: %v", i, err)
		}
		encoded[i], err = ciphertext.MarshalBinary()
		if err != nil {
			b.Fatalf("encode transaction %d: %v", i, err)
		}
	}
	serial, err := cluster.DecodeBatch(encoded)
	if err != nil {
		b.Fatalf("serial decode batch: %v", err)
	}
	serialPlan, err := cluster.PlanDecodedBatch(serial)
	if err != nil {
		b.Fatalf("plan serial decoded batch: %v", err)
	}
	return decodeBenchmarkFixture{cluster: cluster, encoded: encoded, serial: serial, serialBatchID: serialPlan.BatchID}
}

func (fixture decodeBenchmarkFixture) validate(b *testing.B, workers int, decoded DecodedBatch, stats DecodeStats, decodeErr error) {
	b.Helper()
	if decodeErr != nil {
		b.Fatalf("decode with %d workers: %v", workers, decodeErr)
	}
	if stats != (DecodeStats{ConfiguredWorkers: workers, EffectiveWorkers: workers}) {
		b.Fatalf("worker stats = %#v, want configured and effective workers %d", stats, workers)
	}
	if decoded.Len() != len(fixture.encoded) {
		b.Fatalf("decoded ciphertexts = %d, want %d", decoded.Len(), len(fixture.encoded))
	}
	serialCiphertexts := fixture.serial.Ciphertexts()
	for i, ciphertext := range decoded.Ciphertexts() {
		reencoded, err := ciphertext.MarshalBinary()
		if err != nil {
			b.Fatalf("re-encode ciphertext %d: %v", i, err)
		}
		serialEncoded, err := serialCiphertexts[i].MarshalBinary()
		if err != nil {
			b.Fatalf("re-encode serial ciphertext %d: %v", i, err)
		}
		if !bytes.Equal(reencoded, serialEncoded) {
			b.Fatalf("re-encoded ciphertext %d differs from serial oracle", i)
		}
	}
	plan, err := fixture.cluster.PlanDecodedBatch(decoded)
	if err != nil {
		b.Fatalf("plan decoded batch: %v", err)
	}
	if plan.BatchID != fixture.serialBatchID {
		b.Fatalf("planned batch ID = %x, want serial %x", plan.BatchID, fixture.serialBatchID)
	}
}

func BenchmarkDecodeBatchBoundedB512(b *testing.B) {
	for _, committee := range decodeBenchmarkCommittees() {
		b.Run(committee.name, func(b *testing.B) {
			fixture := newDecodeBenchmarkFixture(b, 512, committee.n, committee.threshold)
			for _, workers := range []int{1, 2, 4, 8} {
				b.Run(fmt.Sprintf("workers-%d", workers), func(b *testing.B) {
					b.ReportAllocs()
					b.ResetTimer()
					for i := 0; i < b.N; i++ {
						decoded, stats, err := fixture.cluster.DecodeBatchBounded(fixture.encoded, DecodeOptions{MaxWorkers: workers})
						b.StopTimer()
						fixture.validate(b, workers, decoded, stats, err)
						b.ReportMetric(float64(stats.ConfiguredWorkers), "configured_workers")
						b.ReportMetric(float64(stats.EffectiveWorkers), "effective_workers")
						b.ReportMetric(512, "ciphertexts")
						if i+1 < b.N {
							b.StartTimer()
						}
					}
				})
			}
		})
	}
}
