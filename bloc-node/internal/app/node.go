package app

import (
	"bytes"
	"context"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"math/big"
	"net/http"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"sort"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"bloc-node/internal/app/ethdemo"
	"bloc-node/internal/app/inclusion"
	"bloc-node/internal/app/placeholder"
	"btd/be"
	"btd/curves"
	"github.com/anthdm/hbbft"
	ethcrypto "github.com/ethereum/go-ethereum/crypto"
	"github.com/libp2p/go-libp2p/core/peer"
	"go.dedis.ch/kyber/v4"
	"go.dedis.ch/kyber/v4/share"
)

// newNode builds one operator from public cluster configuration plus that
// operator's private BTE share and libp2p identity.
func newNode(cfg ConfigFile, secrets NodeSecretConfig, id uint64, faults FaultConfig) (*Node, error) {
	normalizeConfig(&cfg)
	if err := validateResourceLimits(cfg.Limits); err != nil {
		return nil, err
	}
	if err := validateProviderConfig(cfg.Provider); err != nil {
		return nil, err
	}
	if err := validateNetworkConfig(cfg.Network); err != nil {
		return nil, err
	}
	if secrets.ClusterID != cfg.ClusterID {
		return nil, fmt.Errorf("node secrets cluster %q does not match config cluster %q", secrets.ClusterID, cfg.ClusterID)
	}
	if secrets.OperatorID != id {
		return nil, fmt.Errorf("node secrets operator %d does not match requested operator %d", secrets.OperatorID, id)
	}
	var self NodeConfig
	foundSelf := false
	peers := make(map[uint64]NodeConfig)
	var ids []uint64
	for _, n := range cfg.Nodes {
		ids = append(ids, n.ID)
		peers[n.ID] = n
		if n.ID == id {
			self = n
			foundSelf = true
		}
	}
	if !foundSelf {
		return nil, fmt.Errorf("node id %d not found in config", id)
	}
	sort.Slice(ids, func(i, j int) bool { return ids[i] < ids[j] })
	suite := newSuite()
	btd, err := be.NewBTDFromPublicCRS(suite, cfg.BMax, cfg.CRSBytes)
	if err != nil {
		return nil, fmt.Errorf("load public CRS: %w", err)
	}
	pk, err := unmarshalPointHex(suite, cfg.PublicKeyHex)
	if err != nil {
		return nil, err
	}
	publicConfigID, err := be.PublicConfigID(cfg.BMax, cfg.CRSSHA256, pk)
	if err != nil {
		return nil, fmt.Errorf("derive public config id: %w", err)
	}
	if expected := cfg.Provider.ExpectedPublicConfigID; expected != "" && expected != publicConfigID {
		return nil, fmt.Errorf("provider public config id %q does not match loaded setup %q", expected, publicConfigID)
	}
	scalar, err := unmarshalScalarHex(suite, secrets.BTEShareScalarHex)
	if err != nil {
		return nil, fmt.Errorf("decode BTE share for operator %d: %w", id, err)
	}
	secret := be.SecretShare{OperatorID: int(id), Share: &share.PriShare{I: uint32(id), V: scalar}}
	privateKey, err := unmarshalLibP2PPrivateKey(secrets.P2PPrivateKeyHex)
	if err != nil {
		return nil, fmt.Errorf("decode libp2p private key for operator %d: %w", id, err)
	}
	derivedPeerID, err := peer.IDFromPrivateKey(privateKey)
	if err != nil {
		return nil, fmt.Errorf("derive libp2p peer id for operator %d: %w", id, err)
	}
	if derivedPeerID.String() != self.P2PPeerID {
		return nil, fmt.Errorf("libp2p private key for operator %d derives peer id %s, expected %s", id, derivedPeerID, self.P2PPeerID)
	}
	cluster := be.NewNode(btd, pk, secret, cfg.N, cfg.Threshold)
	if err := setVerificationKeys(cluster, suite, cfg.Nodes); err != nil {
		return nil, err
	}
	node := &Node{
		cfg:              cfg,
		self:             self,
		nodeIDs:          ids,
		peers:            peers,
		cluster:          cluster,
		secret:           secret,
		p2pPrivateKeyHex: secrets.P2PPrivateKeyHex,
		suite:            suite,
		faults:           faults,
		mempoolClient:    &http.Client{Timeout: time.Duration(cfg.Provider.MempoolTimeoutMS) * time.Millisecond},
		publicConfigID:   publicConfigID,
		lastSlot:         cfg.Slot,
		observability:    newNodeMetrics(cfg.ClusterID, id),
	}
	node.slotState = node.newSlotState(cfg.Slot)
	node.transport = newLibP2PTransport(node, ProtoEnvelopeCodec{})
	return node, nil
}

// setVerificationKeys installs the operators' public share keys, which the BTE
// library checks against the cluster public key.
func setVerificationKeys(cluster *be.ClusterBTE, suite curves.Suite, nodes []NodeConfig) error {
	keys := make([]kyber.Point, len(nodes))
	for _, node := range nodes {
		if node.ID >= uint64(len(nodes)) || keys[node.ID] != nil {
			return fmt.Errorf("node ids must be unique and in [0,%d], got %d", len(nodes)-1, node.ID)
		}
		if node.BTEVerificationKeyHex == "" {
			return fmt.Errorf("operator %d has no BTE verification key; regenerate the cluster config", node.ID)
		}
		key, err := unmarshalPointHex(suite, node.BTEVerificationKeyHex)
		if err != nil {
			return fmt.Errorf("decode BTE verification key for operator %d: %w", node.ID, err)
		}
		keys[node.ID] = key
	}
	if err := cluster.SetVerificationKeys(keys); err != nil {
		return fmt.Errorf("install BTE verification keys: %w", err)
	}
	return nil
}

func (n *Node) newSlotState(slotID uint64) *slotState {
	return n.newSlotStateWithLimit(slotID, 0)
}

func (n *Node) newSlotStateWithLimit(slotID uint64, proposalLimit int) *slotState {
	state := &slotState{
		id:              slotID,
		proposalLimit:   proposalLimit,
		phase:           slotPrepared,
		seenPending:     make(map[string]bool),
		shareCandidates: make(map[int]*operatorShareCandidates),
		metrics: Metrics{
			SharesNeededPerSub: n.cfg.Threshold,
			MaxDecryptedGas:    n.cfg.Blockspace.MaxDecryptedGas,
			MaxDecryptedTxs:    inclusion.EffectiveMaxDecryptedTxs(n.cfg.Blockspace, n.cfg.BMax),
			OutboundMessages:   make(map[string]int),
			InboundMessages:    make(map[string]int),
			OutboundBytes:      make(map[string]int64),
			InboundBytes:       make(map[string]int64),
		},
		slot: hbbft.NewSlotACS(hbbft.SlotConfig{
			Config: hbbft.Config{N: n.cfg.N, F: (n.cfg.N - 1) / 3, ID: n.self.ID, Nodes: n.nodeIDs, BatchSize: n.cfg.BMax},
			Slot:   slotID,
			Trace:  hbbft.TraceOptions{Enabled: n.cfg.Diagnostics.ACSTrace},
		}),
	}
	if n.observability != nil {
		n.observability.setCurrentSlot(slotID)
		n.observability.setPhase(slotPrepared)
		n.observability.setResultAvailable(false)
		n.observability.setSelected(0, 0)
	}
	return state
}

// parseFaults converts evaluator fault names into runtime fault switches.
func parseFaults(raw string, delay time.Duration) FaultConfig {
	faults := FaultConfig{Delay: delay}
	for _, part := range strings.Split(raw, ",") {
		switch strings.TrimSpace(part) {
		case "":
		case "omit-proposal":
			faults.OmitProposal = true
		case "withhold-share":
			faults.WithholdShare = true
		case "corrupt-share":
			faults.CorruptShare = true
		default:
			log.Printf("ignoring unknown fault mode %q", part)
		}
	}
	return faults
}

// startTransport starts the configured node-to-node network backend.
func (n *Node) startTransport() error {
	return n.transport.Start(context.Background(), n.handleEnvelope)
}

