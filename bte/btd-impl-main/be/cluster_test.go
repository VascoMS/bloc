package be

import (
	"bytes"
	"encoding/binary"
	"fmt"
	"runtime"
	"strings"
	"testing"

	"btd/curves"

	"github.com/stretchr/testify/require"
	"go.dedis.ch/kyber/v4"
	"go.dedis.ch/kyber/v4/pairing/bls12381/kilic"
	"go.dedis.ch/kyber/v4/share"
)

func newTestCluster(t testing.TB, bMax, n, threshold int) *ClusterBTE {
	t.Helper()
	suite := curves.NewSuite(kilic.NewBLS12381Suite())
	btd := NewBTD(suite, bMax)
	shares, pk := btd.KeyGen(n, threshold)
	return NewClusterBTE(btd, pk, shares)
}

func TestPublicConfigIDBindsClusterPublicInputs(t *testing.T) {
	cluster := newTestCluster(t, 8, 4, 3)
	crsDigest := strings.Repeat("ab", 32)

	first, err := PublicConfigID(cluster.Params.BMax, crsDigest, cluster.PK.Point)
	require.NoError(t, err)
	second, err := PublicConfigID(cluster.Params.BMax, strings.ToUpper(crsDigest), cluster.PK.Point)
	require.NoError(t, err)
	require.Equal(t, first, second)

	otherBMax, err := PublicConfigID(cluster.Params.BMax+1, crsDigest, cluster.PK.Point)
	require.NoError(t, err)
	require.NotEqual(t, first, otherBMax)
}

func TestBatchCombineMessagesReturnsPlaintexts(t *testing.T) {
	cluster := newTestCluster(t, 8, 10, 5)
	msgs := make([]kyber.Point, 4)
	cts := make([]CT, len(msgs))
	for i := range msgs {
		msgs[i] = cluster.pickGT()
		ct, err := cluster.btd.Enc(cluster.PK.Point, i, msgs[i])
		require.NoError(t, err)
		cts[i] = ct
	}
	decShares := make([]*share.PubShare, cluster.btd.T)
	for i := 0; i < cluster.btd.T; i++ {
		decShare, err := cluster.btd.BatchDec(cts, i, true)
		require.NoError(t, err)
		decShares[i] = decShare
	}
	decrypted, _, err := cluster.btd.BatchCombineMessages(cts, decShares, true)
	require.NoError(t, err)
	require.Len(t, decrypted, len(msgs))
	for i := range msgs {
		require.True(t, decrypted[i].Equal(msgs[i]))
	}
}

func TestVerifyCTRejectsMutations(t *testing.T) {
	cluster := newTestCluster(t, 8, 10, 5)
	msg := cluster.pickGT()
	ct, err := cluster.btd.Enc(cluster.PK.Point, 1, msg)
	require.NoError(t, err)
	ok, err := cluster.btd.VerifyCT(ct)
	require.NoError(t, err)
	require.True(t, ok)

	tests := map[string]func(CT) CT{
		"gamma": func(mut CT) CT {
			mut.Gamma = cluster.btd.suite.GT().Point().Add(mut.Gamma, cluster.pickGT())
			return mut
		},
		"punctured key": func(mut CT) CT {
			mut.Kp = cluster.btd.suite.G1().Point().Add(mut.Kp, cluster.btd.suite.G1().Point().Base())
			return mut
		},
		"elgamal A": func(mut CT) CT {
			mut.C.A = cluster.btd.suite.G1().Point().Add(mut.C.A, cluster.btd.suite.G1().Point().Base())
			return mut
		},
		"elgamal B": func(mut CT) CT {
			mut.C.B = cluster.btd.suite.G1().Point().Add(mut.C.B, cluster.btd.suite.G1().Point().Base())
			return mut
		},
		"index": func(mut CT) CT {
			mut.I = 2
			return mut
		},
		"proof Ap": func(mut CT) CT {
			mut.Pi.Ap = cluster.btd.suite.G1().Point().Add(mut.Pi.Ap, cluster.btd.suite.G1().Point().Base())
			return mut
		},
		"proof Bp": func(mut CT) CT {
			mut.Pi.Bp = cluster.btd.suite.G1().Point().Add(mut.Pi.Bp, cluster.btd.suite.G1().Point().Base())
			return mut
		},
		"proof Yp": func(mut CT) CT {
			mut.Pi.Yp = cluster.btd.suite.G1().Point().Add(mut.Pi.Yp, cluster.btd.suite.G1().Point().Base())
			return mut
		},
		"proof KHat": func(mut CT) CT {
			mut.Pi.KHat = cluster.btd.suite.G1().Scalar().Add(mut.Pi.KHat, cluster.btd.suite.G1().Scalar().One())
			return mut
		},
		"proof UHat": func(mut CT) CT {
			mut.Pi.UHat = cluster.btd.suite.G1().Scalar().Add(mut.Pi.UHat, cluster.btd.suite.G1().Scalar().One())
			return mut
		},
	}
	for name, mutate := range tests {
		t.Run(name, func(t *testing.T) {
			ok, err := cluster.btd.VerifyCT(mutate(ct))
			require.NoError(t, err)
			require.False(t, ok)
		})
	}
}

func TestProofChallengeBindsSelectedCRSPoint(t *testing.T) {
	cluster := newTestCluster(t, 8, 10, 5)
	ct, err := cluster.btd.Enc(cluster.PK.Point, 3, cluster.pickGT())
	require.NoError(t, err)

	original, err := cluster.btd.SHash(cluster.PK.Point, ct, ct.Pi.Ap, ct.Pi.Bp, ct.Pi.Yp)
	require.NoError(t, err)

	selected := cluster.btd.prf.G1xi[ct.I]
	cluster.btd.prf.G1xi[ct.I] = cluster.btd.suite.G1().Point().Add(
		selected,
		cluster.btd.suite.G1().Point().Base(),
	)
	t.Cleanup(func() {
		cluster.btd.prf.G1xi[ct.I] = selected
	})

	changed, err := cluster.btd.SHash(cluster.PK.Point, ct, ct.Pi.Ap, ct.Pi.Bp, ct.Pi.Yp)
	require.NoError(t, err)
	require.False(t, original.Equal(changed))
}

