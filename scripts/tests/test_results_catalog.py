import importlib.util
import json
import tempfile
import unittest
from pathlib import Path


ROOT = Path(__file__).resolve().parents[2]
SPEC = importlib.util.spec_from_file_location("results_catalog", ROOT / "scripts/results_catalog.py")
catalog = importlib.util.module_from_spec(SPEC)
assert SPEC.loader
SPEC.loader.exec_module(catalog)


class ResultsCatalogTest(unittest.TestCase):
    def setUp(self):
        self.temp = tempfile.TemporaryDirectory(prefix="bloc catalog ")
        self.root = Path(self.temp.name)

    def tearDown(self):
        self.temp.cleanup()

    def campaign(self, root, name, status="complete"):
        path = root / "ec2" / name
        path.mkdir(parents=True)
        (path / "manifest.json").write_text(json.dumps({
            "status": status, "source_sha": "abc123", "node_count": 4,
            "batches": [512], "max_combine_workers": 4, "max_decode_workers": 4,
        }))
        (path / "checksums.sha256").write_text("sample manifest\n")
        return path

    def test_nested_campaigns_and_private_material_are_indexed_without_copying(self):
        root = self.root / "results"
        accepted = self.campaign(root, "bloc-ec2-i38-n4")
        secret = accepted / "secrets/operator-0.json"
        secret.parent.mkdir()
        secret.write_text("PRIVATE_VALUE_DO_NOT_COPY")
        state = accepted / "generated-public/terraform/terraform.tfstate"
        state.parent.mkdir(parents=True)
        state.write_text("{}")
        rejected = self.campaign(root, "bloc-ec2-i38-n7", status="invalid")
        nested = root / "local/parallel-decode/campaign-1"
        nested.mkdir(parents=True)
        (nested / "campaign-contract.json").write_text(json.dumps({"source_sha": "local123"}))
        (nested / "manifest.json").write_text(json.dumps({"scope": "local-only"}))
        before = secret.read_bytes()

        rows = catalog.write_catalog([("current", root)], root / "catalog")
        self.assertEqual(len(rows), 3)
        by_path = {row["path"]: row for row in rows}
        first = by_path["ec2/bloc-ec2-i38-n4"]
        self.assertEqual(first["kind"], "campaign")
        self.assertEqual(first["recorded_status"], "complete")
        self.assertEqual(first["issue"], "38")
        self.assertEqual(first["batch_sizes"], "512")
        self.assertEqual(first["source_sha"], "abc123")
        self.assertTrue(first["contains_private_material"])
        self.assertTrue(first["contains_terraform_state"])
        self.assertEqual(by_path["ec2/bloc-ec2-i38-n7"]["recorded_status"], "invalid")
        self.assertEqual(by_path["local/parallel-decode/campaign-1"]["source_sha"], "local123")
        self.assertEqual(secret.read_bytes(), before)
        for output in (root / "catalog/catalog.json", root / "catalog/catalog.csv", root / "catalog/INDEX.md"):
            self.assertNotIn("PRIVATE_VALUE_DO_NOT_COPY", output.read_text())
            self.assertNotIn("accepted", output.read_text())
        self.assertTrue(rejected.exists())
        self.assertEqual(len(catalog.write_catalog([("current", root)], root / "catalog")), 3)

    def test_private_root_is_not_descended_into(self):
        root = self.root / "results"
        private = root / "private/campaign-1/secrets"
        private.mkdir(parents=True)
        (private / "operator-0.json").write_text("key material")
        rows = catalog.catalog([("here", root)], root / "catalog")
        self.assertEqual(len(rows), 1)
        self.assertEqual(rows[0]["path"], "private/campaign-1")
        self.assertEqual(rows[0]["kind"], "private-bundle")
        self.assertTrue(rows[0]["contains_private_material"])

    def test_archived_worktree_results_are_indexed_without_source_tree(self):
        root = self.root / "results"
        snapshot = root / "worktrees/issue-30-snapshot"
        self.campaign(snapshot / "results", "bloc-ec2-i30-n4")
        (snapshot / "bloc-node/internal").mkdir(parents=True)
        (snapshot / "bloc-node/internal/source.go").write_text("package internal")
        rows = catalog.catalog([("archive", root)], root / "catalog")
        self.assertEqual(len(rows), 1)
        self.assertEqual(rows[0]["path"],
                         "worktrees/issue-30-snapshot/results/ec2/bloc-ec2-i30-n4")
        self.assertEqual(rows[0]["environment"], "ec2")
        self.assertEqual(rows[0]["issue"], "30")

    def test_duplicate_manifest_locations_are_not_treated_as_verified_artifacts(self):
        left, right = self.root / "left", self.root / "right"
        self.campaign(left, "bloc-ec2-i33-n4")
        self.campaign(right, "bloc-ec2-i33-n4")
        output = self.root / "catalog"
        first = catalog.write_catalog([("left", left), ("right", right)], output)
        self.assertEqual([row["matching_manifest_locations"] for row in first], [2, 2])
        self.assertIn("do not verify", json.loads((output / "catalog.json").read_text())["notes"])
        before = (output / "catalog.json").read_bytes()
        index_before = (output / "INDEX.md").read_bytes()
        catalog.write_catalog([("left", left), ("right", right)], output)
        self.assertEqual((output / "catalog.json").read_bytes(), before)
        self.assertEqual((output / "INDEX.md").read_bytes(), index_before)

    def test_symlink_is_listed_without_traversing_target(self):
        root, outside = self.root / "results", self.root / "outside"
        root.mkdir()
        outside.mkdir()
        (outside / "manifest.json").write_text(json.dumps({"status": "complete"}))
        (root / "external").symlink_to(outside, target_is_directory=True)
        rows = catalog.catalog([("here", root)], self.root / "catalog")
        self.assertEqual(len(rows), 1)
        self.assertTrue(rows[0]["is_symlink"])
        self.assertEqual(rows[0]["recorded_status"], "")

    def test_duplicate_roots_and_labels_fail(self):
        one, two = self.root / "one", self.root / "two"
        one.mkdir(); two.mkdir()
        with self.assertRaisesRegex(ValueError, "labels"):
            catalog.catalog([("x", one), ("x", two)], self.root / "out")
        with self.assertRaisesRegex(ValueError, "distinct"):
            catalog.catalog([("x", one), ("y", one)], self.root / "out")


if __name__ == "__main__":
    unittest.main()
