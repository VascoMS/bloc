package inclusion

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"runtime"
	"slices"
	"sort"
	"sync"
	"sync/atomic"

	"bloc-node/internal/app/placeholder"
	"github.com/ethereum/go-ethereum/common"
)

// HashInclusionList returns the stable identity of an inclusion-list proposal.
// The Hash field is excluded so nodes can recompute and verify list identity.
func HashInclusionList(list InclusionList) string {
	type canonical struct {
		Slot       uint64   `json:"slot"`
		OperatorID uint64   `json:"operator_id"`
		Items      [][]byte `json:"items"`
	}
	data, _ := json.Marshal(canonical{Slot: list.Slot, OperatorID: list.OperatorID, Items: list.Items})
	return hashHex(data)
}

// NewAgreedSet canonicalizes the ACS output independently of the order in
// which a local HoneyBadger instance exposes accepted batches.
func NewAgreedSet(slot uint64, lists []InclusionList) AgreedInclusionSet {
	canonicalLists := append([]InclusionList(nil), lists...)
	for i := range canonicalLists {
		canonicalLists[i].Hash = HashInclusionList(canonicalLists[i])
	}
	sort.Slice(canonicalLists, func(i, j int) bool {
		if canonicalLists[i].Hash != canonicalLists[j].Hash {
			return canonicalLists[i].Hash < canonicalLists[j].Hash
		}
		return canonicalLists[i].OperatorID < canonicalLists[j].OperatorID
	})
	total := 0
	for _, list := range canonicalLists {
		total += len(list.Items)
	}
	type canonical struct {
		Slot  uint64          `json:"slot"`
		Lists []InclusionList `json:"lists"`
	}
	data, _ := json.Marshal(canonical{Slot: slot, Lists: canonicalLists})
	return AgreedInclusionSet{Slot: slot, Lists: canonicalLists, Hash: hashHex(data), TotalItems: total}
}

// senderBatch is how many senders are recovered together, ahead of the selection.
const senderBatch = 64

// Merge selects the encrypted set to decrypt from the accepted lists. It visits
// valid placeholders by descending maximum fee, takes at most one per account,
// and gives every list an equal quota of the places and gas, so no operator can
// fill the batch. Unused quota stays unused.
//
// The result depends only on the slot, the lists, and the configured limits, and
// not on the order of the lists or the number of workers.
func Merge(slot uint64, lists []InclusionList, blockspace BlockspaceConfig, bmax, workers int) MergedEncryptedSet {
	maxTxs := EffectiveMaxDecryptedTxs(blockspace, bmax)
	candidates := collectCandidates(slot, lists, blockspace.MinPenaltyGwei)
	quotas := newListQuotas(len(lists), maxTxs, blockspace.MaxDecryptedGas)

	selected := make([]SelectedPlaceholder, 0, min(maxTxs, len(candidates)))
	accounts := make(map[common.Address]bool, cap(selected))
	var selectedGas uint64
	fits := func(candidate *mergeCandidate) bool {
		gas := candidate.item.Gas
		return (blockspace.MaxDecryptedGas == 0 || gas <= blockspace.MaxDecryptedGas-selectedGas) && quotas.find(candidate.lists, gas) >= 0
	}
	for i := range candidates {
		candidate := &candidates[i]
		if len(selected) >= maxTxs {
			break
		}
		if !fits(candidate) {
			continue
		}
		if !candidate.recovered {
			recoverSenders(candidates[i:], min(senderBatch, maxTxs-len(selected)), workers, fits)
		}
		if candidate.err == nil && accounts[candidate.from] {
			continue
		}
		// Honest operators never list an entry without a valid signature, so it
		// uses up a place of the list that offered it.
		quotas.charge(candidate.lists, candidate.item.Gas)
		if candidate.err != nil {
			continue
		}
		accounts[candidate.from] = true
		selected = append(selected, SelectedPlaceholder{Placeholder: candidate.item, Hash: candidate.item.Hash().Hex(), From: candidate.from})
		selectedGas += candidate.item.Gas
	}
	merged := MergedEncryptedSet{
		Slot:         slot,
		Items:        selected,
		SelectedGas:  selectedGas,
		SkippedItems: len(candidates) - len(selected),
	}
	merged.Hash = hashMergedSet(merged)
	return merged
}