func TestCapsuleEncodingContainsOnlyCryptographicStatement(t *testing.T) {
	cluster := newTestCluster(t, 8, 10, 5)
	ct, err := cluster.btd.Enc(cluster.PK.Point, 3, cluster.pickGT())
	require.NoError(t, err)

	var expected bytes.Buffer
	require.NoError(t, binary.Write(&expected, binary.BigEndian, int64(ct.I)))
	for _, point := range []kyber.Point{
		ct.Gamma,
		ct.Kp,
		ct.C.A,
		ct.C.B,
		ct.Pi.Ap,
		ct.Pi.Bp,
		ct.Pi.Yp,
	} {
		encoded, marshalErr := point.MarshalBinary()
		require.NoError(t, marshalErr)
		require.NoError(t, binary.Write(&expected, binary.BigEndian, uint64(len(encoded))))
		_, writeErr := expected.Write(encoded)
		require.NoError(t, writeErr)
	}
	for _, scalar := range []kyber.Scalar{ct.Pi.KHat, ct.Pi.UHat} {
		encoded, marshalErr := scalar.MarshalBinary()
		require.NoError(t, marshalErr)
		require.NoError(t, binary.Write(&expected, binary.BigEndian, uint64(len(encoded))))
		_, writeErr := expected.Write(encoded)
		require.NoError(t, writeErr)
	}

	actual, err := ct.MarshalBinary()
	require.NoError(t, err)
	require.Equal(t, expected.Bytes(), actual)
}

func TestHybridEncryptionRoundTrip(t *testing.T) {
	cluster := newTestCluster(t, 16, 10, 5)
	rawTxs := [][]byte{
		[]byte("raw ethereum tx 0"),
		[]byte("raw ethereum tx 1"),
		[]byte("raw ethereum tx 2"),
		[]byte("raw ethereum tx 3"),
	}
	ciphertexts := make([]Ciphertext, len(rawTxs))
	for i, rawTx := range rawTxs {
		ct, err := cluster.EncryptTx(rawTx, i)
		require.NoError(t, err)
		ciphertexts[i] = ct
	}
	plan, err := cluster.PlanBatch(ciphertexts)
	require.NoError(t, err)
	shares := make([]DecryptionShare, 0, cluster.btd.T*plan.Alpha)
	for _, secretShare := range cluster.Shares[:cluster.btd.T] {
		for subBatchID := range plan.SubBatches {
			decShare, err := cluster.MakeShare(secretShare, plan, subBatchID)
			require.NoError(t, err)
			shares = append(shares, decShare)
		}
	}
	results, err := cluster.CombineShares(plan, shares)
	require.NoError(t, err)
	require.Len(t, results, len(rawTxs))
	for i, result := range results {
		require.NoError(t, result.Err)
		require.Equal(t, rawTxs[i], result.Plaintext)
	}
}

func TestCiphertextWireUsesV2Discriminator(t *testing.T) {
	cluster := newTestCluster(t, 8, 10, 5)
	ct, err := cluster.EncryptTx([]byte("wire-v2"), 3)
	require.NoError(t, err)

	encoded, err := ct.MarshalBinary()
	require.NoError(t, err)
	require.GreaterOrEqual(t, len(encoded), len("bte-tx-v2"))
	require.Equal(t, "bte-tx-v2", string(encoded[:len("bte-tx-v2")]))
}

func TestHybridKeyDerivationBindsCapsuleDigest(t *testing.T) {
	cluster := newTestCluster(t, 8, 10, 5)
	secret := cluster.pickGT()
	var firstDigest, secondDigest [32]byte
	firstDigest[0] = 1
	secondDigest[0] = 2

	firstAEAD, err := aeadFromGT(secret, firstDigest)
	require.NoError(t, err)
	secondAEAD, err := aeadFromGT(secret, secondDigest)
	require.NoError(t, err)
	nonce := make([]byte, aeadNonceSize)
	sealed := firstAEAD.Seal(nil, nonce, []byte("key-bound"), []byte("fixed-aad"))

	_, err = secondAEAD.Open(nil, nonce, sealed, []byte("fixed-aad"))
	require.Error(t, err)
}

func TestHybridAssociatedDataBindsCapsuleDigest(t *testing.T) {
	cluster := newTestCluster(t, 8, 10, 5)
	secret := cluster.pickGT()
	var keyDigest, firstDigest, secondDigest [32]byte
	firstDigest[0] = 1
	secondDigest[0] = 2

	aead, err := aeadFromGT(secret, keyDigest)
	require.NoError(t, err)
	nonce := make([]byte, aeadNonceSize)
	sealed := aead.Seal(nil, nonce, []byte("aad-bound"), hybridAAD(firstDigest))

	_, err = aead.Open(nil, nonce, sealed, hybridAAD(secondDigest))
	require.Error(t, err)
}

func TestHybridRejectsPayloadMovedToDifferentCapsuleWithReusedSecret(t *testing.T) {
	cluster := newTestCluster(t, 8, 10, 5)
	secret := cluster.pickGT()
	firstCapsule, err := cluster.btd.Enc(cluster.PK.Point, 1, secret)
	require.NoError(t, err)
	secondCapsule, err := cluster.btd.Enc(cluster.PK.Point, 2, secret)
	require.NoError(t, err)

	firstDigest, err := digestCapsule(firstCapsule)
	require.NoError(t, err)
	aead, err := aeadFromGT(secret, firstDigest)
	require.NoError(t, err)
	nonce := make([]byte, aeadNonceSize)
	encryptedTx := append([]byte(nil), nonce...)
	encryptedTx = aead.Seal(encryptedTx, nonce, []byte("capsule-bound"), hybridAAD(firstDigest))

	_, err = decryptTx(secret, Ciphertext{Capsule: secondCapsule, EncryptedTx: encryptedTx})
	require.Error(t, err)
}

func TestPublicCRSArtifactSupportsHybridRoundTrip(t *testing.T) {
	suite := curves.NewSuite(kilic.NewBLS12381Suite())
	encoded, err := GeneratePublicCRS(suite, 8)
	require.NoError(t, err)
	require.NotEmpty(t, encoded)

	btd, err := NewBTDFromPublicCRS(suite, 8, encoded)
	require.NoError(t, err)
	shares, pk := btd.KeyGen(4, 3)
	cluster := NewClusterBTE(btd, pk, shares)

	ct, err := cluster.EncryptTx([]byte("public CRS round trip"), 3)
	require.NoError(t, err)
	plan, err := cluster.PlanBatch([]Ciphertext{ct})
	require.NoError(t, err)
	var decryptionShares []DecryptionShare
	for _, secret := range cluster.Shares[:3] {
		decShare, shareErr := cluster.MakeShare(secret, plan, 0)
		require.NoError(t, shareErr)
		decryptionShares = append(decryptionShares, decShare)
	}
	results, err := cluster.CombineShares(plan, decryptionShares)
	require.NoError(t, err)
	require.Len(t, results, 1)
	require.NoError(t, results[0].Err)
	require.Equal(t, []byte("public CRS round trip"), results[0].Plaintext)

	_, err = NewBTDFromPublicCRS(suite, 7, encoded)
	require.ErrorContains(t, err, "does not match expected BMax")
	_, err = NewBTDFromPublicCRS(suite, 8, append(append([]byte(nil), encoded...), 0))
	require.ErrorContains(t, err, "trailing public CRS bytes")
	_, err = NewBTDFromPublicCRS(suite, 8, encoded[:len(encoded)-1])
	require.Error(t, err)
	badMagic := append([]byte(nil), encoded...)
	badMagic[0] ^= 1
	_, err = NewBTDFromPublicCRS(suite, 8, badMagic)
	require.ErrorContains(t, err, "invalid public CRS magic")
}

