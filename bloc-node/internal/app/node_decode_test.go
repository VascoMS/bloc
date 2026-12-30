package app

import (
	"bytes"
	"fmt"
	"math/big"
	"net/http"
	"net/http/httptest"
	"runtime"
	"strings"
	"testing"

	"bloc-node/internal/app/inclusion"
	"bloc-node/internal/app/placeholder"
	"btd/be"
	"github.com/anthdm/hbbft"
)

func TestNodeRecordsDecodeWorkers(t *testing.T) {
	previous := runtime.GOMAXPROCS(2)
	t.Cleanup(func() { runtime.GOMAXPROCS(previous) })

	t.Run("successful ciphertexts", func(t *testing.T) {
		node, batches := decodeMetricsTestNode(t, 2)

		node.handleACSOutput(&hbbft.SlotOutput{Slot: 1, OrderedBatches: batches})

		if node.metrics.DecodeWorkersConfigured != 2 {
			t.Fatal("configured decode workers not recorded")
		}
		if node.metrics.DecodeWorkersEffective != 2 {
			t.Fatal("effective decode workers not recorded")
		}
	})

	t.Run("empty merged set", func(t *testing.T) {
		node, batches := decodeMetricsTestNode(t, 0)

		node.handleACSOutput(&hbbft.SlotOutput{Slot: 1, OrderedBatches: batches})

		if node.metrics.DecodeWorkersConfigured != 2 {
			t.Fatal("configured decode workers not recorded")
		}
		if node.metrics.DecodeWorkersEffective != 0 {
			t.Fatal("effective decode workers not recorded for empty merged set")
		}
	})
}

func decodeMetricsTestNode(t *testing.T, ciphertexts int) (*Node, []hbbft.AcceptedBatch) {
	t.Helper()
	btd := be.NewBTDFromSeed(newSuite(), 8, bytes.Repeat([]byte{0x42}, 32))
	shares, publicKey := btd.KeyGen(4, 3)
	cluster := be.NewClusterBTE(btd, publicKey, shares)
	limits := defaultResourceLimits()
	limits.MaxDecodeWorkers = 2
	node := &Node{
		cfg: ConfigFile{
			N: 4, BMax: 8, Threshold: 3, Slot: 1,
			Limits: limits,
		},
		self:    NodeConfig{ID: 0},
		nodeIDs: []uint64{0, 1, 2, 3},
		cluster: cluster,
		secret:  cluster.Shares[0],
		faults:  FaultConfig{WithholdShare: true},
	}
	node.slotState = node.newSlotState(1)
	t.Cleanup(func() { node.slot.Close() })

	items := make([][]byte, ciphertexts)
	for i := range items {
		var err error
		if items[i], _, err = node.signPlaceholder(fmt.Appendf(nil, "tx-%d", i), i, 21_000, big.NewInt(1)); err != nil {
			t.Fatalf("sign placeholder %d: %v", i, err)
		}
	}
	encodedList, err := inclusion.EncodeList(InclusionList{Slot: 1, OperatorID: 0, Items: items})
	if err != nil {
		t.Fatalf("encode inclusion list: %v", err)
	}
	return node, []hbbft.AcceptedBatch{{ProposerID: 0, Batch: encodedList}}
}

func TestHandleACSOutputUsesConfiguredShareWorkers(t *testing.T) {
	previous := runtime.GOMAXPROCS(2)
	t.Cleanup(func() { runtime.GOMAXPROCS(previous) })
	node, batches := decodeMetricsTestNode(t, 4)
	node.faults = FaultConfig{}
	node.nodeIDs = []uint64{0}
	node.peers = map[uint64]NodeConfig{0: {ID: 0}}
	node.suite = newSuite()
	node.cfg.Limits.MaxShareWorkers = 2

	node.handleACSOutput(&hbbft.SlotOutput{Slot: 1, OrderedBatches: batches})

	if node.failure != nil {
		t.Fatalf("slot failed: %+v", node.failure)
	}
	if !node.shareGenerationDone {
		t.Fatal("share generation did not complete")
	}
	if got, want := node.metrics.SharesGenerated, len(node.plan.SubBatches); got != want || want < 2 {
		t.Fatalf("generated shares = %d, want %d", got, want)
	}
	if node.metrics.ShareWorkersConfigured != 2 || node.metrics.ShareWorkersEffective != 2 {
		t.Fatalf("share workers = %d/%d, want 2/2", node.metrics.ShareWorkersConfigured, node.metrics.ShareWorkersEffective)
	}
}

// The node stands in for the user's wallet, so a submitted transaction must pass
// the checks every other node makes.
func TestSubmittedTransactionBecomesAValidPlaceholder(t *testing.T) {
	node, _ := decodeMetricsTestNode(t, 0)
	node.phase = slotPrepared
	node.seenPending = map[string]bool{}
	node.cfg.Blockspace.MinPenaltyGwei = defaultMinPenaltyGwei
	raw, summary := demoTx(t, "submitted")
	submit := func(body string) int {
		request := httptest.NewRequest(http.MethodPost, "/tx", strings.NewReader(body))
		request.Header.Set("content-type", "application/json")
		response := httptest.NewRecorder()
		node.handleSubmitTx(response, request)
		return response.Code
	}
	body := fmt.Sprintf(`{"raw_tx":"0x%x","effective_fee_per_gas_wei":"7"}`, raw)
	if code := submit(body); code != http.StatusOK {
		t.Fatalf("submit status = %d", code)
	}
	if code := submit(body); code != http.StatusOK || len(node.pending) != 1 {
		t.Fatalf("resubmission: status %d, %d pending placeholders, want 1", code, len(node.pending))
	}
	if code := submit(fmt.Sprintf(`{"raw_tx":"0x%x","effective_fee_per_gas_wei":"-1"}`, raw)); code != http.StatusBadRequest {
		t.Fatalf("negative fee status = %d", code)
	}

	list, err := node.buildInclusionList()
	if err != nil || len(list.Items) != 1 {
		t.Fatalf("listed %d placeholders: %v", len(list.Items), err)
	}
	got, err := placeholder.Parse(list.Items[0], 1, defaultMinPenaltyGwei)
	if err != nil {
		t.Fatal(err)
	}
	if got.TargetHash.Hex() != summary.Hash || got.TargetGas != summary.Gas || got.FeePerGas.Int64() != 7 {
		t.Fatalf("placeholder promises %s with %d gas, want %s with %d", got.TargetHash, got.TargetGas, summary.Hash, summary.Gas)
	}
}
