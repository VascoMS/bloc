// Package placeholder reads and builds placeholders: the ordinary signed
// Ethereum transactions that carry encrypted transactions through the public
// mempool. A placeholder pays a penalty to a fixed contract, so it costs its
// sender ETH whenever the encrypted transaction cannot replace it.
package placeholder

import (
	"crypto/ecdsa"
	"crypto/sha256"
	"encoding/binary"
	"errors"
	"fmt"
	"math/big"

	"github.com/ethereum/go-ethereum/common"
	"github.com/ethereum/go-ethereum/core/types"
	ethcrypto "github.com/ethereum/go-ethereum/crypto"
	"github.com/ethereum/go-ethereum/params"
)

// The calldata is the selector "phld", three 32-byte words (target slot, hash of
// the encrypted transaction, gas limit of the encrypted transaction), and the
// ciphertext.
const (
	selector   = "phld"
	wordSize   = 32
	headerSize = len(selector) + 3*wordSize
)

var (
	chainID = big.NewInt(1337)
	signer  = types.LatestSignerForChainID(chainID)
	// PenaltyContract receives the penalty. The contract itself is designed but
	// not built, so this address is a stand-in.
	PenaltyContract = common.HexToAddress("0x00000000000000000000000000000000b10c0001")
)

// Placeholder is a decoded placeholder. Every field is read from the signed
// bytes, so nobody but the sender can choose them.
type Placeholder struct {
	SignedTx   []byte
	Nonce      uint64
	Slot       uint64
	TargetHash common.Hash
	TargetGas  uint64
	// Gas is the space reserved in the block: enough for either transaction.
	Gas       uint64
	FeePerGas *big.Int
	Penalty   *big.Int
	// Ciphertext aliases the decoded calldata and must not be modified.
	Ciphertext []byte

	tx *types.Transaction
}

// Parse decodes a placeholder and checks that it can charge its sender in the
// given slot. It does not recover the sender, which costs far more than every
// other check together, and cannot check that the account holds enough ETH.
func Parse(signedTx []byte, slot, minPenaltyGwei uint64) (Placeholder, error) {
	tx := new(types.Transaction)
	if err := tx.UnmarshalBinary(signedTx); err != nil {
		return Placeholder{}, fmt.Errorf("decode placeholder: %w", err)
	}
	if tx.Type() != types.DynamicFeeTxType {
		return Placeholder{}, fmt.Errorf("placeholder has transaction type %d, expected %d", tx.Type(), types.DynamicFeeTxType)
	}
	if tx.ChainId().Cmp(chainID) != 0 {
		return Placeholder{}, fmt.Errorf("placeholder is for chain %s, expected %s", tx.ChainId(), chainID)
	}
	if tx.To() == nil || *tx.To() != PenaltyContract {
		return Placeholder{}, errors.New("placeholder does not pay the penalty contract")
	}
	if len(tx.AccessList()) > 0 {
		return Placeholder{}, errors.New("placeholder has an access list")
	}
	fee, value := tx.GasFeeCap(), tx.Value()
	if fee.BitLen() > 256 || value.BitLen() > 256 {
		return Placeholder{}, errors.New("placeholder fee or penalty exceeds 256 bits")
	}
	if tx.GasTipCap().Cmp(fee) > 0 {
		return Placeholder{}, errors.New("placeholder tip exceeds its maximum fee")
	}
	data := tx.Data()
	if len(data) <= headerSize || string(data[:len(selector)]) != selector {
		return Placeholder{}, errors.New("transaction is not a placeholder")
	}
	words := data[len(selector):headerSize]
	targetSlot := new(big.Int).SetBytes(words[:wordSize])
	if !targetSlot.IsUint64() || targetSlot.Uint64() != slot {
		return Placeholder{}, fmt.Errorf("placeholder targets slot %s, expected %d", targetSlot, slot)
	}
	targetGas := new(big.Int).SetBytes(words[2*wordSize:])
	if !targetGas.IsUint64() || targetGas.Sign() == 0 {
		return Placeholder{}, fmt.Errorf("placeholder reserves invalid gas %s", targetGas)
	}
	if minimum := minimumGas(data); tx.Gas() < minimum {
		return Placeholder{}, fmt.Errorf("placeholder gas limit %d is below the required %d", tx.Gas(), minimum)
	}
	gas := max(tx.Gas(), targetGas.Uint64())
	if minimum := penalty(gas, fee, minPenaltyGwei); value.Cmp(minimum) < 0 {
		return Placeholder{}, fmt.Errorf("placeholder penalty %s is below the required %s", value, minimum)
	}
	return Placeholder{
		SignedTx:   signedTx,
		Nonce:      tx.Nonce(),
		Slot:       slot,
		TargetHash: common.BytesToHash(words[wordSize : 2*wordSize]),
		TargetGas:  targetGas.Uint64(),
		Gas:        gas,
		FeePerGas:  fee,
		Penalty:    value,
		Ciphertext: data[headerSize:],
		tx:         tx,
	}, nil
}