func TestCombineSharesAcceptsAnyValidThresholdSubset(t *testing.T) {
	cluster := newTestCluster(t, 16, 4, 3)
	rawTxs := make([][]byte, 8)
	ciphertexts := make([]Ciphertext, len(rawTxs))
	for i := range rawTxs {
		rawTxs[i] = []byte(fmt.Sprintf("raw ethereum tx %d", i))
		ct, err := cluster.EncryptTx(rawTxs[i], i)
		require.NoError(t, err)
		ciphertexts[i] = ct
	}
	plan, err := cluster.PlanBatch(ciphertexts)
	require.NoError(t, err)

	subsets := [][]int{
		{0, 1, 2},
		{0, 1, 3},
		{0, 2, 3},
		{1, 2, 3},
		{3, 1, 2},
	}
	for _, subset := range subsets {
		t.Run(fmt.Sprint(subset), func(t *testing.T) {
			shares := make([]DecryptionShare, 0, len(subset)*plan.Alpha)
			for subBatchID := range plan.SubBatches {
				for _, operatorID := range subset {
					decShare, err := cluster.MakeShare(cluster.Shares[operatorID], plan, subBatchID)
					require.NoError(t, err)
					shares = append(shares, decShare)
				}
			}
			results, err := cluster.CombineShares(plan, shares)
			require.NoError(t, err)
			require.Len(t, results, len(rawTxs))
			for i, result := range results {
				require.NoError(t, result.Err)
				require.Equal(t, rawTxs[i], result.Plaintext)
			}
		})
	}
}

func TestCombineSharesSkipsInvalidExtraShareSubset(t *testing.T) {
	cluster := newTestCluster(t, 16, 4, 3)
	rawTx := []byte("raw ethereum tx")
	ct, err := cluster.EncryptTx(rawTx, 0)
	require.NoError(t, err)
	plan, err := cluster.PlanBatch([]Ciphertext{ct})
	require.NoError(t, err)

	shares := make([]DecryptionShare, 0, 4)
	for _, operatorID := range []int{0, 1, 2, 3} {
		decShare, err := cluster.MakeShare(cluster.Shares[operatorID], plan, 0)
		require.NoError(t, err)
		shares = append(shares, decShare)
	}
	shares[0].Share.V = cluster.btd.suite.G1().Point().Add(shares[0].Share.V, cluster.btd.suite.G1().Point().Base())

	results, err := cluster.CombineShares(plan, shares)

	require.NoError(t, err)
	require.Len(t, results, 1)
	require.NoError(t, results[0].Err)
	require.Equal(t, rawTx, results[0].Plaintext)
}

func TestCombineSharesBoundedStopsAtDeterministicAttemptLimit(t *testing.T) {
	cluster := newTestCluster(t, 16, 4, 3)
	rawTx := []byte("bounded recovery")
	ct, err := cluster.EncryptTx(rawTx, 0)
	require.NoError(t, err)
	plan, err := cluster.PlanBatch([]Ciphertext{ct})
	require.NoError(t, err)

	shares := make([]DecryptionShare, 0, 4)
	for operatorID := 0; operatorID < 4; operatorID++ {
		candidate, err := cluster.MakeShare(cluster.Shares[operatorID], plan, 0)
		require.NoError(t, err)
		shares = append(shares, candidate)
	}
	shares[0].Share.V = cluster.btd.suite.G1().Point().Add(shares[0].Share.V, cluster.btd.suite.G1().Point().Base())

	_, stats, err := cluster.CombineSharesBounded(plan, shares, CombineOptions{MaxAttemptsPerSubBatch: 3})
	require.ErrorContains(t, err, "attempt limit 3 exhausted")
	require.Equal(t, []int{3}, stats.AttemptsBySubBatch)

	results, stats, err := cluster.CombineSharesBounded(plan, shares, CombineOptions{MaxAttemptsPerSubBatch: 4})
	require.NoError(t, err)
	require.Equal(t, []int{4}, stats.AttemptsBySubBatch)
	require.Equal(t, rawTx, results[0].Plaintext)
}

// This fixture fixes memberships and plaintext positions independently of the
// combiner, and supplies candidates in reverse order to exercise sorting.
func newParallelCombineFixture(t *testing.T, label string, candidates int, repeatedIndices bool) (*ClusterBTE, BatchPlan, []DecryptionShare, [][]byte) {
	t.Helper()
	cluster := newTestCluster(t, 8, 4, 3)
	raw := make([][]byte, 8)
	ciphertexts := make([]Ciphertext, len(raw))
	for i := range raw {
		raw[i] = []byte(fmt.Sprintf("%s transaction %d", label, i))
		index := i
		if repeatedIndices {
			index = i / 2
		}
		var err error
		ciphertexts[i], err = cluster.EncryptTx(raw[i], index)
		require.NoError(t, err)
	}
	plan, err := cluster.PlanBatch(ciphertexts)
	require.NoError(t, err)
	wantPositions := [][]int{{0, 6}, {1, 7}, {2}, {3}, {4}, {5}}
	require.Len(t, plan.SubBatches, len(wantPositions))
	var shares []DecryptionShare
	for id, items := range plan.SubBatches {
		positions := make([]int, len(items))
		for i, item := range items {
			positions[i] = item.OriginalPosition
		}
		require.Equal(t, wantPositions[id], positions, "sub-batch %d", id)
		for operator := candidates - 1; operator >= 0; operator-- {
			candidate, err := cluster.MakeShare(cluster.Shares[operator], plan, id)
			require.NoError(t, err)
			shares = append(shares, candidate)
		}
	}
	return cluster, plan, shares, raw
}

func requireParallelPlaintexts(t *testing.T, results []PlaintextResult, raw [][]byte) {
	t.Helper()
	require.Len(t, results, len(raw))
	for position, result := range results {
		require.NoError(t, result.Err, "position %d", position)
		require.Equal(t, raw[position], result.Plaintext, "position %d", position)
	}
}

func corruptParallelCandidate(cluster *ClusterBTE, shares []DecryptionShare, subBatchID int) {
	for _, candidate := range shares {
		if candidate.SubBatchID == subBatchID && candidate.OperatorID == 0 {
			candidate.Share.V = cluster.btd.suite.G1().Point().Add(candidate.Share.V, cluster.btd.suite.G1().Point().Base())
		}
	}
}

