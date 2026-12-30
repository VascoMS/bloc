package app

import (
	"context"
	"encoding/csv"
	"encoding/json"
	"fmt"
	"io"
	"math/rand"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strconv"
	"sync"
	"time"

	"bloc-node/internal/app/ethdemo"
)

type persistentCluster struct {
	self          string
	root          string
	configPath    string
	nodes         int
	threshold     int
	basePort      int
	generation    int
	currentSlot   uint64
	cancel        context.CancelFunc
	processes     []*exec.Cmd
	logFiles      []*os.File
	client        *http.Client
	clientBackend *http.Transport
}

type persistentRunSpec struct {
	scenario         evalScenario
	phase            string
	iteration        int
	measurementBlock int
	blockIteration   int
}

type evalSubmission struct {
	nodeID  int
	request SubmitTxRequest
}

func runPersistentSuite(self, outDir string, options suiteOptions, scenarios []evalScenario, record func(EvalRun) error) ([]EvalRun, []clusterMeasurement, error) {
	configBase := options.ConfigBase
	if configBase == "" {
		var err error
		configBase, err = os.MkdirTemp("", "bloc-eval-suite-config-*")
		if err != nil {
			return nil, nil, err
		}
		defer os.RemoveAll(configBase)
	}
	groups := make(map[int][]evalScenario)
	var nodeCounts []int
	for _, scenario := range scenarios {
		if _, ok := groups[scenario.Nodes]; !ok {
			nodeCounts = append(nodeCounts, scenario.Nodes)
		}
		groups[scenario.Nodes] = append(groups[scenario.Nodes], scenario)
	}
	sort.Ints(nodeCounts)
	corpora := make(map[string][]evalSubmission, len(scenarios))
	for _, scenario := range scenarios {
		items, err := buildSubmissionCorpusForSource(scenario, options)
		if err != nil {
			return nil, nil, err
		}
		corpora[scenario.ID] = items
	}

	var allRuns []EvalRun
	var measurements []clusterMeasurement
	var nextSlot uint64 = 1
	actualOrder := 0
	for _, nodes := range nodeCounts {
		group := groups[nodes]
		specs := persistentSpecs(group, options, nodes)
		generation := 0
		consecutiveFailures := 0
		needsRecovery := false
		var cluster *persistentCluster

		startCluster := func(reason string) error {
			generation++
			started, measurement, err := startPersistentCluster(self, outDir, configBase, options, group[0], generation, nextSlot, reason)
			measurements = append(measurements, measurement)
			if err != nil {
				consecutiveFailures++
				return err
			}
			cluster = started
			return nil
		}

		for _, spec := range specs {
			for cluster == nil {
				reason := "initial"
				if needsRecovery {
					reason = "recovery"
				}
				if err := startCluster(reason); err != nil {
					if consecutiveFailures >= options.MaxRestarts {
						return allRuns, measurements, fmt.Errorf("persistent n%d cluster failed to start after %d attempts: %w", nodes, consecutiveFailures, err)
					}
					continue
				}
				if needsRecovery {
					recoveryOK := true
					for recoveryIndex, scenario := range group {
						actualOrder++
						runID := fmt.Sprintf("recovery-g%03d-%02d-%s", generation, recoveryIndex+1, scenario.ID)
						run, runErr := cluster.runSlot(outDir, runID, scenario, "recovery", recoveryIndex+1, actualOrder, nextSlot, corpora[scenario.ID], options)
						nextSlot++
						if runErr != nil {
							run.Error = runErr.Error()
							run.Success = false
						}
						run.ScheduleSeed = options.Seed
						run.PlannedScenarioRuns = options.Repetitions
						classifyRunOutcome(&run, runErr, options.Deadline)
						allRuns = append(allRuns, run)
						if err := record(run); err != nil {
							cluster.close()
							return allRuns, measurements, err
						}
						if !run.Success || !run.Consistent {
							recoveryOK = false
							break
						}
					}
					if !recoveryOK {
						cluster.close()
						cluster = nil
						consecutiveFailures++
						if consecutiveFailures >= options.MaxRestarts {
							return allRuns, measurements, fmt.Errorf("persistent n%d recovery failed after %d generations", nodes, consecutiveFailures)
						}
						continue
					}
					needsRecovery = false
					consecutiveFailures = 0
				}
			}

			actualOrder++
			runID := fmt.Sprintf("%s-r%03d-%s", spec.phase, spec.iteration, spec.scenario.ID)
			run, runErr := cluster.runSlot(outDir, runID, spec.scenario, spec.phase, spec.iteration, actualOrder, nextSlot, corpora[spec.scenario.ID], options)
			nextSlot++
			if runErr != nil {
				run.Error = runErr.Error()
				run.Success = false
			}
			run.MeasurementBlock = spec.measurementBlock
			run.BlockIteration = spec.blockIteration
			run.ScheduleSeed = options.Seed
			run.PlannedScenarioRuns = options.Repetitions
			classifyRunOutcome(&run, runErr, options.Deadline)
			allRuns = append(allRuns, run)
			if err := record(run); err != nil {
				cluster.close()
				return allRuns, measurements, err
			}
			fmt.Printf("%s iteration=%d scenario=%s slot=%d generation=%d success=%t critical_node=%d total_us=%d\n", spec.phase, spec.iteration, spec.scenario.ID, run.Slot, run.ClusterGeneration, run.Success, run.CriticalNodeID, criticalTotalUS(run))
			if shouldRecoverPersistentCluster(run, runErr) {
				cluster.close()
				cluster = nil
				needsRecovery = true
				consecutiveFailures++
				if consecutiveFailures >= options.MaxRestarts {
					return allRuns, measurements, fmt.Errorf("persistent n%d cluster failed in %d consecutive generations", nodes, consecutiveFailures)
				}
			} else {
				consecutiveFailures = 0
			}
		}
		if cluster != nil {
			cluster.close()
		}
	}
	return allRuns, measurements, nil
}

