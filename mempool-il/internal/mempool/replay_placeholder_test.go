package mempool

import (
	"encoding/hex"
	"encoding/json"
	"math/big"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"btd/be"
	"btd/curves"
	"github.com/ethereum/go-ethereum/common"
	"github.com/ethereum/go-ethereum/core/types"
	ethcrypto "github.com/ethereum/go-ethereum/crypto"
	"go.dedis.ch/kyber/v4/pairing/bls12381/kilic"
)

func TestReplayPlaceholderSourceEncryptsCorpusTargets(t *testing.T) {
	dir := t.TempDir()
	cluster, clusterPath, corpusPath, rawTarget := writeReplayFixture(t, dir)

	source, err := NewReplayPlaceholderClient(ReplayPlaceholderConfig{CorpusPath: corpusPath, ClusterPath: clusterPath, Slot: 7, MinPenaltyGwei: 2 * DefaultMinPenaltyGwei})
	if err != nil {
		t.Fatalf("new replay source: %v", err)
	}
	items, err := source.Fetch(t.Context())
	if err != nil {
		t.Fatalf("fetch: %v", err)
	}
	if len(items) != 1 {
		t.Fatalf("items = %d, want 1", len(items))
	}
	item := items[0]
	if item.Kind != TxKindPlaceholder {
		t.Fatalf("kind = %q", item.Kind)
	}
	if item.RawTx == strings.ToLower("0x"+hex.EncodeToString(rawTarget)) {
		t.Fatalf("placeholder raw transaction exposed the target raw transaction")
	}
	if item.EncryptedPayloadHex == "" || item.TargetTxHash == "" || item.PlaceholderTxHash == "" {
		t.Fatalf("missing placeholder metadata: %+v", item)
	}
	if item.TargetTxSizeBytes != len(rawTarget) {
		t.Fatalf("target size = %d, want %d", item.TargetTxSizeBytes, len(rawTarget))
	}
	// The entry reserves enough gas for the target and for the placeholder itself.
	if want := max(item.Placeholder.RequestedGas, item.PlaceholderGasEstimate); item.Gas != want {
		t.Fatalf("gas = %d, want reserved gas %d", item.Gas, want)
	}
	requireSignedPlaceholder(t, cluster, item, 7, "2000000000000000")
	parsed, err := ParsePlaceholderCalldata(item.Input)
	if err != nil {
		t.Fatalf("parse generated placeholder calldata: %v", err)
	}
	if parsed.EncryptedPayloadHex != item.EncryptedPayloadHex {
		t.Fatalf("encrypted payload was not derived from placeholder calldata")
	}

	plaintext := decryptReplayPayload(t, cluster, item)
	if string(plaintext) != string(rawTarget) {
		t.Fatalf("decrypted target mismatch")
	}
}

func TestReplayPlaceholderSplitEncryptionBoundary(t *testing.T) {
	dir := t.TempDir()
	cluster, clusterPath, _, rawTarget := writeReplayFixture(t, dir)
	clusterConfig, err := readReplayCluster(clusterPath)
	if err != nil {
		t.Fatalf("read replay cluster: %v", err)
	}
	encryptor, err := newReplayEncryptor(clusterConfig)
	if err != nil {
		t.Fatalf("new replay encryptor: %v", err)
	}
	target, err := parseTargetRawTx("0x" + hex.EncodeToString(rawTarget))
	if err != nil {
		t.Fatalf("parse target: %v", err)
	}

	encoded, err := encryptReplayTarget(target, 3, 7, clusterConfig, encryptor)
	if err != nil {
		t.Fatalf("encrypt replay target: %v", err)
	}
	item, err := buildMockPlaceholderFromCiphertext(target, 3, 7, 0, encoded)
	if err != nil {
		t.Fatalf("build placeholder from ciphertext: %v", err)
	}

	plaintext := decryptReplayPayload(t, cluster, item)
	if string(plaintext) != string(rawTarget) {
		t.Fatalf("decrypted target mismatch")
	}
	if got := strings.TrimPrefix(item.EncryptedPayloadHex, "0x"); got != hex.EncodeToString(encoded) {
		t.Fatalf("placeholder payload does not match encrypted boundary")
	}
}

