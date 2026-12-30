package app

import (
	"context"
	"encoding/binary"
	"fmt"
	"math/big"
	"runtime"
	"slices"
	"strings"
	"testing"

	"bloc-node/internal/app/ethdemo"
	"bloc-node/internal/app/inclusion"
	"bloc-node/internal/app/placeholder"
	"btd/be"
	"github.com/anthdm/hbbft"
	ethcrypto "github.com/ethereum/go-ethereum/crypto"
)

// These tests drive one honest operator (0) of a four-operator cluster in which
// operator 3 is corrupt.

type discardTransport struct{}

func (discardTransport) Start(context.Context, EnvelopeHandler) error { return nil }
func (discardTransport) Send(context.Context, uint64, WireEnvelope) (transportSendResult, error) {
	return transportSendResult{}, nil
}
func (discardTransport) Close() error { return nil }

type byzantineFixture struct {
	t       *testing.T
	node    *Node
	batches []hbbft.AcceptedBatch
}

// newByzantineFixture accepts one valid transaction from each honest operator.
func newByzantineFixture(t *testing.T) *byzantineFixture {
	t.Helper()
	node, _ := decodeMetricsTestNode(t, 0)
	node.faults = FaultConfig{}
	node.suite = newSuite()
	node.transport = discardTransport{}
	node.peers = map[uint64]NodeConfig{0: {ID: 0}, 1: {ID: 1}, 2: {ID: 2}, 3: {ID: 3}}
	fixture := &byzantineFixture{t: t, node: node}
	for operator := range uint64(3) {
		fixture.accept(operator, fixture.item(fmt.Sprintf("honest-%d", operator), int(operator), 1, nil))
	}
	return fixture
}

// demoTx returns the signed Ethereum transaction that a test names by text.
func demoTx(t testing.TB, text string) ([]byte, ethdemo.Summary) {
	t.Helper()
	seed := int(binary.BigEndian.Uint32(ethcrypto.Keccak256([]byte(text))))
	raw, summary, err := ethdemo.Generate(seed, 0, 21_000, "10", seed, 0)
	if err != nil {
		t.Fatal(err)
	}
	return raw, summary
}

// item signs a correct placeholder for the transaction named text, except for the
// given change to its ciphertext.
func (f *byzantineFixture) item(text string, index int, fee int, change func(*be.Ciphertext)) []byte {
	f.t.Helper()
	raw, _ := demoTx(f.t, text)
	return f.sign(text, fee, f.request(text, raw, index, change))
}

func (f *byzantineFixture) request(account string, raw []byte, index int, change func(*be.Ciphertext)) placeholder.Request {
	f.t.Helper()
	_, address, err := placeholder.DemoKey(account)
	if err != nil {
		f.t.Fatal(err)
	}
	ciphertext, err := f.node.cluster.EncryptTxFor(raw, index, address.Bytes())
	if err != nil {
		f.t.Fatal(err)
	}
	if change != nil {
		change(&ciphertext)
	}
	encoded, err := ciphertext.MarshalBinary()
	if err != nil {
		f.t.Fatal(err)
	}
	return placeholder.Request{Slot: 1, TargetHash: ethcrypto.Keccak256Hash(raw), TargetGas: 21_000, Ciphertext: encoded}
}

func (f *byzantineFixture) sign(account string, fee int, request placeholder.Request) []byte {
	f.t.Helper()
	key, _, err := placeholder.DemoKey(account)
	if err != nil {
		f.t.Fatal(err)
	}
	request.FeePerGas = big.NewInt(int64(fee))
	signed, err := placeholder.Sign(request, key)
	if err != nil {
		f.t.Fatal(err)
	}
	return signed
}

// requireKept checks which placeholders stay in the block, by account.
func (f *byzantineFixture) requireKept(result *Result, want map[string]string) {
	f.t.Helper()
	kept := result.Materialized.KeptPlaceholders
	if len(kept) != len(want) || result.Metrics.KeptPlaceholders != len(want) {
		f.t.Fatalf("kept placeholders = %+v (metric %d), want %v", kept, result.Metrics.KeptPlaceholders, want)
	}
	for account, reason := range want {
		_, address, _ := placeholder.DemoKey(account)
		if !slices.ContainsFunc(kept, func(entry KeptPlaceholder) bool {
			return entry.From == address.Hex() && entry.Reason == reason && entry.Hash != "" && entry.PenaltyWei != "" && entry.PenaltyWei != "0"
		}) {
			f.t.Fatalf("no placeholder of %s kept for %s: %+v", account, reason, kept)
		}
	}
}