func persistentSpecs(group []evalScenario, options suiteOptions, nodes int) []persistentRunSpec {
	rng := rand.New(rand.NewSource(options.Seed + int64(nodes)*1_000_003))
	var specs []persistentRunSpec
	for iteration := 1; iteration <= options.Warmups; iteration++ {
		order := append([]evalScenario(nil), group...)
		rng.Shuffle(len(order), func(i, j int) { order[i], order[j] = order[j], order[i] })
		for _, scenario := range order {
			specs = append(specs, persistentRunSpec{
				scenario: scenario, phase: "warmup", iteration: iteration,
				blockIteration: iteration,
			})
		}
	}
	perBlock := options.Repetitions / options.RepetitionBlocks
	for block := 1; block <= options.RepetitionBlocks; block++ {
		for blockIteration := 1; blockIteration <= perBlock; blockIteration++ {
			iteration := (block-1)*perBlock + blockIteration
			order := append([]evalScenario(nil), group...)
			rng.Shuffle(len(order), func(i, j int) { order[i], order[j] = order[j], order[i] })
			for _, scenario := range order {
				specs = append(specs, persistentRunSpec{
					scenario: scenario, phase: "measured", iteration: iteration,
					measurementBlock: block, blockIteration: blockIteration,
				})
			}
		}
	}
	return specs
}

func buildSubmissionCorpus(scenario evalScenario, options suiteOptions) ([]evalSubmission, error) {
	items := make([]evalSubmission, scenario.BatchSize)
	for i := 0; i < scenario.BatchSize; i++ {
		nodeID := i % scenario.Nodes
		feeWei := strconv.FormatUint(options.FeeStart+uint64(i)*options.FeeStep, 10)
		rawTx, txSummary, err := ethdemo.Generate(i, options.TxSize, options.TxGas, feeWei, nodeID, uint64(i/scenario.Nodes))
		if err != nil {
			return nil, fmt.Errorf("generate ethereum tx %d for %s: %w", i, scenario.ID, err)
		}
		items[i] = evalSubmission{nodeID: nodeID, request: SubmitTxRequest{
			RawTx: "0x" + fmt.Sprintf("%x", rawTx), Gas: txSummary.Gas,
			EffectiveFeePerGasWei: txSummary.EffectiveFeePerGasWei,
		}}
	}
	return items, nil
}