// KeepValid returns the placeholders an honest operator may list for the slot,
// at most one per account, and a reason for every other one.
func KeepValid(slot uint64, items [][]byte, minPenaltyGwei uint64, workers int) ([][]byte, []error) {
	candidates := make([]mergeCandidate, len(items))
	for i, signed := range items {
		candidates[i].item, candidates[i].err = placeholder.Parse(signed, slot, minPenaltyGwei)
		candidates[i].recovered = candidates[i].err != nil
	}
	recoverSenders(candidates, len(candidates), workers, func(*mergeCandidate) bool { return true })
	valid := make([][]byte, 0, len(items))
	accounts := make(map[common.Address]bool, len(items))
	var rejected []error
	for i, candidate := range candidates {
		switch {
		case candidate.err != nil:
			rejected = append(rejected, fmt.Errorf("placeholder %d: %w", i, candidate.err))
		case accounts[candidate.from]:
			rejected = append(rejected, fmt.Errorf("placeholder %d: account %s already has one in this list", i, candidate.from))
		default:
			accounts[candidate.from] = true
			valid = append(valid, items[i])
		}
	}
	return valid, rejected
}

// mergeCandidate is one distinct placeholder and the lists that contain it, in
// rotated order.
type mergeCandidate struct {
	item  placeholder.Placeholder
	lists []int

	recovered bool
	from      common.Address
	err       error
}

// recoverSenders recovers up to limit senders in parallel, for the first
// candidates that still need it and pass the filter.
func recoverSenders(candidates []mergeCandidate, limit, workers int, filter func(*mergeCandidate) bool) {
	pending := make([]*mergeCandidate, 0, limit)
	for i := range candidates {
		if len(pending) == limit {
			break
		}
		if candidate := &candidates[i]; !candidate.recovered && filter(candidate) {
			pending = append(pending, candidate)
		}
	}
	var next atomic.Int64
	var running sync.WaitGroup
	for range min(max(1, workers), len(pending), runtime.GOMAXPROCS(0)) {
		running.Go(func() {
			for i := int(next.Add(1) - 1); i < len(pending); i = int(next.Add(1) - 1) {
				pending[i].from, pending[i].err = pending[i].item.Sender()
				pending[i].recovered = true
			}
		})
	}
	running.Wait()
}

// collectCandidates returns the distinct well-formed placeholders in selection
// order: by descending maximum fee, then by their signed bytes.
func collectCandidates(slot uint64, lists []InclusionList, minPenaltyGwei uint64) []mergeCandidate {
	var candidates []mergeCandidate
	known := make(map[string]int)
	for position, list := range rotateLists(slot, lists) {
		for _, signed := range list.Items {
			index, seen := known[string(signed)]
			if !seen {
				index = -1
				if item, err := placeholder.Parse(signed, slot, minPenaltyGwei); err == nil {
					index = len(candidates)
					candidates = append(candidates, mergeCandidate{item: item})
				}
				known[string(signed)] = index
			}
			if index < 0 {
				continue
			}
			candidate := &candidates[index]
			if len(candidate.lists) == 0 || candidate.lists[len(candidate.lists)-1] != position {
				candidate.lists = append(candidate.lists, position)
			}
		}
	}
	slices.SortFunc(candidates, func(left, right mergeCandidate) int {
		if order := right.item.FeePerGas.Cmp(left.item.FeePerGas); order != 0 {
			return order
		}
		return bytes.Compare(left.item.SignedTx, right.item.SignedTx)
	})
	return candidates
}

