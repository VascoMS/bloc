package inclusion

import (
	"bytes"
	"fmt"
	"math/big"
	"math/rand"
	"slices"
	"testing"

	"bloc-node/internal/app/placeholder"
	"github.com/ethereum/go-ethereum/core/types"
)

const (
	garbageKind = "garbage"
	// placeGas covers a test placeholder's own gas, so reserved gas equals it.
	placeGas = 30_000
)

func entry(kind string, id int, gas uint64, fee int) []byte {
	return entryAt(1, kind, id, gas, fee)
}

func entryAt(slot uint64, kind string, id int, gas uint64, fee int) []byte {
	return signedBy(fmt.Sprintf("%s-%d", kind, id), placeholder.Request{
		Slot: slot, TargetGas: gas, FeePerGas: big.NewInt(int64(fee)), Ciphertext: []byte(fmt.Sprintf("%s-%d", kind, id)),
	})
}

func signedBy(account string, request placeholder.Request) []byte {
	key, _, err := placeholder.DemoKey(account)
	if err != nil {
		panic(err)
	}
	signed, err := placeholder.Sign(request, key)
	if err != nil {
		panic(err)
	}
	return signed
}

// forge changes one signed field and keeps the original signature.
func forge(t *testing.T, signed []byte, change func(*types.DynamicFeeTx)) []byte {
	t.Helper()
	var tx types.Transaction
	if err := tx.UnmarshalBinary(signed); err != nil {
		t.Fatal(err)
	}
	inner := &types.DynamicFeeTx{
		ChainID: tx.ChainId(), Nonce: tx.Nonce(), GasTipCap: tx.GasTipCap(), GasFeeCap: tx.GasFeeCap(),
		Gas: tx.Gas(), To: tx.To(), Value: tx.Value(), Data: bytes.Clone(tx.Data()),
	}
	inner.V, inner.R, inner.S = tx.RawSignatureValues()
	change(inner)
	forged, err := types.NewTx(inner).MarshalBinary()
	if err != nil {
		t.Fatal(err)
	}
	return forged
}

// raiseFee claims a higher fee, with a penalty that matches it.
func raiseFee(tx *types.DynamicFeeTx) {
	tx.GasFeeCap = big.NewInt(1_000_000)
	tx.Value = new(big.Int).Lsh(big.NewInt(1), 100)
}

func entries(kind string, first, count int, gas uint64, fee int) [][]byte {
	return entriesAt(1, kind, first, count, gas, fee)
}

func entriesAt(slot uint64, kind string, first, count int, gas uint64, fee int) [][]byte {
	out := make([][]byte, count)
	for i := range out {
		out[i] = entryAt(slot, kind, first+i, gas, fee+i)
	}
	return out
}

func listsOf(items ...[][]byte) []InclusionList {
	out := make([]InclusionList, len(items))
	for i := range items {
		out[i] = InclusionList{Slot: 1, OperatorID: uint64(i), Items: items[i]}
	}
	return out
}

func tally(merged MergedEncryptedSet) (honest, garbage int, garbageGas uint64) {
	for _, item := range merged.Items {
		if bytes.HasPrefix(item.Ciphertext, []byte(garbageKind)) {
			garbage++
			garbageGas += item.Gas
		} else {
			honest++
		}
	}
	return honest, garbage, garbageGas
}

func requireHashes(t *testing.T, merged MergedEncryptedSet, want ...[]byte) {
	t.Helper()
	if len(merged.Items) != len(want) {
		t.Fatalf("selected %d items, want %d: %+v", len(merged.Items), len(want), merged.Items)
	}
	for i := range want {
		if !bytes.Equal(merged.Items[i].SignedTx, want[i]) {
			t.Fatalf("item %d = %q is not the wanted entry", i, merged.Items[i].Ciphertext)
		}
	}
}

func TestMergeLimitsFeeFloodingToCorruptShares(t *testing.T) {
	const bmax = 512
	for _, faults := range []int{1, 2, 3} {
		nodes := 3*faults + 1
		for _, accepted := range []int{nodes - faults, nodes} {
			t.Run(fmt.Sprintf("n%d-accepted%d", nodes, accepted), func(t *testing.T) {
				var items [][][]byte
				for operator := 0; operator < accepted; operator++ {
					if operator < faults {
						items = append(items, entries(garbageKind, operator*bmax, bmax, placeGas, 1_000_000))
					} else {
						items = append(items, entries("honest", operator*bmax, bmax, placeGas, 1))
					}
				}
				honest, garbage, _ := tally(Merge(1, listsOf(items...), BlockspaceConfig{}, bmax, 1))
				share := (bmax + accepted - 1) / accepted
				if garbage > faults*share {
					t.Fatalf("garbage took %d places, corrupt shares allow %d", garbage, faults*share)
				}
				if honest+garbage != bmax {
					t.Fatalf("busy batch has %d items, want %d", honest+garbage, bmax)
				}
			})
		}
	}
}

