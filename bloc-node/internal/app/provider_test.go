package app

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"bloc-node/internal/app/inclusion"
)

func newMempoolProviderTestNode(serverURL string, timeout time.Duration) *Node {
	return &Node{
		cfg: ConfigFile{Provider: ProviderConfig{
			Mode:             "mempool-http",
			MempoolURL:       serverURL,
			MempoolTimeoutMS: timeout.Milliseconds(),
		}},
		self:          NodeConfig{ID: 2},
		mempoolClient: &http.Client{Timeout: timeout},
		slotState:     &slotState{id: 9},
	}
}

func TestMempoolProviderConsumesSignedPlaceholders(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("content-type", "application/json")
		_, _ = w.Write([]byte(`{"items":[{"hash":"0xplaceholder","kind":"placeholder","signed_placeholder_hex":"0x010203"},{"hash":"0xplain","kind":"plaintext"}]}`))
	}))
	defer server.Close()

	node := newMempoolProviderTestNode(server.URL, time.Second)
	list, err := node.fetchMempoolInclusionList()
	if err != nil {
		t.Fatalf("fetch: %v", err)
	}
	if len(list.Items) != 1 {
		t.Fatalf("items = %d, want 1", len(list.Items))
	}
	if got := list.Items[0]; string(got) != string([]byte{0x01, 0x02, 0x03}) {
		t.Fatalf("signed placeholder = %x", got)
	}
}

func TestMempoolProviderRequestsLimitAndValidatesProvenance(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if got := r.URL.Query().Get("slot"); got != "9" {
			t.Fatalf("slot query = %q, want 9", got)
		}
		if got := r.URL.Query().Get("limit"); got != "1" {
			t.Fatalf("limit query = %q, want 1", got)
		}
		w.Header().Set("content-type", "application/json")
		_, _ = w.Write([]byte(`{
			"schema_version":"bloc-encrypted-corpus-v2",
			"ciphertext_wire_version":"bte-tx-v2",
			"public_config_id":"public",
			"plaintext_master_corpus_id":"plaintext",
			"encrypted_corpus_id":"encrypted",
			"encrypted_prefix_set_id":"prefix-1",
			"slot":9,
			"requested_count":1,
			"available_count":8,
			"returned_count":1,
			"items":[{"hash":"0xplaceholder","kind":"placeholder","signed_placeholder_hex":"0x010203"}]
		}`))
	}))
	defer server.Close()

	node := newMempoolProviderTestNode(server.URL, time.Second)
	node.proposalLimit = 1
	node.publicConfigID = "public"
	node.cfg.Provider.ExpectedPublicConfigID = "public"
	node.cfg.Provider.ExpectedPlaintextMasterID = "plaintext"
	node.cfg.Provider.ExpectedEncryptedCorpusID = "encrypted"
	node.cfg.Provider.ExpectedEncryptedPrefixSetIDs = map[string]string{"1": "prefix-1"}
	node.cfg.Provider.RequireExactCount = true

	list, err := node.fetchMempoolInclusionList()
	if err != nil {
		t.Fatalf("fetch: %v", err)
	}
	if len(list.Items) != 1 {
		t.Fatalf("items = %d, want 1", len(list.Items))
	}
}

func TestMempoolProviderRejectsMismatchedCorpusIdentity(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("content-type", "application/json")
		_, _ = w.Write([]byte(`{
			"schema_version":"bloc-encrypted-corpus-v2",
			"ciphertext_wire_version":"bte-tx-v2",
			"public_config_id":"wrong",
			"slot":9,
			"requested_count":1,
			"available_count":1,
			"returned_count":1,
			"items":[{"kind":"placeholder","signed_placeholder_hex":"0x01"}]
		}`))
	}))
	defer server.Close()
	node := newMempoolProviderTestNode(server.URL, time.Second)
	node.proposalLimit = 1
	node.publicConfigID = "public"
	node.cfg.Provider.ExpectedPublicConfigID = "public"

	_, err := node.fetchMempoolInclusionList()
	if err == nil || !strings.Contains(err.Error(), "public config id") {
		t.Fatalf("identity error = %v", err)
	}
}

