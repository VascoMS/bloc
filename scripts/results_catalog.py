#!/usr/bin/env python3
"""Index local BLOC result directories without changing retained evidence."""

from __future__ import annotations

import argparse
import csv
import hashlib
import json
import os
import re
from collections import Counter
from pathlib import Path


REPO = Path(__file__).resolve().parents[1]
MARKERS = {
    "manifest.json", "checksums.sha256", "run_measurements.csv", "retained.txt",
    "bundle-manifest.json", "scenario_summary.json", "summary.csv", "REPORT.md",
}
PRIVATE_NAMES = {"secrets", "private-bundles", "generated-private"}
SKIP_DESCENT = {".terraform", "__pycache__", ".venv", "linux-gocache", "linux-gomod"}
CSV_FIELDS = (
    "root_label", "path", "environment", "kind", "recorded_status",
    "issue", "source_sha", "nodes", "batch_sizes", "combine_workers",
    "decode_workers", "checksum_manifest_sha256", "contains_private_material",
    "contains_terraform_state", "matching_manifest_locations", "is_symlink",
)


def parse_root(value: str) -> tuple[str, Path]:
    label, separator, path = value.partition("=")
    if not separator or not re.fullmatch(r"[a-z][a-z0-9-]*", label) or not path:
        raise argparse.ArgumentTypeError("--root must be LABEL=PATH with a lowercase label")
    root = Path(path).expanduser().resolve()
    if not root.is_dir():
        raise argparse.ArgumentTypeError(f"result root is not a directory: {root}")
    return label, root


def read_json(path: Path) -> dict:
    if not path.is_file():
        return {}
    try:
        payload = json.loads(path.read_text(encoding="utf-8-sig"))
    except (OSError, ValueError) as error:
        raise ValueError(f"invalid JSON in {path}: {error}") from error
    if not isinstance(payload, dict):
        raise ValueError(f"expected JSON object in {path}")
    return payload


def metadata(directory: Path) -> dict:
    manifest = read_json(directory / "manifest.json")
    contract = read_json(directory / "campaign-contract.json")
    nested = manifest.get("contract") if isinstance(manifest.get("contract"), dict) else {}
    sources = (manifest, nested, contract)

    def field(*names: str) -> str:
        for source in sources:
            for name in names:
                value = source.get(name)
                if value is None or isinstance(value, (dict, list)):
                    continue
                return str(value)
        return ""

    def list_field(*names: str) -> str:
        for source in sources:
            for name in names:
                value = source.get(name)
                if isinstance(value, list) and all(isinstance(item, (str, int)) for item in value):
                    return ",".join(str(item) for item in value)
                if isinstance(value, int):
                    return str(value)
        return ""

    return {
        "recorded_status": field("status"),
        "source_sha": field("source_sha", "source_commit", "git_commit"),
        "nodes": field("node_count", "nodes"),
        "batch_sizes": list_field("batches", "batch_sizes", "batch_size"),
        "combine_workers": field("max_combine_workers"),
        "decode_workers": field("max_decode_workers"),
    }


def classify(directory: Path, relative: Path) -> tuple[str, str]:
    parts = relative.parts
    root_categories = {"ec2", "local", "distributed", "analysis", "charts", "private",
                       "release-candidate", "final-evidence", "worktrees"}
    category = parts[0] if parts else ""
    if category == "worktrees" and "results" in parts:
        result_index = parts.index("results")
        category = parts[result_index + 1] if result_index + 1 < len(parts) else ""
    environment = category if category in root_categories else "legacy"
    names = {part.lower() for part in parts}
    files = {item.name for item in directory.iterdir()} if directory.is_dir() and not directory.is_symlink() else set()
    if environment == "private":
        kind = "private-bundle"
    elif "manifest.json" in files and ("checksums.sha256" in files or "scenarios" in files or "run_measurements.csv" in files):
        kind = "campaign"
    elif "bundle-manifest.json" in files or any("bundle" in part for part in names):
        kind = "private-bundle"
    elif "manifest.json" in files or "run_measurements.csv" in files:
        kind = "campaign"
    elif "retained.txt" in files:
        kind = "benchmark"
    elif "REPORT.md" in files:
        kind = "analysis"
    elif "summary.csv" in files or "scenario_summary.json" in files:
        kind = "evaluation"
    else:
        kind = "legacy-collection"
    return environment, kind