// listenHTTP exposes the prototype control plane used by manual tests and the
// local evaluator.
func (n *Node) listenHTTP(outPath string) error {
	mux := http.NewServeMux()
	mux.HandleFunc("/healthz", n.instrumentHTTP("healthz", func(w http.ResponseWriter, _ *http.Request) {
		ready := true
		if transport, ok := n.transport.(interface{ Ready() bool }); ok {
			ready = transport.Ready()
		}
		if !ready {
			writeJSON(w, http.StatusServiceUnavailable, map[string]any{"status": "starting", "id": n.self.ID})
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{"status": "ready", "id": n.self.ID})
	}))
	mux.HandleFunc("/tx", n.instrumentHTTP("tx", n.handleSubmitTx))
	mux.HandleFunc("/slot/prepare", n.instrumentHTTP("slot_prepare", n.handlePrepareSlot))
	mux.HandleFunc("/slot/status", n.instrumentHTTP("slot_status", n.handleSlotStatus))
	mux.HandleFunc("/metrics", n.instrumentHTTP("metrics", n.handleMetrics))
	mux.HandleFunc("/start", n.instrumentHTTP("start", n.handleStart))
	mux.HandleFunc("/result", n.instrumentHTTP("result", n.handleResult))
	server := &http.Server{Addr: n.self.httpListenAddr(), Handler: mux}
	log.Printf("event=http_listen node_id=%d listen_addr=%s advertise_url=%s", n.self.ID, n.self.httpListenAddr(), n.self.httpAdvertiseURL())
	go func() {
		if err := server.ListenAndServe(); err != nil && !errors.Is(err, http.ErrServerClosed) {
			log.Printf("http: %v", err)
		}
	}()
	if outPath != "" {
		go n.writeResultWhenReady(outPath)
	}
	return nil
}

func (n *Node) handleStart(w http.ResponseWriter, r *http.Request) {
	if err := n.validateRequestedSlot(r); err != nil {
		writeJSON(w, http.StatusConflict, map[string]string{"error": err.Error()})
		return
	}
	if err := n.startConsensus(); err != nil {
		n.mu.Lock()
		failure := n.failure
		result := n.result
		n.mu.Unlock()
		if failure != nil {
			writeJSON(w, http.StatusOK, slotFailureResponse{Status: string(slotFailed), SlotFailure: *failure})
			return
		}
		if result != nil {
			writeJSON(w, http.StatusOK, map[string]any{"status": slotCompleted, "slot": result.Slot})
			return
		}
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": err.Error()})
		return
	}
	writeJSON(w, http.StatusOK, map[string]string{"status": "started"})
}

func (n *Node) handleResult(w http.ResponseWriter, r *http.Request) {
	n.lifecycleMu.RLock()
	defer n.lifecycleMu.RUnlock()
	if err := n.validateRequestedSlotLocked(r); err != nil {
		writeJSON(w, http.StatusConflict, map[string]string{"error": err.Error()})
		return
	}
	n.mu.Lock()
	if n.failure != nil {
		failure := *n.failure
		n.mu.Unlock()
		writeJSON(w, http.StatusUnprocessableEntity, slotFailureResponse{Status: string(slotFailed), SlotFailure: failure})
		return
	}
	n.mu.Unlock()
	if result, ok := n.publishableResultLocked(); ok {
		writeJSON(w, http.StatusOK, result)
		return
	}
	writeJSON(w, http.StatusAccepted, map[string]string{"status": "pending"})
}

// publishableResultLocked returns a detached result carrying the latest final
// trace. The caller must hold lifecycleMu for the active slot.
func (n *Node) publishableResultLocked() (*Result, bool) {
	trace := n.slot.Trace()
	n.mu.Lock()
	defer n.mu.Unlock()
	if n.result == nil || (trace.Enabled && !trace.Transport.Finalized) {
		return nil, false
	}
	result := *n.result
	result.ACSTrace = trace
	return &result, true
}

type prepareSlotRequest struct {
	Slot          uint64 `json:"slot"`
	ProposalLimit int    `json:"proposal_limit,omitempty"`
}

// handlePrepareSlot replaces a terminal slot while retaining the process,
// cryptographic material, HTTP server, and libp2p mesh.
func (n *Node) handlePrepareSlot(w http.ResponseWriter, r *http.Request) {
	defer r.Body.Close()
	var req prepareSlotRequest
	if err := json.NewDecoder(io.LimitReader(r.Body, 64<<10)).Decode(&req); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": err.Error()})
		return
	}
	if err := n.prepareSlotWithLimit(req.Slot, req.ProposalLimit); err != nil {
		writeJSON(w, http.StatusConflict, map[string]string{"error": err.Error()})
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"status": slotPrepared, "slot": req.Slot})
}

func (n *Node) prepareSlot(slotID uint64) error {
	return n.prepareSlotWithLimit(slotID, 0)
}

func (n *Node) prepareSlotWithLimit(slotID uint64, proposalLimit int) error {
	if proposalLimit < 0 || proposalLimit > n.cfg.BMax {
		return fmt.Errorf("proposal limit %d must be in [0,%d]", proposalLimit, n.cfg.BMax)
	}
	n.lifecycleMu.Lock()
	defer n.lifecycleMu.Unlock()
	n.mu.Lock()
	if slotID == n.id && n.phase == slotPrepared && n.proposalLimit == 0 && proposalLimit > 0 {
		n.proposalLimit = proposalLimit
		n.mu.Unlock()
		return nil
	}
	n.mu.Unlock()
	if slotID <= n.lastSlot {
		return fmt.Errorf("slot %d must be greater than previous slot %d", slotID, n.lastSlot)
	}
	n.mu.Lock()
	phase := n.phase
	n.mu.Unlock()
	if phase != slotCompleted && phase != slotFailed {
		return fmt.Errorf("slot %d is %s and cannot be replaced", n.id, phase)
	}
	if phase == slotCompleted && n.cfg.Diagnostics.ACSTrace && !n.slot.TraceFinalized() {
		return fmt.Errorf("slot %d trace finalization pending", n.id)
	}
	n.slot.Close()
	n.cfg.Slot = slotID
	n.slotState = n.newSlotStateWithLimit(slotID, proposalLimit)
	n.lastSlot = slotID
	return nil
}

func (n *Node) handleSlotStatus(w http.ResponseWriter, r *http.Request) {
	n.lifecycleMu.RLock()
	defer n.lifecycleMu.RUnlock()
	if err := n.validateRequestedSlotLocked(r); err != nil {
		writeJSON(w, http.StatusConflict, map[string]string{"error": err.Error()})
		return
	}
	n.mu.Lock()
	status := map[string]any{
		"slot": n.id, "phase": n.phase, "node_id": n.self.ID,
		"pending": len(n.pending), "planned": n.planned,
		"shares": n.retainedShareCountLocked(), "combine_in_flight": n.combineInFlight,
		"complete": n.result != nil, "failure": n.failure,
	}
	n.mu.Unlock()
	if n.slot != nil {
		status["acs"] = n.slot.Progress()
	}
	trace := n.slot.Trace()
	status["acs_trace_enabled"] = trace.Enabled
	status["acs_trace_finalized"] = !trace.Enabled || trace.Transport.Finalized
	status["acs_trace_finalization_pending"] = trace.Enabled && trace.Transport.Sealed && !trace.Transport.Finalized
	writeJSON(w, http.StatusOK, status)
}

func (n *Node) validateRequestedSlot(r *http.Request) error {
	n.lifecycleMu.RLock()
	defer n.lifecycleMu.RUnlock()
	return n.validateRequestedSlotLocked(r)
}

func (n *Node) validateRequestedSlotLocked(r *http.Request) error {
	raw := r.URL.Query().Get("slot")
	if raw == "" {
		return nil
	}
	slotID, err := strconv.ParseUint(raw, 10, 64)
	if err != nil {
		return fmt.Errorf("invalid slot %q", raw)
	}
	if slotID != n.id {
		return fmt.Errorf("requested slot %d, active slot is %d", slotID, n.id)
	}
	return nil
}

