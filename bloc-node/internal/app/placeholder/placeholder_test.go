package placeholder

import (
	"bytes"
	"encoding/hex"
	"math/big"
	"os"
	"strings"
	"testing"

	"github.com/ethereum/go-ethereum/common"
	"github.com/ethereum/go-ethereum/core/types"
)

func request() Request {
	return Request{
		Slot: 100, Nonce: 7, TargetHash: common.HexToHash("0xabc"), TargetGas: 200_000,
		FeePerGas: big.NewInt(10_000_000_000), Ciphertext: bytes.Repeat([]byte{1}, 600),
	}
}

func signTx(t *testing.T, tx types.TxData) []byte {
	t.Helper()
	key, _, err := DemoKey("alice")
	if err != nil {
		t.Fatal(err)
	}
	raw, err := types.MustSignNewTx(key, types.LatestSignerForChainID(big.NewInt(1337)), tx).MarshalBinary()
	if err != nil {
		t.Fatal(err)
	}
	return raw
}

func TestParseReadsEverythingFromTheSignedBytes(t *testing.T) {
	key, alice, err := DemoKey("alice")
	if err != nil {
		t.Fatal(err)
	}
	want := request()
	raw, err := Sign(want, key)
	if err != nil {
		t.Fatal(err)
	}
	got, err := Parse(raw, 100, 0)
	if err != nil {
		t.Fatal(err)
	}
	from, err := got.Sender()
	if err != nil || from != alice {
		t.Fatalf("sender = %s, %v, want %s", from, err, alice)
	}
	if got.Slot != 100 || got.Nonce != 7 || got.TargetHash != want.TargetHash || got.TargetGas != 200_000 || got.Gas != 200_000 ||
		got.FeePerGas.Cmp(want.FeePerGas) != 0 || !bytes.Equal(got.Ciphertext, want.Ciphertext) {
		t.Fatalf("unexpected placeholder: %+v", got)
	}
	// 200,000 gas at 10 gwei.
	if got.Penalty.String() != "2000000000000000" {
		t.Fatalf("penalty = %s", got.Penalty)
	}
}

// A 21,000-gas transfer still needs a placeholder big enough for its calldata,
// and either transaction may end up in the block.
func TestParseReservesGasForThePlaceholderItself(t *testing.T) {
	small := request()
	small.TargetGas = 21_000
	unsigned := Unsigned(small)
	got, err := Parse(signTx(t, unsigned), 100, 0)
	if err != nil {
		t.Fatal(err)
	}
	if unsigned.Gas <= 21_000 || got.Gas != unsigned.Gas {
		t.Fatalf("reserved %d gas for a placeholder that needs %d", got.Gas, unsigned.Gas)
	}
}

func TestParseRejectsPlaceholdersThatCannotCharge(t *testing.T) {
	other := common.HexToAddress("0x1")
	tooBig := new(big.Int).Lsh(big.NewInt(1), 256)
	for name, test := range map[string]struct {
		change func(*types.DynamicFeeTx)
		want   string
	}{
		"penalty below the reserved gas": {func(tx *types.DynamicFeeTx) { tx.Value.Sub(tx.Value, big.NewInt(1)) }, "penalty"},
		"penalty covers only the real transaction": {func(tx *types.DynamicFeeTx) {
			tx.Gas = 300_000
		}, "penalty"},
		"another recipient":      {func(tx *types.DynamicFeeTx) { tx.To = &other }, "penalty contract"},
		"contract creation":      {func(tx *types.DynamicFeeTx) { tx.To = nil }, "penalty contract"},
		"another slot":           {func(tx *types.DynamicFeeTx) { tx.Data[len(selector)+wordSize-1]++ }, "slot"},
		"slot above 64 bits":     {func(tx *types.DynamicFeeTx) { tx.Data[len(selector)]++ }, "slot"},
		"gas above 64 bits":      {func(tx *types.DynamicFeeTx) { tx.Data[len(selector)+2*wordSize]++ }, "gas"},
		"no gas for the target":  {func(tx *types.DynamicFeeTx) { clear(tx.Data[len(selector)+2*wordSize : headerSize]) }, "gas"},
		"gas below the calldata": {func(tx *types.DynamicFeeTx) { tx.Gas = 21_000 }, "gas"},
		"tip above the fee":      {func(tx *types.DynamicFeeTx) { tx.GasTipCap = new(big.Int).Add(tx.GasFeeCap, big.NewInt(1)) }, "tip"},
		"oversized penalty":      {func(tx *types.DynamicFeeTx) { tx.Value = tooBig }, "256 bits"},
		"no ciphertext":          {func(tx *types.DynamicFeeTx) { tx.Data = tx.Data[:headerSize] }, "not a placeholder"},
		"other calldata":         {func(tx *types.DynamicFeeTx) { tx.Data[0]++ }, "not a placeholder"},
		"access list":            {func(tx *types.DynamicFeeTx) { tx.AccessList = types.AccessList{{Address: other}} }, "access list"},
	} {
		t.Run(name, func(t *testing.T) {
			tx := Unsigned(request())
			test.change(tx)
			if _, err := Parse(signTx(t, tx), 100, 0); err == nil || !strings.Contains(err.Error(), test.want) {
				t.Fatalf("error = %v, want one containing %q", err, test.want)
			}
		})
	}
}