// rotateLists orders lists by operator and starts at a different one each slot,
// so that no operator is always charged first for shared entries.
func rotateLists(slot uint64, lists []InclusionList) []InclusionList {
	if len(lists) == 0 {
		return nil
	}
	ordered := append([]InclusionList(nil), lists...)
	sort.SliceStable(ordered, func(i, j int) bool { return ordered[i].OperatorID < ordered[j].OperatorID })
	start := int(slot % uint64(len(ordered)))
	return append(ordered[start:len(ordered):len(ordered)], ordered[:start]...)
}

// listQuotas tracks how much of its equal quota each accepted list has used.
type listQuotas struct {
	maxPlaces  int
	maxGas     uint64
	gasLimited bool
	places     []int
	gas        []uint64
}

func newListQuotas(lists, maxTxs int, maxGas uint64) *listQuotas {
	quotas := &listQuotas{gasLimited: maxGas > 0, places: make([]int, lists), gas: make([]uint64, lists)}
	if lists > 0 {
		quotas.maxPlaces = (maxTxs + lists - 1) / lists
		quotas.maxGas = maxGas / uint64(lists)
		if maxGas%uint64(lists) != 0 {
			quotas.maxGas++
		}
	}
	return quotas
}

// find returns the list with the most free places among those that contain an
// entry and can still fit it, or -1 when none can.
func (s *listQuotas) find(lists []int, gas uint64) int {
	best := -1
	for _, list := range lists {
		if s.places[list] >= s.maxPlaces || (s.gasLimited && gas > s.maxGas-s.gas[list]) {
			continue
		}
		if best < 0 || s.places[list] < s.places[best] {
			best = list
		}
	}
	return best
}

// charge counts one entry that fits against the list chosen by find.
func (s *listQuotas) charge(lists []int, gas uint64) {
	list := s.find(lists, gas)
	s.places[list]++
	s.gas[list] += gas
}

// Keep returns the set without the items for which keep reports false. Dropped
// items count as skipped and are not replaced by lower-ranked candidates.
func (m MergedEncryptedSet) Keep(keep func(index int) bool) MergedEncryptedSet {
	kept := MergedEncryptedSet{Slot: m.Slot, Items: make([]SelectedPlaceholder, 0, len(m.Items)), SkippedItems: m.SkippedItems}
	for i, item := range m.Items {
		if !keep(i) {
			kept.SkippedItems++
			continue
		}
		kept.Items = append(kept.Items, item)
		kept.SelectedGas += item.Gas
	}
	kept.Hash = hashMergedSet(kept)
	return kept
}

// PlaceholderHashes extracts the selected Ethereum transaction hashes for the
// materialized artifact.
func PlaceholderHashes(items []SelectedPlaceholder) []string {
	out := make([]string, len(items))
	for i, item := range items {
		out[i] = item.Hash
	}
	return out
}

// hashMergedSet identifies a selection. Each placeholder hash covers the whole
// signed transaction.
func hashMergedSet(merged MergedEncryptedSet) string {
	type canonical struct {
		Slot         uint64   `json:"slot"`
		Placeholders []string `json:"placeholders"`
		SelectedGas  uint64   `json:"selected_gas"`
	}
	data, _ := json.Marshal(canonical{Slot: merged.Slot, Placeholders: PlaceholderHashes(merged.Items), SelectedGas: merged.SelectedGas})
	return hashHex(data)
}

// EffectiveMaxDecryptedTxs resolves a zero or oversized transaction cap to bmax.
func EffectiveMaxDecryptedTxs(blockspace BlockspaceConfig, bmax int) int {
	if bmax <= 0 {
		return 0
	}
	if blockspace.MaxDecryptedTxs <= 0 || blockspace.MaxDecryptedTxs > bmax {
		return bmax
	}
	return blockspace.MaxDecryptedTxs
}

func hashHex(data []byte) string {
	h := sha256.Sum256(data)
	return hex.EncodeToString(h[:])
}