// handleSubmitTx encrypts a submitted raw transaction into a placeholder and
// stores it in the node-local pending proposal buffer.
func (n *Node) handleSubmitTx(w http.ResponseWriter, r *http.Request) {
	n.lifecycleMu.RLock()
	defer n.lifecycleMu.RUnlock()
	n.inputMu.Lock()
	defer n.inputMu.Unlock()
	if err := n.validateRequestedSlotLocked(r); err != nil {
		writeJSON(w, http.StatusConflict, map[string]string{"error": err.Error()})
		return
	}
	n.mu.Lock()
	phase := n.phase
	n.mu.Unlock()
	if phase != slotPrepared {
		writeJSON(w, http.StatusConflict, map[string]string{"error": fmt.Sprintf("slot %d is %s and no longer accepts transactions", n.id, phase)})
		return
	}
	defer r.Body.Close()
	raw, err := io.ReadAll(io.LimitReader(r.Body, 2<<20))
	if err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": err.Error()})
		return
	}
	var req SubmitTxRequest
	if strings.HasPrefix(r.Header.Get("content-type"), "application/json") {
		if err := json.Unmarshal(raw, &req); err != nil {
			writeJSON(w, http.StatusBadRequest, map[string]string{"error": err.Error()})
			return
		}
		raw, err = decodeHexMaybe(req.RawTx)
		if err != nil {
			writeJSON(w, http.StatusBadRequest, map[string]string{"error": err.Error()})
			return
		}
	}
	if req.Gas == 0 {
		req.Gas = n.cfg.Blockspace.DefaultTxGas
		if summary, err := ethdemo.Parse(raw); err == nil {
			req.Gas = summary.Gas
		}
	}
	if req.EffectiveFeePerGasWei == "" {
		req.EffectiveFeePerGasWei = "0"
	}
	fee, ok := new(big.Int).SetString(req.EffectiveFeePerGasWei, 10)
	if !ok || fee.Sign() < 0 {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "effective_fee_per_gas_wei must be a non-negative integer"})
		return
	}
	n.mu.Lock()
	index := len(n.pending) % n.cfg.BMax
	n.mu.Unlock()
	signed, account, err := n.signPlaceholder(raw, index, req.Gas, fee)
	if err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": err.Error()})
		return
	}
	n.mu.Lock()
	if !n.seenPending[account] {
		if len(n.pending) >= n.cfg.BMax {
			n.mu.Unlock()
			writeJSON(w, http.StatusRequestEntityTooLarge, map[string]string{"error": fmt.Sprintf("proposal item count exceeds BMax %d", n.cfg.BMax)})
			return
		}
		candidateItems := append(slices.Clone(n.pending), signed)
		candidateList := InclusionList{Slot: n.id, OperatorID: n.self.ID, Items: candidateItems}
		candidateEncoded, encodeErr := inclusion.EncodeList(candidateList)
		if encodeErr != nil {
			n.mu.Unlock()
			writeJSON(w, http.StatusInternalServerError, map[string]string{"error": encodeErr.Error()})
			return
		}
		if len(candidateEncoded) > n.cfg.Limits.MaxProposalBytes {
			n.mu.Unlock()
			writeJSON(w, http.StatusRequestEntityTooLarge, map[string]string{"error": fmt.Sprintf("encoded proposal has %d bytes, maximum %d", len(candidateEncoded), n.cfg.Limits.MaxProposalBytes)})
			return
		}
		n.pending = candidateItems
		n.seenPending[account] = true
		n.metrics.SubmittedTxs++
		n.metrics.SubmittedBytes += len(raw)
	}
	n.mu.Unlock()
	writeJSON(w, http.StatusOK, map[string]any{"account": account, "index": index, "placeholder_bytes": len(signed), "gas": req.Gas})
}

// signPlaceholder encrypts a raw transaction and signs its placeholder the way a
// user's wallet would, with a demo account derived from the transaction.
func (n *Node) signPlaceholder(raw []byte, index int, gas uint64, fee *big.Int) ([]byte, string, error) {
	key, account, err := placeholder.DemoKey(hashHex(raw))
	if err != nil {
		return nil, "", err
	}
	ciphertext, err := n.cluster.EncryptTxFor(raw, index, account.Bytes())
	if err != nil {
		return nil, "", err
	}
	encoded, err := ciphertext.MarshalBinary()
	if err != nil {
		return nil, "", err
	}
	signed, err := placeholder.Sign(placeholder.Request{
		Slot: n.id, TargetHash: ethcrypto.Keccak256Hash(raw), TargetGas: gas, FeePerGas: fee, MinPenaltyGwei: n.cfg.Blockspace.MinPenaltyGwei, Ciphertext: encoded,
	}, key)
	return signed, account.Hex(), err
}

// startConsensus builds this node's inclusion-list proposal, inputs it into the
// slot ACS instance, and drains any initial ACS messages.
func (n *Node) startConsensus() error {
	n.lifecycleMu.RLock()
	defer n.lifecycleMu.RUnlock()
	var err error
	n.startOnce.Do(func() {
		n.inputMu.Lock()
		defer n.inputMu.Unlock()
		start := time.Now()
		n.mu.Lock()
		if n.failure != nil {
			err = fmt.Errorf("slot %d already failed: %s", n.failure.Slot, n.failure.Reason)
			n.mu.Unlock()
			return
		}
		if n.result != nil {
			err = fmt.Errorf("slot %d already completed", n.result.Slot)
			n.mu.Unlock()
			return
		}
		n.phase = slotRunning
		if n.observability != nil {
			n.observability.slotStarted()
		}
		n.mu.Unlock()
		list, buildErr := n.buildInclusionList()
		if buildErr != nil {
			err = buildErr
			n.markSlotFailed("proposal")
			return
		}
		if n.faults.OmitProposal {
			list.Items = nil
			list.Hash = inclusion.HashInclusionList(list)
		}
		encodedList, encodeErr := inclusion.EncodeList(list)
		err = encodeErr
		if err != nil {
			n.markSlotFailed("proposal")
			return
		}
		if boundsErr := validateProposalBounds(len(list.Items), len(encodedList), n.cfg); boundsErr != nil {
			err = boundsErr
			n.markSlotFailed("proposal")
			return
		}
		proposalReady := time.Now()
		n.mu.Lock()
		n.metricTimes.slotStart = start
		n.metricTimes.proposalReady = proposalReady
		n.metrics.SlotStartUnixNano = start.UnixNano()
		n.metrics.ProposalReadyUnixNano = proposalReady.UnixNano()
		n.metrics.ProposalTxs = len(list.Items)
		n.metrics.ProposalHash = list.Hash
		n.refreshMetricsLocked()
		n.mu.Unlock()
		n.slot.BeginTrace(proposalReady)
		log.Printf("event=slot_start node_id=%d slot=%d proposal_hash=%s proposal_txs=%d", n.self.ID, n.id, list.Hash, len(list.Items))
		output, stepErr := n.stepACS(func() error {
			return n.slot.InputBatch(encodedList)
		})
		if stepErr != nil {
			err = stepErr
			n.markSlotFailed("acs")
			return
		}
		n.handleACSOutput(output)
	})
	return err
}

func validateProposalBounds(itemCount, encodedBytes int, cfg ConfigFile) error {
	if itemCount > cfg.BMax {
		return fmt.Errorf("proposal item count %d exceeds BMax %d", itemCount, cfg.BMax)
	}
	if encodedBytes > cfg.Limits.MaxProposalBytes {
		return fmt.Errorf("encoded proposal has %d bytes, maximum %d", encodedBytes, cfg.Limits.MaxProposalBytes)
	}
	return nil
}