func buildSubmissionCorpusForSource(scenario evalScenario, options suiteOptions) ([]evalSubmission, error) {
	switch options.TxSource {
	case "", "synthetic":
		return buildSubmissionCorpus(scenario, options)
	case "mock-placeholder", "mock-encrypted-corpus":
		return nil, nil
	default:
		return nil, fmt.Errorf("unsupported tx-source %q", options.TxSource)
	}
}

func startPersistentCluster(self, outDir, configBase string, options suiteOptions, scenario evalScenario, generation int, initialSlot uint64, reason string) (*persistentCluster, clusterMeasurement, error) {
	measurement := clusterMeasurement{Nodes: scenario.Nodes, Threshold: scenario.Threshold, Generation: generation, Reason: reason, StartedAt: time.Now().UTC()}
	clusterRoot := filepath.Join(outDir, "clusters", fmt.Sprintf("n%d", scenario.Nodes))
	configRoot := filepath.Join(configBase, fmt.Sprintf("n%d", scenario.Nodes))
	configPath := filepath.Join(configRoot, "cluster.json")
	if err := os.MkdirAll(clusterRoot, 0755); err != nil {
		measurement.Error = err.Error()
		return nil, measurement, err
	}
	if _, err := os.Stat(configPath); os.IsNotExist(err) {
		if options.TxSource == "mock-encrypted-corpus" {
			err = fmt.Errorf("immutable encrypted corpus run requires existing config %s", configPath)
			measurement.Error = err.Error()
			return nil, measurement, err
		}
		args := []string{"gen-config", "--nodes", strconv.Itoa(scenario.Nodes), "--threshold", strconv.Itoa(scenario.Threshold), "--bmax", strconv.Itoa(options.BMax), "--slot", strconv.FormatUint(initialSlot, 10), "--base-http-port", strconv.Itoa(options.BasePort + 1000), "--base-p2p-port", strconv.Itoa(options.BasePort + 2000), "--default-tx-gas", strconv.FormatUint(options.TxGas, 10), "--cluster-id", fmt.Sprintf("%s-n%d", options.ExperimentID, scenario.Nodes), "--stream-mode", options.StreamMode, "--max-combine-workers", strconv.Itoa(options.MaxCombineWorkers), "--max-decode-workers", strconv.Itoa(options.MaxDecodeWorkers), "--out", configPath}
		if options.ACSTrace {
			args = append(args, "--acs-trace")
		}
		if usesMempoolSource(options.TxSource) {
			args = append(args, "--provider", "mempool-http", "--mempool-url", options.MempoolURL)
		}
		if out, genErr := exec.Command(self, args...).CombinedOutput(); genErr != nil {
			err = fmt.Errorf("gen-config: %w: %s", genErr, string(out))
			measurement.Error = err.Error()
			return nil, measurement, err
		}
	} else if err != nil {
		measurement.Error = err.Error()
		return nil, measurement, err
	}
	if err := validatePersistentClusterConfig(configPath, options.StreamMode, options.MaxCombineWorkers, options.MaxDecodeWorkers); err != nil {
		measurement.Error = err.Error()
		return nil, measurement, err
	}
	if options.TxSource == "mock-encrypted-corpus" {
		if err := validatePersistentCorpusConfig(configPath, scenario, options.CorpusByNodes[scenario.Nodes]); err != nil {
			measurement.Error = err.Error()
			return nil, measurement, err
		}
	}

	ctx, cancel := context.WithCancel(context.Background())
	cluster := &persistentCluster{self: self, root: clusterRoot, configPath: configPath, nodes: scenario.Nodes, threshold: scenario.Threshold, basePort: options.BasePort, generation: generation, currentSlot: initialSlot, cancel: cancel}
	cluster.client, cluster.clientBackend = newEvalHTTPClient()
	generationDir := filepath.Join(clusterRoot, fmt.Sprintf("generation-%03d", generation))
	if err := os.MkdirAll(generationDir, 0755); err != nil {
		cancel()
		measurement.Error = err.Error()
		return nil, measurement, err
	}
	for id := 0; id < scenario.Nodes; id++ {
		logFile, err := os.Create(filepath.Join(generationDir, fmt.Sprintf("node-%d.log", id)))
		if err != nil {
			cluster.close()
			measurement.Error = err.Error()
			return nil, measurement, err
		}
		cluster.logFiles = append(cluster.logFiles, logFile)
		secretsPath := filepath.Join(configRoot, "secrets", fmt.Sprintf("operator-%d.json", id))
		cmd := exec.CommandContext(ctx, self, "run", "--config", configPath, "--secrets", secretsPath, "--id", strconv.Itoa(id), "--slot", strconv.FormatUint(initialSlot, 10))
		cmd.Stdout, cmd.Stderr = logFile, logFile
		if err := cmd.Start(); err != nil {
			cluster.close()
			measurement.Error = err.Error()
			return nil, measurement, err
		}
		cluster.processes = append(cluster.processes, cmd)
	}
	readinessTimeout := options.Timeout
	if readinessTimeout < 15*time.Second {
		readinessTimeout = 15 * time.Second
	}
	if err := waitForHTTP(cluster.client, scenario.Nodes, options.BasePort+1000, readinessTimeout); err != nil {
		cluster.close()
		measurement.Error = err.Error()
		measurement.StartupUS = time.Since(measurement.StartedAt).Microseconds()
		return nil, measurement, err
	}
	measurement.ReadyAt = time.Now().UTC()
	measurement.StartupUS = measurement.ReadyAt.Sub(measurement.StartedAt).Microseconds()
	measurement.Success = true
	return cluster, measurement, nil
}