func TestMempoolProviderRejectsPublicConfigDifferentFromLoadedSetup(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("content-type", "application/json")
		_, _ = w.Write([]byte(`{
			"schema_version":"bloc-encrypted-corpus-v2",
			"ciphertext_wire_version":"bte-tx-v2",
			"public_config_id":"configured-but-not-loaded",
			"slot":9,
			"requested_count":1,
			"available_count":1,
			"returned_count":1,
			"items":[{"kind":"placeholder","signed_placeholder_hex":"0x01"}]
		}`))
	}))
	defer server.Close()
	node := newMempoolProviderTestNode(server.URL, time.Second)
	node.proposalLimit = 1
	node.publicConfigID = "derived-from-loaded-setup"
	node.cfg.Provider.ExpectedPublicConfigID = "configured-but-not-loaded"

	_, err := node.fetchMempoolInclusionList()
	if err == nil || !strings.Contains(err.Error(), "loaded setup") {
		t.Fatalf("loaded setup identity error = %v", err)
	}
}

func TestMempoolProviderRejectsMalformedSignedPlaceholderHex(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("content-type", "application/json")
		_, _ = w.Write([]byte(`{"items":[{"kind":"placeholder","signed_placeholder_hex":"not-hex"}]}`))
	}))
	defer server.Close()

	node := newMempoolProviderTestNode(server.URL, time.Second)
	_, err := node.fetchMempoolInclusionList()
	if err == nil || !strings.Contains(err.Error(), "decode mempool item") {
		t.Fatalf("error = %v, want malformed payload rejection", err)
	}
}

func TestMempoolProviderRejectsProposalBeyondBMax(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("content-type", "application/json")
		_, _ = w.Write([]byte(`{"items":[{"kind":"placeholder","signed_placeholder_hex":"01"},{"kind":"placeholder","signed_placeholder_hex":"02"}]}`))
	}))
	defer server.Close()

	node := newMempoolProviderTestNode(server.URL, time.Second)
	node.cfg.BMax = 1
	node.cfg.Limits = defaultResourceLimits()
	_, err := node.buildInclusionList()
	if err == nil || !strings.Contains(err.Error(), "BMax") {
		t.Fatalf("error = %v, want provider BMax rejection", err)
	}
}

// An operator checks the mempool's placeholders itself, because other nodes would
// charge its list for an invalid one.
func TestBuildInclusionListLeavesOutInvalidPlaceholders(t *testing.T) {
	good, wrongSlot := testPlaceholder(t, 9, "alice", 30000, 1), testPlaceholder(t, 8, "bob", 30000, 1)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_, _ = fmt.Fprintf(w, `{"schema_version":"bloc-encrypted-corpus-v2","ciphertext_wire_version":"bte-tx-v2","slot":9,"available_count":3,"returned_count":3,
			"items":[{"signed_placeholder_hex":"%x"},{"signed_placeholder_hex":"0x01"},{"signed_placeholder_hex":"%x"}]}`, wrongSlot, good)
	}))
	defer server.Close()

	node := newMempoolProviderTestNode(server.URL, time.Second)
	node.cfg.BMax = 4
	node.cfg.Limits = defaultResourceLimits()
	list, err := node.buildInclusionList()
	if err != nil {
		t.Fatal(err)
	}
	if len(list.Items) != 1 || !bytes.Equal(list.Items[0], good) || list.Hash != inclusion.HashInclusionList(list) {
		t.Fatalf("listed %d placeholders, want only the valid one", len(list.Items))
	}
	node.cfg.Blockspace.MinPenaltyGwei = defaultMinPenaltyGwei
	if list, err := node.buildInclusionList(); err != nil || len(list.Items) != 0 {
		t.Fatalf("listed %d placeholders below the minimum penalty: %v", len(list.Items), err)
	}
	node.cfg.Provider.RequireExactCount = true
	if _, err := node.buildInclusionList(); err == nil || !strings.Contains(err.Error(), "invalid placeholders") {
		t.Fatalf("exact-count error = %v", err)
	}
}

