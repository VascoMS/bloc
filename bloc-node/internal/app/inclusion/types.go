package inclusion

import (
	"bloc-node/internal/app/placeholder"
	"github.com/ethereum/go-ethereum/common"
)

// InclusionList is one operator's ACS proposal for a slot. Each item is a signed
// placeholder transaction, which every node decodes and checks for itself.
type InclusionList struct {
	Slot       uint64   `json:"slot"`
	OperatorID uint64   `json:"operator_id"`
	Items      [][]byte `json:"items"`
	Hash       string   `json:"hash"`
}

// AgreedInclusionSet is the canonical set of inclusion lists output by ACS.
type AgreedInclusionSet struct {
	Slot       uint64          `json:"slot"`
	Lists      []InclusionList `json:"lists"`
	Hash       string          `json:"hash"`
	TotalItems int             `json:"total_items"`
}

// SelectedPlaceholder is a placeholder with a checked signature.
type SelectedPlaceholder struct {
	placeholder.Placeholder
	Hash string
	From common.Address
}

// MergedEncryptedSet is the deterministic post-ACS encrypted prefix selected
// under the configured blockspace limits.
type MergedEncryptedSet struct {
	Slot         uint64
	Items        []SelectedPlaceholder
	Hash         string
	SelectedGas  uint64
	SkippedItems int
}

// BlockspaceConfig limits how much decrypted transaction material a slot may
// output. These limits are applied after ACS decides the set of inclusion lists.
type BlockspaceConfig struct {
	MaxDecryptedGas uint64 `json:"max_decrypted_gas,omitempty"`
	MaxDecryptedTxs int    `json:"max_decrypted_txs,omitempty"`
	DefaultTxGas    uint64 `json:"default_tx_gas,omitempty"`
	// MinPenaltyGwei is the least ETH a placeholder must pay when it stays in the
	// block. Every operator must use the same value, or their batches differ.
	MinPenaltyGwei uint64 `json:"min_penalty_gwei,omitempty"`
}