func TestMergeSkipsEntryClaimingAllGas(t *testing.T) {
	const gasLimit = 30 * placeGas
	honest := entries("honest", 0, 30, placeGas, 1)
	lists := listsOf([][]byte{entry(garbageKind, 0, gasLimit, 1_000_000)}, honest, honest)

	merged := Merge(1, lists, BlockspaceConfig{MaxDecryptedGas: gasLimit}, 512, 1)

	if honest, garbage, _ := tally(merged); garbage != 0 || honest != 20 {
		t.Fatalf("honest=%d garbage=%d, want both honest shares (20) and no garbage", honest, garbage)
	}
}

func TestMergeDoesNotLendUnusedGas(t *testing.T) {
	const gasLimit = 3_000_000
	var descending [][]byte
	for i := 0; i < 200; i++ {
		descending = append(descending, entry(garbageKind, i, uint64(gasLimit-i*14_000), 1_000_000-i))
	}
	honest := entries("honest", 0, 3, placeGas, 1)

	merged := Merge(1, listsOf(descending, honest, honest), BlockspaceConfig{MaxDecryptedGas: gasLimit}, 512, 1)

	count, _, garbageGas := tally(merged)
	if garbageGas > gasLimit/3 {
		t.Fatalf("garbage claimed %d gas, one share is %d", garbageGas, gasLimit/3)
	}
	if count != 3 {
		t.Fatalf("selected %d honest items, want 3", count)
	}
}

// Changing a signed field does not break the signature, it makes the copy look
// signed by another account. The copy is then a separate entry, limited to its
// own list's places, and never replaces the honest one.
func TestMergeForgedCopiesCannotReplaceHonestEntries(t *testing.T) {
	const bmax = 24
	honest := entries("honest", 0, 16, placeGas, 1)
	copies := make([][]byte, len(honest))
	for i := range copies {
		copies[i] = forge(t, honest[i], raiseFee)
	}

	merged := Merge(1, listsOf(copies, honest, honest), BlockspaceConfig{}, bmax, 1)

	var kept int
	for i, item := range merged.Items {
		_, owner, _ := placeholder.DemoKey(string(item.Ciphertext))
		if isCopy := item.FeePerGas.Cmp(big.NewInt(1_000_000)) == 0; isCopy != (item.From != owner) {
			t.Fatalf("item %d has sender %s, owner %s, copy %t", i, item.From, owner, isCopy)
		} else if !isCopy {
			kept++
		}
	}
	if kept != 16 || len(merged.Items) != bmax {
		t.Fatalf("selected %d honest entries of %d, want all 16 of %d", kept, len(merged.Items), bmax)
	}
}

// Honest operators never list an entry whose signature cannot be recovered. Each
// one uses up a place of the list that offered it, which bounds the checks.
func TestMergeUnsignedEntriesUseUpTheirOwnList(t *testing.T) {
	unsigned := make([][]byte, 6)
	for i := range unsigned {
		unsigned[i] = forge(t, entry(garbageKind, i, placeGas, 100), func(tx *types.DynamicFeeTx) { tx.R = new(big.Int) })
	}
	good := entry(garbageKind, 10, placeGas, 50)
	a, b := entry("honest", 1, placeGas, 9), entry("honest", 2, placeGas, 8)

	merged := Merge(1, listsOf(append(unsigned, good), [][]byte{a, b}), BlockspaceConfig{}, 8, 1)

	requireHashes(t, merged, a, b)
}

func TestMergeSelectsOnePlaceholderPerAccount(t *testing.T) {
	first := signedBy("alice", placeholder.Request{Slot: 1, Nonce: 1, TargetGas: placeGas, FeePerGas: big.NewInt(5), Ciphertext: []byte("a")})
	second := signedBy("alice", placeholder.Request{Slot: 1, Nonce: 2, TargetGas: placeGas, FeePerGas: big.NewInt(9), Ciphertext: []byte("b")})
	bob := signedBy("bob", placeholder.Request{Slot: 1, TargetGas: placeGas, FeePerGas: big.NewInt(1), Ciphertext: []byte("a")})

	merged := Merge(1, listsOf([][]byte{first, second}, [][]byte{first, bob}), BlockspaceConfig{}, 4, 1)

	// Bob reuses Alice's ciphertext, which must not push her entry out.
	requireHashes(t, merged, second, bob)
	if merged.Items[0].From == merged.Items[1].From {
		t.Fatal("accounts were not recovered")
	}
}