func (f *byzantineFixture) accept(operator uint64, items ...[]byte) {
	f.t.Helper()
	encoded, err := inclusion.EncodeList(InclusionList{Slot: 1, OperatorID: operator, Items: items})
	if err != nil {
		f.t.Fatal(err)
	}
	f.batches = append(f.batches, hbbft.AcceptedBatch{ProposerID: operator, Batch: encoded})
}

func (f *byzantineFixture) decide() {
	f.node.handleACSOutput(&hbbft.SlotOutput{Slot: 1, OrderedBatches: f.batches})
}

func (f *byzantineFixture) shares(operator int, plan be.BatchPlan) []WireShare {
	f.t.Helper()
	var out []WireShare
	for id := range plan.SubBatches {
		made, err := f.node.cluster.MakeShare(f.node.cluster.Shares[operator], plan, id)
		if err != nil {
			f.t.Fatal(err)
		}
		wire, err := f.node.marshalShare(made)
		if err != nil {
			f.t.Fatal(err)
		}
		out = append(out, wire)
	}
	return out
}

func (f *byzantineFixture) corrupted(shares []WireShare) []WireShare {
	f.t.Helper()
	out := slices.Clone(shares)
	for i := range out {
		point, err := unmarshalPointHex(f.node.suite, out[i].PointHex)
		if err != nil {
			f.t.Fatal(err)
		}
		if out[i].PointHex, err = marshalPointHex(point.Add(point, f.node.suite.G1().Point().Base())); err != nil {
			f.t.Fatal(err)
		}
	}
	return out
}

func (f *byzantineFixture) deliver(shares []WireShare) {
	for i := range shares {
		f.node.handleEnvelope(WireEnvelope{From: uint64(shares[i].OperatorID), Kind: "share", Slot: 1, Share: &shares[i]}, 1)
	}
}

func (f *byzantineFixture) requireResult(want ...string) *Result {
	f.t.Helper()
	if f.node.failure != nil {
		f.t.Fatalf("slot failed: %+v", f.node.failure)
	}
	if f.node.result == nil {
		f.t.Fatal("slot has no result")
	}
	var got []string
	for _, hash := range f.node.result.Materialized.EthereumTxHashes {
		if hash != "" {
			got = append(got, hash)
		}
	}
	var wantHashes []string
	for _, text := range want {
		_, summary := demoTx(f.t, text)
		wantHashes = append(wantHashes, summary.Hash)
	}
	slices.Sort(got)
	slices.Sort(wantHashes)
	if !slices.Equal(got, wantHashes) {
		f.t.Fatalf("decrypted %d transactions, want %v", len(got), want)
	}
	material := f.node.result.Materialized
	if len(material.PlaceholderHashes) != len(material.PlaintextHashes) {
		f.t.Fatalf("%d placeholder hashes for %d results", len(material.PlaceholderHashes), len(material.PlaintextHashes))
	}
	return f.node.result
}

var honestTexts = []string{"honest-0", "honest-1", "honest-2"}

func TestSlotCompletesWithoutTheCorruptOperatorsShares(t *testing.T) {
	f := newByzantineFixture(t)
	f.decide()
	f.deliver(f.shares(1, f.node.plan))
	if f.node.result != nil {
		t.Fatal("result produced below the threshold")
	}
	f.deliver(f.shares(2, f.node.plan))
	f.requireResult(honestTexts...)
}

func TestSlotRejectsWrongSharesAndWaitsForAnHonestOne(t *testing.T) {
	f := newByzantineFixture(t)
	f.decide()
	f.deliver(f.corrupted(f.shares(3, f.node.plan)))
	f.deliver(f.shares(1, f.node.plan))
	if f.node.metrics.CombineAttempts != 0 {
		t.Fatal("wrong shares counted toward the threshold")
	}
	if got, want := f.node.metrics.SharesRejected, len(f.node.plan.SubBatches); got != want {
		t.Fatalf("rejected shares = %d, want %d", got, want)
	}
	f.deliver(f.shares(2, f.node.plan))
	f.requireResult(honestTexts...)
	if f.node.metrics.CombineAttempts != 1 {
		t.Fatalf("combine attempts = %d, want 1", f.node.metrics.CombineAttempts)
	}
}

func TestRejectedShareCannotBeReplaced(t *testing.T) {
	f := newByzantineFixture(t)
	f.decide()
	good := f.shares(3, f.node.plan)
	f.deliver(f.corrupted(good))
	if err := f.node.addWireShare(good[0]); err == nil || !strings.Contains(err.Error(), "conflicting") {
		t.Fatalf("replacement share error = %v", err)
	}
}

