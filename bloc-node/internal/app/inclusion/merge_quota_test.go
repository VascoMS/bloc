package inclusion

import (
	"fmt"
	"math/rand"
	"strconv"
	"testing"
)

const garbageKind = "garbage"

func entry(kind string, id int, gas uint64, fee int) EncryptedPlaceholder {
	ciphertext := []byte(fmt.Sprintf("%s-%d", kind, id))
	return EncryptedPlaceholder{
		Hash:                  hashHex(ciphertext),
		Ciphertext:            ciphertext,
		Gas:                   gas,
		EffectiveFeePerGasWei: strconv.Itoa(fee),
		From:                  fmt.Sprintf("0x%06d", id),
		Kind:                  kind,
	}
}

func entries(kind string, first, count int, gas uint64, fee int) []EncryptedPlaceholder {
	out := make([]EncryptedPlaceholder, count)
	for i := range out {
		out[i] = entry(kind, first+i, gas, fee+i)
	}
	return out
}

func listsOf(items ...[]EncryptedPlaceholder) []InclusionList {
	out := make([]InclusionList, len(items))
	for i := range items {
		out[i] = InclusionList{Slot: 1, OperatorID: uint64(i), Items: items[i]}
	}
	return out
}

func tally(merged MergedEncryptedSet) (honest, garbage int, garbageGas uint64) {
	for _, item := range merged.Items {
		if item.Kind == garbageKind {
			garbage++
			garbageGas += item.Gas
		} else {
			honest++
		}
	}
	return honest, garbage, garbageGas
}

func requireHashes(t *testing.T, merged MergedEncryptedSet, want ...EncryptedPlaceholder) {
	t.Helper()
	if len(merged.Items) != len(want) {
		t.Fatalf("selected %d items, want %d: %+v", len(merged.Items), len(want), merged.Items)
	}
	for i := range want {
		if merged.Items[i].Hash != want[i].Hash {
			t.Fatalf("item %d = %s, want %s", i, merged.Items[i].Ciphertext, want[i].Ciphertext)
		}
	}
}

