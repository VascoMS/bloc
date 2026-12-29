package inclusion

import (
	"encoding/json"
	"math/big"
	"strings"
	"testing"

	"mempool-il/internal/mempool"
)

func TestBuilderExposesMockPlaceholderMetadataWithoutRawTarget(t *testing.T) {
	builder := NewBuilder(Config{MaxTransactions: 4, MaxGas: 1_000_000})
	list := builder.Build(mempool.Snapshot{Transactions: []mempool.Transaction{{
		Hash:                     "0xplaceholder",
		From:                     "0xabc",
		Nonce:                    1,
		Gas:                      50_000,
		GasPriceWei:              big.NewInt(100),
		Kind:                     mempool.TxKindPlaceholder,
		Input:                    "0x70686c64",
		RawTx:                    "0xraw-target-tx",
		TargetTxHash:             "0xtarget",
		TargetTxType:             2,
		TargetTxSizeBytes:        180,
		EncryptedPayloadHex:      "0xencrypted",
		EncryptedPayloadHash:     "0xencryptedhash",
		PlaceholderTxHash:        "0xplaceholder",
		PlaceholderTxRaw:         "0x02signed",
		PlaceholderCalldataBytes: 100,
		PlaceholderGasEstimate:   52_000,
	}}})
	if len(list.Items) != 1 {
		t.Fatalf("items = %d, want 1", len(list.Items))
	}
	item := list.Items[0]
	if item.SignedPlaceholderHex != "0x02signed" || item.TargetTxHash != "0xtarget" {
		t.Fatalf("missing mock placeholder metadata: %+v", item)
	}
	encoded, _ := json.Marshal(item)
	if strings.Contains(string(encoded), "raw_tx") || strings.Contains(string(encoded), "raw-target-tx") {
		t.Fatalf("inclusion item exposed raw transaction material: %s", encoded)
	}
}

// A node cannot use a placeholder without its signed bytes.
func TestBuilderLeavesOutPlaceholdersWithoutSignedBytes(t *testing.T) {
	list := NewBuilder(Config{}).Build(mempool.Snapshot{Transactions: []mempool.Transaction{
		{Hash: "0x1", Gas: 21_000, Kind: mempool.TxKindPlaceholder},
		{Hash: "0x2", Gas: 21_000, Kind: mempool.TxKindPlaintext},
	}})
	if len(list.Items) != 1 || list.Items[0].Hash != "0x2" {
		t.Fatalf("items = %+v", list.Items)
	}
}
