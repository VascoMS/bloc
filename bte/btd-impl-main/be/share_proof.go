package be

import (
	"btd/elgamal"
	"crypto/sha256"
	"encoding/binary"
	"errors"
	"fmt"

	"go.dedis.ch/kyber/v4"
	"go.dedis.ch/kyber/v4/share"
)

const (
	shareProofDomain = "bloc-share-proof-v1"
	scalarSize       = 32
	// ShareProofSize is the length of an encoded share proof.
	ShareProofSize = 2 * scalarSize
)

// ShareProof is a non-interactive Chaum-Pedersen proof that one secret scalar s
// links an operator's verification key P = s*G to its share D = s*A, where A is
// the summed ElGamal component of the sub-batch.
type ShareProof struct {
	C kyber.Scalar
	Z kyber.Scalar
}

// MarshalBinary returns the challenge followed by the response.
func (p ShareProof) MarshalBinary() ([]byte, error) {
	if p.C == nil || p.Z == nil {
		return nil, errors.New("share proof is incomplete")
	}
	out := make([]byte, 0, ShareProofSize)
	for _, scalar := range []kyber.Scalar{p.C, p.Z} {
		encoded, err := scalar.MarshalBinary()
		if err != nil {
			return nil, err
		}
		out = append(out, encoded...)
	}
	return out, nil
}

// UnmarshalShareProof decodes a fixed-size proof with canonical scalars.
func (c *ClusterBTE) UnmarshalShareProof(encoded []byte) (ShareProof, error) {
	if len(encoded) != ShareProofSize {
		return ShareProof{}, fmt.Errorf("share proof has %d bytes, expected %d", len(encoded), ShareProofSize)
	}
	g := c.btd.suite.G1()
	proof := ShareProof{C: g.Scalar(), Z: g.Scalar()}
	if err := proof.C.UnmarshalBinary(encoded[:scalarSize]); err != nil {
		return ShareProof{}, fmt.Errorf("decode share proof challenge: %w", err)
	}
	if err := proof.Z.UnmarshalBinary(encoded[scalarSize:]); err != nil {
		return ShareProof{}, fmt.Errorf("decode share proof response: %w", err)
	}
	return proof, nil
}

// VerificationKeys returns every operator's public key in operator order.
func (c *ClusterBTE) VerificationKeys() []kyber.Point {
	return append([]kyber.Point(nil), c.verificationKeys...)
}

// SetVerificationKeys installs every operator's public key in operator order.
// It rejects keys that are not one threshold sharing of the cluster public key,
// and keys that do not match the secret shares held locally.
func (c *ClusterBTE) SetVerificationKeys(keys []kyber.Point) error {
	n, t := c.btd.N, c.btd.T
	if t < 1 || t > n {
		return fmt.Errorf("invalid threshold configuration n=%d t=%d", n, t)
	}
	if len(keys) != n {
		return fmt.Errorf("provided %d verification keys, need %d", len(keys), n)
	}
	g := c.btd.suite.G1()
	shares := make([]*share.PubShare, n)
	for i, key := range keys {
		if key == nil {
			return fmt.Errorf("verification key %d is missing", i)
		}
		shares[i] = &share.PubShare{I: uint32(i), V: key}
	}
	polynomial, err := share.RecoverPubPoly(g, shares[:t], t, n)
	if err != nil {
		return fmt.Errorf("recover verification key polynomial: %w", err)
	}
	if !polynomial.Commit().Equal(c.PK.Point) {
		return errors.New("verification keys do not match the cluster public key")
	}
	for i, key := range keys {
		if !polynomial.Eval(uint32(i)).V.Equal(key) {
			return fmt.Errorf("verification key %d is not part of the cluster sharing", i)
		}
	}
	for _, secret := range c.Shares {
		if secret.Share == nil {
			continue
		}
		if secret.OperatorID < 0 || secret.OperatorID >= n || !g.Point().Mul(secret.Share.V, nil).Equal(keys[secret.OperatorID]) {
			return fmt.Errorf("secret share of operator %d does not match its verification key", secret.OperatorID)
		}
	}
	c.verificationKeys = append([]kyber.Point(nil), keys...)
	return nil
}

// verificationKeysFromShares derives all operator keys from at least threshold
// secret shares. It returns nil when too few shares are held.
func verificationKeysFromShares(g kyber.Group, shares []*share.PriShare, n, t int) []kyber.Point {
	if t <= 0 || len(shares) < t {
		return nil
	}
	public := make([]*share.PubShare, t)
	for i, secret := range shares[:t] {
		public[i] = &share.PubShare{I: secret.I, V: g.Point().Mul(secret.V, nil)}
	}
	polynomial, err := share.RecoverPubPoly(g, public, t, n)
	if err != nil {
		return nil
	}
	keys := make([]kyber.Point, n)
	for i := range keys {
		keys[i] = polynomial.Eval(uint32(i)).V
	}
	return keys
}