func TestMergeLimitsFeeFloodingToCorruptShares(t *testing.T) {
	const bmax = 512
	for _, faults := range []int{1, 2, 3} {
		nodes := 3*faults + 1
		for _, accepted := range []int{nodes - faults, nodes} {
			t.Run(fmt.Sprintf("n%d-accepted%d", nodes, accepted), func(t *testing.T) {
				var items [][]EncryptedPlaceholder
				for operator := 0; operator < accepted; operator++ {
					if operator < faults {
						items = append(items, entries(garbageKind, operator*bmax, bmax, 21000, 1_000_000))
					} else {
						items = append(items, entries("honest", operator*bmax, bmax, 21000, 1))
					}
				}
				honest, garbage, _ := tally(Merge(1, listsOf(items...), BlockspaceConfig{}, bmax))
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
	const gasLimit = 30 * 21000
	honest := entries("honest", 0, 30, 21000, 1)
	lists := listsOf([]EncryptedPlaceholder{entry(garbageKind, 0, gasLimit, 1_000_000)}, honest, honest)

	merged := Merge(1, lists, BlockspaceConfig{MaxDecryptedGas: gasLimit}, 512)

	if honest, garbage, _ := tally(merged); garbage != 0 || honest != 20 {
		t.Fatalf("honest=%d garbage=%d, want both honest shares (20) and no garbage", honest, garbage)
	}
}

func TestMergeDoesNotLendUnusedGas(t *testing.T) {
	const gasLimit = 3_000_000
	var descending []EncryptedPlaceholder
	for i := 0; i < 200; i++ {
		descending = append(descending, entry(garbageKind, i, uint64(gasLimit-i*14_000), 1_000_000-i))
	}
	honest := entries("honest", 0, 3, 21000, 1)

	merged := Merge(1, listsOf(descending, honest, honest), BlockspaceConfig{MaxDecryptedGas: gasLimit}, 512)

	count, _, garbageGas := tally(merged)
	if garbageGas > gasLimit/3 {
		t.Fatalf("garbage claimed %d gas, one share is %d", garbageGas, gasLimit/3)
	}
	if count != 3 {
		t.Fatalf("selected %d honest items, want 3", count)
	}
}

func TestMergeFalseCopiesDoNotBlockHonestEntries(t *testing.T) {
	const gasLimit = 40 * 21000
	honest := entries("honest", 0, 10, 21000, 1)
	copies := append([]EncryptedPlaceholder(nil), honest...)
	for i := range copies {
		copies[i].Gas = gasLimit + 1
		copies[i].EffectiveFeePerGasWei = "1000000"
	}

	merged := Merge(1, listsOf(copies, honest, honest), BlockspaceConfig{MaxDecryptedGas: gasLimit}, 512)

	if len(merged.Items) != 10 || merged.SelectedGas != 10*21000 {
		t.Fatalf("selected %d items with %d gas, want the 10 honest entries", len(merged.Items), merged.SelectedGas)
	}
}

func TestMergeConflictingCopyIsChargedToItsOwnList(t *testing.T) {
	a, b, c := entry("honest", 1, 21000, 9), entry("honest", 2, 21000, 7), entry("honest", 3, 21000, 8)
	falseCopy := a
	falseCopy.EffectiveFeePerGasWei = "1000000"

	merged := Merge(1, listsOf([]EncryptedPlaceholder{falseCopy, c}, []EncryptedPlaceholder{a, b}), BlockspaceConfig{}, 2)

	// The false copy uses up operator 0's only place, so operator 1 keeps its own.
	requireHashes(t, merged, a, b)
}

func TestMergeQuietBatchIsNotInflatedBeyondCorruptShare(t *testing.T) {
	const bmax = 512
	honest := entries("honest", 0, 30, 21000, 1)
	lists := listsOf(entries(garbageKind, 0, bmax, 21000, 1_000_000), honest, honest, honest, honest, honest, honest)

	honestCount, garbage, _ := tally(Merge(1, lists, BlockspaceConfig{}, bmax))

	if honestCount != 30 || garbage != 74 {
		t.Fatalf("honest=%d garbage=%d, want 30 and one share of 74", honestCount, garbage)
	}
}

func TestMergeCountsSharedEntryAgainstListWithMostRoom(t *testing.T) {
	a, b, c := entry("honest", 1, 21000, 9), entry("honest", 2, 21000, 7), entry("honest", 3, 21000, 5)
	d, e := entry("honest", 4, 21000, 8), entry("honest", 5, 21000, 4)
	garbage := entries(garbageKind, 0, 6, 21000, 1000)
	lists := listsOf([]EncryptedPlaceholder{a, b, c}, []EncryptedPlaceholder{a, d, e}, garbage)

	merged := Merge(3, lists, BlockspaceConfig{}, 6)

	requireHashes(t, merged, garbage[5], garbage[4], a, d, b, e)

	// B is only on list 0, so the shared entry S must go to list 1.
	s := entry("honest", 6, 21000, 6)
	merged = Merge(3, listsOf([]EncryptedPlaceholder{b, s, c}, []EncryptedPlaceholder{s}), BlockspaceConfig{}, 4)
	requireHashes(t, merged, b, s, c)
}

func TestMergeBreaksChargingTiesBySlot(t *testing.T) {
	a, b, c := entry("honest", 1, 21000, 9), entry("honest", 2, 21000, 8), entry("honest", 3, 21000, 7)
	lists := listsOf([]EncryptedPlaceholder{a, b}, []EncryptedPlaceholder{a, c})

	requireHashes(t, Merge(2, lists, BlockspaceConfig{}, 2), a, c)
	requireHashes(t, Merge(3, lists, BlockspaceConfig{}, 2), a, b)
}

func TestMergeKeepsFeeOrderForIdenticalLists(t *testing.T) {
	const bmax = 100
	items := entries("honest", 0, 300, 21000, 1)
	merged := Merge(5, listsOf(items, items, items, items, items, items, items), BlockspaceConfig{}, bmax)

	want := make([]EncryptedPlaceholder, bmax)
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
	pool := entries("honest", 0, 80, 21000, 1)
	for i := range pool {
		pool[i].EffectiveFeePerGasWei = strconv.Itoa(rng.Intn(5))
		pool[i].Gas = 21000 + uint64(rng.Intn(4))*30000
	}
	var items [][]EncryptedPlaceholder
	for operator := 0; operator < 7; operator++ {
		var list []EncryptedPlaceholder
		for _, index := range rng.Perm(len(pool))[:40] {
			item := pool[index]
			if rng.Intn(4) == 0 {
				item.Gas += uint64(rng.Intn(3)) * 1000
				item.Kind = fmt.Sprintf("version-%d", rng.Intn(3))
			}
			list = append(list, item)
		}
		items = append(items, list)
	}
	lists := listsOf(items...)
	config := BlockspaceConfig{MaxDecryptedGas: 2_000_000}
	want := Merge(9, lists, config, 48)
	for range 50 {
		rng.Shuffle(len(lists), func(i, j int) { lists[i], lists[j] = lists[j], lists[i] })
		if got := Merge(9, lists, config, 48); got.Hash != want.Hash || got.SkippedItems != want.SkippedItems {
			t.Fatalf("merge depends on list order: %s != %s", got.Hash, want.Hash)
		}
	}
}