// handleEnvelope is the common inbound message path for every transport.
func (n *Node) handleEnvelope(env WireEnvelope, size int) {
	n.lifecycleMu.RLock()
	defer n.lifecycleMu.RUnlock()
	if env.Direct && env.To != n.self.ID {
		return
	}
	if env.Slot != n.id {
		log.Printf("ignoring %s envelope for stale slot %d; active slot is %d", env.Kind, env.Slot, n.id)
		return
	}
	n.recordInbound(env.Kind, size)
	switch env.Kind {
	case "acs":
		if env.ACS == nil {
			log.Printf("nil acs message from %d", env.From)
			return
		}
		if subtype, err := classifyACSMessage(env.ACS); err == nil {
			n.slot.RecordACSInbound(subtype, size)
		}
		output, err := n.stepACS(func() error {
			return n.slot.HandleMessage(env.From, env.ACS)
		})
		if err != nil {
			if isBenignDuplicate(err) {
				return
			}
			log.Printf("handle acs from %d: %v", env.From, err)
			return
		}
		n.handleACSOutput(output)
	case "share":
		if env.Share == nil {
			log.Printf("nil share from %d", env.From)
			return
		}
		if err := n.addWireShare(*env.Share); err != nil {
			log.Printf("share from %d: %v", env.From, err)
			return
		}
		n.tryCombine()
	default:
		log.Printf("unknown envelope kind %q from %d", env.Kind, env.From)
	}
}

// isBenignDuplicate recognizes duplicate ACS messages that can happen during
// local retries and are safe to ignore.
func isBenignDuplicate(err error) bool {
	msg := err.Error()
	return strings.Contains(msg, "received multiple readys") ||
		strings.Contains(msg, "received multiple echos") ||
		strings.Contains(msg, "received proof from") && strings.Contains(msg, "more the once")
}

// stepACS serializes the non-thread-safe slot ACS state machine. libp2p may
// deliver streams concurrently, but each node must drive ACS as a single local
// event loop: mutate protocol state, drain emitted messages, and consume output
// as one ordered transition.
func (n *Node) stepACS(step func() error) (*hbbft.SlotOutput, error) {
	n.acsMu.Lock()
	if err := step(); err != nil {
		n.acsMu.Unlock()
		return nil, err
	}
	messages, err := n.collectACSMessages()
	if err != nil {
		n.acsMu.Unlock()
		return nil, err
	}
	output := n.slot.Output()
	if output != nil {
		n.slot.SealACSOutbound()
	}
	n.acsMu.Unlock()
	for _, env := range messages {
		n.sendEnvelopeTracked(env.to, env.envelope, env.traceToken)
	}
	return output, nil
}

type pendingEnvelope struct {
	to         uint64
	envelope   WireEnvelope
	traceToken *hbbft.ACSSendToken
}

// collectACSMessages drains pending HoneyBadger ACS messages emitted by the
// local ACS state machine. Callers must hold acsMu.
func (n *Node) collectACSMessages() ([]pendingEnvelope, error) {
	return n.collectACSMessagesFrom(n.slot.Messages())
}

func (n *Node) collectACSMessagesFrom(messages []hbbft.MessageTuple) ([]pendingEnvelope, error) {
	var out []pendingEnvelope
	for _, msg := range messages {
		slotMsg, ok := msg.Payload.(*hbbft.SlotMessage)
		if !ok {
			log.Printf("unexpected slot payload %T", msg.Payload)
			continue
		}
		subtype, err := classifyACSMessage(slotMsg)
		if err != nil {
			classifyErr := fmt.Errorf("classify emitted ACS message: %w", err)
			for _, env := range out {
				env.traceToken.Complete(hbbft.ACSSendObservation{Err: classifyErr})
			}
			return nil, classifyErr
		}
		out = append(out, pendingEnvelope{
			to:         msg.To,
			envelope:   WireEnvelope{From: n.self.ID, Kind: "acs", Slot: n.id, ACS: slotMsg},
			traceToken: n.slot.BeginACSOutbound(subtype),
		})
	}
	return out, nil
}

// handleACSOutput processes an ACS decision. Once ACS has decided, every correct node
// canonicalizes the decided inclusion lists, applies the deterministic merge
// rule, drops unusable input, plans BTE sub-batches, and gossips decryption
// shares. ACS agrees on bytes without checking them, so a corrupt proposer can
// put anything in its list. What is dropped depends only on those agreed bytes
// and the shared config, so every correct node plans the same batch.
func (n *Node) handleACSOutput(out *hbbft.SlotOutput) {
	if out == nil {
		return
	}
	if out.Slot != n.id {
		log.Printf("decode ACS output: slot %d does not match active slot %d", out.Slot, n.id)
		n.markSlotFailed("decode")
		return
	}
	decisionAt := time.Now()
	n.captureACSTrace(out)
	lists, rejectedLists := decodeAcceptedLists(n.id, out.OrderedBatches, n.cfg.BMax)
	for _, reason := range rejectedLists {
		log.Printf("event=list_rejected node_id=%d slot=%d reason=%q", n.self.ID, n.id, reason)
	}
	decodedAt := time.Now()
	agreed := inclusion.NewAgreedSet(n.id, lists)
	agreedAt := time.Now()
	merged := inclusion.Merge(n.id, lists, n.cfg.Blockspace, n.cfg.BMax, n.cfg.Limits.MaxDecodeWorkers)
	mergedAt := time.Now()
	encodedCiphertexts := make([][]byte, len(merged.Items))
	senders := make([][]byte, len(merged.Items))
	for i, item := range merged.Items {
		encodedCiphertexts[i], senders[i] = item.Ciphertext, item.From.Bytes()
	}
	decodedBatch, rejections, decodeStats, err := n.cluster.AdmitBatchBounded(encodedCiphertexts, senders, be.DecodeOptions{
		MaxWorkers: n.cfg.Limits.MaxDecodeWorkers,
	})
	ciphertextsAt := time.Now()
	n.recordDecodeStats(decodeStats)
	if err != nil {
		log.Printf("decode ciphertext batch: %v", err)
		n.markSlotFailed("decode")
		return
	}
	var kept []KeptPlaceholder
	if rejected := len(encodedCiphertexts) - decodedBatch.Len(); rejected > 0 {
		for i, reason := range rejections {
			if reason != nil {
				log.Printf("event=ciphertext_rejected node_id=%d slot=%d hash=%s reason=%q", n.self.ID, n.id, merged.Items[i].Hash, reason)
				kept = append(kept, keptPlaceholder(merged.Items[i], keptInvalidEncryption))
			}
		}
		merged = merged.Keep(func(i int) bool { return rejections[i] == nil })
	}
	n.mu.Lock()
	n.metrics.RejectedLists = len(rejectedLists)
	n.metrics.RejectedCiphertexts = len(encodedCiphertexts) - decodedBatch.Len()
	n.mu.Unlock()
	if decodedBatch.Len() == 0 {
		n.finishEmptyMaterializedSet(decisionAt, decodedAt, agreedAt, mergedAt, ciphertextsAt, agreed, merged, kept)
		return
	}
	plan, err := n.cluster.PlanDecodedBatch(decodedBatch)
	if err != nil {
		log.Printf("plan batch: %v", err)
		n.markSlotFailed("planning")
		return
	}
	planAt := time.Now()
	n.mu.Lock()
	if n.planned || n.failure != nil {
		n.mu.Unlock()
		return
	}
	n.plan = plan
	n.pruneShareCandidatesLocked(plan)
	n.metricTimes.acsDecision = decisionAt
	n.metricTimes.acsOutputDecoded = decodedAt
	n.metricTimes.agreedSetDone = agreedAt
	n.metricTimes.mergeDone = mergedAt
	n.metricTimes.ciphertextsDecoded = ciphertextsAt
	n.metricTimes.planDone = planAt
	n.metricTimes.shareGenerationStart = planAt
	n.material = MaterializedTransactionSet{
		Slot:              n.id,
		AgreedSetHash:     agreed.Hash,
		MergedSetHash:     merged.Hash,
		SelectedGas:       merged.SelectedGas,
		PlaceholderHashes: inclusion.PlaceholderHashes(merged.Items),
		KeptPlaceholders:  kept,
	}
	n.selected = merged.Items
	n.planned = true
	n.metrics.ACSDecisionUnixNano = decisionAt.UnixNano()
	n.metrics.PlanDoneUnixNano = planAt.UnixNano()
	n.metrics.ShareGenerationStartUnixNano = planAt.UnixNano()
	n.metrics.AgreedLists = len(agreed.Lists)
	n.metrics.AgreedSetHash = agreed.Hash
	n.metrics.AgreedCiphertexts = agreed.TotalItems
	n.metrics.MergedSetHash = merged.Hash
	n.metrics.SelectedCiphertexts = len(merged.Items)
	n.metrics.SkippedCiphertexts = merged.SkippedItems
	n.metrics.SelectedGas = merged.SelectedGas
	n.metrics.SubBatches = len(plan.SubBatches)
	n.refreshMetricsLocked()
	n.mu.Unlock()
	log.Printf("event=acs_decision node_id=%d slot=%d agreed_lists=%d agreed_candidates=%d selected_txs=%d selected_gas=%d batch_id=%s sub_batches=%d", n.self.ID, n.id, len(agreed.Lists), agreed.TotalItems, decodedBatch.Len(), merged.SelectedGas, hex.EncodeToString(plan.BatchID[:]), len(plan.SubBatches))
	if !n.faults.WithholdShare {
		stats, err := n.cluster.MakeSharesBounded(n.secret, plan, n.cfg.Limits.MaxShareWorkers, n.publishOwnShare)
		n.mu.Lock()
		n.metrics.ShareWorkersConfigured = stats.ConfiguredWorkers
		n.metrics.ShareWorkersEffective = stats.EffectiveWorkers
		n.mu.Unlock()
		if err != nil {
			log.Printf("generate shares: %v", err)
			n.markSlotFailed("share")
			return
		}
	}
	n.mu.Lock()
	sharesDone := time.Now()
	n.shareGenerationDone = true
	n.metricTimes.sharesDone = sharesDone
	n.metrics.SharesDoneUnixNano = sharesDone.UnixNano()
	n.refreshMetricsLocked()
	if n.result != nil {
		n.result.Metrics = n.metrics.snapshot()
	}
	n.mu.Unlock()
	n.checkEarlyShares(len(plan.SubBatches))
	n.tryCombine()
}