// requireSignedPlaceholder checks the signed bytes a node receives: the target
// slot, the penalty, and that the ciphertext belongs to the signing account.
func requireSignedPlaceholder(t *testing.T, cluster *be.ClusterBTE, item Transaction, slot uint64, penaltyWei string) {
	t.Helper()
	raw, err := decodeHexStrict(item.PlaceholderTxRaw)
	if err != nil {
		t.Fatal(err)
	}
	var tx types.Transaction
	if err := tx.UnmarshalBinary(raw); err != nil {
		t.Fatal(err)
	}
	from, err := types.Sender(types.LatestSignerForChainID(tx.ChainId()), &tx)
	if err != nil || !strings.EqualFold(from.Hex(), item.From) {
		t.Fatalf("placeholder signed by %s, item says %s: %v", from, item.From, err)
	}
	parsed, err := ParsePlaceholderCalldata("0x" + hex.EncodeToString(tx.Data()))
	if err != nil {
		t.Fatal(err)
	}
	if parsed.Slot != slot || parsed.EncryptedPayloadHex != item.EncryptedPayloadHex {
		t.Fatalf("placeholder targets slot %d, want %d", parsed.Slot, slot)
	}
	if got := tx.Value().String(); got != penaltyWei {
		t.Fatalf("penalty = %s wei, want %s", got, penaltyWei)
	}
	ciphertext, err := decodeHexStrict(item.EncryptedPayloadHex)
	if err != nil {
		t.Fatal(err)
	}
	_, rejected, _, err := cluster.AdmitBatchBounded([][]byte{ciphertext}, [][]byte{from.Bytes()}, be.DecodeOptions{})
	if err != nil || rejected[0] != nil {
		t.Fatalf("ciphertext is not bound to its sender: %v %v", err, rejected)
	}
}

func TestSignedMockPlaceholderUsesEIP7623CarrierGasLimit(t *testing.T) {
	calldata := buildPlaceholderCalldata(1, "0xabc", 21_000, []byte{0x00, 0x01, 0x02})
	_, summary, err := signMockPlaceholderTx(0, calldata, "100", 0)
	if err != nil {
		t.Fatalf("sign mock placeholder: %v", err)
	}
	if got, want := summary.Gas, estimateCarrierGas(calldata); got != want {
		t.Fatalf("placeholder gas = %d, want EIP-7623 estimate %d", got, want)
	}
}

func TestMockPlaceholderPenaltyFollowsTheReservedGasAboveTheMinimum(t *testing.T) {
	signed, _, err := signMockPlaceholderTx(0, buildPlaceholderCalldata(1, "0xabc", 200_000, []byte{1}), "10000000000", DefaultMinPenaltyGwei)
	if err != nil {
		t.Fatal(err)
	}
	var tx types.Transaction
	if err := tx.UnmarshalBinary(signed); err != nil {
		t.Fatal(err)
	}
	if got := tx.Value().String(); got != "2000000000000000" {
		t.Fatalf("penalty = %s wei, want 200,000 gas at 10 gwei", got)
	}
}

// bloc-node reads this file in its own tests, so the two modules cannot drift
// apart on the placeholder format.
func TestMockPlaceholderMatchesTheFormatNodesCheck(t *testing.T) {
	signed, _, err := signMockPlaceholderTx(4, buildPlaceholderCalldata(9, "0xabc", 200_000, []byte("ciphertext")), "7", DefaultMinPenaltyGwei)
	if err != nil {
		t.Fatal(err)
	}
	shared, err := os.ReadFile(filepath.Join("..", "..", "..", "bloc-node", "internal", "app", "placeholder", "testdata", "mempool-placeholder.hex"))
	if err != nil {
		t.Fatal(err)
	}
	if got := hex.EncodeToString(signed); got != strings.TrimSpace(string(shared)) {
		t.Fatalf("placeholder changed; update the shared file and the bloc-node parser together:\n%s", got)
	}
}