// Shares can arrive before the local ACS decision, when nothing can be checked.
func TestEarlySharesAreCheckedOnceThePlanIsKnown(t *testing.T) {
	for _, workers := range []int{0, 4} {
		t.Run(fmt.Sprintf("workers-%d", workers), func(t *testing.T) {
			previous := runtime.GOMAXPROCS(4)
			t.Cleanup(func() { runtime.GOMAXPROCS(previous) })
			f := newByzantineFixture(t)
			f.node.cfg.Limits.MaxShareWorkers = workers
			plan := f.expectedPlan()
			f.deliver(f.corrupted(f.shares(3, plan)))
			f.deliver(f.shares(1, plan))
			f.decide()
			if f.node.result != nil || f.node.failure != nil {
				t.Fatal("slot ended with only two proven shares")
			}
			if got, want := f.node.metrics.SharesRejected, len(plan.SubBatches); got != want {
				t.Fatalf("rejected shares = %d, want %d", got, want)
			}
			f.deliver(f.shares(2, plan))
			f.requireResult(honestTexts...)
		})
	}

	t.Run("already at threshold", func(t *testing.T) {
		f := newByzantineFixture(t)
		plan := f.expectedPlan()
		f.deliver(f.shares(1, plan))
		f.deliver(f.shares(2, plan))
		f.decide()
		f.requireResult(honestTexts...)
	})
}

func (f *byzantineFixture) expectedPlan() be.BatchPlan {
	f.t.Helper()
	lists, dropped := decodeAcceptedLists(1, f.batches, f.node.cfg.BMax)
	if len(dropped) != 0 {
		f.t.Fatal(dropped)
	}
	merged := inclusion.Merge(1, lists, f.node.cfg.Blockspace, f.node.cfg.BMax, 1)
	encoded, senders := make([][]byte, len(merged.Items)), make([][]byte, len(merged.Items))
	for i, item := range merged.Items {
		encoded[i], senders[i] = item.Ciphertext, item.From.Bytes()
	}
	decoded, _, _, err := f.node.cluster.AdmitBatchBounded(encoded, senders, be.DecodeOptions{})
	if err != nil {
		f.t.Fatal(err)
	}
	plan, err := f.node.cluster.PlanDecodedBatch(decoded)
	if err != nil {
		f.t.Fatal(err)
	}
	return plan
}

func TestSlotDropsAnUnusableList(t *testing.T) {
	tooMany := make([][]byte, 9)
	encode := func(list InclusionList) []byte {
		encoded, err := inclusion.EncodeList(list)
		if err != nil {
			t.Fatal(err)
		}
		return encoded
	}
	for name, batch := range map[string][]byte{
		"garbage":        []byte("garbage"),
		"empty":          nil,
		"wrong slot":     encode(InclusionList{Slot: 2, OperatorID: 3}),
		"wrong operator": encode(InclusionList{Slot: 1, OperatorID: 0}),
		"too many items": encode(InclusionList{Slot: 1, OperatorID: 3, Items: tooMany}),
	} {
		t.Run(name, func(t *testing.T) {
			f := newByzantineFixture(t)
			f.batches = append(f.batches, hbbft.AcceptedBatch{ProposerID: 3, Batch: batch})
			f.decide()
			f.deliver(f.shares(1, f.node.plan))
			f.deliver(f.shares(2, f.node.plan))
			result := f.requireResult(honestTexts...)
			if result.Metrics.AgreedLists != 3 || result.Metrics.RejectedLists != 1 {
				t.Fatalf("lists = %d agreed, %d rejected, want 3 and 1", result.Metrics.AgreedLists, result.Metrics.RejectedLists)
			}
		})
	}
}

func (f *byzantineFixture) malformed(account string) []byte {
	return f.sign(account, 9, placeholder.Request{Slot: 1, TargetGas: 21_000, Ciphertext: []byte("not a ciphertext")})
}

func TestSlotDropsMalformedCiphertextsBeforePlanning(t *testing.T) {
	f := newByzantineFixture(t)
	badProof := f.item("bad-proof", 3, 8, func(ciphertext *be.Ciphertext) {
		ciphertext.Capsule.C.B = ciphertext.Capsule.C.A
	})
	f.accept(3, f.malformed("malformed"), badProof)
	f.decide()
	f.deliver(f.shares(1, f.node.plan))
	f.deliver(f.shares(2, f.node.plan))
	result := f.requireResult(honestTexts...)
	if result.Metrics.RejectedCiphertexts != 2 || result.Metrics.SelectedCiphertexts != 3 {
		t.Fatalf("rejected=%d selected=%d", result.Metrics.RejectedCiphertexts, result.Metrics.SelectedCiphertexts)
	}
	f.requireKept(result, map[string]string{"malformed": keptInvalidEncryption, "bad-proof": keptInvalidEncryption})

	honest := newByzantineFixture(t)
	honest.batches = f.batches[:3]
	honest.node.cluster = f.node.cluster
	honest.node.secret = f.node.secret
	honest.decide()
	if honest.node.plan.BatchID != f.node.plan.BatchID {
		t.Fatal("dropped ciphertexts changed the planned batch")
	}
}

