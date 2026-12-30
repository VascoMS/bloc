package app

import (
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
)

func TestMaterializeCampaignConfigPreservesFrozenInputsAcrossTopologies(t *testing.T) {
	root := writeCampaignBundleFixture(t, 4, 3)
	manifest, err := buildCampaignBundleManifest(root, testCampaignSourceSHA, testCampaignBlocImage, testCampaignMempoolImage)
	if err != nil {
		t.Fatal(err)
	}
	if err := writeJSONFileAtomic(filepath.Join(root, campaignBundleManifestFile), manifest, 0644); err != nil {
		t.Fatal(err)
	}
	bundle, err := loadCampaignBundle(root)
	if err != nil {
		t.Fatal(err)
	}
	sameInventory := campaignTestInventory("same-az")
	threeInventory := campaignTestInventory("three-region")
	base := campaignMaterializeOptions{
		ClusterOut: "generated/cluster.json", CRSOut: "generated/cluster.crs",
		Topology: "T0-same-az", MempoolURL: "http://mempool-il:8080",
		HTTPPort: 8000, P2PPort: 9000, HTTPHostMode: "private-ip", P2PHostMode: "private-ip",
	}
	sameCluster, sameCRS, sameRemote, err := buildMaterializedCampaignConfigs(bundle, sameInventory, base)
	if err != nil {
		t.Fatalf("same-AZ materialization: %v", err)
	}
	base.Topology = "T2-three-region"
	threeCluster, threeCRS, threeRemote, err := buildMaterializedCampaignConfigs(bundle, threeInventory, base)
	if err != nil {
		t.Fatalf("three-region materialization: %v", err)
	}
	if sameCluster.PublicKeyHex != threeCluster.PublicKeyHex || sameCluster.CRSSHA256 != threeCluster.CRSSHA256 || !reflect.DeepEqual(sameCRS, threeCRS) {
		t.Fatal("materialization changed frozen BTE public inputs")
	}
	if !reflect.DeepEqual(sameCluster.Provider, threeCluster.Provider) || !reflect.DeepEqual(sameRemote.Corpus, threeRemote.Corpus) {
		t.Fatal("materialization changed frozen corpus inputs")
	}
	if !reflect.DeepEqual(sameCluster.Blockspace, threeCluster.Blockspace) || !reflect.DeepEqual(sameCluster.Limits, threeCluster.Limits) {
		t.Fatal("materialization changed frozen limits")
	}
	for i := range sameCluster.Nodes {
		if key := sameCluster.Nodes[i].BTEVerificationKeyHex; key == "" || key != bundle.VerificationKeysHex[i] || key != threeCluster.Nodes[i].BTEVerificationKeyHex {
			t.Fatalf("operator %d verification key = %q", i, key)
		}
		if sameCluster.Nodes[i].P2PPeerID != threeCluster.Nodes[i].P2PPeerID {
			t.Fatalf("operator %d peer identity changed", i)
		}
		if sameCluster.Nodes[i].HTTPAdvertiseURL == threeCluster.Nodes[i].HTTPAdvertiseURL {
			t.Fatalf("operator %d topology address did not change", i)
		}
	}
}