func writeReplayFixture(t *testing.T, dir string) (*be.ClusterBTE, string, string, []byte) {
	t.Helper()
	suite := curves.NewSuite(kilic.NewBLS12381Suite())
	crs, err := be.GeneratePublicCRS(suite, 8)
	if err != nil {
		t.Fatalf("generate public CRS: %v", err)
	}
	btd, err := be.NewBTDFromPublicCRS(suite, 8, crs)
	if err != nil {
		t.Fatalf("load public CRS: %v", err)
	}
	shares, pk := btd.KeyGen(4, 3)
	cluster := be.NewClusterBTE(btd, pk, shares)
	pkBytes, err := pk.MarshalBinary()
	if err != nil {
		t.Fatalf("marshal pk: %v", err)
	}
	clusterDoc := map[string]any{
		"version":        "bloc-cluster-v3",
		"cluster_id":     "replay-test",
		"bmax":           8,
		"n":              4,
		"threshold":      3,
		"crs_file":       "cluster.crs",
		"crs_sha256":     hashHex(crs),
		"public_key_hex": hex.EncodeToString(pkBytes),
	}
	if err := os.WriteFile(filepath.Join(dir, "cluster.crs"), crs, 0644); err != nil {
		t.Fatalf("write CRS: %v", err)
	}
	clusterPath := filepath.Join(dir, "cluster.json")
	data, _ := json.Marshal(clusterDoc)
	if err := os.WriteFile(clusterPath, data, 0644); err != nil {
		t.Fatalf("write cluster: %v", err)
	}
	rawTarget := signedTestTx(t)
	corpusPath := filepath.Join(dir, "corpus.jsonl")
	line := `{"raw_tx":"0x` + hex.EncodeToString(rawTarget) + `"}` + "\n"
	if err := os.WriteFile(corpusPath, []byte(line), 0644); err != nil {
		t.Fatalf("write corpus: %v", err)
	}
	return cluster, clusterPath, corpusPath, rawTarget
}

func signedTestTx(t *testing.T) []byte {
	t.Helper()
	key, err := ethcrypto.ToECDSA(common.Hex2Bytes("0123456789abcdef0123456789abcdef0123456789abcdef0123456789abcdef"))
	if err != nil {
		t.Fatalf("key: %v", err)
	}
	to := common.HexToAddress("0x000000000000000000000000000000000000c0de")
	tx := types.NewTx(&types.DynamicFeeTx{
		ChainID:   big.NewInt(1337),
		Nonce:     1,
		GasTipCap: big.NewInt(1),
		GasFeeCap: big.NewInt(100),
		Gas:       22000,
		To:        &to,
		Value:     big.NewInt(0),
		Data:      []byte{0x01, 0x02, 0x03},
	})
	signed, err := types.SignTx(tx, types.LatestSignerForChainID(big.NewInt(1337)), key)
	if err != nil {
		t.Fatalf("sign: %v", err)
	}
	raw, err := signed.MarshalBinary()
	if err != nil {
		t.Fatalf("marshal: %v", err)
	}
	return raw
}

func decryptReplayPayload(t *testing.T, cluster *be.ClusterBTE, item Transaction) []byte {
	t.Helper()
	payload, err := hex.DecodeString(strings.TrimPrefix(item.EncryptedPayloadHex, "0x"))
	if err != nil {
		t.Fatalf("decode payload: %v", err)
	}
	admitted, _, _, err := cluster.AdmitBatchBounded([][]byte{payload}, [][]byte{common.HexToAddress(item.From).Bytes()}, be.DecodeOptions{})
	if err != nil {
		t.Fatalf("admit ciphertext: %v", err)
	}
	plan, err := cluster.PlanDecodedBatch(admitted)
	if err != nil {
		t.Fatalf("plan: %v", err)
	}
	var shares []be.DecryptionShare
	for i := 0; i < 3; i++ {
		share, err := cluster.MakeShare(cluster.Shares[i], plan, 0)
		if err != nil {
			t.Fatalf("share: %v", err)
		}
		shares = append(shares, share)
	}
	results, err := cluster.CombineShares(plan, shares)
	if err != nil {
		t.Fatalf("combine: %v", err)
	}
	if len(results) != 1 || results[0].Err != nil {
		t.Fatalf("bad results: %+v", results)
	}
	return results[0].Plaintext
}
