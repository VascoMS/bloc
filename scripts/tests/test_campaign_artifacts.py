import csv
import importlib.util
import json
import math
import re
import shutil
import tempfile
import unittest
from pathlib import Path


ROOT = Path(__file__).resolve().parents[2]
SPEC = importlib.util.spec_from_file_location("campaign_artifacts", ROOT / "scripts/lib/campaign_artifacts.py")
artifacts = importlib.util.module_from_spec(SPEC)
assert SPEC.loader
SPEC.loader.exec_module(artifacts)


class CampaignArtifactsTest(unittest.TestCase):
    def setUp(self):
        self.temp = tempfile.TemporaryDirectory(prefix="bloc runner space ")
        self.root = Path(self.temp.name)

    def tearDown(self):
        self.temp.cleanup()

    def write_csv(self, path, rows):
        path.parent.mkdir(parents=True, exist_ok=True)
        with path.open("w", encoding="utf-8", newline="") as handle:
            writer = csv.DictWriter(handle, fieldnames=list(rows[0]), lineterminator="\n")
            writer.writeheader(); writer.writerows(rows)

    def measured(self, nodes="4", batch="8", run="r1"):
        return {"phase": "measured", "success": "true", "consistent": "true", "nodes": nodes,
                "batch_size": batch, "run_id": run, "merge_plan_us": "10", "acs_output_decode_us": "1",
                "agreed_set_us": "2", "merge_us": "3", "ciphertext_decode_us": "2", "batch_plan_us": "2"}

    def test_evaluator_acceptance_and_rejection(self):
        path = self.root / "measurements.csv"
        self.write_csv(path, [self.measured()])
        artifacts.evaluator_assert(path, ["4/8=1"], require_success=True)
        rows = artifacts.read_csv(path); rows[0]["consistent"] = "false"; self.write_csv(path, rows)
        artifacts.evaluator_assert(path, ["4/8=1"], require_success=False)
        with self.assertRaises(ValueError):
            artifacts.evaluator_assert(path, ["4/8=1"], require_success=True)

    def test_scenario_merge_prefixes_block_run_ids(self):
        specs = []
        for block in (1, 2):
            path = self.root / f"block {block}"
            for name in ("run_measurements.csv", "node_measurements.csv", "scenario_summary.csv"):
                self.write_csv(path / name, [self.measured(run="same")])
            artifacts.write_json(path / "scenario_summary.json", {"block": block})
            specs.append(f"{block}:{path}")
        artifacts.merge_scenarios(self.root / "merged", specs, True)
        rows = artifacts.read_csv(self.root / "merged/run_measurements.csv")
        self.assertEqual([r["run_id"] for r in rows], ["block-1-same", "block-2-same"])
        self.assertEqual([r["measurement_block"] for r in rows], ["1", "2"])
        self.assertEqual([r["campaign_order_index"] for r in rows], ["1", "2"])
        node_rows = artifacts.read_csv(self.root / "merged/node_measurements.csv")
        self.assertEqual([r["campaign_order_index"] for r in node_rows], ["1", "2"])

    def test_placement_annotation_does_not_invent_failed_run_critical_node(self):
        phase = self.root / "phase"
        inventory = self.root / "inventory.json"
        artifacts.write_json(inventory, {
            "nodes": [{"id": 0, "region": "us-east-1", "zone": "us-east-1a", "instance_type": "t3.small"}]
        })
        self.write_csv(phase / "node_measurements.csv", [{
            "run_id": "failed", "node_id": "0",
        }])
        self.write_csv(phase / "run_measurements.csv", [{
            "run_id": "failed", "success": "false", "consistent": "false", "critical_node_id": "0",
        }])

        artifacts.annotate_placement(phase, inventory)

        row = artifacts.read_csv(phase / "run_measurements.csv")[0]
        self.assertEqual(row["critical_node_region"], "")
        self.assertEqual(row["critical_node_availability_zone"], "")

    def test_json_is_utf8_without_bom(self):
        path = self.root / "artifact.json"
        artifacts.write_json(path, {"label": "BLOC–portable"})
        data = path.read_bytes()
        self.assertFalse(data.startswith(b"\xef\xbb\xbf"))
        self.assertEqual(json.loads(data), {"label": "BLOC–portable"})

    def test_benchmark_and_evaluator_summaries(self):
        bench = self.root / "bench.txt"
        bench.write_text("BenchmarkThing/pipeline-8  1  10 ns/op  20 B/op  3 allocs/op\n", encoding="utf-8")
        self.assertEqual(artifacts.benchmark_summary([bench])[0]["median_ns_per_op"], 10)
        data = self.root / "eval.csv"; self.write_csv(data, [self.measured()])
        self.assertEqual(artifacts.evaluator_summary(data)[0]["median_merge_plan_us"], 10)

    def test_csv_and_json_merges_preserve_schema_and_utf8(self):
        first, second = self.root / "first.csv", self.root / "second.csv"
        self.write_csv(first, [{"name": "baseline", "value": "1"}])
        self.write_csv(second, [{"name": "optimized–phase", "value": "2"}])
        output = self.root / "merged.csv"
        artifacts.merge_csv(output, [first, second])
        self.assertEqual([row["value"] for row in artifacts.read_csv(output)], ["1", "2"])
        self.assertFalse(output.read_bytes().startswith(b"\xef\xbb\xbf"))
        incompatible = self.root / "incompatible.csv"
        self.write_csv(incompatible, [{"different": "column"}])
        with self.assertRaises(ValueError):
            artifacts.merge_csv(output, [first, incompatible])

        one, two = self.root / "one.json", self.root / "two.json"
        artifacts.write_json(one, {"phase": 1}); artifacts.write_json(two, [{"phase": 2}])
        merged_json = self.root / "merged.json"
        artifacts.merge_json(merged_json, [one, two])
        self.assertEqual(json.loads(merged_json.read_text()), [{"phase": 1}, {"phase": 2}])

    def test_command_records_reject_malformed_metadata(self):
        records = self.root / "commands.tsv"
        records.write_text("stage\t/work space\tbash test.sh\tstart\tfinish\t0\tlog.txt\n", encoding="utf-8")
        self.assertEqual(artifacts.commands_json(records)[0]["exit_code"], 0)
        records.write_text("missing\tfields\n", encoding="utf-8")
        with self.assertRaises(ValueError):
            artifacts.commands_json(records)

    def test_comparison_outputs_and_markdown_report(self):
        campaign = self.root / "campaign with space"
        for phase, ns, merge_us in (("baseline", "100", "20"), ("optimized", "80", "15")):
            phase_root = campaign / phase
            self.write_csv(phase_root / "benchmark-summary.csv", [{
                "benchmark": "BenchmarkThing/n4-b32/pipeline", "samples": "3",
                "median_ns_per_op": ns, "median_bytes_per_op": "40", "median_allocs_per_op": "5",
            }])
            self.write_csv(phase_root / "evaluator-summary.csv", [{
                "nodes": "4", "batch_size": "32", "samples": "3", "median_merge_plan_us": merge_us,
            }])
        artifacts.compare_merge_plan(campaign)
        self.assertEqual(artifacts.read_csv(campaign / "comparison.csv")[0]["latency_delta_percent"], "-20.0")
        self.assertIn("Merge/Plan Optimization Report", (campaign / "REPORT.md").read_text(encoding="utf-8"))

    def make_three_region_phase(self):
        phase = self.root / "n4"
        regions = ["us-east-1", "eu-west-1", "eu-central-1"]
        placement = [
            {"id": node, "region": regions[node % 3], "zone": f"{regions[node % 3]}a", "instance_type": "t3.small"}
            for node in range(4)
        ]
        artifacts.write_json(phase / "manifest.json", {
            "schema_version": "bloc-ec2-three-region-phase/v1", "status": "complete",
            "topology": "T2-three-region", "node_count": 4, "repetitions": 1,
            "batch_sizes": [8], "primary_region": regions[0], "secondary_region": regions[1],
            "tertiary_region": regions[2], "operator_instance_type": "t3.small",
            "controller_instance_type": "t3.small", "docker_image_digest": "sha256:" + "a" * 64,
            "placement": placement, "peering_connection_ids": {
                "primary_secondary": "pcx-1", "primary_tertiary": "pcx-2", "secondary_tertiary": "pcx-3",
            },
        })
        run = {
            "run_id": "run-1", "phase": "measured", "success": "true", "consistent": "true",
            "batch_size": "8", "selected_ciphertexts": "8", "critical_node_id": "2",
            "critical_node_region": regions[2], "critical_node_availability_zone": f"{regions[2]}a",
            "total_slot_us": "100", "proposal_preparation_us": "10", "acs_us": "20",
            "merge_plan_us": "50", "threshold_wait_us": "5", "combine_us": "5", "materialization_us": "10",
        }
        self.write_csv(phase / "run_measurements.csv", [run])
        nodes = []
        for node in range(4):
            nodes.append({
                "run_id": "run-1", "phase": "measured", "success": "true", "consistent": "true",
                "node_id": str(node), "critical_node": str(node == 2).lower(), "metrics_finalized": "true",
                "selected_ciphertexts": "8", "merge_plan_us": "50", "acs_output_decode_us": "10",
                "agreed_set_us": "10", "merge_us": "10", "ciphertext_decode_us": "10", "batch_plan_us": "10",
                "region": regions[node % 3], "availability_zone": f"{regions[node % 3]}a", "instance_type": "t3.small",
            })
        self.write_csv(phase / "node_measurements.csv", nodes)
        targets = {"data": {"activeTargets": [{"health": "up"} for _ in range(4)]}}
        artifacts.write_json(phase / "prometheus-targets-before.json", targets)
        artifacts.write_json(phase / "prometheus-targets.json", targets)
        network = []
        for source in range(4):
            for target in range(4):
                network.append({
                    "source_node_id": str(source), "source_region": regions[source % 3],
                    "target_node_id": str(target), "target_region": regions[target % 3],
                    "attempts": "5", "successes": "5",
                })
        self.write_csv(phase / "network-pre.csv", network)
        self.write_csv(phase / "network-post.csv", network)
        resource_rows = []
        for node in range(4):
            for index in range(4):
                resource_rows.append({
                    "timestamp": f"2026-07-24T00:00:00.{index * 250:03d}Z", "sample_index": str(index), "node": str(node),
                    "region": regions[node % 3], "scenario": "n4-b8", "phase": "resource-measured",
                    "cpu_usage_us": str(100 + index), "memory_current_bytes": "10", "memory_peak_bytes": "12",
                    "network_receive_bytes": str(1000 + index), "network_transmit_bytes": str(2000 + index),
                    "restart_count": "0", "oom_killed": "false",
                })
        self.write_csv(phase / "resource_timeseries.csv", resource_rows)
        return phase

    def test_three_region_phase_contract_accepts_complete_evidence(self):
        phase = self.make_three_region_phase()
        artifacts.assert_three_region_phase(phase)

    def test_three_region_phase_contract_retains_timed_out_attempt(self):
        phase = self.make_three_region_phase()
        runs = artifacts.read_csv(phase / "run_measurements.csv")
        runs[0].update({
            "success": "false",
            "consistent": "false",
            "outcome": "timed_out",
            "timed_out": "true",
            "deadline_met": "false",
            "error": "timed out waiting for results",
        })
        self.write_csv(phase / "run_measurements.csv", runs)

        artifacts.assert_three_region_phase(phase)

    def test_three_region_phase_contract_rejects_unclassified_new_failure(self):
        phase = self.make_three_region_phase()
        runs = artifacts.read_csv(phase / "run_measurements.csv")
        runs[0].update({
            "success": "false",
            "consistent": "false",
            "outcome": "",
            "timed_out": "false",
        })
        self.write_csv(phase / "run_measurements.csv", runs)

        with self.assertRaisesRegex(ValueError, "failure outcome"):
            artifacts.assert_three_region_phase(phase)

    def test_three_region_phase_contract_rejects_incomplete_pairwise_health(self):
        phase = self.make_three_region_phase()
        rows = artifacts.read_csv(phase / "network-post.csv")
        rows[0]["successes"] = "4"
        self.write_csv(phase / "network-post.csv", rows)
        with self.assertRaisesRegex(ValueError, "five health attempts"):
            artifacts.assert_three_region_phase(phase)

    def resource_rows(self):
        fields = (
            "timestamp", "sample_index", "node", "region", "scenario", "phase", "cpu_usage_us",
            "memory_current_bytes", "memory_peak_bytes", "network_receive_bytes", "network_transmit_bytes",
            "restart_count", "oom_killed",
        )
        rows = []
        for node, region in (("0", "us-east-1"), ("1", "eu-west-1")):
            for index, cpu, current, peak, receive, transmit in (
                (0, 100, 10, 12, 1000, 2000), (1, 160, 20, 25, 1300, 2600),
                (2, 220, 15, 25, 1600, 3200), (3, 280, 12, 25, 1900, 3800),
                (4, 340, 11, 25, 2200, 4400),
            ):
                rows.append(dict(zip(fields, (
                    f"2026-07-24T00:00:{index // 4:02d}.{(index % 4) * 250:03d}Z", str(index), node, region, "n2-b8", "resource-measured",
                    str(cpu + int(node) * 10), str(current), str(peak), str(receive + int(node) * 100),
                    str(transmit + int(node) * 100), "0", "false",
                ))))
        return rows

    def test_resource_evidence_summarizes_node_and_cluster_counter_deltas(self):
        path = self.root / "resource_timeseries.csv"
        self.write_csv(path, self.resource_rows())
        summary = artifacts.resource_evidence_summary(path, expected_nodes={"0", "1"}, expected_configurations={("n2-b8", "resource-measured")})
        self.assertEqual(len(summary), 3)
        node_zero = next(row for row in summary if row["scope"] == "node" and row["node"] == "0")
        self.assertEqual(node_zero["cpu_usage_delta_us"], 240)
        self.assertEqual(node_zero["memory_peak_bytes"], 25)
        self.assertEqual(node_zero["network_receive_delta_bytes"], 1200)
        cluster = next(row for row in summary if row["scope"] == "cluster")
        self.assertEqual(cluster["cpu_usage_delta_us"], 480)
        self.assertEqual(cluster["memory_current_max_bytes"], 40)
        self.assertEqual(cluster["memory_peak_bytes"], 50)
        self.assertEqual(cluster["network_transmit_delta_bytes"], 4800)

    def test_resource_evidence_rejects_missing_sample_indexes(self):
        path = self.root / "resource_timeseries.csv"
        rows = self.resource_rows(); rows = [row for row in rows if not (row["node"] == "0" and row["sample_index"] == "1")]
        self.write_csv(path, rows)
        with self.assertRaisesRegex(ValueError, "missing samples"):
            artifacts.resource_evidence_summary(path, expected_nodes={"0", "1"}, expected_configurations={("n2-b8", "resource-measured")})

    def test_resource_evidence_rejects_incomplete_node_configuration_coverage(self):
        path = self.root / "resource_timeseries.csv"
        rows = [row for row in self.resource_rows() if row["node"] == "0"]
        self.write_csv(path, rows)
        with self.assertRaisesRegex(ValueError, "incomplete node/configuration coverage"):
            artifacts.resource_evidence_summary(path, expected_nodes={"0", "1"}, expected_configurations={("n2-b8", "resource-measured")})

    def test_resource_evidence_rejects_counter_resets(self):
        path = self.root / "resource_timeseries.csv"
        rows = self.resource_rows(); rows[1]["network_receive_bytes"] = "900"
        self.write_csv(path, rows)
        with self.assertRaisesRegex(ValueError, "counter reset"):
            artifacts.resource_evidence_summary(path, expected_nodes={"0", "1"}, expected_configurations={("n2-b8", "resource-measured")})

    def test_resource_evidence_rejects_restart_or_oom(self):
        path = self.root / "resource_timeseries.csv"
        rows = self.resource_rows(); rows[0]["restart_count"] = "1"; rows[1]["oom_killed"] = "true"
        self.write_csv(path, rows)
        with self.assertRaisesRegex(ValueError, "restart or OOM"):
            artifacts.resource_evidence_summary(path, expected_nodes={"0", "1"}, expected_configurations={("n2-b8", "resource-measured")})

    def test_resource_evidence_rejects_invalid_phase(self):
        path = self.root / "resource_timeseries.csv"
        rows = self.resource_rows(); rows[0]["phase"] = "measured"
        self.write_csv(path, rows)
        with self.assertRaisesRegex(ValueError, "invalid resource phase"):
            artifacts.resource_evidence_summary(path, expected_nodes={"0", "1"}, expected_configurations={("n2-b8", "resource-measured")})

    def test_resource_evidence_rejects_memory_peak_below_current_or_decreasing(self):
        path = self.root / "resource_timeseries.csv"
        rows = self.resource_rows(); rows[1]["memory_peak_bytes"] = "19"
        self.write_csv(path, rows)
        with self.assertRaisesRegex(ValueError, "memory peak"):
            artifacts.resource_evidence_summary(path, expected_nodes={"0", "1"}, expected_configurations={("n2-b8", "resource-measured")})

    def test_resource_evidence_rejects_truncated_or_off_cadence_samples(self):
        path = self.root / "resource_timeseries.csv"
        rows = self.resource_rows()[:3]
        self.write_csv(path, rows)
        with self.assertRaisesRegex(ValueError, "insufficient resource samples"):
            artifacts.resource_evidence_summary(path, expected_nodes={"0"}, expected_configurations={("n2-b8", "resource-measured")})
        rows = self.resource_rows(); rows[2]["timestamp"] = "2026-07-24T00:00:03.000Z"
        self.write_csv(path, rows)
        with self.assertRaisesRegex(ValueError, "off-cadence"):
            artifacts.resource_evidence_summary(path, expected_nodes={"0", "1"}, expected_configurations={("n2-b8", "resource-measured")})

    def test_host_resource_sampler_declares_250ms_cgroup_and_docker_fallback_contract(self):
        sampler = ROOT / "deploy/ec2/sample-container-resources.sh"
        text = sampler.read_text(encoding="utf-8")
        self.assertIn("interval_ms=250", text)
        self.assertIn("/sys/fs/cgroup", text)
        self.assertIn("docker_call stats --no-stream", text)
        self.assertIn("--stop-file", text)
        self.assertIn("RESOURCE_TIMESERIES", text)
        self.assertNotIn("printenv", text.lower())
        self.assertNotIn("/proc/$pid/environ", text.lower())
        self.assertNotIn(".config.env", text.lower())

    def test_active_runners_collect_dedicated_resource_phase_before_teardown(self):
        for name in ("run-a1-pilot.sh", "run-m3-three-region.sh"):
            text = (ROOT / "deploy/ec2" / name).read_text(encoding="utf-8")
            self.assertIn("sample-container-resources.sh", text)
            self.assertIn("resource-measured", text)
            self.assertIn("resource_timeseries.csv", text)
            self.assertIn("resource-summary", text)

    def test_sampler_and_runners_bound_cadence_and_stop_lifecycle(self):
        sampler = (ROOT / "deploy/ec2/sample-container-resources.sh").read_text(encoding="utf-8")
        self.assertIn('sleep "$remaining_seconds"', sampler)
        self.assertIn("next_deadline_ns", sampler)
        self.assertIn('timeout "$docker_timeout_seconds" docker', sampler)
        self.assertIn('sampler_iteration_max_seconds=$((docker_timeout_seconds * 4))', sampler)
        self.assertIn("fallback_peak_bytes", sampler)
        for name in ("run-a1-pilot.sh", "run-m3-three-region.sh"):
            text = (ROOT / "deploy/ec2" / name).read_text(encoding="utf-8")
            self.assertIn(".sampler.pid", text)
            self.assertIn("kill -0", text)

    def test_runners_gate_live_sampler_and_wait_for_minimum_rows_before_stop(self):
        for name in ("run-a1-pilot.sh", "run-m3-three-region.sh"):
            text = (ROOT / "deploy/ec2" / name).read_text(encoding="utf-8")
            self.assertIn("wc -l", text)
            self.assertIn("minimum_resource_rows", text)
            self.assertIn("sampler_iteration_max_seconds=8", text)
            self.assertIn("sampler_stop_timeout_seconds=10", text)
            iteration = int(re.search(r"sampler_iteration_max_seconds=(\d+)", text).group(1))
            stop_window = int(re.search(r"sampler_stop_timeout_seconds=(\d+)", text).group(1))
            self.assertGreater(stop_window, iteration)
            self.assertIn("kill -0 \\$(cat '$pid_file') || exit 1; touch '$stop_file'", text)


