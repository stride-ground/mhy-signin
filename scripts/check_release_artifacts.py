#!/usr/bin/env python3
"""独立复核 package_release.py 生成的发布 artifact。"""

import argparse
import hashlib
import json
from pathlib import Path
import tarfile


def fail(message):
    raise SystemExit("check_release_artifacts: " + message)


def sha256_bytes(data):
    return hashlib.sha256(data).hexdigest()


def sha256_file(path):
    h = hashlib.sha256()
    with open(path, "rb") as f:
        for chunk in iter(lambda: f.read(1024 * 1024), b""):
            h.update(chunk)
    return h.hexdigest()


def read_member(tf, name):
    try:
        return tf.extractfile(name).read()
    except Exception:
        fail(f"tar member missing or unreadable: {name}")


def check_plugin_tar(path, record):
    prefix = f"plus/{'games' if record['kind'] == 'game.cn' else record['kind']}/{record['plugin_id']}/{record['version']}"
    with tarfile.open(path, "r:gz") as tf:
        names = set(tf.getnames())
        if f"{prefix}/plugin.json" not in names:
            fail(f"{path.name} missing {prefix}/plugin.json")
        manifest = json.loads(read_member(tf, f"{prefix}/plugin.json").decode("utf-8"))
        entry = manifest.get("entry", {})
        if set(entry) != {"linux/amd64"}:
            fail(f"{path.name} entry is not linux/amd64-only")
        entry_name = entry.get("linux/amd64")
        if not entry_name or "/" in entry_name or "\\" in entry_name:
            fail(f"{path.name} has invalid linux/amd64 entry name")
        entry_member = f"{prefix}/{entry_name}"
        if entry_member not in names:
            fail(f"{path.name} missing {entry_member}")
        binary = read_member(tf, entry_member)
        digest = sha256_bytes(binary)
        if manifest.get("sha256", {}).get("linux/amd64") != digest:
            fail(f"{path.name} manifest sha256 does not match entry artifact")
        if digest != record.get("entry_sha256"):
            fail(f"{path.name} entry sha256 does not match release manifest")
        info = tf.getmember(entry_member)
        if not info.mode & 0o111:
            fail(f"{path.name} plugin entry is not executable")


def check_host_tar(path, full):
    with tarfile.open(path, "r:gz") as tf:
        names = set(tf.getnames())
        for required in ("mhy-signin", "static", ".env.example", "docs/DEPLOYMENT.md", "VERSION"):
            if required not in names:
                fail(f"{path.name} missing {required}")
        has_plus = any(name == "plus" or name.startswith("plus/") for name in names)
        if full and not has_plus:
            fail(f"{path.name} is full bundle but has no plus/ tree")
        if not full and has_plus:
            fail(f"{path.name} is host-only bundle but contains plus/ tree")


def check_full_plugins(path, record):
    with tarfile.open(path, "r:gz") as tf:
        names = set(tf.getnames())
        for plugin in record.get("plugins", []):
            kind = plugin["kind"]
            prefix = f"plus/{'games' if kind == 'game.cn' else kind}/{plugin['plugin_id']}/{plugin['version']}"
            if f"{prefix}/plugin.json" not in names:
                fail(f"{path.name} missing bundled plugin {plugin['plugin_id']}@{plugin['version']}")
            manifest = json.loads(read_member(tf, f"{prefix}/plugin.json").decode("utf-8"))
            entry_name = manifest.get("entry", {}).get("linux/amd64")
            if not entry_name or f"{prefix}/{entry_name}" not in names:
                fail(f"{path.name} missing bundled plugin entry for {plugin['plugin_id']}")
            binary = read_member(tf, f"{prefix}/{entry_name}")
            if manifest.get("sha256", {}).get("linux/amd64") != sha256_bytes(binary):
                fail(f"{path.name} bundled plugin hash mismatch for {plugin['plugin_id']}")


def main():
    parser = argparse.ArgumentParser()
    parser.add_argument("directory")
    args = parser.parse_args()
    root = Path(args.directory)
    metadata_path = root / "release-manifest.json"
    sums_path = root / "SHA256SUMS.txt"
    if not metadata_path.exists() or not sums_path.exists():
        fail("release-manifest.json or SHA256SUMS.txt missing")
    metadata = json.loads(metadata_path.read_text(encoding="utf-8"))
    artifacts = metadata.get("artifacts", [])
    if not artifacts:
        fail("no artifacts in release manifest")
    expected_sums = {}
    for record in artifacts:
        path = root / record["file"]
        if not path.exists():
            fail(f"artifact missing: {record['file']}")
        digest = sha256_file(path)
        if digest != record.get("sha256"):
            fail(f"artifact sha256 mismatch: {record['file']}")
        if path.stat().st_size != record.get("size"):
            fail(f"artifact size mismatch: {record['file']}")
        expected_sums[record["file"]] = digest
        companion = root / (record["file"] + ".sha256")
        if not companion.exists() or companion.read_text(encoding="utf-8").strip() != f"{digest}  {record['file']}":
            fail(f"per-artifact checksum missing or mismatch: {companion.name}")
        if record["type"] == "plugin":
            check_plugin_tar(path, record)
        elif record["type"] == "host":
            check_host_tar(path, full=False)
        elif record["type"] == "full":
            check_host_tar(path, full=True)
            check_full_plugins(path, record)
        else:
            fail(f"unknown artifact type {record['type']}")
    actual_sums = {}
    for line in sums_path.read_text(encoding="utf-8").splitlines():
        digest, filename = line.split(None, 1)
        actual_sums[filename.strip()] = digest.strip()
    if actual_sums != expected_sums:
        fail("SHA256SUMS.txt does not match artifact metadata")
    print(f"发布 artifact 复核通过：{len(artifacts)} 个文件")


if __name__ == "__main__":
    main()