def sensitive_flags(directory: Path) -> tuple[bool, bool]:
    private = False
    terraform_state = False
    for current, dirs, files in os.walk(directory, followlinks=False):
        names = set(dirs)
        if names & PRIVATE_NAMES:
            private = True
        if any(name.endswith(".tfstate") or ".tfstate." in name for name in files):
            terraform_state = True
        if any(name.endswith(".pem") for name in files):
            private = True
        dirs[:] = [name for name in dirs if name not in SKIP_DESCENT and name not in PRIVATE_NAMES]
        if private and terraform_state:
            break
    return private, terraform_state


def candidate_directories(root: Path, output: Path):
    """Yield highest meaningful roots, descending only through collections."""
    output = output.resolve()

    def visit(directory: Path, depth: int):
        if directory.resolve() == output:
            return
        if directory.is_symlink():
            yield directory
            return
        names = {child.name for child in directory.iterdir()}
        if directory.name == "worktrees":
            for snapshot in sorted(directory.iterdir(), key=lambda p: p.name):
                if not snapshot.is_dir() or snapshot.is_symlink():
                    continue
                for relative in ("results", "bloc-node/results", "bte/btd-impl-main/results"):
                    nested_root = snapshot / relative
                    if nested_root.is_dir() and not nested_root.is_symlink():
                        for child in sorted(nested_root.iterdir(), key=lambda p: p.name):
                            if child.is_dir():
                                yield from visit(child, 1)
            return
        if names & MARKERS or depth >= 4 or directory.name == "private-bundles":
            yield directory
            return
        children = sorted((child for child in directory.iterdir()
                           if child.is_dir() and child.name not in SKIP_DESCENT | PRIVATE_NAMES),
                          key=lambda p: p.name)
        if not children:
            yield directory
        else:
            for child in children:
                yield from visit(child, depth + 1)

    for child in sorted((item for item in root.iterdir() if item.is_dir()), key=lambda p: p.name):
        yield from visit(child, 1)


def record(label: str, root: Path, directory: Path) -> dict:
    relative = directory.relative_to(root)
    issue_match = re.search(r"(?:^|[-/])(?:issue-?|i)(\d{1,3})(?:[-/]|$)", relative.as_posix())
    checksum = directory / "checksums.sha256"
    private, terraform_state = (False, False) if directory.is_symlink() else sensitive_flags(directory)
    environment, kind = classify(directory, relative)
    details = {} if directory.is_symlink() else metadata(directory)
    return {
        "root_label": label,
        "path": relative.as_posix(),
        "environment": environment,
        "kind": kind,
        "recorded_status": details.get("recorded_status", ""),
        "issue": issue_match.group(1) if issue_match else "",
        "source_sha": details.get("source_sha", ""),
        "nodes": details.get("nodes", ""),
        "batch_sizes": details.get("batch_sizes", ""),
        "combine_workers": details.get("combine_workers", ""),
        "decode_workers": details.get("decode_workers", ""),
        "checksum_manifest_sha256": hashlib.sha256(checksum.read_bytes()).hexdigest() if checksum.is_file() else "",
        "contains_private_material": private or kind == "private-bundle",
        "contains_terraform_state": terraform_state,
        "matching_manifest_locations": 0,
        "is_symlink": directory.is_symlink(),
    }


def catalog(roots: list[tuple[str, Path]], output: Path) -> list[dict]:
    if len({label for label, _ in roots}) != len(roots):
        raise ValueError("root labels must be unique")
    if len({path for _, path in roots}) != len(roots):
        raise ValueError("result roots must be distinct")
    entries = [record(label, root, directory)
               for label, root in roots for directory in candidate_directories(root, output)]
    entries.sort(key=lambda item: (item["root_label"], item["path"]))
    digest_counts: dict[str, int] = {}
    for entry in entries:
        digest = entry["checksum_manifest_sha256"]
        if digest:
            digest_counts[digest] = digest_counts.get(digest, 0) + 1
    for entry in entries:
        digest = entry["checksum_manifest_sha256"]
        entry["matching_manifest_locations"] = digest_counts[digest] if digest else 0
    return entries