func TestMergeSkipsPlaceholdersForAnotherSlot(t *testing.T) {
	right := entry("honest", 1, placeGas, 1)
	merged := Merge(1, listsOf([][]byte{entryAt(2, "honest", 2, placeGas, 9), []byte("malformed"), nil, right}), BlockspaceConfig{}, 4, 1)
	requireHashes(t, merged, right)
}

func TestMergeDoesNotDependOnWorkers(t *testing.T) {
	honest := entries("honest", 0, 150, placeGas, 1)
	forged := [][]byte{honest[149], forge(t, honest[75], raiseFee), forge(t, honest[10], func(tx *types.DynamicFeeTx) { tx.R = new(big.Int) })}
	lists := listsOf(append(entries(garbageKind, 0, 40, placeGas, 50), forged...), honest[:100], honest[50:], honest)
	want := Merge(1, lists, BlockspaceConfig{}, 128, 1)
	for _, workers := range []int{0, 2, 16} {
		if got := Merge(1, lists, BlockspaceConfig{}, 128, workers); got.Hash != want.Hash || got.SkippedItems != want.SkippedItems {
			t.Fatalf("%d workers changed the selection", workers)
		}
	}
}

func TestMergeQuietBatchIsNotInflatedBeyondCorruptShare(t *testing.T) {
	const bmax = 512
	honest := entries("honest", 0, 30, placeGas, 1)
	lists := listsOf(entries(garbageKind, 0, bmax, placeGas, 1_000_000), honest, honest, honest, honest, honest, honest)

	honestCount, garbage, _ := tally(Merge(1, lists, BlockspaceConfig{}, bmax, 1))

	if honestCount != 30 || garbage != 74 {
		t.Fatalf("honest=%d garbage=%d, want 30 and one share of 74", honestCount, garbage)
	}
}

func TestMergeCountsSharedEntryAgainstListWithMostRoom(t *testing.T) {
	honest := func(id, fee int) []byte { return entryAt(3, "honest", id, placeGas, fee) }
	a, b, c, d, e := honest(1, 9), honest(2, 7), honest(3, 5), honest(4, 8), honest(5, 4)
	garbage := entriesAt(3, garbageKind, 0, 6, placeGas, 1000)
	lists := listsOf([][]byte{a, b, c}, [][]byte{a, d, e}, garbage)

	merged := Merge(3, lists, BlockspaceConfig{}, 6, 1)

	requireHashes(t, merged, garbage[5], garbage[4], a, d, b, e)

	// B is only on list 0, so the shared entry S must go to list 1.
	s := honest(6, 6)
	merged = Merge(3, listsOf([][]byte{b, s, c}, [][]byte{s}), BlockspaceConfig{}, 4, 1)
	requireHashes(t, merged, b, s, c)
}

func TestMergeBreaksChargingTiesBySlot(t *testing.T) {
	for slot, winner := range map[uint64]int{2: 3, 3: 2} {
		honest := map[int][]byte{}
		for id, fee := range map[int]int{1: 9, 2: 8, 3: 7} {
			honest[id] = entryAt(slot, "honest", id, placeGas, fee)
		}
		lists := listsOf([][]byte{honest[1], honest[2]}, [][]byte{honest[1], honest[3]})

		requireHashes(t, Merge(slot, lists, BlockspaceConfig{}, 2, 1), honest[1], honest[winner])
	}
}

func TestMergeKeepsFeeOrderForIdenticalLists(t *testing.T) {
	const bmax = 100
	items := entriesAt(5, "honest", 0, 300, placeGas, 1)
	merged := Merge(5, listsOf(items, items, items, items, items, items, items), BlockspaceConfig{}, bmax, 1)

	want := make([][]byte, bmax)
	for i := range want {
		want[i] = items[len(items)-1-i]
	}
	requireHashes(t, merged, want...)
	if merged.SkippedItems != 200 {
		t.Fatalf("skipped %d items, want 200", merged.SkippedItems)
	}
}