// checkEarlyShares checks the proofs of shares that arrived before the plan was
// known. It shares the share-worker limit and stops at the threshold.
func (n *Node) checkEarlyShares(subBatches int) {
	var next atomic.Int64
	var workers sync.WaitGroup
	for range min(max(1, n.cfg.Limits.MaxShareWorkers), subBatches, runtime.GOMAXPROCS(0)) {
		workers.Add(1)
		go func() {
			defer workers.Done()
			for id := int(next.Add(1) - 1); id < subBatches; id = int(next.Add(1) - 1) {
				for _, operatorID := range n.nodeIDs {
					if err := n.checkShare(int(operatorID), id); err != nil {
						log.Printf("early share from %d: %v", operatorID, err)
					}
				}
			}
		}()
	}
	workers.Wait()
}

// publishOwnShare retains one local share and sends it to every other operator.
func (n *Node) publishOwnShare(d be.DecryptionShare) error {
	if err := n.retainShare(d, shareProven); err != nil {
		return fmt.Errorf("add own share: %w", err)
	}
	if n.faults.CorruptShare {
		d = n.corruptShare(d)
	}
	wire, err := n.marshalShare(d)
	if err != nil {
		return fmt.Errorf("marshal share: %w", err)
	}
	for _, peer := range n.nodeIDs {
		if peer != n.self.ID {
			n.sendEnvelope(peer, WireEnvelope{From: n.self.ID, Kind: "share", Slot: n.id, Share: &wire})
		}
	}
	return nil
}

func (n *Node) captureACSTrace(out *hbbft.SlotOutput) {
	if out == nil || n.slot == nil {
		return
	}
	n.slot.MarkNodeOutputReceived()
	trace := n.slot.Trace()
	out.ACSTrace = trace
	n.mu.Lock()
	n.acsTrace = trace
	n.mu.Unlock()
}

// corruptShare returns a well-formed share with the wrong value, so that the
// corrupt-share fault reaches the receivers' proof check.
func (n *Node) corruptShare(d be.DecryptionShare) be.DecryptionShare {
	g := n.suite.G1()
	d.Share = &share.PubShare{I: d.Share.I, V: g.Point().Add(d.Share.V, g.Point().Base())}
	return d
}

// decodeAcceptedLists returns the usable lists and one reason for every list it
// dropped. A correct proposer never sends an unusable list.
func decodeAcceptedLists(expectedSlot uint64, batches []hbbft.AcceptedBatch, bmax int) ([]InclusionList, []error) {
	lists := make([]InclusionList, 0, len(batches))
	var rejected []error
	for _, accepted := range batches {
		list, err := inclusion.DecodeList(accepted.Batch)
		switch {
		case err != nil:
			err = fmt.Errorf("decode accepted inclusion list from %d: %w", accepted.ProposerID, err)
		case list.Slot != expectedSlot:
			err = fmt.Errorf("accepted inclusion list from %d has slot %d, expected %d", accepted.ProposerID, list.Slot, expectedSlot)
		case list.OperatorID != accepted.ProposerID:
			err = fmt.Errorf("accepted inclusion list from proposer %d claims operator %d", accepted.ProposerID, list.OperatorID)
		case len(list.Items) > bmax:
			err = fmt.Errorf("accepted inclusion list from %d has %d items, maximum %d", accepted.ProposerID, len(list.Items), bmax)
		}
		if err != nil {
			rejected = append(rejected, err)
			continue
		}
		lists = append(lists, list)
	}
	return lists, rejected
}

// finishEmptyMaterializedSet records a successful slot result when ACS decides
// no decryptable ciphertexts.
func (n *Node) finishEmptyMaterializedSet(decisionAt, decodedAt, agreedAt, mergedAt, ciphertextsAt time.Time, agreed AgreedInclusionSet, merged MergedEncryptedSet, kept []KeptPlaceholder) {
	now := time.Now()
	n.mu.Lock()
	defer n.mu.Unlock()
	if n.result != nil || n.failure != nil || n.planned {
		return
	}
	n.planned = true
	n.metricTimes.acsDecision = decisionAt
	n.metricTimes.acsOutputDecoded = decodedAt
	n.metricTimes.agreedSetDone = agreedAt
	n.metricTimes.mergeDone = mergedAt
	n.metricTimes.ciphertextsDecoded = ciphertextsAt
	n.metricTimes.planDone = ciphertextsAt
	n.metricTimes.shareGenerationStart = ciphertextsAt
	n.metricTimes.sharesDone = ciphertextsAt
	n.metricTimes.threshold = ciphertextsAt
	n.metricTimes.combineDone = ciphertextsAt
	n.metricTimes.materialized = now
	n.material = MaterializedTransactionSet{
		Slot:              n.id,
		AgreedSetHash:     agreed.Hash,
		MergedSetHash:     merged.Hash,
		SelectedGas:       merged.SelectedGas,
		PlaceholderHashes: inclusion.PlaceholderHashes(merged.Items),
		PlaintextHashes:   []string{},
		PlaintextsHex:     []string{},
		KeptPlaceholders:  kept,
	}
	n.metrics.KeptPlaceholders = len(kept)
	n.metrics.ACSDecisionUnixNano = decisionAt.UnixNano()
	n.metrics.PlanDoneUnixNano = ciphertextsAt.UnixNano()
	n.metrics.ShareGenerationStartUnixNano = ciphertextsAt.UnixNano()
	n.metrics.SharesDoneUnixNano = ciphertextsAt.UnixNano()
	n.metrics.ThresholdUnixNano = ciphertextsAt.UnixNano()
	n.metrics.CombineDoneUnixNano = ciphertextsAt.UnixNano()
	n.metrics.MaterializedUnixNano = now.UnixNano()
	n.metrics.AgreedLists = len(agreed.Lists)
	n.metrics.AgreedSetHash = agreed.Hash
	n.metrics.AgreedCiphertexts = agreed.TotalItems
	n.metrics.MergedSetHash = merged.Hash
	n.metrics.SelectedCiphertexts = 0
	n.metrics.SkippedCiphertexts = merged.SkippedItems
	n.metrics.SelectedGas = merged.SelectedGas
	n.refreshMetricsLocked()
	n.result = &Result{
		Slot:         n.id,
		NodeID:       n.self.ID,
		BatchID:      "",
		Ciphertexts:  0,
		Plaintexts:   []string{},
		Materialized: n.material,
		LatencyMS:    n.metrics.TotalSlotMS,
		Metrics:      n.metrics.snapshot(),
		ACSTrace:     n.acsTrace,
	}
	n.phase = slotCompleted
	n.completedSlots++
	if n.observability != nil {
		n.observability.slotCompleted(n.metrics.snapshot())
	}
	log.Printf("event=result_available node_id=%d slot=%d selected_txs=0 selected_gas=%d empty=true", n.self.ID, n.id, merged.SelectedGas)
}

