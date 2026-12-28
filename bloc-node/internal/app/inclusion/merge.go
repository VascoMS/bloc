package inclusion

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"math/big"
	"sort"
	"strings"
)

// HashInclusionList returns the stable identity of an inclusion-list proposal.
// The Hash field is excluded so nodes can recompute and verify list identity.
func HashInclusionList(list InclusionList) string {
	type canonical struct {
		Slot       uint64                 `json:"slot"`
		OperatorID uint64                 `json:"operator_id"`
		Items      []EncryptedPlaceholder `json:"items"`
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

// Merge selects the encrypted set to decrypt from the accepted lists. It visits
// entries by descending claimed fee, and gives every list an equal quota
// of the places and gas, so no operator can fill the batch with entries whose
// fee and gas cannot be verified yet. Unused quota stays unused.
//
// The result depends only on the slot, the lists, and the configured limits,
// and not on the order of the lists.
func Merge(slot uint64, lists []InclusionList, blockspace BlockspaceConfig, bmax int) MergedEncryptedSet {
	maxTxs := EffectiveMaxDecryptedTxs(blockspace, bmax)
	candidates, unique := collectCandidates(slot, lists)
	quotas := newListQuotas(len(lists), maxTxs, blockspace.MaxDecryptedGas)

	selected := make([]EncryptedPlaceholder, 0, minInt(maxTxs, unique))
	taken := make(map[string]bool, minInt(maxTxs, unique))
	var selectedGas uint64
	for _, candidate := range candidates {
		item := candidate.item
		if len(selected) >= maxTxs {
			break
		}
		if taken[item.Hash] {
			continue
		}
		if blockspace.MaxDecryptedGas > 0 && item.Gas > blockspace.MaxDecryptedGas-selectedGas {
			continue
		}
		if !quotas.charge(candidate.lists, item.Gas) {
			continue
		}
		taken[item.Hash] = true
		selected = append(selected, item)
		selectedGas += item.Gas
	}
	merged := MergedEncryptedSet{
		Slot:         slot,
		Items:        selected,
		SelectedGas:  selectedGas,
		SkippedItems: unique - len(selected),
	}
	merged.Hash = hashMergedSet(merged)
	return merged
}

// collectCandidates returns the valid entries in selection order, with the lists
// that contain each one, and the number of distinct ciphertexts. Copies of one
// ciphertext with different metadata are separate candidates. A list offers each
// ciphertext once, through its first valid entry.
func collectCandidates(slot uint64, lists []InclusionList) ([]mergeCandidate, int) {
	var candidates []mergeCandidate
	versions := make(map[string][]int)
	for position, list := range rotateLists(slot, lists) {
		for _, item := range list.Items {
			claimedHash := strings.TrimPrefix(strings.ToLower(item.Hash), "0x")
			index := findVersion(candidates, versions[claimedHash], func(known mergeCandidate) bool {
				return placeholdersEqual(known.raw, item)
			})
			if index < 0 {
				normalized, fee, ok := normalizePlaceholder(item)
				if !ok {
					continue
				}
				claimedHash = normalized.Hash
				index = findVersion(candidates, versions[claimedHash], func(known mergeCandidate) bool {
					return placeholdersEqual(known.item, normalized)
				})
				if index < 0 {
					index = len(candidates)
					candidates = append(candidates, mergeCandidate{item: normalized, raw: item, fee: fee})
				}
			}
			if offered := findVersion(candidates, versions[claimedHash], func(known mergeCandidate) bool {
				return len(known.lists) > 0 && known.lists[len(known.lists)-1] == position
			}); offered >= 0 {
				continue
			}
			if len(candidates[index].lists) == 0 {
				versions[claimedHash] = append(versions[claimedHash], index)
			}
			candidates[index].lists = append(candidates[index].lists, position)
		}
	}
	sortCandidates(candidates)
	return candidates, len(versions)
}

func findVersion(candidates []mergeCandidate, indexes []int, match func(mergeCandidate) bool) int {
	for _, index := range indexes {
		if match(candidates[index]) {
			return index
		}
	}
	return -1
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

// charge counts one entry against the list with the most free places among those
// that contain it and can still fit it. It reports false when none can.
func (s *listQuotas) charge(lists []int, gas uint64) bool {
	best := -1
	for _, list := range lists {
		if s.places[list] >= s.maxPlaces || (s.gasLimited && gas > s.maxGas-s.gas[list]) {
			continue
		}
		if best < 0 || s.places[list] < s.places[best] {
			best = list
		}
	}
	if best < 0 {
		return false
	}
	s.places[best]++
	s.gas[best] += gas
	return true
}

// Keep returns the set without the items for which keep reports false. Dropped
// items count as skipped and are not replaced by lower-ranked candidates.
func (m MergedEncryptedSet) Keep(keep func(index int) bool) MergedEncryptedSet {
	kept := MergedEncryptedSet{Slot: m.Slot, Items: make([]EncryptedPlaceholder, 0, len(m.Items)), SkippedItems: m.SkippedItems}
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

// EncryptedHashes extracts ciphertext identities for the materialized artifact.
func EncryptedHashes(items []EncryptedPlaceholder) []string {
	out := make([]string, len(items))
	for i, item := range items {
		out[i] = item.Hash
	}
	return out
}

// mergeCandidate is one version of an entry and the lists that contain it, in
// rotated order. raw is the entry as first received, before normalization.
type mergeCandidate struct {
	item  EncryptedPlaceholder
	raw   EncryptedPlaceholder
	fee   *big.Int
	lists []int
}

func normalizePlaceholder(item EncryptedPlaceholder) (EncryptedPlaceholder, *big.Int, bool) {
	if len(item.Ciphertext) == 0 || item.Gas == 0 {
		return EncryptedPlaceholder{}, nil, false
	}
	fee, ok := parseBigInt(item.EffectiveFeePerGasWei)
	if !ok {
		return EncryptedPlaceholder{}, nil, false
	}
	computedHash := hashHex(item.Ciphertext)
	if item.Hash == "" {
		item.Hash = computedHash
	}
	normalizedHash := strings.TrimPrefix(strings.ToLower(item.Hash), "0x")
	if normalizedHash != computedHash {
		return EncryptedPlaceholder{}, nil, false
	}
	item.Hash = normalizedHash
	item.From = strings.ToLower(item.From)
	if item.Kind == "" {
		item.Kind = "placeholder"
	}
	if item.EffectiveFeePerGasWei == "" {
		item.EffectiveFeePerGasWei = "0"
	}
	return item, fee, true
}

// sortCandidates defines a total order: versions of one ciphertext that tie on
// fee, sender, and nonce still sort by gas, kind, and the written fee.
func sortCandidates(candidates []mergeCandidate) {
	sort.Slice(candidates, func(i, j int) bool {
		if cmp := candidates[i].fee.Cmp(candidates[j].fee); cmp != 0 {
			return cmp > 0
		}
		left, right := candidates[i].item, candidates[j].item
		if left.From != right.From {
			return left.From < right.From
		}
		if left.Nonce != right.Nonce {
			return left.Nonce < right.Nonce
		}
		if left.Hash != right.Hash {
			return left.Hash < right.Hash
		}
		if left.Gas != right.Gas {
			return left.Gas < right.Gas
		}
		if left.Kind != right.Kind {
			return left.Kind < right.Kind
		}
		return left.EffectiveFeePerGasWei < right.EffectiveFeePerGasWei
	})
}

func placeholdersEqual(left, right EncryptedPlaceholder) bool {
	return left.Hash == right.Hash &&
		bytes.Equal(left.Ciphertext, right.Ciphertext) &&
		left.Gas == right.Gas &&
		left.EffectiveFeePerGasWei == right.EffectiveFeePerGasWei &&
		left.From == right.From &&
		left.Nonce == right.Nonce &&
		left.Kind == right.Kind
}

func hashMergedSet(merged MergedEncryptedSet) string {
	type canonical struct {
		Slot        uint64                 `json:"slot"`
		Items       []EncryptedPlaceholder `json:"items"`
		SelectedGas uint64                 `json:"selected_gas"`
	}
	data, _ := json.Marshal(canonical{Slot: merged.Slot, Items: merged.Items, SelectedGas: merged.SelectedGas})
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

func parseBigInt(raw string) (*big.Int, bool) {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		raw = "0"
	}
	out, ok := new(big.Int).SetString(raw, 10)
	if !ok || out.Sign() < 0 {
		return nil, false
	}
	return out, true
}

func hashHex(data []byte) string {
	h := sha256.Sum256(data)
	return hex.EncodeToString(h[:])
}

func minInt(a, b int) int {
	if a < b {
		return a
	}
	return b
}