func TestCampaignMaterializeWorkersReachPublicAndRemoteConfigs(t *testing.T) {
	crsPath := filepath.Join(t.TempDir(), "cluster.crs")
	if err := os.WriteFile(crsPath, []byte("validated fixture CRS"), 0644); err != nil {
		t.Fatal(err)
	}
	limits := defaultResourceLimits()
	limits.MaxCombineWorkers = 2
	limits.MaxDecodeWorkers = 2
	bundle := campaignBundle{
		CRSPath: crsPath, VerificationKeysHex: []string{"key-0", "key-1", "key-2", "key-3"},
		Identity: campaignIdentity{
			ClusterID: "workers-n4", N: 4, Threshold: 3, BMax: 512, Limits: limits,
			Operators: []campaignOperatorIdentity{
				{ID: 0, P2PPeerID: "peer-0"}, {ID: 1, P2PPeerID: "peer-1"},
				{ID: 2, P2PPeerID: "peer-2"}, {ID: 3, P2PPeerID: "peer-3"},
			},
		},
		Manifest: campaignBundleManifest{MaxCombineWorkers: 2, MaxDecodeWorkers: 2},
		Corpus: corpusProvenance{
			PublicConfigID: "public", PlaintextMasterCorpusID: "plaintext",
			EncryptedCorpusID: "encrypted", EncryptedPrefixSetIDs: map[string]string{"512": "prefix"},
		},
	}
	options := campaignMaterializeOptions{
		ClusterOut: "cluster.json", CRSOut: "cluster.crs", Topology: "T2-three-region",
		MempoolURL: "http://mempool-il:8080", HTTPPort: 8000, P2PPort: 9000,
		HTTPHostMode: "private-ip", P2PHostMode: "private-ip", StreamMode: streamModePersistentLanes,
	}
	cluster, _, remote, err := buildMaterializedCampaignConfigs(bundle, campaignTestInventory("three-region"), options)
	if err != nil {
		t.Fatal(err)
	}
	if got := cluster.Limits.MaxCombineWorkers; got != 2 {
		t.Fatalf("public config max combine workers = %d, want 2", got)
	}
	if got := remote.MaxCombineWorkers; got != 2 {
		t.Fatalf("remote config max combine workers = %d, want 2", got)
	}
	if got := cluster.Limits.MaxDecodeWorkers; got != 2 {
		t.Fatalf("public config max decode workers = %d, want 2", got)
	}
	if got := remote.MaxDecodeWorkers; got != 2 {
		t.Fatalf("remote config max decode workers = %d, want 2", got)
	}
	c8iInventory := campaignTestInventory("three-region")
	for i := range c8iInventory.Nodes {
		c8iInventory.Nodes[i].InstanceType = "c8i.xlarge"
	}
	for _, workers := range []int{2, 4} {
		bundle.Identity.Limits.MaxCombineWorkers = workers
		bundle.Identity.Limits.MaxDecodeWorkers = workers
		bundle.Manifest.MaxCombineWorkers = workers
		bundle.Manifest.MaxDecodeWorkers = workers
		if _, _, _, err := buildMaterializedCampaignConfigs(bundle, c8iInventory, options); err != nil {
			t.Fatalf("worker %d C8i materialization: %v", workers, err)
		}
		n7Inventory := campaignTestInventory("three-region")
		for i := 0; i < 3; i++ {
			id := len(n7Inventory.Nodes)
			region := []string{"us-east-1", "eu-west-1", "eu-central-1"}[id%3]
			n7Inventory.Nodes = append(n7Inventory.Nodes, ec2InventoryHost{
				ID: id, Label: "operator", PrivateIP: fmt.Sprintf("10.0.0.%d", 20+id),
				Region: region, Zone: region + "a", InstanceType: "c8i.xlarge",
			})
			bundle.Identity.Operators = append(bundle.Identity.Operators, campaignOperatorIdentity{
				ID: uint64(id), P2PPeerID: fmt.Sprintf("peer-%d", id),
			})
		}
		for i := range n7Inventory.Nodes {
			n7Inventory.Nodes[i].InstanceType = "c8i.xlarge"
		}
		bundle.VerificationKeysHex = make([]string, 7)
		bundle.Identity.N = 7
		bundle.Identity.Threshold = 5
		if _, _, _, err := buildMaterializedCampaignConfigs(bundle, n7Inventory, options); err != nil {
			t.Fatalf("n7 worker %d C8i materialization: %v", workers, err)
		}
		bundle.VerificationKeysHex = make([]string, 4)
		bundle.Identity.N = 4
		bundle.Identity.Threshold = 3
		bundle.Identity.Operators = bundle.Identity.Operators[:4]
	}
	bundle.Identity.BMax = 128
	if _, _, _, err := buildMaterializedCampaignConfigs(bundle, c8iInventory, options); err != nil {
		t.Fatalf("C8i lower-batch materialization: %v", err)
	}
	bundle.Identity.BMax = 512
	n10Inventory := campaignTestInventory("three-region")
	for id := len(n10Inventory.Nodes); id < 10; id++ {
		region := []string{"us-east-1", "eu-west-1", "eu-central-1"}[id%3]
		n10Inventory.Nodes = append(n10Inventory.Nodes, ec2InventoryHost{
			ID: id, Label: "operator", PrivateIP: fmt.Sprintf("10.0.0.%d", 20+id),
			Region: region, Zone: region + "a", InstanceType: "c8i.2xlarge",
		})
		bundle.Identity.Operators = append(bundle.Identity.Operators, campaignOperatorIdentity{
			ID: uint64(id), P2PPeerID: fmt.Sprintf("peer-%d", id),
		})
	}
	for i := range n10Inventory.Nodes {
		n10Inventory.Nodes[i].InstanceType = "c8i.2xlarge"
	}
	bundle.VerificationKeysHex = make([]string, 10)
	bundle.Identity.N, bundle.Identity.Threshold = 10, 7
	for _, workers := range []int{4, 8} {
		bundle.Identity.Limits.MaxCombineWorkers = workers
		bundle.Identity.Limits.MaxDecodeWorkers = workers
		bundle.Manifest.MaxCombineWorkers = workers
		bundle.Manifest.MaxDecodeWorkers = workers
		if _, _, _, err := buildMaterializedCampaignConfigs(bundle, n10Inventory, options); err != nil {
			t.Fatalf("n10 C8i.2xlarge worker %d materialization: %v", workers, err)
		}
	}
	for i := range n10Inventory.Nodes {
		n10Inventory.Nodes[i].InstanceType = "c8i.xlarge"
	}
	bundle.Identity.Limits.MaxCombineWorkers, bundle.Identity.Limits.MaxDecodeWorkers = 4, 4
	bundle.Manifest.MaxCombineWorkers, bundle.Manifest.MaxDecodeWorkers = 4, 4
	if _, _, _, err := buildMaterializedCampaignConfigs(bundle, n10Inventory, options); err != nil {
		t.Fatalf("n10 C8i.xlarge worker 4 materialization: %v", err)
	}
}