def write_catalog(roots: list[tuple[str, Path]], output: Path) -> list[dict]:
    entries = catalog(roots, output)
    output.mkdir(parents=True, exist_ok=True)
    payload = {"schema_version": "bloc-results-catalog/v1",
               "notes": "Recorded status is runner metadata, not an evidence acceptance decision. Matching manifest hashes do not verify their referenced files.",
               "roots": [{"label": label, "path": str(path)} for label, path in roots],
               "artifacts": entries}
    json_tmp = output / ".catalog.json.tmp"
    csv_tmp = output / ".catalog.csv.tmp"
    index_tmp = output / ".INDEX.md.tmp"
    try:
        json_tmp.write_text(json.dumps(payload, indent=2, sort_keys=True) + "\n", encoding="utf-8")
        with csv_tmp.open("w", encoding="utf-8", newline="") as handle:
            writer = csv.DictWriter(handle, fieldnames=CSV_FIELDS, lineterminator="\n")
            writer.writeheader()
            writer.writerows(entries)
        environments = Counter(entry["environment"] for entry in entries)
        statuses = Counter(entry["recorded_status"] or "missing" for entry in entries)
        lines = ["# Local BLOC results index", "",
                 "Generated discovery metadata. Runner status is not evidence acceptance; manifest hashes do not verify referenced files. Do not publish this index without reviewing local paths and privacy flags.",
                 "", "## Roots", "", "| Label | Local path |", "|---|---|"]
        lines += [f"| {label} | `{path}` |" for label, path in roots]
        lines += ["", "## Inventory", "", f"- Artifact roots: {len(entries)}",
                  f"- With checksum manifests: {sum(bool(entry['checksum_manifest_sha256']) for entry in entries)}",
                  f"- Possible duplicate manifest locations: {sum(entry['matching_manifest_locations'] > 1 for entry in entries)}",
                  f"- Flagged for private material: {sum(entry['contains_private_material'] for entry in entries)}",
                  "- Environments: " + ", ".join(f"{name} {count}" for name, count in sorted(environments.items())),
                  "- Runner statuses: " + ", ".join(f"{name} {count}" for name, count in sorted(statuses.items())),
                  "", "## Artifact locations", "",
                  "| Root | Relative path | Type | Runner status | Issue | Manifest | Private |",
                  "|---|---|---|---|---:|---|---|"]
        for entry in entries:
            lines.append("| " + " | ".join((entry["root_label"], f"`{entry['path']}`",
                      entry["kind"], entry["recorded_status"] or "-", entry["issue"] or "-",
                      "yes" if entry["checksum_manifest_sha256"] else "-",
                      "yes" if entry["contains_private_material"] else "-")) + " |")
        index_tmp.write_text("\n".join(lines) + "\n", encoding="utf-8")
        json_tmp.replace(output / "catalog.json")
        csv_tmp.replace(output / "catalog.csv")
        index_tmp.replace(output / "INDEX.md")
    finally:
        json_tmp.unlink(missing_ok=True)
        csv_tmp.unlink(missing_ok=True)
        index_tmp.unlink(missing_ok=True)
    return entries


def main() -> None:
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("--root", action="append", type=parse_root, help="Result root as LABEL=PATH; repeat for each checkout/module")
    parser.add_argument("--output", type=Path, default=REPO / "results/catalog", help="Ignored output directory")
    args = parser.parse_args()
    roots = args.root or [("repo", REPO / "results"),
                          ("bloc-node", REPO / "bloc-node/results"),
                          ("bte", REPO / "bte/btd-impl-main/results")]
    roots = [(label, path.resolve()) for label, path in roots if path.is_dir()]
    if not roots:
        parser.error("no result roots exist")
    entries = write_catalog(roots, args.output.expanduser().resolve())
    print(f"Cataloged {len(entries)} artifact roots from {len(roots)} locations in {args.output}")
    print("Recorded status is not an acceptance verdict; verify each referenced artifact before citing it.")


if __name__ == "__main__":
    main()