func validateClusterConfigStreamMode(path, expected string) error {
	return validatePersistentClusterConfig(path, expected, 0, 0)
}

func validatePersistentClusterConfig(path, expectedStreamMode string, expectedCombineWorkers, expectedDecodeWorkers int) error {
	data, err := os.ReadFile(path)
	if err != nil {
		return fmt.Errorf("read cluster config stream mode: %w", err)
	}
	var config struct {
		Network NetworkConfig  `json:"network"`
		Limits  ResourceLimits `json:"limits"`
	}
	if err := json.Unmarshal(data, &config); err != nil {
		return fmt.Errorf("decode cluster config stream mode: %w", err)
	}
	normalizeNetworkConfig(&config.Network)
	if err := validateNetworkConfig(config.Network); err != nil {
		return err
	}
	if config.Network.StreamMode != expectedStreamMode {
		return fmt.Errorf("cluster config stream mode %q does not match evaluator stream mode %q", config.Network.StreamMode, expectedStreamMode)
	}
	if config.Limits.MaxCombineWorkers == 0 && !config.Limits.explicitZeroCombineWorkers {
		config.Limits.MaxCombineWorkers = defaultMaxCombineWorkers
	}
	if expectedCombineWorkers > 0 && config.Limits.MaxCombineWorkers != expectedCombineWorkers {
		return fmt.Errorf("cluster config combine workers %d does not match evaluator combine workers %d", config.Limits.MaxCombineWorkers, expectedCombineWorkers)
	}
	if config.Limits.MaxDecodeWorkers == 0 && !config.Limits.explicitZeroDecodeWorkers {
		config.Limits.MaxDecodeWorkers = defaultMaxDecodeWorkers
	}
	if expectedDecodeWorkers > 0 && config.Limits.MaxDecodeWorkers != expectedDecodeWorkers {
		return fmt.Errorf("cluster config decode workers %d does not match evaluator decode workers %d", config.Limits.MaxDecodeWorkers, expectedDecodeWorkers)
	}
	return nil
}