// Hash is the placeholder's Ethereum transaction hash.
func (p Placeholder) Hash() common.Hash { return p.tx.Hash() }

// Sender recovers the account that signed the placeholder.
func (p Placeholder) Sender() (common.Address, error) {
	from, err := types.Sender(signer, p.tx)
	if err != nil {
		return common.Address{}, fmt.Errorf("recover placeholder sender: %w", err)
	}
	return from, nil
}

// Request describes the placeholder a user signs for one encrypted transaction.
type Request struct {
	Slot       uint64
	Nonce      uint64
	TargetHash common.Hash
	TargetGas  uint64
	FeePerGas  *big.Int
	// MinPenaltyGwei is the least penalty the operators accept.
	MinPenaltyGwei uint64
	Ciphertext     []byte
}

// Sign builds a placeholder that reserves enough gas for either transaction and
// pays the matching penalty.
func Sign(request Request, key *ecdsa.PrivateKey) ([]byte, error) {
	tx := Unsigned(request)
	signed, err := types.SignNewTx(key, signer, tx)
	if err != nil {
		return nil, fmt.Errorf("sign placeholder: %w", err)
	}
	return signed.MarshalBinary()
}

// Unsigned returns the transaction that Sign signs.
func Unsigned(request Request) *types.DynamicFeeTx {
	data := make([]byte, headerSize, headerSize+len(request.Ciphertext))
	copy(data, selector)
	binary.BigEndian.PutUint64(data[len(selector)+wordSize-8:], request.Slot)
	copy(data[len(selector)+wordSize:], request.TargetHash[:])
	binary.BigEndian.PutUint64(data[headerSize-8:], request.TargetGas)
	data = append(data, request.Ciphertext...)
	gas := minimumGas(data)
	fee := new(big.Int)
	if request.FeePerGas != nil {
		fee.Set(request.FeePerGas)
	}
	to := PenaltyContract
	return &types.DynamicFeeTx{
		ChainID:   chainID,
		Nonce:     request.Nonce,
		GasTipCap: new(big.Int).Div(fee, big.NewInt(10)),
		GasFeeCap: fee,
		Gas:       gas,
		To:        &to,
		Value:     penalty(max(gas, request.TargetGas), fee, request.MinPenaltyGwei),
		Data:      data,
	}
}

// penalty prices the reserved gas at the maximum fee. The minimum applies when
// fees are so low that this would make garbage almost free.
func penalty(gas uint64, fee *big.Int, minPenaltyGwei uint64) *big.Int {
	price := new(big.Int).Mul(new(big.Int).SetUint64(gas), fee)
	minimum := new(big.Int).Mul(new(big.Int).SetUint64(minPenaltyGwei), big.NewInt(params.GWei))
	if price.Cmp(minimum) < 0 {
		return minimum
	}
	return price
}

// minimumGas is the least gas limit Ethereum accepts for this calldata (the
// EIP-7623 floor).
func minimumGas(data []byte) uint64 {
	tokens := uint64(0)
	for _, value := range data {
		if value == 0 {
			tokens++
		} else {
			tokens += 4
		}
	}
	return 21_000 + 10*tokens
}

// DemoKey derives a fixed test account from a label. Demo accounts hold no funds
// and their keys are public.
func DemoKey(label string) (*ecdsa.PrivateKey, common.Address, error) {
	for attempt := range 256 {
		seed := sha256.Sum256(fmt.Appendf(nil, "bloc-demo-placeholder-%s-%d", label, attempt))
		key, err := ethcrypto.ToECDSA(seed[:])
		if err == nil {
			return key, ethcrypto.PubkeyToAddress(key.PublicKey), nil
		}
	}
	return nil, common.Address{}, fmt.Errorf("could not derive a demo key for %q", label)
}
