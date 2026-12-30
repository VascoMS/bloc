package app

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"log"
	"net/http"
	"slices"
	"strconv"
	"strings"

	"bloc-node/internal/app/inclusion"
	"btd/be"
)

// buildInclusionList loads the node's proposal from the configured provider and
// leaves out placeholders that the other nodes would not accept.
func (n *Node) buildInclusionList() (InclusionList, error) {
	var list InclusionList
	switch n.cfg.Provider.Mode {
	case "", "direct":
		n.mu.Lock()
		list = InclusionList{Slot: n.id, OperatorID: n.self.ID, Items: slices.Clone(n.pending)}
		n.mu.Unlock()
	case "mempool-http":
		var err error
		if list, err = n.fetchMempoolInclusionList(); err != nil {
			return InclusionList{}, err
		}
	default:
		return InclusionList{}, fmt.Errorf("unknown inclusion-list provider %q", n.cfg.Provider.Mode)
	}
	if err := n.validateProviderProposal(list); err != nil {
		return InclusionList{}, err
	}
	var rejected []error
	list.Items, rejected = inclusion.KeepValid(n.id, list.Items, n.cfg.Blockspace.MinPenaltyGwei, n.cfg.Limits.MaxDecodeWorkers)
	for _, reason := range rejected {
		log.Printf("event=placeholder_rejected node_id=%d slot=%d reason=%q", n.self.ID, n.id, reason)
	}
	if n.cfg.Provider.RequireExactCount && len(rejected) > 0 {
		return InclusionList{}, fmt.Errorf("mempool returned %d invalid placeholders: %w", len(rejected), rejected[0])
	}
	list.Hash = inclusion.HashInclusionList(list)
	return list, nil
}

func (n *Node) validateProviderProposal(list InclusionList) error {
	encoded, err := inclusion.EncodeList(list)
	if err != nil {
		return err
	}
	return validateProposalBounds(len(list.Items), len(encoded), n.cfg)
}

// fetchMempoolInclusionList adapts the standalone mempool-il HTTP response into
// the bloc-node InclusionList type.
func (n *Node) fetchMempoolInclusionList() (InclusionList, error) {
	return n.fetchMempoolInclusionListContext(context.Background())
}