func validatePersistentCorpusConfig(path string, scenario evalScenario, provenance corpusProvenance) error {
	cfg, err := readConfig(path)
	if err != nil {
		return fmt.Errorf("read immutable corpus cluster config: %w", err)
	}
	if cfg.N != scenario.Nodes || cfg.Threshold != scenario.Threshold || cfg.BMax != provenance.BMax {
		return fmt.Errorf("cluster config n/t/BMax %d/%d/%d does not match scenario and corpus %d/%d/%d", cfg.N, cfg.Threshold, cfg.BMax, scenario.Nodes, scenario.Threshold, provenance.BMax)
	}
	provider := cfg.Provider
	if !provider.RequireExactCount ||
		provider.ExpectedPublicConfigID != provenance.PublicConfigID ||
		provider.ExpectedPlaintextMasterID != provenance.PlaintextMasterCorpusID ||
		provider.ExpectedEncryptedCorpusID != provenance.EncryptedCorpusID {
		return fmt.Errorf("cluster config provider does not match immutable corpus identities")
	}
	for size, want := range provenance.EncryptedPrefixSetIDs {
		if provider.ExpectedEncryptedPrefixSetIDs[size] != want {
			return fmt.Errorf("cluster config encrypted prefix %s does not match immutable corpus", size)
		}
	}
	return nil
}

func (c *persistentCluster) runSlot(outDir, runID string, scenario evalScenario, phase string, iteration, orderIndex int, slotID uint64, corpus []evalSubmission, options suiteOptions) (EvalRun, error) {
	run := EvalRun{RunID: runID, ScenarioID: scenario.ID, Phase: phase, Iteration: iteration, OrderIndex: orderIndex, Slot: slotID, ClusterGeneration: c.generation, Nodes: scenario.Nodes, Threshold: scenario.Threshold, BMax: options.BMax, BatchSize: scenario.BatchSize, TxSize: options.TxSize, TxGas: options.TxGas, TxSource: options.TxSource, MaxCombineWorkers: options.MaxCombineWorkers, MaxDecodeWorkers: options.MaxDecodeWorkers, Network: scenario.Network, StreamMode: options.StreamMode, StartedAt: time.Now(), Results: []Result{}}
	if options.TxSource == "mock-encrypted-corpus" {
		identity := corpusIdentityForCount(options.CorpusByNodes[scenario.Nodes], scenario.BatchSize)
		run.Corpus = &identity
	}
	prepareStarted := time.Now()
	if err := parallelNodes(c.nodes, func(id int) error {
		return postJSON(c.client, fmt.Sprintf("http://127.0.0.1:%d/slot/prepare", c.basePort+1000+id), prepareRequestForScenario(slotID, scenario))
	}); err != nil {
		run.PrepareUS = time.Since(prepareStarted).Microseconds()
		run.FinishedAt = time.Now()
		return run, fmt.Errorf("prepare slot %d: %w", slotID, err)
	}
	c.currentSlot = slotID
	run.PrepareUS = time.Since(prepareStarted).Microseconds()

	submitStarted := time.Now()
	byNode := make([][]SubmitTxRequest, c.nodes)
	for _, item := range corpus {
		byNode[item.nodeID] = append(byNode[item.nodeID], item.request)
	}
	if err := parallelNodes(c.nodes, func(id int) error {
		for _, request := range byNode[id] {
			url := fmt.Sprintf("http://127.0.0.1:%d/tx?slot=%d", c.basePort+1000+id, slotID)
			if err := postJSON(c.client, url, request); err != nil {
				return err
			}
		}
		return nil
	}); err != nil {
		run.SubmissionUS = time.Since(submitStarted).Microseconds()
		run.FinishedAt = time.Now()
		return run, fmt.Errorf("submit transactions: %w", err)
	}
	run.SubmissionUS = time.Since(submitStarted).Microseconds()

	harnessStarted := time.Now()
	if err := startNodesForSlot(c.client, c.nodes, c.basePort+1000, slotID); err != nil {
		run.HarnessWallUS = time.Since(harnessStarted).Microseconds()
		run.FinishedAt = time.Now()
		return run, err
	}
	results, err := pollResultsForSlot(c.client, c.nodes, c.basePort+1000, slotID, options.Timeout)
	run.FinishedAt = time.Now()
	run.HarnessWallUS = time.Since(harnessStarted).Microseconds()
	run.Results = results
	run.ReceivedTxCount = receivedTxCount(results)
	run.StartSkewUS = resultStartSkewUS(results)
	run.CriticalNodeID = criticalNodeID(results)
	run.Consistent = resultsConsistent(results)
	run.Success = err == nil && run.Consistent
	if err == nil && options.TxSource == "mock-encrypted-corpus" && run.ReceivedTxCount != scenario.BatchSize {
		err = fmt.Errorf("received %d selected ciphertexts, expected exact corpus prefix %d", run.ReceivedTxCount, scenario.BatchSize)
		run.Success = false
	}
	c.writeRunArtifacts(outDir, run)
	if err != nil {
		c.captureStatuses(outDir, runID, slotID)
		return run, err
	}
	return run, nil
}