func TestMergeIsIndependentOfListOrder(t *testing.T) {
	rng := rand.New(rand.NewSource(1))
	pool := make([][]byte, 80)
	for i := range pool {
		pool[i] = entryAt(9, "honest", i%60, placeGas+uint64(rng.Intn(4))*30000, rng.Intn(5))
	}
	var items [][][]byte
	for operator := 0; operator < 7; operator++ {
		var list [][]byte
		for _, index := range rng.Perm(len(pool))[:40] {
			item := pool[index]
			if operator == 0 && rng.Intn(8) == 0 {
				item = forge(t, item, func(tx *types.DynamicFeeTx) { tx.R = new(big.Int) })
			}
			list = append(list, item)
		}
		items = append(items, list)
	}
	lists := listsOf(items...)
	config := BlockspaceConfig{MaxDecryptedGas: 2_000_000}
	want := Merge(9, lists, config, 48, 1)
	for range 50 {
		rng.Shuffle(len(lists), func(i, j int) { lists[i], lists[j] = lists[j], lists[i] })
		if got := Merge(9, lists, config, 48, 1); got.Hash != want.Hash || got.SkippedItems != want.SkippedItems {
			t.Fatalf("merge depends on list order: %s != %s", got.Hash, want.Hash)
		}
	}
}

// A corrupt operator can list a cheap placeholder that honest operators refuse,
// so every node checks the minimum again while merging.
func TestMinimumPenaltyKeepsCheapPlaceholdersOut(t *testing.T) {
	const minimum = 1_000_000
	cheap := signedBy("mallory", placeholder.Request{Slot: 1, TargetGas: placeGas, FeePerGas: big.NewInt(9), Ciphertext: []byte("a")})
	paying := signedBy("alice", placeholder.Request{Slot: 1, TargetGas: placeGas, FeePerGas: big.NewInt(1), MinPenaltyGwei: minimum, Ciphertext: []byte("b")})

	merged := Merge(1, listsOf([][]byte{cheap}, [][]byte{paying}), BlockspaceConfig{MinPenaltyGwei: minimum}, 4, 1)
	if len(merged.Items) != 1 || !bytes.Equal(merged.Items[0].SignedTx, paying) {
		t.Fatalf("selected %d placeholders, want only the one that pays the minimum", len(merged.Items))
	}
	valid, rejected := KeepValid(1, [][]byte{cheap, paying}, minimum, 1)
	if len(valid) != 1 || !bytes.Equal(valid[0], paying) || len(rejected) != 1 {
		t.Fatalf("listed %d and rejected %d placeholders, want 1 and 1", len(valid), len(rejected))
	}
}

func TestKeepValidListsOnlyWhatOtherNodesAccept(t *testing.T) {
	good := entries("honest", 0, 3, placeGas, 1)
	unsigned := forge(t, entry("honest", 5, placeGas, 1), func(tx *types.DynamicFeeTx) { tx.R = new(big.Int) })
	repeated := signedBy("honest-1", placeholder.Request{Slot: 1, Nonce: 9, TargetGas: placeGas, Ciphertext: []byte("x")})

	items := [][]byte{good[0], []byte("malformed"), good[1], unsigned, entryAt(2, "honest", 6, placeGas, 1), repeated, good[2]}
	for _, workers := range []int{1, 4} {
		valid, rejected := KeepValid(1, items, 0, workers)
		if !slices.EqualFunc(valid, good, bytes.Equal) || len(rejected) != 4 {
			t.Fatalf("kept %d entries and rejected %v", len(valid), rejected)
		}
	}
}

func BenchmarkMerge(b *testing.B) {
	const bmax = 512
	for name, operators := range map[string]int{"same": 1, "different": 10} {
		pools := make([][][]byte, operators)
		for i := range pools {
			pools[i] = make([][]byte, bmax)
			for j := range pools[i] {
				id := i*bmax + j
				pools[i][j] = signedBy(fmt.Sprint(id), placeholder.Request{
					Slot: 1, TargetGas: 100_000, FeePerGas: big.NewInt(int64(id * 7919 % 5003)), Ciphertext: bytes.Repeat([]byte{byte(id)}, 900),
				})
			}
		}
		lists := make([][][]byte, 10)
		for i := range lists {
			lists[i] = pools[i%operators]
		}
		for _, workers := range []int{1, 8} {
			b.Run(fmt.Sprintf("n10-b512-%s-w%d", name, workers), func(b *testing.B) {
				for b.Loop() {
					Merge(1, listsOf(lists...), BlockspaceConfig{}, bmax, workers)
				}
			})
		}
	}
}
