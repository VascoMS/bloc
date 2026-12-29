package be

import (
	"bytes"
	"testing"

	"github.com/stretchr/testify/require"
	"go.dedis.ch/kyber/v4"
	"go.dedis.ch/kyber/v4/share"
)

func shareProofFixture(t *testing.T, count int) (*ClusterBTE, BatchPlan, [][]byte) {
	t.Helper()
	cluster := newTestCluster(t, 8, 4, 3)
	raw := make([][]byte, count)
	ciphertexts := make([]Ciphertext, count)
	for i := range raw {
		raw[i] = []byte{byte('a' + i)}
		var err error
		ciphertexts[i], err = cluster.EncryptTx(raw[i], i)
		require.NoError(t, err)
	}
	plan, err := cluster.PlanBatch(ciphertexts)
	require.NoError(t, err)
	return cluster, plan, raw
}

func allShares(t *testing.T, cluster *ClusterBTE, plan BatchPlan, operators ...int) []DecryptionShare {
	t.Helper()
	var out []DecryptionShare
	for id := range plan.SubBatches {
		for _, operator := range operators {
			made, err := cluster.MakeShare(cluster.Shares[operator], plan, id)
			require.NoError(t, err)
			out = append(out, made)
		}
	}
	return out
}

func TestVerifyShareAcceptsEveryOperatorShare(t *testing.T) {
	cluster, plan, _ := shareProofFixture(t, 4)
	for _, candidate := range allShares(t, cluster, plan, 0, 1, 2, 3) {
		require.NoError(t, cluster.VerifyShare(plan, candidate))
	}
}

func TestVerifyShareRejectsAnythingTheProofDoesNotCover(t *testing.T) {
	cluster, plan, _ := shareProofFixture(t, 4)
	g := cluster.btd.suite.G1()
	made := func(operator, subBatchID int) DecryptionShare {
		candidate, err := cluster.MakeShare(cluster.Shares[operator], plan, subBatchID)
		require.NoError(t, err)
		return candidate
	}
	otherPlan := plan
	otherPlan.BatchID[0] ^= 1
	tests := map[string]struct {
		plan  BatchPlan
		share func() DecryptionShare
	}{
		"wrong point": {plan, func() DecryptionShare {
			candidate := made(0, 0)
			candidate.Share.V = g.Point().Add(candidate.Share.V, g.Point().Base())
			return candidate
		}},
		"missing proof": {plan, func() DecryptionShare {
			candidate := made(0, 0)
			candidate.Proof = ShareProof{}
			return candidate
		}},
		"changed challenge": {plan, func() DecryptionShare {
			candidate := made(0, 0)
			candidate.Proof.C = g.Scalar().Add(candidate.Proof.C, g.Scalar().One())
			return candidate
		}},
		"changed response": {plan, func() DecryptionShare {
			candidate := made(0, 0)
			candidate.Proof.Z = g.Scalar().Add(candidate.Proof.Z, g.Scalar().One())
			return candidate
		}},
		"another operator": {plan, func() DecryptionShare {
			candidate := made(0, 0)
			candidate.OperatorID = 1
			candidate.Share = &share.PubShare{I: 1, V: candidate.Share.V}
			return candidate
		}},
		"another sub-batch": {plan, func() DecryptionShare {
			candidate := made(0, 0)
			candidate.SubBatchID = 1
			return candidate
		}},
		"another batch": {otherPlan, func() DecryptionShare {
			candidate := made(0, 0)
			candidate.BatchID = otherPlan.BatchID
			return candidate
		}},
		"operator out of range": {plan, func() DecryptionShare {
			candidate := made(0, 0)
			candidate.OperatorID = 4
			candidate.Share = &share.PubShare{I: 4, V: candidate.Share.V}
			return candidate
		}},
		"sub-batch out of range": {plan, func() DecryptionShare {
			candidate := made(0, 0)
			candidate.SubBatchID = len(plan.SubBatches)
			return candidate
		}},
		"nil point": {plan, func() DecryptionShare {
			candidate := made(0, 0)
			candidate.Share = nil
			return candidate
		}},
	}
	for name, test := range tests {
		t.Run(name, func(t *testing.T) {
			require.Error(t, cluster.VerifyShare(test.plan, test.share()))
		})
	}
}

// Reusing a nonce across shares would reveal the operator's secret key.
func TestMakeShareUsesFreshProofNonce(t *testing.T) {
	cluster, plan, _ := shareProofFixture(t, 1)
	first := allShares(t, cluster, plan, 0)[0]
	second := allShares(t, cluster, plan, 0)[0]
	require.True(t, first.Share.V.Equal(second.Share.V))
	require.False(t, first.Proof.C.Equal(second.Proof.C))
	require.False(t, first.Proof.Z.Equal(second.Proof.Z))
}