func prepareRequestForScenario(slotID uint64, scenario evalScenario) prepareSlotRequest {
	return prepareSlotRequest{Slot: slotID, ProposalLimit: scenario.BatchSize}
}

func parallelNodes(nodes int, fn func(int) error) error {
	var wg sync.WaitGroup
	errs := make(chan error, nodes)
	for id := 0; id < nodes; id++ {
		wg.Add(1)
		go func(id int) {
			defer wg.Done()
			if err := fn(id); err != nil {
				errs <- fmt.Errorf("node %d: %w", id, err)
			}
		}(id)
	}
	wg.Wait()
	close(errs)
	var first error
	for err := range errs {
		if first == nil {
			first = err
		}
	}
	return first
}

func startNodesForSlot(client *http.Client, nodes, baseHTTP int, slotID uint64) error {
	return parallelNodes(nodes, func(id int) error {
		return postBytes(client, fmt.Sprintf("http://127.0.0.1:%d/start?slot=%d", baseHTTP+id, slotID), nil)
	})
}

func pollResultsForSlot(client *http.Client, nodes, baseHTTP int, slotID uint64, timeout time.Duration) ([]Result, error) {
	return pollResultsForSlotWithURL(client, nodes, slotID, timeout, func(id int) string {
		return fmt.Sprintf("http://127.0.0.1:%d/result?slot=%d", baseHTTP+id, slotID)
	})
}

// pollResultsForSlotWithURL collects one finalized result per node. Nodes are
// polled concurrently, and a node whose result has arrived is not asked again,
// so collection costs one wide-area transfer rather than one per node.
func pollResultsForSlotWithURL(client *http.Client, nodes int, slotID uint64, timeout time.Duration, urlFor func(int) string) ([]Result, error) {
	deadline := time.Now().Add(timeout)
	completed := make([]*Result, nodes)
	for {
		err := pollPendingResults(client, completed, slotID, urlFor)
		results := make([]Result, 0, nodes)
		missing := make([]int, 0, nodes)
		for id, result := range completed {
			if result == nil {
				missing = append(missing, id)
				continue
			}
			results = append(results, *result)
		}
		sort.Slice(results, func(i, j int) bool { return results[i].NodeID < results[j].NodeID })
		if err != nil {
			return results, err
		}
		if len(missing) == 0 {
			return results, nil
		}
		if time.Now().After(deadline) {
			return results, fmt.Errorf("timed out waiting for %d node results for slot %d; got %d; missing nodes: %v", nodes, slotID, len(results), missing)
		}
		time.Sleep(100 * time.Millisecond)
	}
}

// pollPendingResults asks every node without a completed result once and
// returns the error of the lowest-numbered node that failed terminally.
func pollPendingResults(client *http.Client, completed []*Result, slotID uint64, urlFor func(int) string) error {
	errs := make([]error, len(completed))
	var wg sync.WaitGroup
	for id := range completed {
		if completed[id] != nil {
			continue
		}
		wg.Add(1)
		go func(id int) {
			defer wg.Done()
			completed[id], errs[id] = fetchSlotResult(client, id, slotID, urlFor(id))
		}(id)
	}
	wg.Wait()
	for _, err := range errs {
		if err != nil {
			return err
		}
	}
	return nil
}