// When fees are low, the reserved gas alone would make garbage almost free.
func TestParseRequiresTheMinimumPenalty(t *testing.T) {
	const minimum = 1_000_000 // 0.001 ETH
	cheap := request()
	cheap.FeePerGas = big.NewInt(100_000_000) // 0.1 gwei, so 200,000 gas cost 0.00002 ETH
	if _, err := Parse(signTx(t, Unsigned(cheap)), 100, minimum); err == nil || !strings.Contains(err.Error(), "penalty") {
		t.Fatalf("error = %v, want one about the penalty", err)
	}
	cheap.MinPenaltyGwei = minimum
	unsigned := Unsigned(cheap)
	got, err := Parse(signTx(t, unsigned), 100, minimum)
	if err != nil {
		t.Fatal(err)
	}
	if got.Penalty.String() != "1000000000000000" {
		t.Fatalf("penalty = %s, want 0.001 ETH", got.Penalty)
	}
	unsigned.Value.Sub(unsigned.Value, big.NewInt(1))
	if _, err := Parse(signTx(t, unsigned), 100, minimum); err == nil {
		t.Fatal("penalty one wei below the minimum accepted")
	}
}

// The reserved gas still sets the penalty when it costs more than the minimum.
func TestMinimumPenaltyDoesNotReplaceTheGasPenalty(t *testing.T) {
	const minimum = 1_000_000
	expensive := request() // 0.002 ETH
	expensive.MinPenaltyGwei = minimum
	unsigned := Unsigned(expensive)
	if unsigned.Value.String() != "2000000000000000" {
		t.Fatalf("penalty = %s, want 0.002 ETH", unsigned.Value)
	}
	unsigned.Value.Sub(unsigned.Value, big.NewInt(1))
	if _, err := Parse(signTx(t, unsigned), 100, minimum); err == nil {
		t.Fatal("penalty below the reserved gas accepted")
	}
}

func TestParseRejectsOtherTransactionTypesAndChains(t *testing.T) {
	tx := Unsigned(request())
	legacy := signTx(t, &types.LegacyTx{Gas: tx.Gas, GasPrice: tx.GasFeeCap, To: tx.To, Value: tx.Value, Data: tx.Data})
	if _, err := Parse(legacy, 100, 0); err == nil || !strings.Contains(err.Error(), "type") {
		t.Fatalf("legacy error = %v", err)
	}
	key, _, _ := DemoKey("alice")
	tx.ChainID = big.NewInt(1)
	mainnet, _ := types.MustSignNewTx(key, types.LatestSignerForChainID(tx.ChainID), tx).MarshalBinary()
	if _, err := Parse(mainnet, 100, 0); err == nil || !strings.Contains(err.Error(), "chain") {
		t.Fatalf("other chain error = %v", err)
	}
	if _, err := Parse(append(signTx(t, Unsigned(request())), 0), 100, 0); err == nil {
		t.Fatal("trailing bytes accepted")
	}
}

// The mempool service signs this placeholder in its own tests.
func TestParseAcceptsTheMempoolServicesPlaceholder(t *testing.T) {
	encoded, err := os.ReadFile("testdata/mempool-placeholder.hex")
	if err != nil {
		t.Fatal(err)
	}
	raw, err := hex.DecodeString(strings.TrimSpace(string(encoded)))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := Parse(raw, 9, 1_000_001); err == nil {
		t.Fatal("penalty below a higher minimum accepted")
	}
	got, err := Parse(raw, 9, 1_000_000)
	if err != nil {
		t.Fatal(err)
	}
	if got.TargetHash != common.HexToHash("0xabc") || got.TargetGas != 200_000 || got.FeePerGas.Int64() != 7 ||
		got.Penalty.Int64() != 1_000_000_000_000_000 || string(got.Ciphertext) != "ciphertext" {
		t.Fatalf("unexpected placeholder: %+v", got)
	}
}