func TestCombineSharesBoundedEquivalentWorkers(t *testing.T) {
	previous := runtime.GOMAXPROCS(2)
	t.Cleanup(func() { runtime.GOMAXPROCS(previous) })
	for _, invalidExtra := range []bool{false, true} {
		t.Run(fmt.Sprintf("invalid-extra-%t", invalidExtra), func(t *testing.T) {
			cluster, plan, shares, raw := newParallelCombineFixture(t, "equivalence", 4, false)
			wantAttempts := []int{1, 1, 1, 1, 1, 1}
			if invalidExtra {
				corruptParallelCandidate(cluster, shares, 0)
				wantAttempts[0] = 4
			}
			serial, serialStats, serialErr := cluster.CombineSharesBounded(plan, shares, CombineOptions{MaxAttemptsPerSubBatch: 4, MaxWorkers: 1})
			parallel, parallelStats, parallelErr := cluster.CombineSharesBounded(plan, shares, CombineOptions{MaxAttemptsPerSubBatch: 4, MaxWorkers: 2})
			require.NoError(t, serialErr)
			require.Equal(t, fmt.Sprint(serialErr), fmt.Sprint(parallelErr))
			requireParallelPlaintexts(t, serial, raw)
			requireParallelPlaintexts(t, parallel, raw)
			require.Equal(t, serial, parallel)
			require.Equal(t, wantAttempts, serialStats.AttemptsBySubBatch)
			require.Equal(t, serialStats.AttemptsBySubBatch, parallelStats.AttemptsBySubBatch)
			require.Equal(t, 1, serialStats.ConfiguredWorkers)
			require.Equal(t, 1, serialStats.EffectiveWorkers)
			require.Equal(t, 2, parallelStats.ConfiguredWorkers)
			require.Equal(t, 2, parallelStats.EffectiveWorkers)
			legacy, err := cluster.CombineShares(plan, shares)
			require.NoError(t, err)
			require.Equal(t, serial, legacy)
		})
	}
}

func TestCombineSharesBoundedLowestFailure(t *testing.T) {
	previous := runtime.GOMAXPROCS(2)
	t.Cleanup(func() { runtime.GOMAXPROCS(previous) })
	for _, firstFailure := range []int{0, 1} {
		t.Run(fmt.Sprintf("first-failure-%d", firstFailure), func(t *testing.T) {
			cluster, plan, shares, _ := newParallelCombineFixture(t, "failure", 3, false)
			corruptParallelCandidate(cluster, shares, firstFailure)
			corruptParallelCandidate(cluster, shares, firstFailure+1)
			wantAttempts := []int{1, 0, 0, 0, 0, 0}
			if firstFailure == 1 {
				wantAttempts[1] = 1
			}
			var serialError string
			for _, workers := range []int{1, 2} {
				results, stats, err := cluster.CombineSharesBounded(plan, shares, CombineOptions{MaxAttemptsPerSubBatch: 1, MaxWorkers: workers})
				require.Nil(t, results)
				require.EqualError(t, err, fmt.Sprintf("sub-batch %d: combine attempt limit 1 exhausted", firstFailure))
				if workers == 1 {
					serialError = err.Error()
				}
				require.Equal(t, serialError, err.Error())
				if workers == 1 {
					require.Equal(t, wantAttempts, stats.AttemptsBySubBatch)
				} else {
					// Work already in flight when the failure appears is charged too.
					require.Equal(t, wantAttempts[:firstFailure+1], stats.AttemptsBySubBatch[:firstFailure+1])
				}
				require.Equal(t, workers, stats.ConfiguredWorkers)
				require.Equal(t, workers, stats.EffectiveWorkers)
			}
		})
	}
}

func TestCombineSharesBoundedPreflight(t *testing.T) {
	previous := runtime.GOMAXPROCS(2)
	t.Cleanup(func() { runtime.GOMAXPROCS(previous) })
	cluster, plan, shares, _ := newParallelCombineFixture(t, "preflight", 3, false)
	for _, test := range []struct {
		name   string
		shares []DecryptionShare
		limits []int
		want   string
	}{
		{"missing-late-threshold", shares[:len(shares)-1], nil, "sub-batch 5 has 2 shares, need 3"},
		{"exhausted-late-budget", shares, []int{1, 1, 1, 1, 1, 0}, "sub-batch 5: combine attempt budget exhausted"},
	} {
		t.Run(test.name, func(t *testing.T) {
			for _, workers := range []int{1, 2} {
				results, stats, err := cluster.CombineSharesBounded(plan, test.shares, CombineOptions{MaxAttemptsPerSubBatch: 1, AttemptLimitsBySubBatch: test.limits, MaxWorkers: workers})
				require.Nil(t, results)
				require.EqualError(t, err, test.want)
				require.Equal(t, []int{0, 0, 0, 0, 0, 0}, stats.AttemptsBySubBatch)
				require.Equal(t, workers, stats.ConfiguredWorkers)
				require.Equal(t, workers, stats.EffectiveWorkers)
			}
		})
	}
}

func TestCombineSharesBoundedParallelStress(t *testing.T) {
	previous := runtime.GOMAXPROCS(2)
	t.Cleanup(func() { runtime.GOMAXPROCS(previous) })
	for iteration := 0; iteration < 3; iteration++ {
		cluster, plan, shares, raw := newParallelCombineFixture(t, fmt.Sprintf("stress-%d", iteration), 3, true)
		// Run parallel reconstruction before any serial combine can warm shared
		// CRS points; adjacent jobs use the same puncture indices.
		parallel, stats, err := cluster.CombineSharesBounded(plan, shares, CombineOptions{MaxAttemptsPerSubBatch: 1, MaxWorkers: 2})
		require.NoError(t, err)
		serial, serialStats, err := cluster.CombineSharesBounded(plan, shares, CombineOptions{MaxAttemptsPerSubBatch: 1, MaxWorkers: 1})
		require.NoError(t, err)
		requireParallelPlaintexts(t, parallel, raw)
		require.Equal(t, serial, parallel)
		require.Equal(t, []int{1, 1, 1, 1, 1, 1}, stats.AttemptsBySubBatch)
		require.Equal(t, serialStats.AttemptsBySubBatch, stats.AttemptsBySubBatch)
		require.Equal(t, 2, stats.ConfiguredWorkers)
		require.Equal(t, 2, stats.EffectiveWorkers)
	}
}