// fetchSlotResult returns nil without an error while the node is unreachable or
// has not finalized the slot.
func fetchSlotResult(client *http.Client, id int, slotID uint64, url string) (*Result, error) {
	resp, err := client.Get(url)
	if err != nil {
		return nil, nil
	}
	body, readErr := io.ReadAll(resp.Body)
	_ = resp.Body.Close()
	if readErr != nil {
		return nil, nil
	}
	if resp.StatusCode == http.StatusUnprocessableEntity {
		var failure slotFailureResponse
		if err := json.Unmarshal(body, &failure); err != nil {
			return nil, fmt.Errorf("decode terminal failure from node %d: %w", id, err)
		}
		if failure.Status != string(slotFailed) || failure.Slot != slotID {
			return nil, fmt.Errorf("node %d returned invalid terminal failure for slot %d", id, slotID)
		}
		return nil, fmt.Errorf("node %d reported terminal failure for slot %d: %s", id, failure.Slot, failure.Reason)
	}
	if resp.StatusCode != http.StatusOK {
		return nil, nil
	}
	var result Result
	if err := json.Unmarshal(body, &result); err != nil {
		return nil, err
	}
	if result.Slot != slotID || !result.Metrics.MetricsFinalized {
		return nil, nil
	}
	return &result, nil
}

func (c *persistentCluster) writeRunArtifacts(outDir string, run EvalRun) {
	runDir := filepath.Join(outDir, "runs", run.RunID)
	_ = os.MkdirAll(runDir, 0755)
	for _, result := range run.Results {
		_ = writeJSONFile(filepath.Join(runDir, fmt.Sprintf("node-%d-result.json", result.NodeID)), result)
	}
}

func (c *persistentCluster) captureStatuses(outDir, runID string, slotID uint64) {
	statuses := make(map[string]json.RawMessage)
	for id := 0; id < c.nodes; id++ {
		resp, err := c.client.Get(fmt.Sprintf("http://127.0.0.1:%d/slot/status?slot=%d", c.basePort+1000+id, slotID))
		if err != nil {
			statuses[strconv.Itoa(id)] = json.RawMessage(fmt.Sprintf("%q", err.Error()))
			continue
		}
		body, _ := io.ReadAll(resp.Body)
		_ = resp.Body.Close()
		statuses[strconv.Itoa(id)] = append(json.RawMessage(nil), body...)
	}
	_ = writeJSONFile(filepath.Join(outDir, "runs", runID, "slot-status.json"), statuses)
}

func (c *persistentCluster) close() {
	if c == nil {
		return
	}
	if c.cancel != nil {
		c.cancel()
		c.cancel = nil
	}
	for _, cmd := range c.processes {
		_ = cmd.Wait()
	}
	c.processes = nil
	if c.clientBackend != nil {
		c.clientBackend.CloseIdleConnections()
	}
	for _, file := range c.logFiles {
		_ = file.Close()
	}
	c.logFiles = nil
}

func writeClusterMeasurements(path string, measurements []clusterMeasurement) error {
	header := []string{"nodes", "threshold", "generation", "reason", "started_at", "ready_at", "startup_us", "success", "error"}
	return writeCSV(path, header, func(w *csv.Writer) error {
		for _, m := range measurements {
			record := []string{strconv.Itoa(m.Nodes), strconv.Itoa(m.Threshold), strconv.Itoa(m.Generation), m.Reason, m.StartedAt.Format(time.RFC3339Nano), m.ReadyAt.Format(time.RFC3339Nano), strconv.FormatInt(m.StartupUS, 10), strconv.FormatBool(m.Success), m.Error}
			if err := w.Write(record); err != nil {
				return err
			}
		}
		return nil
	})
}