class FinalCampaignArtifactTests(unittest.TestCase):
    def setUp(self):
        self.temp = tempfile.TemporaryDirectory(prefix="bloc final artifacts ")
        self.root = Path(self.temp.name)

    def tearDown(self):
        self.temp.cleanup()

    def make_phase(self, phase="readiness-pilot", attempts=3, blocks_override=None, warmups_override=None,
                   stream_mode="fresh", topology="same-az", nodes=4, batches=(8, 32, 128), decode_workers=1,
                   operator_instance_type="t3.small", combine_workers=None):
        root = self.root / phase
        root.mkdir(parents=True)
        blocks = blocks_override if blocks_override is not None else (1 if phase == "readiness-pilot" else 10)
        if attempts % blocks != 0:
            raise ValueError("attempts must divide evenly across blocks")
        source = "c" * 40
        bloc = "123456789012.dkr.ecr.us-east-1.amazonaws.com/bloc-node@sha256:" + "a" * 64
        mempool = "123456789012.dkr.ecr.us-east-1.amazonaws.com/mempool-il@sha256:" + "b" * 64
        threshold = {4: 3, 7: 5, 10: 7}[nodes]
        bmax = 512 if tuple(batches) == (512,) else 128
        if combine_workers is None:
            combine_workers = 2 if bmax == 512 else 1
        vcpus = {"t3.small": 2, "c8i.xlarge": 4, "c8i.2xlarge": 8}[operator_instance_type]
        effective_decode_workers = min(decode_workers, min(batches), vcpus)
        artifacts.write_json(root / "manifest.json", {
            "schema_version": "bloc-final-campaign-phase-v1", "status": "complete",
            "topology": topology, "phase": phase, "node_count": nodes,
            "source_sha": source, "bloc_image": bloc, "mempool_image": mempool,
            "bundle_version": "bloc-campaign-bundle-v1", "public_config_id": "public",
            "encrypted_corpus_id": "corpus", "batches": list(batches), "seed": 20260621,
            "deadline": "12s", "warmups": warmups_override if warmups_override is not None else (1 if phase == "readiness-pilot" else (0 if phase == "resource" else 10)),
            "repetitions": attempts, "blocks": blocks,
            "sampler": "on" if phase == "resource" else "off",
            "stream_mode": stream_mode,
            "execution_mode": "persistent", "echo_mode": "broadcast",
            "selective_echo_enabled": False,
            "max_combine_workers": combine_workers,
            "max_decode_workers": decode_workers,
            "operator_instance_type": operator_instance_type,
        })
        artifacts.write_json(root / "frozen-inputs.json", {
            "version": "bloc-campaign-bundle-v1", "source_sha": source,
            "bloc_image": bloc, "mempool_image": mempool,
            "n": nodes, "threshold": threshold, "bmax": bmax,
            "max_combine_workers": combine_workers,
            "max_decode_workers": decode_workers,
            "public_config_id": "public", "encrypted_corpus_id": "corpus",
            "file_sha256": {
                "cluster-identity.json": "d" * 64,
                "cluster.crs": "e" * 64,
                "encrypted-corpus.json": "f" * 64,
            },
        })
        artifacts.write_json(root / "bundle-manifest.json", {
            "version": "bloc-campaign-bundle-v1", "source_sha": source,
            "bloc_image": bloc, "mempool_image": mempool, "n": nodes,
            "threshold": threshold, "bmax": bmax,
            "max_combine_workers": combine_workers,
            "max_decode_workers": decode_workers,
        })
        generated = root / "generated-public"
        generated.mkdir()
        artifacts.write_json(generated / "cluster.json", {
            "network": {"mode": "libp2p", "stream_mode": stream_mode},
            "limits": {"max_combine_workers": combine_workers, "max_decode_workers": decode_workers},
        })
        artifacts.write_json(generated / "remote-eval.json", {
            "stream_mode": stream_mode, "max_combine_workers": combine_workers,
            "max_decode_workers": decode_workers,
        })
        regions = (["us-east-1", "eu-central-1", "ap-northeast-1"] if topology == "wide-region"
                   else ["us-east-1", "eu-west-1", "eu-central-1"])
        artifacts.write_json(root / "inventory.json", {"controller": {
            "region": "us-east-1", "zone": "us-east-1a", "instance_type": "t3.small",
        }, "nodes": [
            {"id": i, "region": regions[i % 3] if topology != "same-az" else "us-east-1",
             "zone": (regions[i % 3] + "a") if topology != "same-az" else "us-east-1a",
             "instance_type": operator_instance_type}
            for i in range(nodes)
        ]})
        scenario = root / "scenarios/controller/results"
        scenario.mkdir(parents=True)
        fields = ["run_id", "phase", "measurement_block", "block_iteration", "schedule_seed",
                  "planned_scenario_runs", "slot", "nodes", "batch_size", "stream_mode",
                  "max_combine_workers", "effective_combine_workers", "combine_us",
                  "max_decode_workers", "effective_decode_workers",
                  "success", "consistent", "outcome", "timed_out", "selected_ciphertexts"]
        artifacts.write_json(scenario / "manifest.json", {
            "stream_mode": stream_mode, "max_combine_workers": combine_workers,
            "max_decode_workers": decode_workers,
        })
        with (scenario / "run_measurements.csv").open("w", newline="", encoding="utf-8") as handle:
            writer = csv.DictWriter(handle, fieldnames=fields); writer.writeheader()
            for batch in batches:
                effective_combine_workers = min(combine_workers, math.ceil(2 * math.sqrt(batch)), vcpus)
                for block in range(1, blocks + 1):
                    for index in range(1, attempts // blocks + 1):
                        writer.writerow({"run_id": f"measured-r{index:03d}-b{batch}", "phase": "measured",
                                         "measurement_block": str(block), "block_iteration": str(index),
                                         "schedule_seed": "20260621", "planned_scenario_runs": str(attempts),
                                         "slot": str((block - 1) * (attempts // blocks) + index),
                                         "nodes": str(nodes), "batch_size": str(batch), "stream_mode": stream_mode, "success": "true",
                                         "max_combine_workers": str(combine_workers),
                                         "effective_combine_workers": str(effective_combine_workers), "combine_us": "1",
                                         "max_decode_workers": str(decode_workers),
                                         "effective_decode_workers": str(effective_decode_workers),
                                         "consistent": "true", "outcome": "completed", "timed_out": "false",
                                         "selected_ciphertexts": str(batch)})
        node_rows = []
        for run in artifacts.read_csv(scenario / "run_measurements.csv"):
            for node_id in range(nodes):
                node_rows.append({
                    "run_id": run["run_id"], "phase": run["phase"],
                    "measurement_block": run["measurement_block"], "node_id": str(node_id),
                    "acs_trace_schema": "", "stream_mode": stream_mode,
                    "max_combine_workers": str(combine_workers),
                    "effective_combine_workers": run["effective_combine_workers"], "combine_us": "1",
                    "max_decode_workers": str(decode_workers),
                    "effective_decode_workers": str(effective_decode_workers),
                })
        artifacts.write_csv(scenario / "node_measurements.csv", node_rows, list(node_rows[0]))
        return root

    def add_acs_trace_artifacts(self, root, trace_schema="bloc-acs-trace/v1"):
        manifest = json.loads((root / "manifest.json").read_text(encoding="utf-8"))
        manifest["acs_trace_schema"] = trace_schema
        artifacts.write_json(root / "manifest.json", manifest)
        for run_path in root.glob("scenarios/**/run_measurements.csv"):
            scenario_root = run_path.parent
            evaluator_manifest = json.loads((scenario_root / "manifest.json").read_text(encoding="utf-8"))
            evaluator_manifest["acs_trace_schema"] = trace_schema
            artifacts.write_json(scenario_root / "manifest.json", evaluator_manifest)
            node_rows = []
            trace_records = []
            for run in artifacts.read_csv(run_path):
                for node_id in range(4):
                    node_rows.append({
                        "run_id": run["run_id"], "phase": run["phase"],
                        "measurement_block": run["measurement_block"], "node_id": str(node_id),
                        "acs_trace_schema": trace_schema, "stream_mode": run["stream_mode"],
                        "acs_inbound_messages": "1", "acs_inbound_bytes": "10",
                        "acs_outbound_messages": "2", "acs_outbound_bytes": "20",
                        "acs_send_count": "2", "acs_send_total_us": "4",
                        "acs_send_max_us": "2", "acs_send_failures": "0",
                        "acs_encode_total_us": "2", "acs_encode_max_us": "1",
                        "acs_queue_wait_total_us": "0", "acs_queue_wait_max_us": "0",
                        "acs_stream_open_total_us": "0", "acs_stream_open_max_us": "0",
                        "acs_write_total_us": "2", "acs_write_max_us": "1",
                        "acs_finalize_total_us": "0", "acs_finalize_max_us": "0",
                        "acs_stream_open_count": "0" if run["stream_mode"] in {"persistent", "persistent-lanes"} else "2",
                        "acs_stream_reuse_count": "2" if run["stream_mode"] in {"persistent", "persistent-lanes"} else "0",
                    })
                    point = lambda offset: {"recorded": True, "offset_us": offset}
                    trace_record = {
                        "key": {
                            "measurement_block": int(run["measurement_block"]),
                            "run_id": run["run_id"], "node_id": node_id,
                            "slot": int(run["slot"]),
                        },
                        "schema_version": trace_schema, "enabled": True,
                        "aggregate": {
                            "input_started": point(0), "first_rbc_output": point(1),
                            "rbc_output_quorum": point(2), "first_true_bba": point(3),
                            "true_bba_quorum": point(4),
                            "false_input_injected": {"recorded": False, "offset_us": 0},
                            "all_bba_decided": point(5), "truthy_rbc_ready": point(6),
                            "core_decision": point(7),
                        },
                        "wait_us": {"true_bba_quorum_us": 1, "all_bba_us": 2, "truthy_rbc_us": 3},
                        "adapter": {
                            "common_subset_decoded": point(8), "block_body_built": point(9),
                            "node_output_received": point(10),
                        },
                        "rbc": [{"proposer_id": proposer, "trace": {}} for proposer in range(4)],
                        "bba": [{"proposer_id": proposer, "trace": {}} for proposer in range(4)],
                        "messages": [
                            {"subtype": "proof", "trace": {
                                "inbound_count": 1, "inbound_bytes": 10,
                                "outbound_count": 2, "outbound_bytes": 20,
                                "send_count": 2, "send_total_us": 4,
                                "send_max_us": 2, "send_failure_count": 0,
                                "encode": {"count": 2, "total_us": 2, "max_us": 1},
                                "queue_wait": {"count": 2, "total_us": 0, "max_us": 0},
                                "stream_open": {"count": 2, "total_us": 0, "max_us": 0},
                                "write": {"count": 2, "total_us": 2, "max_us": 1},
                                "finalize": {"count": 2, "total_us": 0, "max_us": 0},
                                "stream_open_count": 0 if run["stream_mode"] in {"persistent", "persistent-lanes"} else 2,
                                "stream_reuse_count": 2 if run["stream_mode"] in {"persistent", "persistent-lanes"} else 0,
                            }},
                            *[{"subtype": subtype, "trace": {
                                "inbound_count": 0, "inbound_bytes": 0,
                                "outbound_count": 0, "outbound_bytes": 0,
                                "send_count": 0, "send_total_us": 0,
                                "send_max_us": 0, "send_failure_count": 0,
                                "encode": {"count": 0, "total_us": 0, "max_us": 0},
                                "queue_wait": {"count": 0, "total_us": 0, "max_us": 0},
                                "stream_open": {"count": 0, "total_us": 0, "max_us": 0},
                                "write": {"count": 0, "total_us": 0, "max_us": 0},
                                "finalize": {"count": 0, "total_us": 0, "max_us": 0},
                                "stream_open_count": 0, "stream_reuse_count": 0,
                            }} for subtype in ("echo", "ready", "bval", "aux")],
                        ],
                    }
                    if trace_schema == "bloc-acs-trace/v3":
                        trace_record["transport"] = {"sealed": True, "finalized": True}
                        for message in trace_record["messages"]:
                            trace = message["trace"]
                            trace["scheduled_count"] = trace["send_count"] + trace["send_failure_count"]
                            trace["terminal_count"] = trace["scheduled_count"]
                            trace["pending_at_decision"] = 0
                        node_rows[-1].update({
                            "acs_trace_sealed": "true", "acs_trace_finalized": "true",
                            "acs_scheduled_sends": "2", "acs_terminal_sends": "2",
                            "acs_pending_at_decision": "0",
                        })
                    trace_records.append(trace_record)
            artifacts.write_csv(scenario_root / "node_measurements.csv", node_rows, list(node_rows[0]))
            with (scenario_root / "acs_trace.jsonl").open("w", encoding="utf-8") as handle:
                for record in trace_records:
                    handle.write(json.dumps(record, separators=(",", ":")) + "\n")

    def add_resource_segments(self, root):
        for node in range(4):
            for block in range(1, 11):
                for batch in (8, 32, 128):
                    rows = []
                    for index in range(4):
                        rows.append({
                            "timestamp": f"2026-08-18T00:00:00.{index * 250:03d}Z",
                            "sample_index": str(index), "node": str(node), "region": "us-east-1",
                            "scenario": f"n4-b{batch}-block-{block}", "phase": "resource-measured",
                            "cpu_usage_us": str(1000 + index * 10),
                            "memory_current_bytes": str(100 + index), "memory_peak_bytes": "200",
                            "network_receive_bytes": str(2000 + index * 20),
                            "network_transmit_bytes": str(3000 + index * 30),
                            "restart_count": "0", "oom_killed": "false",
                        })
                    path = root / f"logs/node-{node}/resources/node-{node}-block-{block}-batch-{batch}.csv"
                    artifacts.write_csv(path, rows, artifacts.RESOURCE_TIMESERIES_FIELDS)
                    path.with_suffix(".log").write_text("", encoding="utf-8")

    def test_final_phase_accepts_complete_pilot_and_retained_failure(self):
        root = self.make_phase()
        rows = artifacts.read_csv(next(root.glob("scenarios/**/run_measurements.csv")))
        rows[0].update(success="false", consistent="false", outcome="timed_out", timed_out="true", selected_ciphertexts="0")
        artifacts.write_csv(next(root.glob("scenarios/**/run_measurements.csv")), rows)
        artifacts.assert_final_phase(root, "same-az", "readiness-pilot")

    def test_final_phase_allows_zero_effective_decode_workers_for_non_successful_attempts(self):
        for name, outcome in (("timed-out", "timed_out"), ("failed-empty", "failed")):
            with self.subTest(name=name):
                root = self.make_phase("extension-pilot", attempts=30, blocks_override=3,
                                       warmups_override=5, stream_mode="persistent-lanes",
                                       topology="three-region", nodes=4, batches=(512,), decode_workers=2)
                try:
                    run_path = next(root.glob("scenarios/**/run_measurements.csv"))
                    runs = artifacts.read_csv(run_path)
                    failed_run = runs[0]
                    failed_run.update(success="false", consistent="false", outcome=outcome,
                                      timed_out=str(outcome == "timed_out").lower(),
                                      selected_ciphertexts="0", effective_decode_workers="0")
                    artifacts.write_csv(run_path, runs, list(runs[0]))
                    node_path = next(root.glob("scenarios/**/node_measurements.csv"))
                    nodes = artifacts.read_csv(node_path)
                    for node in nodes:
                        if (node["measurement_block"], node["run_id"]) == (failed_run["measurement_block"], failed_run["run_id"]):
                            node["effective_decode_workers"] = "0"
                    artifacts.write_csv(node_path, nodes, list(nodes[0]))

                    artifacts.assert_final_phase(root, "three-region", "extension-pilot")
                finally:
                    shutil.rmtree(root)

    def test_final_phase_rejects_zero_effective_decode_workers_for_successful_nonempty_attempts(self):
        root = self.make_phase("extension-pilot", attempts=30, blocks_override=3,
                               warmups_override=5, stream_mode="persistent-lanes",
                               topology="three-region", nodes=4, batches=(512,), decode_workers=2)
        try:
            run_path = next(root.glob("scenarios/**/run_measurements.csv"))
            runs = artifacts.read_csv(run_path)
            runs[0]["effective_decode_workers"] = "0"
            artifacts.write_csv(run_path, runs, list(runs[0]))

            with self.assertRaisesRegex(ValueError, "effective decode worker"):
                artifacts.assert_final_phase(root, "three-region", "extension-pilot")

            runs[0]["effective_decode_workers"] = "2"
            artifacts.write_csv(run_path, runs, list(runs[0]))
            node_path = next(root.glob("scenarios/**/node_measurements.csv"))
            nodes = artifacts.read_csv(node_path)
            nodes[0]["effective_decode_workers"] = "0"
            artifacts.write_csv(node_path, nodes, list(nodes[0]))

            with self.assertRaisesRegex(ValueError, "effective decode worker"):
                artifacts.assert_final_phase(root, "three-region", "extension-pilot")
        finally:
            shutil.rmtree(root)

    def test_final_diagnostic_phase_accepts_complete_acs_trace_artifacts(self):
        root = self.make_phase()
        self.add_acs_trace_artifacts(root)

        artifacts.assert_final_phase(root, "same-az", "readiness-pilot")

    def test_final_diagnostic_latency_accepts_lean_5_by_30_schedule(self):
        root = self.make_phase("latency", attempts=30, blocks_override=3, warmups_override=5)
        self.add_acs_trace_artifacts(root)

        artifacts.assert_final_phase(root, "same-az", "latency")

    def test_final_persistent_stream_diagnostic_accepts_v2_mode_provenance(self):
        root = self.make_phase("latency", attempts=30, blocks_override=3, warmups_override=5,
                               stream_mode="persistent")
        self.add_acs_trace_artifacts(root, "bloc-acs-trace/v2")

        artifacts.assert_final_phase(root, "same-az", "latency")

    def test_final_persistent_control_diagnostic_accepts_v3_mode_provenance(self):
        root = self.make_phase("latency", attempts=30, blocks_override=3, warmups_override=5,
                               stream_mode="persistent", topology="three-region")
        self.add_acs_trace_artifacts(root, "bloc-acs-trace/v3")

        artifacts.assert_final_phase(root, "three-region", "latency")

    def test_final_persistent_lanes_diagnostic_accepts_v3_mode_provenance(self):
        root = self.make_phase("latency", attempts=30, blocks_override=3, warmups_override=5,
                               stream_mode="persistent-lanes", topology="three-region")
        self.add_acs_trace_artifacts(root, "bloc-acs-trace/v3")

        artifacts.assert_final_phase(root, "three-region", "latency")

    def test_final_persistent_lanes_headline_accepts_trace_off_provenance(self):
        root = self.make_phase("latency", attempts=1000, stream_mode="persistent-lanes")

        artifacts.assert_final_phase(root, "same-az", "latency")

    def test_final_persistent_lanes_headline_rejects_node_mode_drift(self):
        root = self.make_phase("latency", attempts=1000, stream_mode="persistent-lanes")
        path = next(root.glob("scenarios/**/node_measurements.csv"))
        rows = artifacts.read_csv(path)
        rows[0]["stream_mode"] = "fresh"
        artifacts.write_csv(path, rows, list(rows[0]))

        with self.assertRaisesRegex(ValueError, "stream mode mismatch"):
            artifacts.assert_final_phase(root, "same-az", "latency")

    def test_final_persistent_lanes_headline_rejects_architecture_provenance_drift(self):
        cases = (
            ("execution_mode", "isolated", "execution mode"),
            ("echo_mode", "selective", "ECHO mode"),
            ("selective_echo_enabled", True, "selective ECHO"),
        )
        for field, value, error in cases:
            with self.subTest(field=field):
                root = self.make_phase("latency", attempts=1000, stream_mode="persistent-lanes")
                manifest_path = root / "manifest.json"
                manifest = json.loads(manifest_path.read_text(encoding="utf-8"))
                manifest[field] = value
                artifacts.write_json(manifest_path, manifest)
                try:
                    with self.assertRaisesRegex(ValueError, error):
                        artifacts.assert_final_phase(root, "same-az", "latency")
                finally:
                    shutil.rmtree(root)

    def test_final_n10_extension_pilot_accepts_single_small_batch(self):
        root = self.make_phase("extension-pilot", attempts=30, blocks_override=3,
                               warmups_override=5, stream_mode="persistent-lanes",
                               nodes=10, batches=(128,))

        artifacts.assert_final_phase(root, "same-az", "extension-pilot")

    def test_final_c8i_n4_pilot_accepts_matched_worker_arms(self):
        for workers in (2, 4):
            with self.subTest(workers=workers):
                root = self.make_phase("extension-pilot", attempts=30, blocks_override=3,
                                       warmups_override=5, stream_mode="persistent-lanes",
                                       topology="three-region", nodes=4, batches=(512,),
                                       operator_instance_type="c8i.xlarge", combine_workers=workers,
                                       decode_workers=workers)
                artifacts.assert_final_phase(root, "three-region", "extension-pilot")
                shutil.rmtree(root)

    def test_final_c8i_n7_pilot_accepts_matched_worker_arms(self):
        for workers in (2, 4):
            with self.subTest(workers=workers):
                root = self.make_phase("extension-pilot", attempts=30, blocks_override=3,
                                       warmups_override=5, stream_mode="persistent-lanes",
                                       topology="three-region", nodes=7, batches=(512,),
                                       operator_instance_type="c8i.xlarge", combine_workers=workers,
                                       decode_workers=workers)
                try:
                    artifacts.assert_final_phase(root, "three-region", "extension-pilot")
                finally:
                    shutil.rmtree(root)

    def test_final_c8i_n10_2xlarge_accepts_four_and_eight_worker_pilots(self):
        for workers in (4, 8):
            with self.subTest(workers=workers):
                root = self.make_phase("extension-pilot", attempts=30, blocks_override=3,
                                       warmups_override=5, stream_mode="persistent-lanes",
                                       topology="three-region", nodes=10, batches=(512,),
                                       operator_instance_type="c8i.2xlarge", combine_workers=workers,
                                       decode_workers=workers)
                try:
                    artifacts.assert_final_phase(root, "three-region", "extension-pilot")
                finally:
                    shutil.rmtree(root)

    def test_final_c8i_all_committees_accept_lower_batch_full_matrix(self):
        for nodes in (4, 7, 10):
            with self.subTest(nodes=nodes):
                root = self.make_phase("latency", attempts=1000, blocks_override=10,
                                       stream_mode="persistent-lanes", topology="three-region",
                                       nodes=nodes, batches=(8, 32, 128),
                                       operator_instance_type="c8i.xlarge", combine_workers=4,
                                       decode_workers=4)
                try:
                    artifacts.assert_final_phase(root, "three-region", "latency")
                finally:
                    shutil.rmtree(root)

    def test_final_c8i_rejects_more_workers_than_instance_vcpus(self):
        root = self.make_phase("extension-pilot", attempts=30, blocks_override=3,
                               warmups_override=5, stream_mode="persistent-lanes",
                               topology="three-region", nodes=10, batches=(512,),
                               operator_instance_type="c8i.xlarge", combine_workers=8,
                               decode_workers=8)
        with self.assertRaisesRegex(ValueError, "matched worker counts"):
            artifacts.assert_final_phase(root, "three-region", "extension-pilot")

    def test_final_c8i_eight_workers_accepts_six_effective_combine_workers_at_batch8(self):
        root = self.make_phase("extension-pilot", attempts=30, blocks_override=3,
                               warmups_override=5, stream_mode="persistent-lanes",
                               topology="three-region", nodes=10, batches=(8,),
                               operator_instance_type="c8i.2xlarge", combine_workers=8,
                               decode_workers=8)
        artifacts.assert_final_phase(root, "three-region", "extension-pilot")
        run_path = root / "scenarios/controller/results/run_measurements.csv"
        rows = artifacts.read_csv(run_path)
        rows[0]["effective_combine_workers"] = "5"
        artifacts.write_csv(run_path, rows, list(rows[0]))
        with self.assertRaisesRegex(ValueError, "effective combine worker provenance mismatch"):
            artifacts.assert_final_phase(root, "three-region", "extension-pilot")

    def test_final_c8i_n4_pilot_rejects_instance_placement_drift(self):
        root = self.make_phase("extension-pilot", attempts=30, blocks_override=3,
                               warmups_override=5, stream_mode="persistent-lanes",
                               topology="three-region", nodes=4, batches=(512,),
                               operator_instance_type="c8i.xlarge", combine_workers=4,
                               decode_workers=4)
        inventory_path = root / "inventory.json"
        inventory = json.loads(inventory_path.read_text(encoding="utf-8"))
        inventory["nodes"][0]["instance_type"] = "t3.small"
        artifacts.write_json(inventory_path, inventory)
        with self.assertRaisesRegex(ValueError, "placement is invalid"):
            artifacts.assert_final_phase(root, "three-region", "extension-pilot")

    def test_final_c8i_n4_pilot_rejects_unmatched_workers(self):
        root = self.make_phase("extension-pilot", attempts=30, blocks_override=3,
                               warmups_override=5, stream_mode="persistent-lanes",
                               topology="three-region", nodes=4, batches=(512,),
                               operator_instance_type="c8i.xlarge", combine_workers=4,
                               decode_workers=2)
        with self.assertRaisesRegex(ValueError, "matched worker counts"):
            artifacts.assert_final_phase(root, "three-region", "extension-pilot")

    def make_thesis_phase(self, phase, nodes=4, batches=(8, 32, 128), topology="three-region", attempts=100, fault=None):
        root = self.make_phase(phase, attempts=attempts, blocks_override=10, warmups_override=10,
                               stream_mode="persistent-lanes", topology=topology, nodes=nodes, batches=batches,
                               operator_instance_type="c8i.2xlarge", combine_workers=8, decode_workers=8)
        cluster = json.loads((root / "generated-public/cluster.json").read_text(encoding="utf-8"))
        cluster["limits"]["max_share_workers"] = 8
        artifacts.write_json(root / "generated-public/cluster.json", cluster)
        faulty = list(range(nodes - (nodes - 1) // 3, nodes)) if fault else []
        self._change_json(root / "manifest.json", "fault_mode", fault or "none")
        self._change_json(root / "manifest.json", "faulty_operators", faulty)
        artifacts.write_json(root / "fault-evidence.json", {
            "nodes": [{"id": i, "fault_argument": "--fault=" + (fault if i in faulty else "")} for i in range(nodes)],
        })
        return root

    def test_thesis_phases_accept_their_fixed_shapes(self):
        cases = [
            ("thesis-matrix", 10, (8, 32, 128), "three-region", 100, None),
            ("thesis-matrix", 7, (512,), "three-region", 100, None),
            ("thesis-tail", 4, (32, 128), "three-region", 350, None),
            ("thesis-regions", 10, (32, 128), "same-az", 100, None),
            ("thesis-regions", 10, (32, 128), "wide-region", 100, None),
            ("thesis-faults", 7, (128,), "three-region", 100, "corrupt-share"),
        ]
        for phase, nodes, batches, topology, attempts, fault in cases:
            with self.subTest(phase=phase, topology=topology, batches=batches):
                root = self.make_thesis_phase(phase, nodes, batches, topology, attempts, fault)
                try:
                    artifacts.assert_final_phase(root, topology, phase)
                finally:
                    shutil.rmtree(root)

    def test_thesis_phases_reject_wrong_topology_batches_or_workers(self):
        cases = [
            ("thesis-matrix", (32, 128), "three-region", 100, "batch schedule"),
            ("thesis-matrix", (8, 32, 128), "wide-region", 100, "topology"),
            ("thesis-regions", (32, 128), "three-region", 100, "topology"),
            ("thesis-tail", (32, 128), "three-region", 100, "repetitions"),
        ]
        for phase, batches, topology, attempts, message in cases:
            with self.subTest(phase=phase, message=message):
                root = self.make_thesis_phase(phase, 4, batches, topology, attempts)
                try:
                    with self.assertRaisesRegex(ValueError, message):
                        artifacts.assert_final_phase(root, topology, phase)
                finally:
                    shutil.rmtree(root)
        root = self.make_phase("thesis-matrix", attempts=100, stream_mode="persistent-lanes",
                               topology="three-region", nodes=4)
        with self.assertRaisesRegex(ValueError, "c8i.2xlarge"):
            artifacts.assert_final_phase(root, "three-region", "thesis-matrix")

    def test_interval_phase_requires_the_slot_interval_in_every_manifest(self):
        for batches in ((8, 32, 128), (512,)):
            for phase_interval, job_interval, accepted in (("12s", "12s", True), ("", "12s", False),
                                                           ("12s", None, False), ("12s", "6s", False)):
                with self.subTest(batches=batches, phase=phase_interval, job=job_interval):
                    root = self.make_thesis_phase("thesis-interval", 7, batches)
                    self._change_json(root / "manifest.json", "warmups", 1)
                    self._change_json(root / "manifest.json", "slot_interval", phase_interval)
                    if job_interval:
                        self._change_json(root / "scenarios/controller/results/manifest.json", "slot_interval", job_interval)
                    try:
                        if accepted:
                            artifacts.assert_final_phase(root, "three-region", "thesis-interval")
                        else:
                            with self.assertRaisesRegex(ValueError, "slot interval"):
                                artifacts.assert_final_phase(root, "three-region", "thesis-interval")
                    finally:
                        shutil.rmtree(root)

    def test_back_to_back_phase_rejects_a_slot_interval(self):
        root = self.make_thesis_phase("thesis-matrix")
        self._change_json(root / "scenarios/controller/results/manifest.json", "slot_interval", "12s")
        with self.assertRaisesRegex(ValueError, "slot interval"):
            artifacts.assert_final_phase(root, "three-region", "thesis-matrix")

    def test_wide_region_rejects_three_region_placement(self):
        root = self.make_thesis_phase("thesis-regions", 4, (32, 128), "wide-region")
        inventory = json.loads((root / "inventory.json").read_text(encoding="utf-8"))
        inventory["nodes"][1].update(region="eu-west-1", zone="eu-west-1a")
        artifacts.write_json(root / "inventory.json", inventory)
        with self.assertRaisesRegex(ValueError, "wide-region placement"):
            artifacts.assert_final_phase(root, "wide-region", "thesis-regions")

    def test_fault_phase_requires_exactly_the_declared_faulty_operators(self):
        def undeclared(root):
            self._change_json(root / "manifest.json", "fault_mode", "none")

        def wrong_operators(root):
            self._change_json(root / "manifest.json", "faulty_operators", [0])

        def no_evidence(root):
            (root / "fault-evidence.json").unlink()

        def honest_container(root):
            path = root / "fault-evidence.json"
            evidence = json.loads(path.read_text(encoding="utf-8"))
            evidence["nodes"][3]["fault_argument"] = "--fault="
            artifacts.write_json(path, evidence)

        for mutate in (undeclared, wrong_operators, no_evidence, honest_container):
            with self.subTest(mutate=mutate.__name__):
                root = self.make_thesis_phase("thesis-faults", 4, (128,), fault="omit-proposal")
                mutate(root)
                try:
                    with self.assertRaisesRegex(ValueError, "fault"):
                        artifacts.assert_final_phase(root, "three-region", "thesis-faults")
                finally:
                    shutil.rmtree(root)

    def test_thesis_phase_requires_parallel_share_generation(self):
        root = self.make_thesis_phase("thesis-matrix", 4)
        path = root / "generated-public/cluster.json"
        cluster = json.loads(path.read_text(encoding="utf-8"))
        del cluster["limits"]["max_share_workers"]
        artifacts.write_json(path, cluster)
        with self.assertRaisesRegex(ValueError, "share workers"):
            artifacts.assert_final_phase(root, "three-region", "thesis-matrix")

    def test_only_omitted_lists_may_shrink_the_batch(self):
        for fault, selected, accepted in (("omit-proposal", 86, True), ("omit-proposal", 85, False),
                                          ("withhold-share", 127, False)):
            with self.subTest(fault=fault, selected=selected):
                root = self.make_thesis_phase("thesis-faults", 4, (128,), fault=fault)
                path = root / "scenarios/controller/results/run_measurements.csv"
                rows = artifacts.read_csv(path)
                rows[0]["selected_ciphertexts"] = str(selected)
                artifacts.write_csv(path, rows, list(rows[0]))
                try:
                    if accepted:
                        artifacts.assert_final_phase(root, "three-region", "thesis-faults")
                    else:
                        with self.assertRaisesRegex(ValueError, "wrong transaction count"):
                            artifacts.assert_final_phase(root, "three-region", "thesis-faults")
                finally:
                    shutil.rmtree(root)

    def test_non_fault_phase_rejects_injected_faults(self):
        root = self.make_thesis_phase("thesis-matrix", 4, (8, 32, 128), fault="withhold-share")
        with self.assertRaisesRegex(ValueError, "fault"):
            artifacts.assert_final_phase(root, "three-region", "thesis-matrix")

    def test_thesis_set_accepts_one_complete_launch_per_planned_run(self):
        plan, results = self.make_thesis_set()
        self.assertEqual(artifacts.assert_thesis_set(plan, results)["runs"], 2)

    def test_thesis_set_rejects_mixed_builds_bundles_and_incomplete_coverage(self):
        def other_source(results):
            root = results / "bloc-ec2-thesis-a"
            for name in ("manifest.json", "frozen-inputs.json"):
                self._change_json(root / name, "source_sha", "d" * 40)

        def other_image(results):
            root = results / "bloc-ec2-thesis-a"
            image = "123456789012.dkr.ecr.us-east-1.amazonaws.com/bloc-node@sha256:" + "f" * 64
            for name in ("manifest.json", "frozen-inputs.json"):
                self._change_json(root / name, "bloc_image", image)

        def other_bundle(results):
            root = results / "bloc-ec2-thesis-a"
            for name in ("manifest.json", "frozen-inputs.json"):
                self._change_json(root / name, "encrypted_corpus_id", "other")

        def missing(results):
            shutil.rmtree(results / "bloc-ec2-thesis-a")

        def wrong_cell(results):
            self._change_json(results / "bloc-ec2-thesis-a" / "manifest.json", "node_count", 7)

        def second_complete(results):
            shutil.copytree(results / "bloc-ec2-thesis-a", results / "bloc-ec2-thesis-a-r2")

        cases = [(other_source, "source_sha"), (other_image, "bloc_image"), (other_bundle, "bundle"),
                 (missing, "no complete launch"), (wrong_cell, "node_count"), (second_complete, "more than one complete")]
        for mutate, message in cases:
            with self.subTest(mutate=mutate.__name__):
                plan, results = self.make_thesis_set()
                mutate(results)
                with self.assertRaisesRegex(ValueError, message):
                    artifacts.assert_thesis_set(plan, results)
                shutil.rmtree(results)

    def test_thesis_set_reports_failed_launches_beside_their_retry(self):
        plan, results = self.make_thesis_set()
        shutil.copytree(results / "bloc-ec2-thesis-a", results / "bloc-ec2-thesis-a-r2")
        self._change_json(results / "bloc-ec2-thesis-a" / "manifest.json", "status", "invalid")
        self.assertEqual(artifacts.assert_thesis_set(plan, results)["failed_launches"], ["bloc-ec2-thesis-a"])

    def make_thesis_set(self):
        results = self.root / "results"
        results.mkdir()
        runs = []
        for run_id, topology in (("bloc-ec2-thesis-a", "same-az"), ("bloc-ec2-thesis-b", "wide-region")):
            root = self.make_thesis_phase("thesis-regions", 4, (32, 128), topology)
            root.rename(results / run_id)
            runs.append({"id": run_id, "phase": "thesis-regions", "topology": topology,
                         "node_count": 4, "batches": [32, 128], "fault_mode": "none"})
        plan = self.root / "plan.json"
        artifacts.write_json(plan, {"schema_version": "bloc-thesis-plan-v1", "runs": runs})
        return plan, results

    def test_final_batch512_extension_full_accepts_single_batch(self):
        root = self.make_phase("extension-full", attempts=1000, blocks_override=10,
                               warmups_override=10, stream_mode="persistent-lanes",
                               nodes=4, batches=(512,))

        artifacts.assert_final_phase(root, "same-az", "extension-full")

    def test_final_batch512_extension_boundary_accepts_100_samples_without_p99_shape(self):
        root = self.make_phase("extension-boundary", attempts=100, blocks_override=10,
                               warmups_override=10, stream_mode="persistent-lanes",
                               topology="three-region", nodes=7, batches=(512,))

        artifacts.assert_final_phase(root, "three-region", "extension-boundary")

    def test_final_extension_rejects_frozen_bmax_drift(self):
        root = self.make_phase("extension-full", attempts=1000, blocks_override=10,
                               warmups_override=10, stream_mode="persistent-lanes",
                               nodes=10, batches=(512,))
        frozen_path = root / "frozen-inputs.json"
        frozen = json.loads(frozen_path.read_text(encoding="utf-8"))
        frozen["bmax"] = 128
        artifacts.write_json(frozen_path, frozen)

        with self.assertRaisesRegex(ValueError, "frozen BMax"):
            artifacts.assert_final_phase(root, "same-az", "extension-full")

    def test_final_batch512_rejects_combine_worker_provenance_drift(self):
        mutations = {
            "final manifest combine workers": lambda root: self._change_json(root / "manifest.json", "max_combine_workers", 1),
            "frozen combine workers": lambda root: self._change_json(root / "frozen-inputs.json", "max_combine_workers", 1),
            "bundle combine workers": lambda root: self._change_json(root / "bundle-manifest.json", "max_combine_workers", 1),
            "cluster combine workers": lambda root: self._change_nested_json(root / "generated-public/cluster.json", ("limits", "max_combine_workers"), 1),
            "remote combine workers": lambda root: self._change_json(root / "generated-public/remote-eval.json", "max_combine_workers", 1),
            "scenario combine workers": lambda root: self._change_json(next(root.glob("scenarios/**/manifest.json")), "max_combine_workers", 1),
            "run combine workers": lambda root: self._change_csv_field(next(root.glob("scenarios/**/run_measurements.csv")), "max_combine_workers", "1"),
            "run effective combine workers": lambda root: self._change_csv_field(next(root.glob("scenarios/**/run_measurements.csv")), "effective_combine_workers", "1"),
            "node combine workers": lambda root: self._change_csv_field(next(root.glob("scenarios/**/node_measurements.csv")), "max_combine_workers", "1"),
            "node effective combine workers": lambda root: self._change_csv_field(next(root.glob("scenarios/**/node_measurements.csv")), "effective_combine_workers", "1"),
        }
        for name, mutate in mutations.items():
            with self.subTest(name=name):
                root = self.make_phase("extension-pilot", attempts=30, blocks_override=3,
                                       warmups_override=5, stream_mode="persistent-lanes",
                                       topology="three-region", nodes=4, batches=(512,))
                try:
                    mutate(root)
                    with self.assertRaisesRegex(ValueError, "combine worker"):
                        artifacts.assert_final_phase(root, "three-region", "extension-pilot")
                finally:
                    shutil.rmtree(root)

    def test_final_batch512_rejects_decode_worker_provenance_drift(self):
        mutations = {
            "final manifest decode workers": lambda root: self._change_json(root / "manifest.json", "max_decode_workers", 1),
            "frozen decode workers": lambda root: self._change_json(root / "frozen-inputs.json", "max_decode_workers", 1),
            "bundle decode workers": lambda root: self._change_json(root / "bundle-manifest.json", "max_decode_workers", 1),
            "cluster decode workers": lambda root: self._change_nested_json(root / "generated-public/cluster.json", ("limits", "max_decode_workers"), 1),
            "remote decode workers": lambda root: self._change_json(root / "generated-public/remote-eval.json", "max_decode_workers", 1),
            "scenario decode workers": lambda root: self._change_json(next(root.glob("scenarios/**/manifest.json")), "max_decode_workers", 1),
            "run decode workers": lambda root: self._change_csv_field(next(root.glob("scenarios/**/run_measurements.csv")), "max_decode_workers", "1"),
            "run effective decode workers": lambda root: self._change_csv_field(next(root.glob("scenarios/**/run_measurements.csv")), "effective_decode_workers", "1"),
            "node decode workers": lambda root: self._change_csv_field(next(root.glob("scenarios/**/node_measurements.csv")), "max_decode_workers", "1"),
            "node effective decode workers": lambda root: self._change_csv_field(next(root.glob("scenarios/**/node_measurements.csv")), "effective_decode_workers", "1"),
        }
        for name, mutate in mutations.items():
            with self.subTest(name=name):
                root = self.make_phase("extension-pilot", attempts=30, blocks_override=3,
                                       warmups_override=5, stream_mode="persistent-lanes",
                                       topology="three-region", nodes=4, batches=(512,), decode_workers=2)
                try:
                    mutate(root)
                    with self.assertRaisesRegex(ValueError, "decode worker"):
                        artifacts.assert_final_phase(root, "three-region", "extension-pilot")
                finally:
                    shutil.rmtree(root)

    def test_final_rejects_noninteger_decode_worker_values(self):
        mutations = {
            "final manifest null": lambda root: self._change_json(root / "manifest.json", "max_decode_workers", None),
            "frozen false": lambda root: self._change_json(root / "frozen-inputs.json", "max_decode_workers", False),
            "bundle null": lambda root: self._change_json(root / "bundle-manifest.json", "max_decode_workers", None),
            "cluster false": lambda root: self._change_nested_json(root / "generated-public/cluster.json", ("limits", "max_decode_workers"), False),
            "remote null": lambda root: self._change_json(root / "generated-public/remote-eval.json", "max_decode_workers", None),
            "scenario false": lambda root: self._change_json(next(root.glob("scenarios/**/manifest.json")), "max_decode_workers", False),
        }
        for name, mutate in mutations.items():
            with self.subTest(name=name):
                root = self.make_phase("extension-pilot", attempts=30, blocks_override=3,
                                       warmups_override=5, stream_mode="persistent-lanes",
                                       topology="three-region", nodes=4, batches=(512,), decode_workers=2)
                try:
                    mutate(root)
                    with self.assertRaisesRegex(ValueError, "decode worker"):
                        artifacts.assert_final_phase(root, "three-region", "extension-pilot")
                finally:
                    shutil.rmtree(root)

    def test_final_rejects_missing_bundle_for_nondefault_decode_workers(self):
        root = self.make_phase("extension-pilot", attempts=30, blocks_override=3,
                               warmups_override=5, stream_mode="persistent-lanes",
                               nodes=10, batches=(128,), decode_workers=2)
        (root / "bundle-manifest.json").unlink()

        with self.assertRaisesRegex(ValueError, "decode worker provenance is missing"):
            artifacts.assert_final_phase(root, "same-az", "extension-pilot")

    def test_final_rejects_incomplete_or_detached_node_measurements(self):
        def missing(root):
            path = next(root.glob("scenarios/**/node_measurements.csv"))
            rows = artifacts.read_csv(path)
            artifacts.write_csv(path, rows[1:], list(rows[0]))

        def header_only(root):
            path = next(root.glob("scenarios/**/node_measurements.csv"))
            rows = artifacts.read_csv(path)
            path.write_text(",".join(rows[0]) + "\n", encoding="utf-8")

        def duplicate(root):
            path = next(root.glob("scenarios/**/node_measurements.csv"))
            rows = artifacts.read_csv(path)
            artifacts.write_csv(path, rows + [dict(rows[0])], list(rows[0]))

        def detached(root):
            path = next(root.glob("scenarios/**/node_measurements.csv"))
            rows = artifacts.read_csv(path)
            rows[0]["run_id"] = "detached-run"
            artifacts.write_csv(path, rows, list(rows[0]))

        for name, mutate in {
            "missing": missing,
            "header-only": header_only,
            "duplicate": duplicate,
            "detached": detached,
        }.items():
            with self.subTest(name=name):
                root = self.make_phase("extension-pilot", attempts=30, blocks_override=3,
                                       warmups_override=5, stream_mode="persistent-lanes",
                                       topology="three-region", nodes=4, batches=(512,), decode_workers=2)
                try:
                    mutate(root)
                    with self.assertRaisesRegex(ValueError, "node measurement"):
                        artifacts.assert_final_phase(root, "three-region", "extension-pilot")
                finally:
                    shutil.rmtree(root)

    def test_final_extension_rejects_non_candidate_stream_mode(self):
        root = self.make_phase("extension-pilot", attempts=30, blocks_override=3,
                               warmups_override=5, stream_mode="fresh",
                               nodes=10, batches=(128,))

        with self.assertRaisesRegex(ValueError, "extension phase requires trace-off persistent-lanes"):
            artifacts.assert_final_phase(root, "same-az", "extension-pilot")

    def test_final_v3_diagnostic_rejects_out_of_scope_shapes(self):
        cases = (
            ("same-AZ", {"phase": "latency", "attempts": 30, "blocks_override": 3,
                         "warmups_override": 5, "stream_mode": "persistent", "topology": "same-az"},
             "same-az", "latency"),
            ("fresh", {"phase": "latency", "attempts": 30, "blocks_override": 3,
                       "warmups_override": 5, "stream_mode": "fresh", "topology": "three-region"},
             "three-region", "latency"),
            ("readiness", {"stream_mode": "persistent-lanes", "topology": "three-region",
                           "phase": "readiness-pilot", "attempts": 3, "blocks_override": 1,
                           "warmups_override": 1}, "three-region", "readiness-pilot"),
        )
        for name, options, expected_topology, expected_phase in cases:
            with self.subTest(name=name):
                root = self.make_phase(**options)
                self.add_acs_trace_artifacts(root, "bloc-acs-trace/v3")
                try:
                    with self.assertRaisesRegex(ValueError, "v3 diagnostic is restricted"):
                        artifacts.assert_final_phase(root, expected_topology, expected_phase)
                finally:
                    shutil.rmtree(root)

    def test_final_v3_diagnostic_rejects_n7(self):
        root = self.make_phase("latency", attempts=30, blocks_override=3, warmups_override=5,
                               stream_mode="persistent-lanes", topology="three-region")
        self.add_acs_trace_artifacts(root, "bloc-acs-trace/v3")
        manifest = json.loads((root / "manifest.json").read_text(encoding="utf-8"))
        manifest["node_count"] = 7
        artifacts.write_json(root / "manifest.json", manifest)

        with self.assertRaisesRegex(ValueError, "v3 diagnostic is restricted"):
            artifacts.assert_final_phase(root, "three-region", "latency")

    def test_final_persistent_lanes_diagnostic_rejects_v2_trace(self):
        root = self.make_phase("latency", attempts=30, blocks_override=3, warmups_override=5,
                               stream_mode="persistent-lanes")
        self.add_acs_trace_artifacts(root, "bloc-acs-trace/v2")

        with self.assertRaisesRegex(ValueError, "persistent-lanes stream mode requires ACS trace schema"):
            artifacts.assert_final_phase(root, "same-az", "latency")

    def test_final_v3_diagnostic_rejects_unfinalized_transport(self):
        root = self.make_phase("latency", attempts=30, blocks_override=3, warmups_override=5,
                               stream_mode="persistent-lanes", topology="three-region")
        self.add_acs_trace_artifacts(root, "bloc-acs-trace/v3")
        trace_path = next(root.glob("scenarios/**/acs_trace.jsonl"))
        records = [json.loads(line) for line in trace_path.read_text(encoding="utf-8").splitlines()]
        records[0]["transport"]["finalized"] = False
        trace_path.write_text("".join(json.dumps(record) + "\n" for record in records), encoding="utf-8")

        with self.assertRaisesRegex(ValueError, "not sealed and finalized"):
            artifacts.assert_final_phase(root, "three-region", "latency")

    def test_final_v3_diagnostic_rejects_unbalanced_message_lifecycle(self):
        root = self.make_phase("latency", attempts=30, blocks_override=3, warmups_override=5,
                               stream_mode="persistent-lanes", topology="three-region")
        self.add_acs_trace_artifacts(root, "bloc-acs-trace/v3")
        trace_path = next(root.glob("scenarios/**/acs_trace.jsonl"))
        records = [json.loads(line) for line in trace_path.read_text(encoding="utf-8").splitlines()]
        records[0]["messages"][0]["trace"]["terminal_count"] = 1
        trace_path.write_text("".join(json.dumps(record) + "\n" for record in records), encoding="utf-8")
        node_path = next(root.glob("scenarios/**/node_measurements.csv"))
        node_rows = artifacts.read_csv(node_path)
        node_rows[0]["acs_terminal_sends"] = "1"
        artifacts.write_csv(node_path, node_rows, list(node_rows[0]))

        with self.assertRaisesRegex(ValueError, "scheduled count"):
            artifacts.assert_final_phase(root, "three-region", "latency")

    def test_final_v3_diagnostic_rejects_csv_transport_summary_drift(self):
        mutations = {
            "sealed": ("acs_trace_sealed", "false"),
            "finalized": ("acs_trace_finalized", "false"),
            "scheduled": ("acs_scheduled_sends", "3"),
            "terminal": ("acs_terminal_sends", "3"),
            "pending": ("acs_pending_at_decision", "1"),
        }
        for name, (field, value) in mutations.items():
            with self.subTest(name=name):
                root = self.make_phase("latency", attempts=30, blocks_override=3, warmups_override=5,
                                       stream_mode="persistent-lanes", topology="three-region")
                self.add_acs_trace_artifacts(root, "bloc-acs-trace/v3")
                try:
                    path = next(root.glob("scenarios/**/node_measurements.csv"))
                    rows = artifacts.read_csv(path)
                    rows[0][field] = value
                    artifacts.write_csv(path, rows, list(rows[0]))
                    with self.assertRaisesRegex(ValueError, "aggregate/detail ACS transport mismatch"):
                        artifacts.assert_final_phase(root, "three-region", "latency")
                finally:
                    shutil.rmtree(root)

    def test_final_v3_diagnostic_rejects_coordinated_negative_counters(self):
        root = self.make_phase("latency", attempts=30, blocks_override=3, warmups_override=5,
                               stream_mode="persistent-lanes", topology="three-region")
        self.add_acs_trace_artifacts(root, "bloc-acs-trace/v3")
        trace_path = next(root.glob("scenarios/**/acs_trace.jsonl"))
        records = [json.loads(line) for line in trace_path.read_text(encoding="utf-8").splitlines()]
        trace = records[0]["messages"][0]["trace"]
        trace.update(outbound_count=-1, send_count=-1, send_failure_count=3,
                     stream_open_count=0, stream_reuse_count=-1)
        for phase in ("encode", "queue_wait", "stream_open", "write", "finalize"):
            trace[phase]["count"] = -1
        trace_path.write_text("".join(json.dumps(record) + "\n" for record in records), encoding="utf-8")

        node_path = next(root.glob("scenarios/**/node_measurements.csv"))
        node_rows = artifacts.read_csv(node_path)
        node_rows[0].update(acs_outbound_messages="-1", acs_send_count="-1", acs_send_failures="3",
                            acs_stream_open_count="0", acs_stream_reuse_count="-1")
        artifacts.write_csv(node_path, node_rows, list(node_rows[0]))

        with self.assertRaisesRegex(ValueError, "nonnegative integer ACS transport counter"):
            artifacts.assert_final_phase(root, "three-region", "latency")

    def test_final_v3_diagnostic_requires_integer_counters(self):
        for name, value in (("fractional", -0.5), ("boolean", False)):
            with self.subTest(name=name):
                root = self.make_phase("latency", attempts=30, blocks_override=3, warmups_override=5,
                                       stream_mode="persistent-lanes", topology="three-region")
                self.add_acs_trace_artifacts(root, "bloc-acs-trace/v3")
                try:
                    trace_path = next(root.glob("scenarios/**/acs_trace.jsonl"))
                    records = [json.loads(line) for line in trace_path.read_text(encoding="utf-8").splitlines()]
                    trace = records[0]["messages"][0]["trace"]
                    trace.update(outbound_count=value, send_count=value, send_failure_count=2,
                                 stream_open_count=0, stream_reuse_count=value)
                    for phase in ("encode", "queue_wait", "stream_open", "write", "finalize"):
                        trace[phase]["count"] = value
                    trace_path.write_text(
                        "".join(json.dumps(record) + "\n" for record in records), encoding="utf-8"
                    )

                    node_path = next(root.glob("scenarios/**/node_measurements.csv"))
                    node_rows = artifacts.read_csv(node_path)
                    node_rows[0].update(acs_outbound_messages="0", acs_send_count="0", acs_send_failures="2",
                                        acs_stream_open_count="0", acs_stream_reuse_count="0")
                    artifacts.write_csv(node_path, node_rows, list(node_rows[0]))

                    with self.assertRaisesRegex(ValueError, "nonnegative integer ACS transport counter"):
                        artifacts.assert_final_phase(root, "three-region", "latency")
                finally:
                    shutil.rmtree(root)

    def test_final_diagnostic_rejects_unbalanced_measurement_blocks(self):
        root = self.make_phase("latency", attempts=30, blocks_override=3, warmups_override=5,
                               stream_mode="persistent-lanes", topology="three-region")
        self.add_acs_trace_artifacts(root, "bloc-acs-trace/v3")
        path = next(root.glob("scenarios/**/run_measurements.csv"))
        rows = artifacts.read_csv(path)
        batch_rows = [row for row in rows if row["batch_size"] == "8"]
        for index, row in enumerate([*batch_rows[10:19], *batch_rows[20:29]], 1):
            row["measurement_block"] = "1"
            row["run_id"] = f"moved-{index:03d}-b8"
        artifacts.write_csv(path, rows, list(rows[0]))

        with self.assertRaisesRegex(ValueError, "measurement blocks are not balanced"):
            artifacts.assert_final_phase(root, "three-region", "latency")

    def test_final_persistent_stream_diagnostic_rejects_v1_trace(self):
        root = self.make_phase("latency", attempts=30, blocks_override=3, warmups_override=5,
                               stream_mode="persistent")
        self.add_acs_trace_artifacts(root, "bloc-acs-trace/v1")

        with self.assertRaisesRegex(ValueError, "persistent stream mode requires ACS trace schema"):
            artifacts.assert_final_phase(root, "same-az", "latency")

    def test_final_phase_rejects_stream_mode_provenance_drift(self):
        mutations = {
            "missing phase": lambda root: self._remove_json_key(root / "manifest.json", "stream_mode"),
            "phase": lambda root: self._change_json(root / "manifest.json", "stream_mode", "fresh"),
            "cluster": lambda root: self._change_cluster_mode(root, "fresh"),
            "remote": lambda root: self._change_json(root / "generated-public/remote-eval.json", "stream_mode", "fresh"),
            "evaluator": lambda root: self._change_json(next(root.glob("scenarios/**/manifest.json")), "stream_mode", "fresh"),
            "run": lambda root: self._change_csv_mode(next(root.glob("scenarios/**/run_measurements.csv")), "fresh"),
            "node": lambda root: self._change_csv_mode(next(root.glob("scenarios/**/node_measurements.csv")), "fresh"),
        }
        for name, mutate in mutations.items():
            with self.subTest(name=name):
                candidate = self.root / "latency"
                if candidate.exists():
                    shutil.rmtree(candidate)
                root = self.make_phase("latency", attempts=30, blocks_override=3, warmups_override=5,
                                       stream_mode="persistent")
                self.add_acs_trace_artifacts(root, "bloc-acs-trace/v2")
                try:
                    mutate(root)
                    with self.assertRaisesRegex(ValueError, "stream mode"):
                        artifacts.assert_final_phase(root, "same-az", "latency")
                finally:
                    shutil.rmtree(root)

    @staticmethod
    def _change_json(path, key, value):
        payload = json.loads(path.read_text(encoding="utf-8"))
        payload[key] = value
        artifacts.write_json(path, payload)

    @staticmethod
    def _change_nested_json(path, keys, value):
        payload = json.loads(path.read_text(encoding="utf-8"))
        target = payload
        for key in keys[:-1]:
            target = target[key]
        target[keys[-1]] = value
        artifacts.write_json(path, payload)

    @staticmethod
    def _change_csv_field(path, field, value):
        rows = artifacts.read_csv(path)
        rows[0][field] = value
        artifacts.write_csv(path, rows, list(rows[0]))

    @staticmethod
    def _remove_json_key(path, key):
        payload = json.loads(path.read_text(encoding="utf-8"))
        payload.pop(key, None)
        artifacts.write_json(path, payload)

    def test_final_persistent_stream_diagnostic_rejects_v1_v2_mixing(self):
        root = self.make_phase("latency", attempts=30, blocks_override=3, warmups_override=5,
                               stream_mode="persistent")
        self.add_acs_trace_artifacts(root, "bloc-acs-trace/v2")
        evaluator = next(root.glob("scenarios/**/manifest.json"))
        self._change_json(evaluator, "acs_trace_schema", "bloc-acs-trace/v1")

        with self.assertRaisesRegex(ValueError, "ACS trace schema mismatch"):
            artifacts.assert_final_phase(root, "same-az", "latency")

    @staticmethod
    def _change_cluster_mode(root, value):
        path = root / "generated-public/cluster.json"
        payload = json.loads(path.read_text(encoding="utf-8"))
        payload["network"]["stream_mode"] = value
        artifacts.write_json(path, payload)

    @staticmethod
    def _change_csv_mode(path, value):
        rows = artifacts.read_csv(path)
        rows[0]["stream_mode"] = value
        artifacts.write_csv(path, rows, list(rows[0]))

    def test_final_diagnostic_phase_rejects_missing_node_trace(self):
        root = self.make_phase()
        self.add_acs_trace_artifacts(root)
        path = next(root.glob("scenarios/**/acs_trace.jsonl"))
        lines = path.read_text(encoding="utf-8").splitlines()
        path.write_text("\n".join(lines[:-1]) + "\n", encoding="utf-8")

        with self.assertRaisesRegex(ValueError, "missing node trace"):
            artifacts.assert_final_phase(root, "same-az", "readiness-pilot")

    def test_final_diagnostic_phase_rejects_duplicate_trace_key(self):
        root = self.make_phase()
        self.add_acs_trace_artifacts(root)
        path = next(root.glob("scenarios/**/acs_trace.jsonl"))
        lines = path.read_text(encoding="utf-8").splitlines()
        path.write_text("\n".join([*lines, lines[0]]) + "\n", encoding="utf-8")

        with self.assertRaisesRegex(ValueError, "duplicate ACS trace key"):
            artifacts.assert_final_phase(root, "same-az", "readiness-pilot")

    def test_final_diagnostic_phase_rejects_unknown_trace_schema(self):
        root = self.make_phase()
        self.add_acs_trace_artifacts(root)
        manifest = json.loads((root / "manifest.json").read_text(encoding="utf-8"))
        manifest["acs_trace_schema"] = "bloc-acs-trace/v999"
        artifacts.write_json(root / "manifest.json", manifest)

        with self.assertRaisesRegex(ValueError, "unsupported ACS trace schema"):
            artifacts.assert_final_phase(root, "same-az", "readiness-pilot")

    def test_final_diagnostic_phase_rejects_corrupt_trace_details(self):
        root = self.make_phase()
        self.add_acs_trace_artifacts(root)
        path = next(root.glob("scenarios/**/acs_trace.jsonl"))
        original = path.read_text(encoding="utf-8").splitlines()

        def negative_offset(record):
            record["aggregate"]["core_decision"]["offset_us"] = -1

        def impossible_order(record):
            record["aggregate"]["core_decision"]["offset_us"] = 11

        def unknown_proposer(record):
            record["rbc"].append({"proposer_id": 99, "trace": {}})

        def missing_subtype(record):
            record["messages"] = record["messages"][:-1]

        def mismatched_count(record):
            record["messages"][0]["trace"]["inbound_count"] = 2

        for name, mutate, message in (
            ("negative offset", negative_offset, "negative ACS trace offset"),
            ("impossible order", impossible_order, "core decision occurs after"),
            ("unknown proposer", unknown_proposer, "proposer membership"),
            ("missing subtype", missing_subtype, "message subtypes"),
            ("mismatched count", mismatched_count, "aggregate/detail"),
        ):
            with self.subTest(name=name):
                record = json.loads(original[0])
                mutate(record)
                changed = [json.dumps(record, separators=(",", ":")), *original[1:]]
                path.write_text("\n".join(changed) + "\n", encoding="utf-8")
                with self.assertRaisesRegex(ValueError, message):
                    artifacts.assert_final_phase(root, "same-az", "readiness-pilot")
        path.write_text("\n".join(original) + "\n", encoding="utf-8")

    def test_final_phase_accepts_run_ids_scoped_to_measurement_block(self):
        root = self.make_phase("latency", attempts=1000)
        artifacts.assert_final_phase(root, "same-az", "latency")
        path = next(root.glob("scenarios/**/run_measurements.csv"))
        rows = artifacts.read_csv(path)
        first = next(row for row in rows if row["batch_size"] == "8" and row["measurement_block"] == "1")
        second = next(
            row for row in rows
            if row["batch_size"] == "8" and row["measurement_block"] == "1" and row is not first
        )
        second["run_id"] = first["run_id"]
        artifacts.write_csv(path, rows)
        with self.assertRaisesRegex(ValueError, "retained attempts"):
            artifacts.assert_final_phase(root, "same-az", "latency")

    def test_final_resource_phase_merges_exact_segments_and_generates_summaries(self):
        root = self.make_phase("resource", attempts=1000)
        self.add_resource_segments(root)

        artifacts.finalize_final_resource_artifacts(root)
        artifacts.assert_final_phase(root, "same-az", "resource")

        self.assertEqual(len(artifacts.read_csv(root / "resource_timeseries.csv")), 4 * 10 * 3 * 4)
        self.assertEqual(len(artifacts.read_csv(root / "resource-segment-summary.csv")), 4 * 10 * 3 + 10 * 3)
        self.assertEqual(len(artifacts.read_csv(root / "resource-summary.csv")), 4 * 3 + 3)
        scenarios = {row["scenario"] for row in artifacts.read_csv(root / "resource-summary.csv")}
        self.assertEqual(scenarios, {"n4-b8", "n4-b32", "n4-b128"})

    def test_final_resource_phase_rejects_missing_segment_before_acceptance(self):
        root = self.make_phase("resource", attempts=1000)
        self.add_resource_segments(root)
        (root / "logs/node-3/resources/node-3-block-10-batch-128.csv").unlink()

        with self.assertRaisesRegex(ValueError, "resource segment set"):
            artifacts.finalize_final_resource_artifacts(root)

    def test_final_resource_phase_rejects_wrong_operator_region(self):
        root = self.make_phase("resource", attempts=1000)
        self.add_resource_segments(root)
        path = root / "logs/node-2/resources/node-2-block-4-batch-32.csv"
        rows = artifacts.read_csv(path)
        rows[0]["region"] = "eu-west-1"
        artifacts.write_csv(path, rows, artifacts.RESOURCE_TIMESERIES_FIELDS)

        with self.assertRaisesRegex(ValueError, "metadata mismatch"):
            artifacts.finalize_final_resource_artifacts(root)

    def test_final_resource_phase_does_not_accept_manifest_only(self):
        root = self.make_phase("resource", attempts=1000)
        with self.assertRaisesRegex((OSError, ValueError), "resource"):
            artifacts.assert_final_phase(root, "same-az", "resource")

    def test_final_phase_rejects_identity_count_and_phase_mutations(self):
        for field, value, message in (
            ("source_sha", "bad", "source"), ("bloc_image", "latest", "image"),
            ("repetitions", 2, "repetitions"), ("sampler", "on", "sampler"),
        ):
            with self.subTest(field=field):
                root = self.make_phase() if not (self.root / "readiness-pilot").exists() else self.root / "readiness-pilot"
                manifest = json.loads((root / "manifest.json").read_text())
                original = manifest[field]; manifest[field] = value; artifacts.write_json(root / "manifest.json", manifest)
                with self.assertRaisesRegex(ValueError, message):
                    artifacts.assert_final_phase(root, "same-az", "readiness-pilot")
                manifest[field] = original; artifacts.write_json(root / "manifest.json", manifest)

    def test_final_phase_rejects_wrong_selected_count_and_secret_leak(self):
        root = self.make_phase()
        path = next(root.glob("scenarios/**/run_measurements.csv")); rows = artifacts.read_csv(path)
        rows[0]["selected_ciphertexts"] = "7"; artifacts.write_csv(path, rows)
        with self.assertRaisesRegex(ValueError, "selected"):
            artifacts.assert_final_phase(root, "same-az", "readiness-pilot")
        rows[0]["selected_ciphertexts"] = "8"; artifacts.write_csv(path, rows)
        (root / "operator-0.json").write_text("secret")
        with self.assertRaisesRegex(ValueError, "secret"):
            artifacts.assert_final_phase(root, "same-az", "readiness-pilot")

    def test_final_cleanup_requires_successful_empty_categories_and_state(self):
        path = self.root / "cleanup.json"
        artifacts.write_json(path, {"regions": {"us-east-1": {
            "query_succeeded": True, "instances": [], "volumes": [], "vpcs": [],
            "subnets": [], "security_groups": [], "route_tables": [], "key_pairs": [],
            "peering_connections": [],
        }}, "iam": {"query_succeeded": True, "roles": [], "instance_profiles": []}, "terraform_state": []})
        artifacts.assert_final_cleanup(path, ["us-east-1"])
        payload = json.loads(path.read_text()); payload["regions"]["us-east-1"]["volumes"] = ["vol-1"]
        artifacts.write_json(path, payload)
        with self.assertRaisesRegex(ValueError, "volumes"):
            artifacts.assert_final_cleanup(path, ["us-east-1"])

        payload["regions"]["us-east-1"]["volumes"] = []
        payload["regions"]["us-east-1"].pop("peering_connections")
        artifacts.write_json(path, payload)
        with self.assertRaisesRegex(ValueError, "peering_connections"):
            artifacts.assert_final_cleanup(path, ["us-east-1"])


if __name__ == "__main__":
    unittest.main()
