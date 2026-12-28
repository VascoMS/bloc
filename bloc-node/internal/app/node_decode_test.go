package app

import (
	"bytes"
	"fmt"
	"runtime"
	"testing"

	"bloc-node/internal/app/inclusion"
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

	items := make([]EncryptedPlaceholder, ciphertexts)
	for i := range items {
		ciphertext, err := cluster.EncryptTx([]byte(fmt.Sprintf("tx-%d", i)), i)
		if err != nil {
			t.Fatalf("encrypt ciphertext %d: %v", i, err)
		}
		encoded, err := ciphertext.MarshalBinary()
		if err != nil {
			t.Fatalf("encode ciphertext %d: %v", i, err)
		}
		items[i] = EncryptedPlaceholder{
			Ciphertext:            encoded,
			Gas:                   21_000,
			EffectiveFeePerGasWei: "1",
			From:                  fmt.Sprintf("0x%040x", i+1),
			Nonce:                 uint64(i),
			Kind:                  "placeholder",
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
