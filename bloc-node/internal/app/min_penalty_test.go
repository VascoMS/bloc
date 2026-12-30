package app

import (
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
)

// Configs written before the setting existed must give every operator the same
// minimum.
func TestMinimumPenaltyDefaultsWhenOmitted(t *testing.T) {
	var omitted ConfigFile
	normalizeConfig(&omitted)
	if got := omitted.Blockspace.MinPenaltyGwei; got != 1_000_000 {
		t.Fatalf("default minimum penalty = %d gwei, want 0.001 ETH", got)
	}
	configured := ConfigFile{Blockspace: BlockspaceConfig{MinPenaltyGwei: 5}}
	normalizeConfig(&configured)
	if got := configured.Blockspace.MinPenaltyGwei; got != 5 {
		t.Fatalf("configured minimum penalty = %d gwei, want 5", got)
	}
}

func TestGeneratedConfigsCarryTheMinimumPenalty(t *testing.T) {
	for _, test := range []struct {
		args []string
		want uint64
	}{{nil, 1_000_000}, {[]string{"--min-penalty-gwei", "0"}, 1_000_000}, {[]string{"--min-penalty-gwei", "2000000"}, 2_000_000}} {
		root := t.TempDir()
		config, identity := filepath.Join(root, "cluster.json"), filepath.Join(root, "id", "identity.json")
		if err := genConfig(append([]string{"--nodes", "4", "--bmax", "8", "--out", config}, test.args...)); err != nil {
			t.Fatal(err)
		}
		if err := genCampaignIdentity(append([]string{
			"--cluster-id", "penalty-n4", "--nodes", "4", "--threshold", "3", "--bmax", "8", "--identity-out", identity,
			"--crs-out", filepath.Join(root, "id", "cluster.crs"), "--secrets-dir", filepath.Join(root, "id", "secrets"),
		}, test.args...)); err != nil {
			t.Fatal(err)
		}
		for _, path := range []string{config, identity} {
			data, err := os.ReadFile(path)
			if err != nil {
				t.Fatal(err)
			}
			var document struct {
				Blockspace BlockspaceConfig `json:"blockspace"`
			}
			if err := json.Unmarshal(data, &document); err != nil {
				t.Fatal(err)
			}
			if got := document.Blockspace.MinPenaltyGwei; got != test.want {
				t.Fatalf("%s with %v has minimum penalty %d gwei, want %d", filepath.Base(path), test.args, got, test.want)
			}
		}
	}
}