func TestMempoolProviderReturnsHTTPError(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		http.Error(w, "upstream unavailable", http.StatusServiceUnavailable)
	}))
	defer server.Close()

	node := newMempoolProviderTestNode(server.URL, time.Second)
	_, err := node.fetchMempoolInclusionList()
	if err == nil || !strings.Contains(err.Error(), "503 Service Unavailable") || !strings.Contains(err.Error(), "upstream unavailable") {
		t.Fatalf("error = %v, want compatible HTTP status and body", err)
	}
}

func TestMempoolProviderHonorsCallerCancellation(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		<-r.Context().Done()
	}))
	defer server.Close()

	node := newMempoolProviderTestNode(server.URL, time.Second)
	ctx, cancel := context.WithCancel(context.Background())
	cancel()

	_, err := node.fetchMempoolInclusionListContext(ctx)
	if !errors.Is(err, context.Canceled) {
		t.Fatalf("error = %v, want context cancellation", err)
	}
}

func TestMempoolProviderBlockingRequestTimesOut(t *testing.T) {
	started := make(chan struct{})
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		close(started)
		<-r.Context().Done()
	}))
	defer server.Close()

	const timeout = 25 * time.Millisecond
	node := newMempoolProviderTestNode(server.URL, timeout)
	before := time.Now()
	_, err := node.fetchMempoolInclusionList()
	elapsed := time.Since(before)

	if !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("error = %v, want deadline exceeded", err)
	}
	if elapsed > 500*time.Millisecond {
		t.Fatalf("request returned after %s, want bounded near %s", elapsed, timeout)
	}
	select {
	case <-started:
	default:
		t.Fatal("provider request never reached the blocking upstream")
	}
}

func TestProviderConfigDefaultsAndRejectsNegativeTimeout(t *testing.T) {
	cfg := ConfigFile{}
	normalizeConfig(&cfg)
	if cfg.Provider.MempoolTimeoutMS != 2000 {
		t.Fatalf("default mempool timeout = %d ms, want 2000", cfg.Provider.MempoolTimeoutMS)
	}
	if err := validateProviderConfig(cfg.Provider); err != nil {
		t.Fatalf("default provider config rejected: %v", err)
	}
	if err := validateProviderConfig(ProviderConfig{MempoolTimeoutMS: -1}); err == nil ||
		!strings.Contains(err.Error(), "mempool_timeout_ms") {
		t.Fatalf("negative timeout error = %v, want field-specific rejection", err)
	}
	if err := validateProviderConfig(ProviderConfig{MempoolTimeoutMS: 1<<63 - 1}); err == nil ||
		!strings.Contains(err.Error(), "at most") {
		t.Fatalf("overflowing timeout error = %v, want representable-duration rejection", err)
	}
}

func TestValidateTxSource(t *testing.T) {
	if err := validateTxSource("synthetic", ""); err != nil {
		t.Fatalf("synthetic rejected: %v", err)
	}
	if err := validateTxSource("mock-placeholder", "http://127.0.0.1:8080"); err != nil {
		t.Fatalf("mock-placeholder rejected: %v", err)
	}
	if err := validateTxSource("mock-encrypted-corpus", "http://127.0.0.1:8080"); err != nil {
		t.Fatalf("mock-encrypted-corpus rejected: %v", err)
	}
	if err := validateTxSource("mock-placeholder", ""); err == nil {
		t.Fatalf("mock-placeholder without mempool url accepted")
	}
	if err := validateFinalCampaignTxSource("synthetic", ""); err == nil {
		t.Fatal("final campaign accepted synthetic source")
	}
	if err := validateFinalCampaignTxSource("mock-placeholder", "http://127.0.0.1:8080"); err == nil {
		t.Fatal("final campaign accepted development placeholder source")
	}
	if err := validateFinalCampaignTxSource("mock-encrypted-corpus", "http://127.0.0.1:8080"); err != nil {
		t.Fatalf("final campaign rejected static encrypted corpus: %v", err)
	}
}

func TestEvaluatorPrepareRequestUsesExactScenarioSize(t *testing.T) {
	scenario := evalScenario{BatchSize: 128}
	request := prepareRequestForScenario(42, scenario)
	if request.Slot != 42 || request.ProposalLimit != 128 {
		t.Fatalf("prepare request = %+v, want slot 42 and proposal limit 128", request)
	}
}