func TestSlotCompletesEmptyWhenEveryCiphertextIsMalformed(t *testing.T) {
	f := newByzantineFixture(t)
	f.batches = nil
	f.accept(3, f.malformed("malformed"))
	f.decide()
	result := f.requireResult()
	if result.Metrics.RejectedCiphertexts != 1 || result.Ciphertexts != 0 {
		t.Fatalf("rejected=%d ciphertexts=%d", result.Metrics.RejectedCiphertexts, result.Ciphertexts)
	}
	f.requireKept(result, map[string]string{"malformed": keptInvalidEncryption})
}

// The payload looks valid until it is decrypted, whether or not operator 3 also
// sends its shares.
func TestSlotDiscardsOnlyAnUndecryptablePayload(t *testing.T) {
	for _, sends := range []bool{true, false} {
		t.Run(fmt.Sprintf("corrupt-operator-sends-shares-%t", sends), func(t *testing.T) {
			f := newByzantineFixture(t)
			f.accept(3, f.item("poison", 0, 9, func(ciphertext *be.Ciphertext) {
				ciphertext.EncryptedTx[len(ciphertext.EncryptedTx)-1] ^= 1
			}))
			f.decide()
			if sends {
				f.deliver(f.shares(3, f.node.plan))
			}
			f.deliver(f.shares(1, f.node.plan))
			f.deliver(f.shares(2, f.node.plan))
			result := f.requireResult(honestTexts...)
			if result.Metrics.UndecryptableCiphertexts != 1 {
				t.Fatalf("undecryptable ciphertexts = %d, want 1", result.Metrics.UndecryptableCiphertexts)
			}
			if !strings.HasPrefix(result.Plaintexts[0], "ERROR:") {
				t.Fatalf("discarded position = %q", result.Plaintexts[0])
			}
			f.requireKept(result, map[string]string{"poison": keptUndecryptable})
		})
	}
}

// Operator 3 lists enough garbage with the highest fees to fill the batch. The
// garbage has valid proofs, so only its share of the batch limits it.
func TestSlotLimitsAFloodingListToItsShare(t *testing.T) {
	f := newByzantineFixture(t)
	garbage := make([][]byte, f.node.cfg.BMax)
	for i := range garbage {
		garbage[i] = f.item(fmt.Sprintf("garbage-%d", i), i, 9, func(ciphertext *be.Ciphertext) {
			ciphertext.EncryptedTx[len(ciphertext.EncryptedTx)-1] ^= 1
		})
	}
	f.accept(3, garbage...)
	f.decide()
	f.deliver(f.shares(1, f.node.plan))
	f.deliver(f.shares(2, f.node.plan))
	result := f.requireResult(honestTexts...)
	if want := f.node.cfg.BMax / 4; result.Metrics.UndecryptableCiphertexts != want {
		t.Fatalf("garbage entries = %d, want one share of %d", result.Metrics.UndecryptableCiphertexts, want)
	}
}

// Mallory wraps Alice's ciphertext in a placeholder with a higher fee. Without the
// tie to the sender, Alice's transaction would be revealed but not included.
func TestSlotNeverDecryptsACopiedCiphertext(t *testing.T) {
	f := newByzantineFixture(t)
	raw, _ := demoTx(t, "honest-1")
	copied, err := placeholder.Parse(f.item("honest-1", 1, 1, nil), 1, 0)
	if err != nil {
		t.Fatal(err)
	}
	f.batches = f.batches[:1]
	alice := f.request("honest-1", raw, 1, nil)
	alice.Ciphertext = copied.Ciphertext
	f.accept(1, f.sign("honest-1", 1, alice))
	f.accept(3, f.sign("mallory", 9, alice))
	f.decide()
	f.deliver(f.shares(1, f.node.plan))
	f.deliver(f.shares(2, f.node.plan))
	f.requireKept(f.requireResult("honest-0", "honest-1"), map[string]string{"mallory": keptInvalidEncryption})
}