func TestMaterializeCampaignConfigEnablesACSTraceOnlyWhenRequested(t *testing.T) {
	root := writeCampaignBundleFixture(t, 4, 3)
	manifest, err := buildCampaignBundleManifest(root, testCampaignSourceSHA, testCampaignBlocImage, testCampaignMempoolImage)
	if err != nil {
		t.Fatal(err)
	}
	if err := writeJSONFileAtomic(filepath.Join(root, campaignBundleManifestFile), manifest, 0644); err != nil {
		t.Fatal(err)
	}
	bundle, err := loadCampaignBundle(root)
	if err != nil {
		t.Fatal(err)
	}
	options := campaignMaterializeOptions{
		ClusterOut: "cluster.json", CRSOut: "cluster.crs", Topology: "T0-same-az",
		MempoolURL: "http://mempool-il:8080", HTTPPort: 8000, P2PPort: 9000,
		HTTPHostMode: "private-ip", P2PHostMode: "private-ip",
		StreamMode: streamModePersistentLanes,
	}
	legacy, _, legacyRemote, err := buildMaterializedCampaignConfigs(bundle, campaignTestInventory("same-az"), options)
	if err != nil {
		t.Fatal(err)
	}
	if legacy.Diagnostics.ACSTrace {
		t.Fatal("legacy campaign unexpectedly enabled ACS tracing")
	}
	if legacy.Network.StreamMode != streamModePersistentLanes || legacyRemote.StreamMode != streamModePersistentLanes {
		t.Fatalf("stream mode not retained: cluster=%q remote=%q", legacy.Network.StreamMode, legacyRemote.StreamMode)
	}
	options.ACSTrace = true
	diagnostic, _, _, err := buildMaterializedCampaignConfigs(bundle, campaignTestInventory("same-az"), options)
	if err != nil {
		t.Fatal(err)
	}
	if !diagnostic.Diagnostics.ACSTrace {
		t.Fatal("diagnostic campaign did not enable ACS tracing")
	}
}

func TestMaterializeCampaignConfigRejectsInvalidPlacement(t *testing.T) {
	root := writeCampaignBundleFixture(t, 4, 3)
	manifest, err := buildCampaignBundleManifest(root, testCampaignSourceSHA, testCampaignBlocImage, testCampaignMempoolImage)
	if err != nil {
		t.Fatal(err)
	}
	if err := writeJSONFileAtomic(filepath.Join(root, campaignBundleManifestFile), manifest, 0644); err != nil {
		t.Fatal(err)
	}
	bundle, err := loadCampaignBundle(root)
	if err != nil {
		t.Fatal(err)
	}
	base := campaignMaterializeOptions{
		ClusterOut: "cluster.json", CRSOut: "cluster.crs", Topology: "T0-same-az",
		MempoolURL: "http://mempool-il:8080", HTTPPort: 8000, P2PPort: 9000,
		HTTPHostMode: "private-ip", P2PHostMode: "private-ip",
	}
	for _, test := range []struct {
		name   string
		mutate func(*ec2Inventory)
		want   string
	}{
		{name: "duplicate id", mutate: func(value *ec2Inventory) { value.Nodes[1].ID = 0 }, want: "duplicate"},
		{name: "wrong count", mutate: func(value *ec2Inventory) { value.Nodes = value.Nodes[:3] }, want: "node count"},
		{name: "wrong instance", mutate: func(value *ec2Inventory) { value.Nodes[0].InstanceType = "t3.micro" }, want: "t3.small"},
		{name: "wrong same az", mutate: func(value *ec2Inventory) { value.Nodes[0].Zone = "us-east-1b" }, want: "us-east-1a"},
	} {
		t.Run(test.name, func(t *testing.T) {
			inventory := campaignTestInventory("same-az")
			test.mutate(&inventory)
			if _, _, _, err := buildMaterializedCampaignConfigs(bundle, inventory, base); err == nil || !strings.Contains(err.Error(), test.want) {
				t.Fatalf("placement error = %v, want %q", err, test.want)
			}
		})
	}
	base.Topology = "T2-three-region"
	wrongModulo := campaignTestInventory("three-region")
	wrongModulo.Nodes[1].Region = "eu-central-1"
	if _, _, _, err := buildMaterializedCampaignConfigs(bundle, wrongModulo, base); err == nil || !strings.Contains(err.Error(), "modulo-three") {
		t.Fatalf("modulo placement error = %v", err)
	}
}

