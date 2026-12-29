package app

import (
	"encoding/json"
	"sync"
	"testing"

	"btd/be"
	"go.dedis.ch/kyber/v4/share"
)

func TestClaimCombineRequiresGenerationAndThreshold(t *testing.T) {
	node := combineTestNode(2)
	node.shareGenerationDone = false
	if _, ok := node.claimCombine(); ok {
		t.Fatal("combine claimed before local share generation completed")
	}

	node.shareGenerationDone = true
	setCombineTestShares(node, combineTestShares(node.plan.BatchID, 1))
	if _, ok := node.claimCombine(); ok {
		t.Fatal("combine claimed without threshold shares")
	}

	setCombineTestShares(node, combineTestShares(node.plan.BatchID, 2))
	if _, ok := node.claimCombine(); !ok {
		t.Fatal("combine not claimed after generation and threshold")
	}
}

func TestClaimCombineIsSingleFlight(t *testing.T) {
	node := combineTestNode(3)
	const callers = 64
	start := make(chan struct{})
	claimed := make(chan bool, callers)
	var wg sync.WaitGroup
	for range callers {
		wg.Add(1)
		go func() {
			defer wg.Done()
			<-start
			_, ok := node.claimCombine()
			claimed <- ok
		}()
	}
	close(start)
	wg.Wait()
	close(claimed)

	count := 0
	for ok := range claimed {
		if ok {
			count++
		}
	}
	if count != 1 {
		t.Fatalf("claimed attempts = %d, want 1", count)
	}
	if node.metrics.CombineAttempts != 1 {
		t.Fatalf("combine attempts = %d, want 1", node.metrics.CombineAttempts)
	}
}

func TestClaimCombineCountsOnlyProvenShares(t *testing.T) {
	for _, state := range []shareState{shareUnchecked, shareInvalid} {
		node := combineTestNode(2)
		candidate := node.shareCandidates[1].shares[0]
		candidate.state = state
		node.shareCandidates[1].shares[0] = candidate
		if _, ok := node.claimCombine(); ok {
			t.Fatalf("combine claimed with a share in state %d", state)
		}
	}
}

func TestSuccessfulResultPreventsFurtherCombine(t *testing.T) {
	node := combineTestNode(2)
	if _, ok := node.claimCombine(); !ok {
		t.Fatal("initial combine was not claimed")
	}
	node.mu.Lock()
	node.combineInFlight = false
	node.result = &Result{}
	node.mu.Unlock()
	if _, ok := node.claimCombine(); ok {
		t.Fatal("combine claimed after successful result")
	}
}

func TestRecordCombineStatsRetainsWorkerMetrics(t *testing.T) {
	node := combineTestNode(2)
	node.recordCombineStats(be.CombineStats{ConfiguredWorkers: 2, EffectiveWorkers: 1}, 6)
	if node.metrics.ShareSubsetAttempts != 6 {
		t.Fatalf("recorded subset attempts = %d, want 6", node.metrics.ShareSubsetAttempts)
	}
	raw, err := json.Marshal(node.metrics)
	if err != nil {
		t.Fatal(err)
	}
	var document map[string]json.RawMessage
	if err := json.Unmarshal(raw, &document); err != nil {
		t.Fatal(err)
	}
	var configured int
	if err := json.Unmarshal(document["combine_workers_configured"], &configured); err != nil {
		t.Fatal(err)
	}
	if got := configured; got != 2 {
		t.Fatalf("configured combine workers = %d, want 2", got)
	}
	var effective int
	if err := json.Unmarshal(document["combine_workers_effective"], &effective); err != nil {
		t.Fatal(err)
	}
	if got := effective; got != 1 {
		t.Fatalf("effective combine workers = %d, want 1", got)
	}
}

func TestTryCombinePassesConfiguredWorkersToBTE(t *testing.T) {
	fixture := newMergePlanBenchmarkFixture(t, 4, 2, true)
	plan, err := fixture.cluster.PlanDecodedBatch(fixture.decoded)
	if err != nil {
		t.Fatal(err)
	}
	node := combineTestNode(3)
	node.cluster = fixture.cluster
	node.cfg.Limits.MaxCombineWorkers = 2
	node.plan = plan
	node.selected = fixture.merged.Items
	shares := make([]be.DecryptionShare, 0, len(plan.SubBatches)*node.cfg.Threshold)
	for subBatchID := range plan.SubBatches {
		for operatorID := 0; operatorID < node.cfg.Threshold; operatorID++ {
			share, err := fixture.cluster.MakeShare(fixture.cluster.Shares[operatorID], plan, subBatchID)
			if err != nil {
				t.Fatal(err)
			}
			shares = append(shares, share)
		}
	}
	setCombineTestShares(node, shares)

	node.tryCombine()
	if node.result == nil {
		t.Fatal("combine did not produce a result")
	}
	if got := node.metrics.CombineWorkersConfigured; got != 2 {
		t.Fatalf("configured combine workers = %d, want 2", got)
	}
	if got := node.metrics.CombineWorkersEffective; got < 1 || got > 2 {
		t.Fatalf("effective combine workers = %d, want [1,2]", got)
	}
}

func combineTestNode(threshold int) *Node {
	var batchID [32]byte
	batchID[0] = 1
	plan := be.BatchPlan{
		BatchID: batchID,
		SubBatches: [][]be.BatchItem{
			{{OriginalPosition: 0}},
		},
	}
	shares := combineTestShares(batchID, threshold)
	node := &Node{
		cfg:  ConfigFile{N: 4, BMax: 8, Threshold: threshold, Limits: defaultResourceLimits()},
		self: NodeConfig{ID: 0},
		peers: map[uint64]NodeConfig{
			0: {ID: 0}, 1: {ID: 1}, 2: {ID: 2}, 3: {ID: 3},
		},
		nodeIDs: []uint64{0, 1, 2, 3},
		slotState: &slotState{
			planned:             true,
			shareGenerationDone: true,
			plan:                plan,
			shareCandidates:     make(map[int]*operatorShareCandidates),
		},
	}
	setCombineTestShares(node, shares)
	return node
}

func combineTestShares(batchID [32]byte, count int) []be.DecryptionShare {
	shares := make([]be.DecryptionShare, count)
	suite := newSuite()
	for i := range shares {
		shares[i] = be.DecryptionShare{OperatorID: i, BatchID: batchID, SubBatchID: 0, Share: &share.PubShare{I: uint32(i), V: suite.G1().Point().Base()}}
	}
	return shares
}

func setCombineTestShares(node *Node, shares []be.DecryptionShare) {
	node.shareCandidates = make(map[int]*operatorShareCandidates)
	for _, candidate := range shares {
		encoded, _ := candidate.Share.V.MarshalBinary()
		candidates := node.shareCandidates[candidate.OperatorID]
		if candidates == nil {
			candidates = &operatorShareCandidates{
				batchID:  candidate.BatchID,
				batchSet: true,
				shares:   make(map[int]retainedShare),
			}
			node.shareCandidates[candidate.OperatorID] = candidates
		}
		candidates.shares[candidate.SubBatchID] = retainedShare{value: candidate, encoded: encoded, state: shareProven}
	}
}