func TestShareProofEncodingRoundTripsAndIsCanonical(t *testing.T) {
	cluster, plan, _ := shareProofFixture(t, 1)
	candidate := allShares(t, cluster, plan, 0)[0]
	encoded, err := candidate.Proof.MarshalBinary()
	require.NoError(t, err)
	require.Len(t, encoded, ShareProofSize)

	decoded, err := cluster.UnmarshalShareProof(encoded)
	require.NoError(t, err)
	candidate.Proof = decoded
	require.NoError(t, cluster.VerifyShare(plan, candidate))

	for name, raw := range map[string][]byte{
		"empty":           nil,
		"short":           encoded[:ShareProofSize-1],
		"long":            append(bytes.Clone(encoded), 0),
		"scalar overflow": bytes.Repeat([]byte{0xff}, ShareProofSize),
	} {
		_, err := cluster.UnmarshalShareProof(raw)
		require.Error(t, err, name)
	}
	_, err = ShareProof{}.MarshalBinary()
	require.Error(t, err)
}

func TestSetVerificationKeysRequiresKeysOfThisCluster(t *testing.T) {
	cluster, plan, _ := shareProofFixture(t, 1)
	g := cluster.btd.suite.G1()
	keys := cluster.VerificationKeys()
	require.Len(t, keys, 4)
	node := NewNode(cluster.btd, cluster.PK.Point, cluster.Shares[0], 4, 3)
	candidate := allShares(t, cluster, plan, 1)[0]
	require.ErrorContains(t, node.VerifyShare(plan, candidate), "verification keys")

	replaced := func(index int, key kyber.Point) []kyber.Point {
		out := append([]kyber.Point(nil), keys...)
		out[index] = key
		return out
	}
	foreign := newTestCluster(t, 8, 4, 3).VerificationKeys()
	for name, bad := range map[string][]kyber.Point{
		"missing":         keys[:3],
		"nil":             replaced(2, nil),
		"wrong first key": replaced(0, g.Point().Base()),
		"wrong last key":  replaced(3, g.Point().Base()),
		"swapped":         {keys[1], keys[0], keys[2], keys[3]},
		"another cluster": foreign,
	} {
		require.Error(t, node.SetVerificationKeys(bad), name)
	}
	require.NoError(t, node.SetVerificationKeys(keys))
	require.NoError(t, node.VerifyShare(plan, candidate))
}

func TestSetVerificationKeysRejectsForeignSecretShare(t *testing.T) {
	cluster, _, _ := shareProofFixture(t, 1)
	secret := SecretShare{OperatorID: 0, Share: &share.PriShare{I: 0, V: cluster.Shares[1].Share.V}}
	node := NewNode(cluster.btd, cluster.PK.Point, secret, 4, 3)
	require.ErrorContains(t, node.SetVerificationKeys(cluster.VerificationKeys()), "secret share")
}

func TestClusterFromThresholdSharesDerivesEveryVerificationKey(t *testing.T) {
	cluster, plan, _ := shareProofFixture(t, 1)
	var secrets []*share.PriShare
	for _, operator := range []int{3, 0, 2} {
		secrets = append(secrets, cluster.Shares[operator].Share)
	}
	restored, err := NewClusterBTEFromShares(cluster.btd, cluster.PK.Point, secrets, 4, 3)
	require.NoError(t, err)
	require.NoError(t, restored.VerifyShare(plan, allShares(t, cluster, plan, 1)[0]))
}

// A valid key is certain once the shares are proven, so only the bad item is
// discarded and the rest of its sub-batch survives.
func TestCombineSharesDiscardsOnlyUndecryptableItems(t *testing.T) {
	cluster, plan, raw := shareProofFixture(t, 8)
	require.Equal(t, []int{0, 6}, planPositions(plan)[0])
	bad := plan.SubBatches[0][1].Ciphertext.EncryptedTx
	bad[len(bad)-1] ^= 1

	results, err := cluster.CombineShares(plan, allShares(t, cluster, plan, 0, 1, 2))
	require.NoError(t, err)
	require.Len(t, results, 8)
	for i, result := range results {
		if i == 6 {
			require.ErrorContains(t, result.Err, "message authentication failed")
			require.Nil(t, result.Plaintext)
			continue
		}
		require.NoError(t, result.Err)
		require.Equal(t, raw[i], result.Plaintext)
	}
}