func TestCombineSharesBoundedRejectsOperatorIndexMismatch(t *testing.T) {
	cluster := newTestCluster(t, 8, 4, 3)
	ct, err := cluster.EncryptTx([]byte("tx"), 0)
	require.NoError(t, err)
	plan, err := cluster.PlanBatch([]Ciphertext{ct})
	require.NoError(t, err)
	candidate, err := cluster.MakeShare(cluster.Shares[0], plan, 0)
	require.NoError(t, err)
	candidate.Share.I = 1
	_, _, err = cluster.CombineSharesBounded(plan, []DecryptionShare{candidate}, CombineOptions{MaxAttemptsPerSubBatch: 1})
	require.ErrorContains(t, err, "does not match operator")
}

func TestCombineSharesBoundedN10ByzantineRecoveryFitsDefaultBudget(t *testing.T) {
	cluster := newTestCluster(t, 16, 10, 7)
	rawTx := []byte("n10 bounded recovery")
	ct, err := cluster.EncryptTx(rawTx, 0)
	require.NoError(t, err)
	plan, err := cluster.PlanBatch([]Ciphertext{ct})
	require.NoError(t, err)

	shares := make([]DecryptionShare, 0, 10)
	for operatorID := 0; operatorID < 10; operatorID++ {
		candidate, err := cluster.MakeShare(cluster.Shares[operatorID], plan, 0)
		require.NoError(t, err)
		if operatorID < 3 {
			candidate.Share.V = cluster.btd.suite.G1().Point().Add(candidate.Share.V, cluster.btd.suite.G1().Point().Base())
		}
		shares = append(shares, candidate)
	}

	remaining := defaultMaxCombineAttemptsPerSubBatch
	total := 0
	for count := 7; count <= 10; count++ {
		results, stats, combineErr := cluster.CombineSharesBounded(plan, shares[:count], CombineOptions{MaxAttemptsPerSubBatch: remaining})
		require.Len(t, stats.AttemptsBySubBatch, 1)
		remaining -= stats.AttemptsBySubBatch[0]
		total += stats.AttemptsBySubBatch[0]
		if count < 10 {
			require.Error(t, combineErr)
			continue
		}
		require.NoError(t, combineErr)
		require.Equal(t, rawTx, results[0].Plaintext)
	}
	require.Equal(t, 165, total)
	require.Equal(t, defaultMaxCombineAttemptsPerSubBatch-165, remaining)
}

func TestCiphertextSerializationRoundTrip(t *testing.T) {
	cluster := newTestCluster(t, 8, 10, 5)
	ct, err := cluster.EncryptTx([]byte("serialized tx"), 0)
	require.NoError(t, err)
	encoded, err := ct.MarshalBinary()
	require.NoError(t, err)
	decoded, err := cluster.UnmarshalCiphertext(encoded)
	require.NoError(t, err)
	reencoded, err := decoded.MarshalBinary()
	require.NoError(t, err)
	require.Equal(t, encoded, reencoded)
	ok, err := cluster.btd.VerifyCT(decoded.Capsule)
	require.NoError(t, err)
	require.True(t, ok)
}

func TestDecodeAndPlanBatchMatchesLegacyPlan(t *testing.T) {
	cluster := newTestCluster(t, 128, 10, 5)
	for _, batchSize := range []int{8, 32, 128} {
		ciphertexts := make([]Ciphertext, batchSize)
		encoded := make([][]byte, batchSize)
		for i := range ciphertexts {
			ct, err := cluster.EncryptTx([]byte(fmt.Sprintf("canonical-tx-%d", i)), i%17)
			require.NoError(t, err)
			ciphertexts[i] = ct
			encoded[i], err = ct.MarshalBinary()
			require.NoError(t, err)
		}

		legacy, err := cluster.PlanBatch(ciphertexts)
		require.NoError(t, err)
		decoded, optimized, err := cluster.DecodeAndPlanBatch(encoded)
		require.NoError(t, err)
		require.Len(t, decoded, batchSize)
		requirePlansEquivalent(t, legacy, optimized)
		for i := range decoded {
			reencoded, err := decoded[i].MarshalBinary()
			require.NoError(t, err)
			require.Equal(t, encoded[i], reencoded)
		}
	}
}

func TestDecodeBatchRejectsTrailingNoncanonicalEncoding(t *testing.T) {
	cluster := newTestCluster(t, 8, 10, 5)
	ct, err := cluster.EncryptTx([]byte("tx"), 0)
	require.NoError(t, err)
	encoded, err := ct.MarshalBinary()
	require.NoError(t, err)
	encoded = append(encoded, 0)
	_, err = cluster.DecodeBatch([][]byte{encoded})
	require.ErrorContains(t, err, "trailing ciphertext bytes")
}

func TestPlanDecodedBatchRejectsEmptyBatch(t *testing.T) {
	cluster := newTestCluster(t, 8, 10, 5)
	decoded, err := cluster.DecodeBatch(nil)
	require.NoError(t, err)
	_, err = cluster.PlanDecodedBatch(decoded)
	require.ErrorContains(t, err, "empty batch")
}

func TestDecodeBatchRejectsUnsupportedVersionBeforeCapsuleDecode(t *testing.T) {
	cluster := newTestCluster(t, 8, 10, 5)
	ct, err := cluster.EncryptTx([]byte("tx"), 0)
	require.NoError(t, err)
	encoded, err := ct.MarshalBinary()
	require.NoError(t, err)
	copy(encoded[:len("bte-tx-v1")], "bte-tx-v1")
	// Corrupt the capsule after serialization to prove version rejection occurs
	// before any curve decoding.
	encoded[len(encoded)-1] ^= 0xff
	_, err = cluster.DecodeBatch([][]byte{encoded})
	require.ErrorContains(t, err, "unsupported ciphertext version")
}

func TestDecodeBatchReportsFirstMalformedCiphertext(t *testing.T) {
	cluster := newTestCluster(t, 8, 10, 5)
	valid, err := cluster.EncryptTx([]byte("tx"), 0)
	require.NoError(t, err)
	badVersionBytes, err := valid.MarshalBinary()
	require.NoError(t, err)
	copy(badVersionBytes[:len("bte-tx-v1")], "bte-tx-v1")
	badPayload := cloneCiphertext(valid)
	badPayload.EncryptedTx = []byte{1}
	badPayloadBytes, err := badPayload.MarshalBinary()
	require.NoError(t, err)

	_, err = cluster.DecodeBatch([][]byte{badVersionBytes, badPayloadBytes})
	require.ErrorContains(t, err, "decode ciphertext 0")
	require.ErrorContains(t, err, "unsupported ciphertext version")
	_, err = cluster.DecodeBatch([][]byte{badPayloadBytes, badVersionBytes})
	require.ErrorContains(t, err, "decode ciphertext 0")
	require.ErrorContains(t, err, "nonce and AEAD tag size")
}

