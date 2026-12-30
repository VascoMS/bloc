package mempool

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"math/big"
	"strings"
)

var placeholderSelector = []byte{0x70, 0x68, 0x6c, 0x64} // "phld"

// placeholderHeaderSize covers the selector and the slot, target hash, and
// target gas words that precede the ciphertext.
const placeholderHeaderSize = 4 + 3*32

// DefaultMinPenaltyGwei is 0.001 ETH, the default that bloc-node uses.
const DefaultMinPenaltyGwei = 1_000_000

func ClassifyAndParse(tx *Transaction) {
	tx.Kind = TxKindPlaintext
	tx.Placeholder = nil

	p, err := ParsePlaceholderCalldata(tx.Input)
	if err != nil {
		return
	}
	tx.Kind = TxKindPlaceholder
	tx.Placeholder = p
	tx.TargetTxHash = p.CommitmentHex
	tx.EncryptedPayloadHex = p.EncryptedPayloadHex
	tx.EncryptedPayloadHash = p.EncryptedPayloadHash
	tx.PlaceholderTxHash = tx.Hash
	tx.PlaceholderCalldataBytes = p.CalldataBytes
	// Either transaction may end up in the block, so the entry needs the larger.
	tx.Gas = max(tx.Gas, p.RequestedGas)
}

func ParsePlaceholderCalldata(input string) (*PlaceholderData, error) {
	hexInput := strings.TrimPrefix(strings.ToLower(strings.TrimSpace(input)), "0x")
	if len(hexInput) == 0 {
		return nil, fmt.Errorf("empty calldata")
	}
	b, err := hex.DecodeString(hexInput)
	if err != nil {
		return nil, fmt.Errorf("invalid calldata hex: %w", err)
	}
	if len(b) <= placeholderHeaderSize {
		return nil, fmt.Errorf("calldata too short")
	}
	if !bytesEqual(b[:4], placeholderSelector) {
		return nil, fmt.Errorf("not a placeholder selector")
	}

	slot := new(big.Int).SetBytes(b[4:36])
	if !slot.IsUint64() {
		return nil, fmt.Errorf("target slot does not fit uint64")
	}
	commitment := b[36:68]
	gas := new(big.Int).SetBytes(b[68:placeholderHeaderSize])
	if !gas.IsUint64() {
		return nil, fmt.Errorf("requested gas does not fit uint64")
	}

	return &PlaceholderData{
		Slot:                 slot.Uint64(),
		CommitmentHex:        "0x" + hex.EncodeToString(commitment),
		RequestedGas:         gas.Uint64(),
		EncryptedPayloadHex:  "0x" + hex.EncodeToString(b[placeholderHeaderSize:]),
		EncryptedPayloadHash: "0x" + hashHex(b[placeholderHeaderSize:]),
		CalldataBytes:        len(b),
	}, nil
}

func hashHex(data []byte) string {
	h := sha256.Sum256(data)
	return hex.EncodeToString(h[:])
}

func bytesEqual(a, b []byte) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if a[i] != b[i] {
			return false
		}
	}
	return true
}