func TestCampaignInventoryPlacementAcceptsThesisLayouts(t *testing.T) {
	bundle := campaignBundle{Manifest: campaignBundleManifest{MaxCombineWorkers: 8, MaxDecodeWorkers: 8}}
	bundle.Identity.BMax = 128
	bundle.Identity.Limits.MaxCombineWorkers, bundle.Identity.Limits.MaxDecodeWorkers = 8, 8
	place := func(topology, layout string, mutate func(*ec2Inventory)) error {
		inventory := campaignTestInventory(layout)
		for i := range inventory.Nodes {
			inventory.Nodes[i].InstanceType = "c8i.2xlarge"
		}
		if mutate != nil {
			mutate(&inventory)
		}
		return validateCampaignInventoryPlacement(topology, inventory.Controller, inventory.Nodes, bundle)
	}
	if err := place("T0-same-az", "same-az", nil); err != nil {
		t.Fatalf("one-region C8i placement: %v", err)
	}
	if err := place("T3-wide-region", "wide-region", nil); err != nil {
		t.Fatalf("wide-region placement: %v", err)
	}
	if err := place("T3-wide-region", "three-region", nil); err == nil || !strings.Contains(err.Error(), "modulo-three") {
		t.Fatalf("wide-region accepted European placement: %v", err)
	}
	if err := place("T3-wide-region", "wide-region", func(value *ec2Inventory) { value.Controller.Region = "eu-central-1" }); err == nil {
		t.Fatal("wide-region accepted a controller outside us-east-1")
	}
}

func TestCheckReceivedCount(t *testing.T) {
	for _, test := range []struct {
		received, batch, minimum int
		ok                       bool
	}{
		{128, 128, 0, true}, {127, 128, 0, false}, {-1, 128, 0, false},
		{96, 128, 86, true}, {86, 128, 86, true}, {85, 128, 86, false}, {129, 128, 86, false}, {-1, 128, 86, false},
	} {
		if err := checkReceivedCount(test.received, test.batch, test.minimum); (err == nil) != test.ok {
			t.Errorf("checkReceivedCount(%d, %d, %d) = %v, want ok=%t", test.received, test.batch, test.minimum, err, test.ok)
		}
	}
	if _, err := parseRemoteEvalOptions([]string{"--batch-size", "128", "--min-selected", "129"}); err == nil {
		t.Error("eval-remote accepted a minimum above the batch size")
	}
}

func campaignTestInventory(topology string) ec2Inventory {
	regions := []string{"us-east-1", "eu-west-1", "eu-central-1"}
	if topology == "wide-region" {
		regions = []string{"us-east-1", "eu-central-1", "ap-northeast-1"}
	}
	nodes := make([]ec2InventoryHost, 4)
	for i := range nodes {
		region, zone, octet := "us-east-1", "us-east-1a", 10+i
		if topology != "same-az" {
			region = regions[i%3]
			zone = region + "a"
			octet = 20 + i
		}
		nodes[i] = ec2InventoryHost{ID: i, Label: "operator", PrivateIP: fmt.Sprintf("10.0.0.%d", octet), Region: region, Zone: zone, InstanceType: "t3.small"}
	}
	return ec2Inventory{
		Deployment: map[string]string{"environment": "ec2"},
		Controller: &ec2InventoryHost{ID: -1, PrivateIP: "10.0.0.9", Region: "us-east-1", Zone: "us-east-1a", InstanceType: "t3.small"},
		Nodes:      nodes,
	}
}