func TestCiphertextCanBeDecodedAndPlannedRepeatedly(t *testing.T) {
	cluster := newTestCluster(t, 8, 10, 5)
	ct, err := cluster.EncryptTx([]byte("epochless tx"), 0)
	require.NoError(t, err)
	encoded, err := ct.MarshalBinary()
	require.NoError(t, err)

	firstDecoded, err := cluster.DecodeBatch([][]byte{encoded})
	require.NoError(t, err)
	firstPlan, err := cluster.PlanDecodedBatch(firstDecoded)
	require.NoError(t, err)
	secondDecoded, err := cluster.DecodeBatch([][]byte{encoded})
	require.NoError(t, err)
	secondPlan, err := cluster.PlanDecodedBatch(secondDecoded)
	require.NoError(t, err)
	requirePlansEquivalent(t, firstPlan, secondPlan)
}

func TestDecodeBatchRejectsOversizedBatchBeforeParsing(t *testing.T) {
	cluster := newTestCluster(t, 2, 10, 5)
	_, err := cluster.DecodeBatch([][]byte{[]byte("malformed"), []byte("malformed"), []byte("malformed")})
	require.ErrorContains(t, err, "exceeds BMax")
	require.NotContains(t, err.Error(), "decode ciphertext")
}

func TestCiphertextAEADShapeValidation(t *testing.T) {
	cluster := newTestCluster(t, 8, 10, 5)
	valid, err := cluster.EncryptTx([]byte("tx"), 0)
	require.NoError(t, err)

	tests := []struct {
		name   string
		mutate func(*Ciphertext)
		want   string
	}{
		{name: "truncated nonce", mutate: func(ct *Ciphertext) {
			ct.EncryptedTx = bytes.Repeat([]byte{1}, aeadNonceSize-1)
		}, want: "nonce and AEAD tag size"},
		{name: "truncated tag", mutate: func(ct *Ciphertext) {
			ct.EncryptedTx = bytes.Repeat([]byte{1}, aeadNonceSize+aeadTagSize-1)
		}, want: "nonce and AEAD tag size"},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			mutated := cloneCiphertext(valid)
			test.mutate(&mutated)
			_, err := cluster.PlanBatch([]Ciphertext{mutated})
			require.ErrorContains(t, err, test.want)

			encoded, err := mutated.MarshalBinary()
			require.NoError(t, err)
			_, err = cluster.DecodeBatch([][]byte{encoded})
			require.ErrorContains(t, err, test.want)
		})
	}
}

func TestCombineSharesRejectsMutatedNonceWithoutPanic(t *testing.T) {
	cluster := newTestCluster(t, 8, 4, 3)
	ct, err := cluster.EncryptTx([]byte("tx"), 0)
	require.NoError(t, err)
	plan, err := cluster.PlanBatch([]Ciphertext{ct})
	require.NoError(t, err)

	shares := make([]DecryptionShare, 0, cluster.btd.T)
	for _, secret := range cluster.Shares[:cluster.btd.T] {
		decShare, err := cluster.MakeShare(secret, plan, 0)
		require.NoError(t, err)
		shares = append(shares, decShare)
	}
	plan.SubBatches[0][0].Ciphertext.EncryptedTx = []byte{1}

	var combineErr error
	require.NotPanics(t, func() {
		_, combineErr = cluster.CombineShares(plan, shares)
	})
	require.ErrorContains(t, combineErr, "nonce and AEAD tag size")
}

func TestDecodedBatchFreezesCanonicalIdentity(t *testing.T) {
	cluster := newTestCluster(t, 8, 10, 5)
	ct, err := cluster.EncryptTx([]byte("identity"), 0)
	require.NoError(t, err)
	encoded, err := ct.MarshalBinary()
	require.NoError(t, err)
	wantBatchID := computeBatchIDFromEncoded([][]byte{encoded})

	decoded, err := cluster.DecodeBatch([][]byte{encoded})
	require.NoError(t, err)
	encoded[len(encoded)-1] ^= 0xff
	plan, err := cluster.PlanDecodedBatch(decoded)
	require.NoError(t, err)
	require.Equal(t, wantBatchID, plan.BatchID)
}

func TestDecodedBatchCiphertextsAreDeepCopies(t *testing.T) {
	cluster := newTestCluster(t, 8, 10, 5)
	ct, err := cluster.EncryptTx([]byte("owned"), 0)
	require.NoError(t, err)
	encoded, err := ct.MarshalBinary()
	require.NoError(t, err)
	decoded, err := cluster.DecodeBatch([][]byte{encoded})
	require.NoError(t, err)
	require.Equal(t, 1, decoded.Len())

	first := decoded.Ciphertexts()
	first[0].EncryptedTx[0] ^= 0xff
	first[0].Capsule.Gamma.Null()
	first[0].Capsule.Pi.KHat.Zero()

	second := decoded.Ciphertexts()
	reencoded, err := second[0].MarshalBinary()
	require.NoError(t, err)
	require.Equal(t, encoded, reencoded)
	_, err = cluster.PlanDecodedBatch(decoded)
	require.NoError(t, err)
}

func TestUnmarshalCTRejectsInvalidPointAndScalar(t *testing.T) {
	cluster := newTestCluster(t, 8, 10, 5)
	ct, err := cluster.EncryptTx([]byte("tx"), 0)
	require.NoError(t, err)
	encoded, err := ct.Capsule.MarshalBinary()
	require.NoError(t, err)

	_, err = cluster.btd.UnmarshalCT(overwriteCTField(t, encoded, 1))
	require.Error(t, err, "invalid GT point must be rejected")
	_, err = cluster.btd.UnmarshalCT(overwriteCTField(t, encoded, 8))
	require.Error(t, err, "out-of-range scalar must be rejected")
}

func overwriteCTField(t *testing.T, encoded []byte, target int) []byte {
	t.Helper()
	out := append([]byte(nil), encoded...)
	offset := 8 // capsule index
	for field := 0; field <= target; field++ {
		require.GreaterOrEqual(t, len(out)-offset, 8)
		size := int(binary.BigEndian.Uint64(out[offset : offset+8]))
		start := offset + 8
		end := start + size
		require.LessOrEqual(t, end, len(out))
		if field == target {
			for i := start; i < end; i++ {
				out[i] = 0xff
			}
			return out
		}
		offset = end
	}
	t.Fatalf("field %d not found", target)
	return nil
}