func (n *Node) fetchMempoolInclusionListContext(ctx context.Context) (InclusionList, error) {
	if n.cfg.Provider.MempoolURL == "" {
		return InclusionList{}, fmt.Errorf("provider mempool-http requires mempool_url")
	}
	if n.mempoolClient == nil {
		return InclusionList{}, fmt.Errorf("provider mempool-http client is not initialized")
	}
	n.mu.Lock()
	proposalLimit := n.proposalLimit
	n.mu.Unlock()
	requestURL := fmt.Sprintf("%s/inclusion-list?slot=%d", strings.TrimRight(n.cfg.Provider.MempoolURL, "/"), n.id)
	if proposalLimit > 0 {
		requestURL += "&limit=" + strconv.Itoa(proposalLimit)
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, requestURL, nil)
	if err != nil {
		return InclusionList{}, fmt.Errorf("create mempool inclusion-list request: %w", err)
	}
	resp, err := n.mempoolClient.Do(req)
	if err != nil {
		return InclusionList{}, fmt.Errorf("fetch mempool inclusion-list: %w", err)
	}
	defer resp.Body.Close()
	body, err := io.ReadAll(io.LimitReader(resp.Body, 8<<20))
	if err != nil {
		return InclusionList{}, err
	}
	if resp.StatusCode/100 != 2 {
		return InclusionList{}, fmt.Errorf("mempool inclusion-list failed: %s: %s", resp.Status, strings.TrimSpace(string(body)))
	}
	var remote struct {
		SchemaVersion           string `json:"schema_version"`
		CiphertextWireVersion   string `json:"ciphertext_wire_version"`
		PublicConfigID          string `json:"public_config_id"`
		PlaintextMasterCorpusID string `json:"plaintext_master_corpus_id"`
		EncryptedCorpusID       string `json:"encrypted_corpus_id"`
		EncryptedPrefixSetID    string `json:"encrypted_prefix_set_id"`
		Slot                    uint64 `json:"slot"`
		RequestedCount          int    `json:"requested_count"`
		AvailableCount          int    `json:"available_count"`
		ReturnedCount           int    `json:"returned_count"`
		Items                   []struct {
			Hash                 string `json:"hash"`
			Kind                 string `json:"kind"`
			SignedPlaceholderHex string `json:"signed_placeholder_hex"`
		} `json:"items"`
	}
	if err := json.Unmarshal(body, &remote); err != nil {
		return InclusionList{}, err
	}
	provenanceRequired := n.cfg.Provider.ExpectedPublicConfigID != "" ||
		n.cfg.Provider.ExpectedPlaintextMasterID != "" ||
		n.cfg.Provider.ExpectedEncryptedCorpusID != "" ||
		n.cfg.Provider.RequireExactCount
	if provenanceRequired && remote.SchemaVersion == "" {
		return InclusionList{}, fmt.Errorf("mempool inclusion-list omitted encrypted corpus provenance")
	}
	if remote.SchemaVersion != "" {
		if remote.SchemaVersion != "bloc-encrypted-corpus-v2" {
			return InclusionList{}, fmt.Errorf("unsupported encrypted corpus schema %q", remote.SchemaVersion)
		}
		if remote.CiphertextWireVersion != be.LibraryVersion {
			return InclusionList{}, fmt.Errorf("ciphertext wire version %q does not match %q", remote.CiphertextWireVersion, be.LibraryVersion)
		}
		if remote.Slot != n.id {
			return InclusionList{}, fmt.Errorf("mempool response slot %d does not match active slot %d", remote.Slot, n.id)
		}
		if proposalLimit > 0 && remote.RequestedCount != proposalLimit {
			return InclusionList{}, fmt.Errorf("mempool requested count %d does not match proposal limit %d", remote.RequestedCount, proposalLimit)
		}
		if remote.AvailableCount < remote.ReturnedCount || remote.ReturnedCount < 0 {
			return InclusionList{}, fmt.Errorf("invalid mempool returned/available counts")
		}
		if n.publicConfigID != "" && remote.PublicConfigID != n.publicConfigID {
			return InclusionList{}, fmt.Errorf("mempool public config id %q does not match loaded setup %q", remote.PublicConfigID, n.publicConfigID)
		}
		if want := n.cfg.Provider.ExpectedPublicConfigID; want != "" && remote.PublicConfigID != want {
			return InclusionList{}, fmt.Errorf("mempool public config id %q does not match expected %q", remote.PublicConfigID, want)
		}
		if want := n.cfg.Provider.ExpectedPlaintextMasterID; want != "" && remote.PlaintextMasterCorpusID != want {
			return InclusionList{}, fmt.Errorf("mempool plaintext master corpus id %q does not match expected %q", remote.PlaintextMasterCorpusID, want)
		}
		if want := n.cfg.Provider.ExpectedEncryptedCorpusID; want != "" && remote.EncryptedCorpusID != want {
			return InclusionList{}, fmt.Errorf("mempool encrypted corpus id %q does not match expected %q", remote.EncryptedCorpusID, want)
		}
		if proposalLimit > 0 {
			if want := n.cfg.Provider.ExpectedEncryptedPrefixSetIDs[strconv.Itoa(proposalLimit)]; want != "" && remote.EncryptedPrefixSetID != want {
				return InclusionList{}, fmt.Errorf("mempool encrypted prefix id %q does not match expected %q", remote.EncryptedPrefixSetID, want)
			}
		}
	}
	items := make([][]byte, 0, len(remote.Items))
	for _, in := range remote.Items {
		if in.Kind != "" && in.Kind != "placeholder" {
			continue
		}
		signed, err := decodeHexStrict(in.SignedPlaceholderHex)
		if err != nil {
			return InclusionList{}, fmt.Errorf("decode mempool item %s: %w", in.Hash, err)
		}
		items = append(items, signed)
	}
	if remote.SchemaVersion != "" && remote.ReturnedCount != len(items) {
		return InclusionList{}, fmt.Errorf("mempool returned count %d does not match decoded items %d", remote.ReturnedCount, len(items))
	}
	if proposalLimit > 0 && len(items) > proposalLimit {
		return InclusionList{}, fmt.Errorf("mempool returned %d items above proposal limit %d", len(items), proposalLimit)
	}
	if n.cfg.Provider.RequireExactCount && proposalLimit > 0 && len(items) != proposalLimit {
		return InclusionList{}, fmt.Errorf("mempool returned %d items, require exact proposal limit %d", len(items), proposalLimit)
	}
	return InclusionList{Slot: n.id, OperatorID: n.self.ID, Items: items}, nil
}