// tryCombine reconstructs the batch once the node has threshold proven shares for
// every planned sub-batch. The key is then certain, so this runs once per slot
// and a ciphertext that still does not open is discarded on every correct node.
func (n *Node) tryCombine() {
	attempt, ok := n.claimCombine()
	if !ok {
		return
	}
	shares := attempt.shares
	thresholdAt := time.Now()
	log.Printf("event=threshold_reached node_id=%d slot=%d batch_id=%s shares=%d", n.self.ID, n.id, hex.EncodeToString(attempt.plan.BatchID[:]), len(shares))
	results, stats, err := n.cluster.CombineSharesBounded(attempt.plan, shares, be.CombineOptions{
		MaxWorkers:     n.cfg.Limits.MaxCombineWorkers,
		SharesVerified: true,
	})
	n.recordCombineStats(stats, len(attempt.plan.SubBatches))
	if err != nil {
		log.Printf("combine shares: %v", err)
		n.markSlotFailed("combine")
		return
	}
	combineAt := time.Now()
	plaintexts := make([]string, len(results))
	plaintextHashes := make([]string, len(results))
	ethereumTxHashes := make([]string, len(results))
	ethereumTxs := make([]EthereumTxSummary, len(results))
	undecryptable := 0
	keep := func(i int, reason string) {
		attempt.material.KeptPlaceholders = append(attempt.material.KeptPlaceholders, keptPlaceholder(attempt.selected[i], reason))
	}
	for i, r := range results {
		if r.Err != nil {
			undecryptable++
			keep(i, keptUndecryptable)
			plaintexts[i] = "ERROR:" + r.Err.Error()
			plaintextHashes[i] = ""
			continue
		}
		plaintexts[i] = "0x" + hex.EncodeToString(r.Plaintext)
		plaintextHashes[i] = hashHex(r.Plaintext)
		txSummary, err := ethdemo.Parse(r.Plaintext)
		if err != nil {
			plaintexts[i] = "ERROR:invalid ethereum transaction:" + err.Error()
			keep(i, keptMismatch)
			continue
		}
		if promised := attempt.selected[i]; txSummary.Hash != promised.TargetHash.Hex() || txSummary.Gas != promised.TargetGas {
			plaintexts[i] = "ERROR:transaction does not match its placeholder"
			keep(i, keptMismatch)
			continue
		}
		ethereumTxHashes[i] = txSummary.Hash
		ethereumTxs[i] = txSummary
	}
	attempt.material.PlaintextsHex = plaintexts
	attempt.material.PlaintextHashes = plaintextHashes
	attempt.material.EthereumTxHashes = ethereumTxHashes
	attempt.material.EthereumTxs = ethereumTxs
	materializedAt := time.Now()
	result := &Result{
		Slot:         n.id,
		NodeID:       n.self.ID,
		BatchID:      hex.EncodeToString(attempt.plan.BatchID[:]),
		Ciphertexts:  len(results),
		Plaintexts:   plaintexts,
		Materialized: attempt.material,
	}
	n.mu.Lock()
	n.combineInFlight = false
	if n.result == nil && n.failure == nil {
		n.metrics.UndecryptableCiphertexts = undecryptable
		n.metrics.KeptPlaceholders = len(attempt.material.KeptPlaceholders)
		n.metricTimes.threshold = thresholdAt
		n.metricTimes.combineDone = combineAt
		n.metricTimes.materialized = materializedAt
		n.metrics.ThresholdUnixNano = thresholdAt.UnixNano()
		n.metrics.CombineDoneUnixNano = combineAt.UnixNano()
		n.metrics.MaterializedUnixNano = materializedAt.UnixNano()
		n.refreshMetricsLocked()
		result.LatencyMS = n.metrics.TotalSlotMS
		result.Metrics = n.metrics.snapshot()
		result.ACSTrace = n.acsTrace
		n.result = result
		n.phase = slotCompleted
		n.completedSlots++
		if n.observability != nil {
			n.observability.slotCompleted(result.Metrics)
		}
		log.Printf("event=result_available node_id=%d slot=%d batch_id=%s selected_txs=%d selected_gas=%d", n.self.ID, n.id, result.BatchID, len(result.Plaintexts), result.Materialized.SelectedGas)
	}
	n.mu.Unlock()
}

// keptPlaceholder records a placeholder that no matching transaction replaced.
func keptPlaceholder(item inclusion.SelectedPlaceholder, reason string) KeptPlaceholder {
	return KeptPlaceholder{Hash: item.Hash, From: item.From.Hex(), PenaltyWei: item.Penalty.String(), Reason: reason}
}

type combineAttempt struct {
	selected []inclusion.SelectedPlaceholder
	plan     be.BatchPlan
	material MaterializedTransactionSet
	shares   []be.DecryptionShare
}

// claimCombine admits exactly one reconstruction per slot, once local share
// generation is done and every sub-batch has threshold proven shares.
func (n *Node) claimCombine() (combineAttempt, bool) {
	n.mu.Lock()
	defer n.mu.Unlock()
	if n.result != nil || n.failure != nil || !n.planned || !n.shareGenerationDone || n.combineInFlight {
		return combineAttempt{}, false
	}
	shares := n.provenSharesLocked()
	if len(shares) == 0 || !hasThresholdPerSubBatch(shares, n.plan, n.cfg.Threshold) {
		return combineAttempt{}, false
	}
	n.combineInFlight = true
	n.metrics.CombineAttempts++
	return combineAttempt{plan: n.plan, material: n.material, selected: n.selected, shares: shares}, true
}

// recordCombineStats counts one share subset per sub-batch, which is all that
// proven shares ever need.
func (n *Node) recordCombineStats(stats be.CombineStats, subBatches int) {
	n.mu.Lock()
	n.metrics.CombineWorkersConfigured = stats.ConfiguredWorkers
	n.metrics.CombineWorkersEffective = stats.EffectiveWorkers
	n.metrics.ShareSubsetAttempts += subBatches
	n.mu.Unlock()
	if n.observability != nil {
		n.observability.recordShareSubsetAttempts(subBatches)
	}
}

func (n *Node) recordDecodeStats(stats be.DecodeStats) {
	n.mu.Lock()
	defer n.mu.Unlock()
	n.metrics.DecodeWorkersConfigured = stats.ConfiguredWorkers
	n.metrics.DecodeWorkersEffective = stats.EffectiveWorkers
}

// addWireShare validates and converts a transport share into the BTE library
// type before deduplication.
func (n *Node) addWireShare(w WireShare) error {
	if _, ok := n.peers[uint64(w.OperatorID)]; !ok || w.OperatorID < 0 {
		return n.rejectShare("membership", "share operator %d is not configured", w.OperatorID)
	}
	batchHex := w.BatchIDHex
	if len(batchHex) != 64 {
		return n.rejectShare("encoding", "batch id has %d hex characters, expected 64", len(batchHex))
	}
	batchID, err := hex.DecodeString(batchHex)
	if err != nil {
		return n.rejectShare("encoding", "decode batch id: %v", err)
	}
	if w.SubBatchID < 0 || w.SubBatchID >= n.cfg.BMax {
		return n.rejectShare("sub_batch", "share sub-batch id out of range: %d", w.SubBatchID)
	}
	pointHex := w.PointHex
	expectedPointHexLen := n.suite.G1().Point().MarshalSize() * 2
	if len(pointHex) != expectedPointHexLen {
		return n.rejectShare("encoding", "share point has %d hex characters, expected %d", len(pointHex), expectedPointHexLen)
	}
	point, err := unmarshalPointHex(n.suite, pointHex)
	if err != nil {
		return n.rejectShare("encoding", "decode share point: %v", err)
	}
	proof, err := n.cluster.UnmarshalShareProof(w.Proof)
	if err != nil {
		return n.rejectShare("encoding", "decode share proof: %v", err)
	}
	var id [32]byte
	copy(id[:], batchID)
	return n.addShare(be.DecryptionShare{
		OperatorID: w.OperatorID,
		BatchID:    id,
		SubBatchID: w.SubBatchID,
		Share:      &share.PubShare{I: uint32(w.OperatorID), V: point},
		Proof:      proof,
	})
}