func FuzzCiphertextDecoderCanonical(f *testing.F) {
	cluster := newTestCluster(f, 8, 10, 5)
	ct, err := cluster.EncryptTx([]byte("canonical-seed"), 0)
	require.NoError(f, err)
	encoded, err := ct.MarshalBinary()
	require.NoError(f, err)
	f.Add(encoded)
	f.Add([]byte("malformed"))

	f.Fuzz(func(t *testing.T, raw []byte) {
		decoded, err := cluster.UnmarshalCiphertext(raw)
		if err != nil {
			return
		}
		reencoded, err := decoded.MarshalBinary()
		if err != nil {
			t.Fatal(err)
		}
		if !bytes.Equal(raw, reencoded) {
			t.Fatalf("decoder accepted a noncanonical encoding")
		}
	})
}

func FuzzCTDecoderCanonical(f *testing.F) {
	cluster := newTestCluster(f, 8, 10, 5)
	ct, err := cluster.EncryptTx([]byte("canonical-capsule"), 0)
	require.NoError(f, err)
	encoded, err := ct.Capsule.MarshalBinary()
	require.NoError(f, err)
	f.Add(encoded)
	f.Add(append(append([]byte(nil), encoded...), 0))
	f.Add([]byte("malformed"))

	f.Fuzz(func(t *testing.T, raw []byte) {
		decoded, err := cluster.btd.UnmarshalCT(raw)
		if err != nil {
			return
		}
		reencoded, err := decoded.MarshalBinary()
		if err != nil {
			t.Fatal(err)
		}
		if !bytes.Equal(raw, reencoded) {
			t.Fatalf("capsule decoder accepted a noncanonical encoding")
		}
	})
}

func requirePlansEquivalent(t *testing.T, left, right BatchPlan) {
	t.Helper()
	require.Equal(t, left.BatchID, right.BatchID)
	require.Equal(t, left.Alpha, right.Alpha)
	require.Equal(t, len(left.SubBatches), len(right.SubBatches))
	for i := range left.SubBatches {
		require.Equal(t, len(left.SubBatches[i]), len(right.SubBatches[i]))
		for j := range left.SubBatches[i] {
			require.Equal(t, left.SubBatches[i][j].OriginalPosition, right.SubBatches[i][j].OriginalPosition)
			leftEncoded, err := left.SubBatches[i][j].Ciphertext.MarshalBinary()
			require.NoError(t, err)
			rightEncoded, err := right.SubBatches[i][j].Ciphertext.MarshalBinary()
			require.NoError(t, err)
			require.Equal(t, leftEncoded, rightEncoded)
		}
	}
}

func TestPlanBatchSeparatesDuplicateIndices(t *testing.T) {
	cluster := newTestCluster(t, 16, 10, 5)
	ciphertexts := make([]Ciphertext, 6)
	for i := range ciphertexts {
		index := i
		if i < 3 {
			index = 1
		}
		ct, err := cluster.EncryptTx([]byte(fmt.Sprintf("tx-%d", i)), index)
		require.NoError(t, err)
		ciphertexts[i] = ct
	}
	plan, err := cluster.PlanBatch(ciphertexts)
	require.NoError(t, err)
	for subBatchID, subBatch := range plan.SubBatches {
		seen := make(map[int]bool)
		for _, item := range subBatch {
			idx := item.Ciphertext.Capsule.I
			require.False(t, seen[idx], "duplicate index %d in sub-batch %d", idx, subBatchID)
			seen[idx] = true
		}
	}
}

func TestPlanBatchUsesDeterministicCollisionFallback(t *testing.T) {
	cluster := newTestCluster(t, 16, 10, 5)
	indexes := []int{0, 1, 2, 1, 2, 3, 0, 3}
	rawTxs := make([][]byte, len(indexes))
	ciphertexts := make([]Ciphertext, len(indexes))
	for i, index := range indexes {
		rawTxs[i] = []byte(fmt.Sprintf("fallback-tx-%d", i))
		ct, err := cluster.EncryptTx(rawTxs[i], index)
		require.NoError(t, err)
		ciphertexts[i] = ct
	}

	plan, err := cluster.PlanBatch(ciphertexts)
	require.NoError(t, err)
	require.Equal(t, 6, plan.Alpha)
	require.Equal(t, [][]int{{0, 7}, {1, 6}, {2}, {3}, {4}, {5}}, planPositions(plan))
	require.NoError(t, validateSubBatchIndices(plan.SubBatches))

	second, err := cluster.PlanBatch(ciphertexts)
	require.NoError(t, err)
	require.Equal(t, planPositions(plan), planPositions(second))

	shares := make([]DecryptionShare, 0, cluster.btd.T*plan.Alpha)
	for subBatchID := range plan.SubBatches {
		for _, secret := range cluster.Shares[:cluster.btd.T] {
			decShare, err := cluster.MakeShare(secret, plan, subBatchID)
			require.NoError(t, err)
			shares = append(shares, decShare)
		}
	}
	results, err := cluster.CombineShares(plan, shares)
	require.NoError(t, err)
	for i, result := range results {
		require.NoError(t, result.Err)
		require.Equal(t, rawTxs[i], result.Plaintext)
	}
}

func TestPlanBatchPreservesExistingRoundRobinMembership(t *testing.T) {
	cluster := newTestCluster(t, 16, 10, 5)
	ciphertexts := make([]Ciphertext, 8)
	for i := range ciphertexts {
		ct, err := cluster.EncryptTx([]byte(fmt.Sprintf("golden-%d", i)), i%3)
		require.NoError(t, err)
		ciphertexts[i] = ct
	}
	plan, err := cluster.PlanBatch(ciphertexts)
	require.NoError(t, err)
	require.Equal(t, [][]int{{0, 2}, {1, 5}, {3}, {4}, {6}, {7}}, planPositions(plan))
}

func TestArrangeBatchAlwaysSeparatesIndexesUpToBMax(t *testing.T) {
	cluster := newTestCluster(t, 128, 10, 5)
	for size := 1; size <= cluster.Params.BMax; size++ {
		ciphertexts := make([]Ciphertext, size)
		for i := range ciphertexts {
			index := (i*i + size) % 17
			ciphertexts[i] = structuralCiphertext(index)
		}
		alpha, subBatches, err := cluster.arrangeBatch(ciphertexts)
		require.NoError(t, err, "size %d", size)
		require.Positive(t, alpha)
		require.NoError(t, validateSubBatchIndices(subBatches), "size %d", size)
	}
}

func structuralCiphertext(index int) Ciphertext {
	return Ciphertext{
		Capsule:     CT{I: index},
		EncryptedTx: make([]byte, aeadNonceSize+aeadTagSize),
	}
}

func planPositions(plan BatchPlan) [][]int {
	out := make([][]int, len(plan.SubBatches))
	for subBatchID, subBatch := range plan.SubBatches {
		out[subBatchID] = make([]int, len(subBatch))
		for i, item := range subBatch {
			out[subBatchID][i] = item.OriginalPosition
		}
	}
	return out
}