func TestSlotKeepsPlaceholdersThatHideAnotherTransaction(t *testing.T) {
	large, summary, err := ethdemo.Generate(1, 0, 8_000_000, "10", 1, 0)
	if err != nil || summary.Gas != 8_000_000 {
		t.Fatal(summary, err)
	}
	other, _ := demoTx(t, "other")
	for name, build := range map[string]func(*byzantineFixture) placeholder.Request{
		"more gas than reserved": func(f *byzantineFixture) placeholder.Request { return f.request("mallory", large, 3, nil) },
		"less gas than reserved": func(f *byzantineFixture) placeholder.Request {
			request := f.request("mallory", other, 3, nil)
			request.TargetGas = 8_000_000
			return request
		},
		"another transaction": func(f *byzantineFixture) placeholder.Request {
			request := f.request("mallory", other, 3, nil)
			request.TargetHash = ethcrypto.Keccak256Hash([]byte("promised"))
			return request
		},
		"random bytes": func(f *byzantineFixture) placeholder.Request {
			return f.request("mallory", []byte("not a transaction"), 3, nil)
		},
	} {
		t.Run(name, func(t *testing.T) {
			f := newByzantineFixture(t)
			f.accept(3, f.sign("mallory", 9, build(f)))
			f.decide()
			f.deliver(f.shares(1, f.node.plan))
			f.deliver(f.shares(2, f.node.plan))
			f.requireKept(f.requireResult(honestTexts...), map[string]string{"mallory": keptMismatch})
		})
	}
}

func TestWireShareRequiresACanonicalProof(t *testing.T) {
	f := newByzantineFixture(t)
	f.decide()
	valid := f.shares(1, f.node.plan)[0]
	for name, proof := range map[string][]byte{
		"missing": nil,
		"short":   valid.Proof[1:],
		"long":    append(slices.Clone(valid.Proof), 0),
	} {
		candidate := valid
		candidate.Proof = proof
		if err := f.node.addWireShare(candidate); err == nil || !strings.Contains(err.Error(), "proof") {
			t.Fatalf("%s proof error = %v", name, err)
		}
	}
	if err := f.node.addWireShare(valid); err != nil {
		t.Fatal(err)
	}
}

// The fault must reach the proof check, not fail earlier as a bad encoding.
func TestCorruptShareFaultSendsAWellFormedWrongShare(t *testing.T) {
	f := newByzantineFixture(t)
	f.decide()
	made, err := f.node.cluster.MakeShare(f.node.cluster.Shares[3], f.node.plan, 0)
	if err != nil {
		t.Fatal(err)
	}
	wrong := f.node.corruptShare(made)
	if made.Share.V.Equal(wrong.Share.V) {
		t.Fatal("fault did not change the share")
	}
	wire, err := f.node.marshalShare(wrong)
	if err != nil {
		t.Fatal(err)
	}
	if err := f.node.addWireShare(wire); err == nil || !strings.Contains(err.Error(), "is invalid") {
		t.Fatalf("corrupt share error = %v", err)
	}
}

func TestNewNodeRequiresMatchingVerificationKeys(t *testing.T) {
	dir := t.TempDir()
	if err := genConfig([]string{"--nodes", "4", "--bmax", "8", "--out", dir + "/cluster.json"}); err != nil {
		t.Fatal(err)
	}
	cfg, err := readConfig(dir + "/cluster.json")
	if err != nil {
		t.Fatal(err)
	}
	secret, err := readNodeSecrets(dir + "/secrets/operator-1.json")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := newNode(cfg, secret, 1, FaultConfig{}); err != nil {
		t.Fatalf("generated config rejected: %v", err)
	}
	for name, change := range map[string]func([]NodeConfig){
		"missing": func(nodes []NodeConfig) { nodes[2].BTEVerificationKeyHex = "" },
		"swapped": func(nodes []NodeConfig) {
			nodes[2].BTEVerificationKeyHex, nodes[3].BTEVerificationKeyHex = nodes[3].BTEVerificationKeyHex, nodes[2].BTEVerificationKeyHex
		},
	} {
		changed := cfg
		changed.Nodes = slices.Clone(cfg.Nodes)
		change(changed.Nodes)
		if _, err := newNode(changed, secret, 1, FaultConfig{}); err == nil || !strings.Contains(err.Error(), "verification key") {
			t.Fatalf("%s key error = %v", name, err)
		}
	}
	other, err := readNodeSecrets(dir + "/secrets/operator-2.json")
	if err != nil {
		t.Fatal(err)
	}
	secret.BTEShareScalarHex = other.BTEShareScalarHex
	if _, err := newNode(cfg, secret, 1, FaultConfig{}); err == nil || !strings.Contains(err.Error(), "secret share") {
		t.Fatalf("foreign secret share error = %v", err)
	}
}