// addShare retains a received share and, once the plan is known, checks its
// proof. Earlier shares are checked by checkEarlyShares.
func (n *Node) addShare(d be.DecryptionShare) error {
	if err := n.retainShare(d, shareUnchecked); err != nil {
		return err
	}
	return n.checkShare(d.OperatorID, d.SubBatchID)
}

// checkShare verifies a retained share's proof. It does nothing without a plan,
// for a share already checked, or for a sub-batch that has enough proven shares.
func (n *Node) checkShare(operatorID, subBatchID int) error {
	n.mu.Lock()
	candidate, ok := n.uncheckedShareLocked(operatorID, subBatchID)
	plan := n.plan
	n.mu.Unlock()
	if !ok {
		return nil
	}
	proofErr := n.cluster.VerifyShare(plan, candidate.value)
	n.mu.Lock()
	defer n.mu.Unlock()
	// Another goroutine may have checked the same share in the meantime.
	if current := n.shareCandidates[operatorID].shares[subBatchID]; current.state != shareUnchecked {
		return nil
	}
	candidate.state = shareProven
	if proofErr != nil {
		candidate.state = shareInvalid
		n.recordShareRejectedLocked("proof")
	}
	n.shareCandidates[operatorID].shares[subBatchID] = candidate
	return proofErr
}

func (n *Node) uncheckedShareLocked(operatorID, subBatchID int) (retainedShare, bool) {
	if !n.planned || n.result != nil || n.failure != nil || n.shareCandidates[operatorID] == nil {
		return retainedShare{}, false
	}
	candidate, ok := n.shareCandidates[operatorID].shares[subBatchID]
	if !ok || candidate.state != shareUnchecked {
		return retainedShare{}, false
	}
	proven := 0
	for _, candidates := range n.shareCandidates {
		if candidates.shares[subBatchID].state == shareProven {
			proven++
		}
	}
	return candidate, proven < n.cfg.Threshold
}

// retainShare deduplicates a BTE share and updates share-related metrics.
func (n *Node) retainShare(d be.DecryptionShare, state shareState) error {
	if _, ok := n.peers[uint64(d.OperatorID)]; !ok || d.OperatorID < 0 {
		return n.rejectShare("membership", "share operator %d is not configured", d.OperatorID)
	}
	if d.Share == nil || d.Share.V == nil {
		return n.rejectShare("encoding", "nil share from operator %d", d.OperatorID)
	}
	if int(d.Share.I) != d.OperatorID {
		return n.rejectShare("membership", "share index %d does not match operator %d", d.Share.I, d.OperatorID)
	}
	if d.SubBatchID < 0 || d.SubBatchID >= n.cfg.BMax {
		return n.rejectShare("sub_batch", "share sub-batch id out of range: %d", d.SubBatchID)
	}
	encoded, err := d.Share.V.MarshalBinary()
	if err != nil {
		return n.rejectShare("encoding", "marshal share from operator %d: %v", d.OperatorID, err)
	}
	n.mu.Lock()
	defer n.mu.Unlock()
	if n.shareCandidates == nil {
		n.shareCandidates = make(map[int]*operatorShareCandidates)
	}
	if n.planned && d.BatchID != n.plan.BatchID {
		n.recordShareRejectedLocked("batch")
		return fmt.Errorf("share batch id mismatch from operator %d", d.OperatorID)
	}
	if n.planned && d.SubBatchID >= len(n.plan.SubBatches) {
		n.recordShareRejectedLocked("sub_batch")
		return fmt.Errorf("share sub-batch id out of range: %d", d.SubBatchID)
	}
	candidates := n.shareCandidates[d.OperatorID]
	if candidates == nil {
		candidates = &operatorShareCandidates{shares: make(map[int]retainedShare)}
		n.shareCandidates[d.OperatorID] = candidates
	}
	if candidates.batchSet && candidates.batchID != d.BatchID {
		n.recordShareRejectedLocked("batch")
		return fmt.Errorf("operator %d already supplied a different batch identity", d.OperatorID)
	}
	if existing, ok := candidates.shares[d.SubBatchID]; ok {
		if bytes.Equal(existing.encoded, encoded) {
			return nil
		}
		n.recordShareRejectedLocked("conflict")
		return fmt.Errorf("conflicting share from operator %d for sub-batch %d", d.OperatorID, d.SubBatchID)
	}
	candidates.batchID = d.BatchID
	candidates.batchSet = true
	candidates.shares[d.SubBatchID] = retainedShare{value: d, encoded: append([]byte(nil), encoded...), state: state}
	if n.retainedShareCountLocked() > n.cfg.N*n.cfg.BMax {
		delete(candidates.shares, d.SubBatchID)
		n.recordShareRejectedLocked("capacity")
		return fmt.Errorf("share retention capacity exceeded")
	}
	n.metrics.SharesAccepted++
	if n.observability != nil {
		n.observability.recordShareAccepted()
	}
	if d.OperatorID == int(n.self.ID) {
		n.metrics.SharesGenerated++
	}
	if n.metrics.FirstShareUnixNano == 0 {
		n.metrics.FirstShareUnixNano = time.Now().UnixNano()
	}
	return nil
}

func (n *Node) rejectShare(reason, format string, args ...any) error {
	n.mu.Lock()
	n.recordShareRejectedLocked(reason)
	n.mu.Unlock()
	return fmt.Errorf(format, args...)
}

func (n *Node) recordShareRejectedLocked(reason string) {
	n.metrics.SharesRejected++
	if n.observability != nil {
		n.observability.recordShareRejected(reason)
	}
}

func (n *Node) retainedShareCountLocked() int {
	total := 0
	for _, candidates := range n.shareCandidates {
		total += len(candidates.shares)
	}
	return total
}

func (n *Node) provenSharesLocked() []be.DecryptionShare {
	out := make([]be.DecryptionShare, 0, n.retainedShareCountLocked())
	for _, operatorID := range n.nodeIDs {
		candidates := n.shareCandidates[int(operatorID)]
		if candidates == nil {
			continue
		}
		subBatchIDs := make([]int, 0, len(candidates.shares))
		for subBatchID := range candidates.shares {
			subBatchIDs = append(subBatchIDs, subBatchID)
		}
		sort.Ints(subBatchIDs)
		for _, subBatchID := range subBatchIDs {
			if candidates.shares[subBatchID].state == shareProven {
				out = append(out, candidates.shares[subBatchID].value)
			}
		}
	}
	return out
}

func (n *Node) pruneShareCandidatesLocked(plan be.BatchPlan) {
	for operatorID, candidates := range n.shareCandidates {
		if !candidates.batchSet || candidates.batchID != plan.BatchID {
			delete(n.shareCandidates, operatorID)
			continue
		}
		for subBatchID := range candidates.shares {
			if subBatchID < 0 || subBatchID >= len(plan.SubBatches) {
				delete(candidates.shares, subBatchID)
			}
		}
	}
}

// marshalShare converts a BTE decryption share into transport-safe hex fields.
func (n *Node) marshalShare(d be.DecryptionShare) (WireShare, error) {
	pointHex, err := marshalPointHex(d.Share.V)
	if err != nil {
		return WireShare{}, err
	}
	proof, err := d.Proof.MarshalBinary()
	if err != nil {
		return WireShare{}, err
	}
	return WireShare{
		OperatorID: d.OperatorID,
		BatchIDHex: hex.EncodeToString(d.BatchID[:]),
		SubBatchID: d.SubBatchID,
		PointHex:   pointHex,
		Proof:      proof,
	}, nil
}

// sendEnvelope fills in local routing fields and sends one direct envelope in a
// goroutine so ACS state-machine progress is not blocked by network I/O.
func (n *Node) sendEnvelope(to uint64, env WireEnvelope) {
	var token *hbbft.ACSSendToken
	if env.Kind == "acs" && env.ACS != nil {
		if subtype, err := classifyACSMessage(env.ACS); err == nil {
			token = n.slot.BeginACSOutbound(subtype)
		}
	}
	n.sendEnvelopeTracked(to, env, token)
}