func TestBatchDecRejectsDuplicateIndices(t *testing.T) {
	cluster := newTestCluster(t, 8, 10, 5)
	msgA := cluster.pickGT()
	msgB := cluster.pickGT()
	ctA, err := cluster.btd.Enc(cluster.PK.Point, 1, msgA)
	require.NoError(t, err)
	ctB, err := cluster.btd.Enc(cluster.PK.Point, 1, msgB)
	require.NoError(t, err)
	_, err = cluster.btd.BatchDec([]CT{ctA, ctB}, 0, true)
	require.Error(t, err)
}

func TestCombineSharesRequiresThreshold(t *testing.T) {
	cluster := newTestCluster(t, 8, 10, 5)
	ct, err := cluster.EncryptTx([]byte("tx"), 0)
	require.NoError(t, err)
	plan, err := cluster.PlanBatch([]Ciphertext{ct})
	require.NoError(t, err)
	shares := make([]DecryptionShare, 0, cluster.btd.T-1)
	for _, secretShare := range cluster.Shares[:cluster.btd.T-1] {
		decShare, err := cluster.MakeShare(secretShare, plan, 0)
		require.NoError(t, err)
		shares = append(shares, decShare)
	}
	_, err = cluster.CombineShares(plan, shares)
	require.Error(t, err)
}

func TestBatchPlanDeterministic(t *testing.T) {
	cluster := newTestCluster(t, 16, 10, 5)
	ciphertexts := make([]Ciphertext, 8)
	for i := range ciphertexts {
		ct, err := cluster.EncryptTx([]byte(fmt.Sprintf("tx-%d", i)), i%3)
		require.NoError(t, err)
		ciphertexts[i] = ct
	}
	first, err := cluster.PlanBatch(ciphertexts)
	require.NoError(t, err)
	second, err := cluster.PlanBatch(ciphertexts)
	require.NoError(t, err)
	require.Equal(t, first.BatchID, second.BatchID)
	require.Equal(t, first.Alpha, second.Alpha)
	require.Equal(t, len(first.SubBatches), len(second.SubBatches))
	for i := range first.SubBatches {
		require.Equal(t, len(first.SubBatches[i]), len(second.SubBatches[i]))
		for j := range first.SubBatches[i] {
			require.Equal(t, first.SubBatches[i][j].OriginalPosition, second.SubBatches[i][j].OriginalPosition)
			left, err := first.SubBatches[i][j].Ciphertext.MarshalBinary()
			require.NoError(t, err)
			right, err := second.SubBatches[i][j].Ciphertext.MarshalBinary()
			require.NoError(t, err)
			require.True(t, bytes.Equal(left, right))
		}
	}
}

func BenchmarkHybridFullPath8(b *testing.B) {
	benchmarkHybridFullPath(b, 8)
}

func BenchmarkHybridFullPath32(b *testing.B) {
	benchmarkHybridFullPath(b, 32)
}

func BenchmarkHybridFullPath128(b *testing.B) {
	benchmarkHybridFullPath(b, 128)
}

func BenchmarkHybridFullPath512(b *testing.B) {
	benchmarkHybridFullPath(b, 512)
}

func BenchmarkBatchPlanningAttribution(b *testing.B) {
	for _, batchSize := range []int{8, 32, 128} {
		cluster := newTestCluster(b, 128, 10, 5)
		ciphertexts := make([]Ciphertext, batchSize)
		for i := range ciphertexts {
			ct, err := cluster.EncryptTx(bytes.Repeat([]byte{byte(i + 1)}, 256), i)
			if err != nil {
				b.Fatal(err)
			}
			ciphertexts[i] = ct
		}
		encoded := make([][]byte, len(ciphertexts))
		for i := range ciphertexts {
			var err error
			encoded[i], err = ciphertexts[i].MarshalBinary()
			if err != nil {
				b.Fatal(err)
			}
		}
		decoded, err := cluster.DecodeBatch(encoded)
		if err != nil {
			b.Fatal(err)
		}
		b.Run(fmt.Sprintf("b%d/arrangement", batchSize), func(b *testing.B) {
			b.ReportAllocs()
			for range b.N {
				if _, _, err := cluster.arrangeBatch(ciphertexts); err != nil {
					b.Fatal(err)
				}
			}
		})
		b.Run(fmt.Sprintf("b%d/batch-id", batchSize), func(b *testing.B) {
			b.ReportAllocs()
			for range b.N {
				if _, err := computeBatchID(ciphertexts); err != nil {
					b.Fatal(err)
				}
			}
		})
		b.Run(fmt.Sprintf("b%d/batch-id-encoded", batchSize), func(b *testing.B) {
			b.ReportAllocs()
			for range b.N {
				_ = computeBatchIDFromEncoded(encoded)
			}
		})
		b.Run(fmt.Sprintf("b%d/plan", batchSize), func(b *testing.B) {
			b.ReportAllocs()
			for range b.N {
				if _, err := cluster.PlanBatch(ciphertexts); err != nil {
					b.Fatal(err)
				}
			}
		})
		b.Run(fmt.Sprintf("b%d/plan-decoded", batchSize), func(b *testing.B) {
			b.ReportAllocs()
			for range b.N {
				if _, err := cluster.PlanDecodedBatch(decoded); err != nil {
					b.Fatal(err)
				}
			}
		})
	}
}

func benchmarkHybridFullPath(b *testing.B, batchSize int) {
	cluster := newTestCluster(b, batchSize, 10, 5)
	rawTxs := make([][]byte, batchSize)
	for i := range rawTxs {
		rawTxs[i] = []byte(fmt.Sprintf("raw ethereum tx %d", i))
	}
	b.ResetTimer()
	for iter := 0; iter < b.N; iter++ {
		ciphertexts := make([]Ciphertext, batchSize)
		for i, rawTx := range rawTxs {
			ct, err := cluster.EncryptTx(rawTx, i)
			if err != nil {
				b.Fatal(err)
			}
			ciphertexts[i] = ct
		}
		plan, err := cluster.PlanBatch(ciphertexts)
		if err != nil {
			b.Fatal(err)
		}
		shares := make([]DecryptionShare, 0, cluster.btd.T*plan.Alpha)
		for _, secretShare := range cluster.Shares[:cluster.btd.T] {
			for subBatchID := range plan.SubBatches {
				decShare, err := cluster.MakeShare(secretShare, plan, subBatchID)
				if err != nil {
					b.Fatal(err)
				}
				shares = append(shares, decShare)
			}
		}
		results, err := cluster.CombineShares(plan, shares)
		if err != nil {
			b.Fatal(err)
		}
		if len(results) != batchSize {
			b.Fatalf("got %d results, want %d", len(results), batchSize)
		}
	}
}