func TestCombineSharesNeedsThresholdProvenShares(t *testing.T) {
	cluster, plan, raw := shareProofFixture(t, 8)
	shares := allShares(t, cluster, plan, 0, 1, 2, 3)
	corruptParallelCandidate(cluster, shares, 2)

	results, err := cluster.CombineShares(plan, shares)
	require.NoError(t, err)
	requireParallelPlaintexts(t, results, raw)

	var withoutLast []DecryptionShare
	for _, candidate := range shares {
		if candidate.OperatorID != 3 {
			withoutLast = append(withoutLast, candidate)
		}
	}
	_, err = cluster.CombineShares(plan, withoutLast)
	var failure *SubBatchError
	require.ErrorAs(t, err, &failure)
	require.Equal(t, 2, failure.SubBatchID)
	require.ErrorContains(t, err, "2 valid shares, need 3")
}

func TestAdmitBatchDropsBadCiphertextsAndMatchesAnHonestPlan(t *testing.T) {
	cluster := newTestCluster(t, 8, 4, 3)
	encoded := make([][]byte, 5)
	for i := range encoded {
		ciphertext, err := cluster.EncryptTx([]byte{byte('a' + i)}, i)
		require.NoError(t, err)
		if i == 3 {
			// A well-formed capsule whose proof no longer matches.
			ciphertext.Capsule.Gamma = cluster.pickGT()
		}
		encoded[i], err = ciphertext.MarshalBinary()
		require.NoError(t, err)
	}
	encoded[1] = []byte("malformed")
	want := [][]byte{encoded[0], encoded[2], encoded[4]}

	for _, workers := range []int{1, 4} {
		admitted, rejected, stats, err := cluster.AdmitBatchBounded(encoded, nil, DecodeOptions{MaxWorkers: workers})
		require.NoError(t, err)
		require.Equal(t, workers, stats.ConfiguredWorkers)
		require.Equal(t, 3, admitted.Len())
		require.Len(t, rejected, 5)
		for i, reason := range rejected {
			require.Equal(t, i == 1 || i == 3, reason != nil, "item %d: %v", i, reason)
		}
		require.ErrorContains(t, rejected[3], "proof")

		plan, err := cluster.PlanDecodedBatch(admitted)
		require.NoError(t, err)
		require.Equal(t, computeBatchIDFromEncoded(want), plan.BatchID)
		results, err := cluster.CombineShares(plan, allShares(t, cluster, plan, 0, 1, 2))
		require.NoError(t, err)
		requireParallelPlaintexts(t, results, [][]byte{[]byte("a"), []byte("c"), []byte("e")})
	}
}

func TestAdmitBatchHandlesNothingValidAndOversize(t *testing.T) {
	cluster := newTestCluster(t, 8, 4, 3)
	admitted, rejected, _, err := cluster.AdmitBatchBounded([][]byte{nil, []byte("x")}, nil, DecodeOptions{MaxWorkers: 2})
	require.NoError(t, err)
	require.Zero(t, admitted.Len())
	require.Error(t, rejected[0])
	require.Error(t, rejected[1])

	_, _, _, err = cluster.AdmitBatchBounded(make([][]byte, 9), nil, DecodeOptions{})
	require.ErrorContains(t, err, "exceeds BMax")
	_, _, _, err = cluster.AdmitBatchBounded(nil, nil, DecodeOptions{MaxWorkers: -1})
	require.Error(t, err)
}

// A copier can wrap somebody else's ciphertext in its own transaction. The proof
// names the original sender, so the copy must be dropped before decryption.
func TestAdmitBatchDropsCiphertextsCopiedFromAnotherSender(t *testing.T) {
	cluster := newTestCluster(t, 8, 4, 3)
	alice, mallory := []byte("alice"), []byte("mallory")
	encode := func(context []byte) []byte {
		t.Helper()
		ciphertext, err := cluster.EncryptTxFor([]byte("swap"), 0, context)
		require.NoError(t, err)
		encoded, err := ciphertext.MarshalBinary()
		require.NoError(t, err)
		return encoded
	}
	bound, unbound := encode(alice), encode(nil)

	admitted, rejected, _, err := cluster.AdmitBatchBounded(
		[][]byte{bound, bound, bound, unbound, unbound},
		[][]byte{alice, mallory, nil, nil, mallory}, DecodeOptions{})
	require.NoError(t, err)
	require.Equal(t, 2, admitted.Len())
	for i, copied := range []bool{false, true, true, false, true} {
		require.Equal(t, copied, rejected[i] != nil, "ciphertext %d: %v", i, rejected[i])
	}

	plan, err := cluster.PlanDecodedBatch(admitted)
	require.NoError(t, err)
	results, err := cluster.CombineShares(plan, allShares(t, cluster, plan, 0, 1, 2))
	require.NoError(t, err)
	requireParallelPlaintexts(t, results, [][]byte{[]byte("swap"), []byte("swap")})

	_, _, _, err = cluster.AdmitBatchBounded([][]byte{bound}, [][]byte{}, DecodeOptions{})
	require.ErrorContains(t, err, "contexts")
}