func (n *Node) sendEnvelopeTracked(to uint64, env WireEnvelope, token *hbbft.ACSSendToken) {
	go func() {
		n.lifecycleMu.RLock()
		defer n.lifecycleMu.RUnlock()
		observation := hbbft.ACSSendObservation{}
		defer func() { token.Complete(observation) }()
		if env.Slot != n.id {
			observation.Err = fmt.Errorf("stale outbound slot %d, active slot %d", env.Slot, n.id)
			return
		}
		if n.faults.Delay > 0 {
			time.Sleep(n.faults.Delay)
		}
		env.From = n.self.ID
		env.To = to
		env.Direct = true
		sendStarted := time.Now()
		result, err := n.transport.Send(context.Background(), to, env)
		observation = hbbft.ACSSendObservation{
			Size:       result.EncodedBytes,
			Total:      time.Since(sendStarted),
			Encode:     result.EncodeDuration,
			QueueWait:  result.QueueWaitDuration,
			StreamOpen: result.StreamOpenDuration,
			Write:      result.WriteDuration,
			Finalize:   result.FinalizeDuration,
			Reused:     result.StreamReused,
			Err:        err,
		}
		if err != nil {
			log.Printf("send %s to %d failed: %v", env.Kind, to, err)
			return
		}
		n.recordOutbound(env.Kind, result.EncodedBytes)
	}()
}

func (n *Node) recordInbound(kind string, size int) {
	n.mu.Lock()
	defer n.mu.Unlock()
	n.metrics.InboundMessages[kind]++
	n.metrics.InboundBytes[kind] += int64(size)
	if n.observability != nil {
		n.observability.recordProtocol("inbound", kind, size)
	}
}

func (n *Node) recordProtocolRejected(direction, reason string) {
	if n.observability != nil {
		n.observability.recordProtocolRejected(direction, reason)
	}
}

func (n *Node) recordOutbound(kind string, size int) {
	n.mu.Lock()
	defer n.mu.Unlock()
	n.metrics.OutboundMessages[kind]++
	n.metrics.OutboundBytes[kind] += int64(size)
	if n.observability != nil {
		n.observability.recordProtocol("outbound", kind, size)
	}
}

func (n *Node) markSlotFailed(reason string) {
	reason = normalizeFailureReason(reason)
	failedAt := time.Now()
	n.mu.Lock()
	if n.result != nil || n.failure != nil {
		n.mu.Unlock()
		return
	}
	n.failure = &SlotFailure{Slot: n.id, Reason: reason, FailedAtUnixNano: failedAt.UnixNano()}
	n.phase = slotFailed
	n.failedSlots++
	n.mu.Unlock()
	if n.observability != nil {
		n.observability.slotFailed(reason)
	}
	log.Printf("event=slot_failed node_id=%d slot=%d reason=%s", n.self.ID, n.id, reason)
}

// refreshMetricsLocked derives durations from monotonic readings. Several
// stages overlap (notably local share generation and threshold waiting), so
// these fields describe event intervals rather than additive accounting.
func (n *Node) refreshMetricsLocked() {
	t := n.metricTimes
	n.metrics.ProposalPreparationUS = durationUS(t.slotStart, t.proposalReady)
	n.metrics.ACSUS = durationUS(t.proposalReady, t.acsDecision)
	n.metrics.MergePlanUS = durationUS(t.acsDecision, t.planDone)
	n.metrics.ACSOutputDecodeUS = durationUS(t.acsDecision, t.acsOutputDecoded)
	n.metrics.AgreedSetUS = durationUS(t.acsOutputDecoded, t.agreedSetDone)
	n.metrics.MergeUS = durationUS(t.agreedSetDone, t.mergeDone)
	n.metrics.CiphertextDecodeUS = durationUS(t.mergeDone, t.ciphertextsDecoded)
	n.metrics.BatchPlanUS = durationUS(t.ciphertextsDecoded, t.planDone)
	n.metrics.ShareGenerationUS = durationUS(t.shareGenerationStart, t.sharesDone)
	n.metrics.ThresholdWaitUS = durationUS(t.planDone, t.threshold)
	n.metrics.CombineUS = durationUS(t.threshold, t.combineDone)
	n.metrics.MaterializationUS = durationUS(t.combineDone, t.materialized)
	n.metrics.CommitToPlaintextUS = durationUS(t.acsDecision, t.materialized)
	n.metrics.TotalSlotUS = durationUS(t.slotStart, t.materialized)
	n.metrics.MetricsFinalized = !t.materialized.IsZero() && !t.sharesDone.IsZero()

	n.metrics.ACSMS = n.metrics.ACSUS / 1000
	n.metrics.PlanMS = n.metrics.MergePlanUS / 1000
	n.metrics.ShareGenerationMS = n.metrics.ShareGenerationUS / 1000
	n.metrics.CommitToPlaintextMS = n.metrics.CommitToPlaintextUS / 1000
	n.metrics.TotalSlotMS = n.metrics.TotalSlotUS / 1000
}

func durationUS(start, end time.Time) int64 {
	if start.IsZero() || end.IsZero() || end.Before(start) {
		return 0
	}
	return end.Sub(start).Microseconds()
}

func (m Metrics) snapshot() Metrics {
	out := m
	out.OutboundMessages = cloneIntMap(m.OutboundMessages)
	out.InboundMessages = cloneIntMap(m.InboundMessages)
	out.OutboundBytes = cloneInt64Map(m.OutboundBytes)
	out.InboundBytes = cloneInt64Map(m.InboundBytes)
	return out
}

func cloneIntMap(in map[string]int) map[string]int {
	out := make(map[string]int, len(in))
	for k, v := range in {
		out[k] = v
	}
	return out
}

func cloneInt64Map(in map[string]int64) map[string]int64 {
	out := make(map[string]int64, len(in))
	for k, v := range in {
		out[k] = v
	}
	return out
}

func (n *Node) writeResultWhenReady(path string) {
	ticker := time.NewTicker(200 * time.Millisecond)
	defer ticker.Stop()
	for range ticker.C {
		n.lifecycleMu.RLock()
		n.mu.Lock()
		var payload any
		if n.failure != nil {
			failure := *n.failure
			payload = slotFailureResponse{Status: string(slotFailed), SlotFailure: failure}
		}
		n.mu.Unlock()
		if payload == nil {
			result, ok := n.publishableResultLocked()
			n.lifecycleMu.RUnlock()
			if !ok {
				continue
			}
			payload = result
		} else {
			n.lifecycleMu.RUnlock()
		}
		data, err := json.MarshalIndent(payload, "", "  ")
		if err != nil {
			log.Printf("marshal result: %v", err)
			return
		}
		if dir := filepath.Dir(path); dir != "." {
			if err := os.MkdirAll(dir, 0755); err != nil {
				log.Printf("create result dir: %v", err)
				return
			}
		}
		if err := os.WriteFile(path, append(data, '\n'), 0644); err != nil {
			log.Printf("write result: %v", err)
		}
		return
	}
}

func hasThresholdPerSubBatch(shares []be.DecryptionShare, plan be.BatchPlan, threshold int) bool {
	counts := make(map[int]map[int]bool)
	for _, d := range shares {
		if counts[d.SubBatchID] == nil {
			counts[d.SubBatchID] = make(map[int]bool)
		}
		counts[d.SubBatchID][d.OperatorID] = true
	}
	for i := range plan.SubBatches {
		if len(counts[i]) < threshold {
			return false
		}
	}
	return true
}

func matchingSharesForPlan(shares []be.DecryptionShare, plan be.BatchPlan) ([]be.DecryptionShare, int) {
	matching := make([]be.DecryptionShare, 0, len(shares))
	rejected := 0
	for _, d := range shares {
		if d.BatchID != plan.BatchID || d.SubBatchID < 0 || d.SubBatchID >= len(plan.SubBatches) {
			rejected++
			continue
		}
		matching = append(matching, d)
	}
	return matching, rejected
}