// VerifyShare reports whether a share was made with its operator's secret key
// for exactly this plan and sub-batch. It is safe for concurrent use.
func (c *ClusterBTE) VerifyShare(plan BatchPlan, d DecryptionShare) error {
	if err := c.checkShareIdentity(plan, d); err != nil {
		return err
	}
	if len(c.verificationKeys) != c.btd.N {
		return errors.New("verification keys are not configured")
	}
	if d.Proof.C == nil || d.Proof.Z == nil {
		return fmt.Errorf("share from operator %d has no proof", d.OperatorID)
	}
	// Any proof checks of the ciphertexts themselves belong to planning.
	sum, err := c.sumSubBatch(plan, d.SubBatchID, false)
	if err != nil {
		return err
	}
	g := c.btd.suite.G1()
	key := c.verificationKeys[d.OperatorID]
	commitG := g.Point().Sub(g.Point().Mul(d.Proof.Z, nil), g.Point().Mul(d.Proof.C, key))
	commitA := g.Point().Sub(g.Point().Mul(d.Proof.Z, sum.A), g.Point().Mul(d.Proof.C, d.Share.V))
	want, err := c.shareChallenge(d, sum.A, key, commitG, commitA)
	if err != nil {
		return err
	}
	if !want.Equal(d.Proof.C) {
		return fmt.Errorf("share proof from operator %d for sub-batch %d is invalid", d.OperatorID, d.SubBatchID)
	}
	return nil
}

func (c *ClusterBTE) proveShare(d DecryptionShare, secret kyber.Scalar, a kyber.Point) (ShareProof, error) {
	g := c.btd.suite.G1()
	nonce := g.Scalar().Pick(c.btd.suite.RandomStream())
	challenge, err := c.shareChallenge(d, a, g.Point().Mul(secret, nil), g.Point().Mul(nonce, nil), g.Point().Mul(nonce, a))
	if err != nil {
		return ShareProof{}, err
	}
	return ShareProof{
		C: challenge,
		Z: g.Scalar().Add(nonce, g.Scalar().Mul(challenge, secret)),
	}, nil
}

// shareChallenge hashes the full statement, so a proof is valid for only one
// operator, batch, sub-batch, and ciphertext sum.
func (c *ClusterBTE) shareChallenge(d DecryptionShare, a, key, commitG, commitA kyber.Point) (kyber.Scalar, error) {
	h := sha256.New()
	h.Write([]byte(shareProofDomain))
	h.Write([]byte(defaultSuiteID))
	h.Write(d.BatchID[:])
	_ = binary.Write(h, binary.BigEndian, uint64(d.SubBatchID))
	_ = binary.Write(h, binary.BigEndian, uint64(d.OperatorID))
	for _, point := range []kyber.Point{c.PK.Point, a, key, d.Share.V, commitG, commitA} {
		if _, err := point.MarshalTo(h); err != nil {
			return nil, err
		}
	}
	return c.btd.suite.G1().Scalar().SetBytes(h.Sum(nil)), nil
}

// checkShareIdentity validates everything about a share except its proof.
func (c *ClusterBTE) checkShareIdentity(plan BatchPlan, d DecryptionShare) error {
	if d.BatchID != plan.BatchID {
		return fmt.Errorf("share batch id mismatch from operator %d", d.OperatorID)
	}
	if d.SubBatchID < 0 || d.SubBatchID >= len(plan.SubBatches) {
		return fmt.Errorf("share sub-batch id out of range: %d", d.SubBatchID)
	}
	if d.OperatorID < 0 || d.OperatorID >= c.btd.N {
		return fmt.Errorf("share operator id out of range: %d", d.OperatorID)
	}
	if d.Share == nil || d.Share.V == nil {
		return fmt.Errorf("nil share from operator %d", d.OperatorID)
	}
	if int(d.Share.I) != d.OperatorID {
		return fmt.Errorf("share index %d does not match operator %d", d.Share.I, d.OperatorID)
	}
	return nil
}

// sumSubBatch adds the ElGamal ciphertexts of one planned sub-batch.
func (c *ClusterBTE) sumSubBatch(plan BatchPlan, subBatchID int, verify bool) (elgamal.CT, error) {
	cts := capsulesFromItems(plan.SubBatches[subBatchID])
	if len(cts) > c.btd.B {
		return elgamal.CT{}, fmt.Errorf("too many ciphertexts for the given crs")
	}
	if err := validateDistinctIndices(cts); err != nil {
		return elgamal.CT{}, err
	}
	return c.btd.SumEGCt(cts, verify)
}
