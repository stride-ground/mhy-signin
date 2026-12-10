#!/usr/bin/env python3
"""构建宿主与 reference 签到插件的发布 artifact。

输出形态与 docs/RELEASE.md 对齐：
- 宿主-only 包；
- full 包（宿主 + 当前仓库全部 reference 插件）；
- 每个插件独立分发的 plus/ 布局包；
- SHA256SUMS.txt 与 release-manifest.json。

脚本总是从当前工作区源码重新构建，不复用旧二进制，保证 full 包携带的是该提交中的最新 reference 插件。
"""

import argparse
import hashlib
import json
import os
from pathlib import Path
import re
import shutil
import subprocess
import tarfile

SEMVER = re.compile(r"^(0|[1-9][0-9]*)\.(0|[1-9][0-9]*)\.(0|[1-9][0-9]*)(?:-[0-9A-Za-z.-]+)?(?:\+[0-9A-Za-z.-]+)?$")
PLUGIN_ID = re.compile(r"^[a-z0-9._-]+$")
HEX64 = re.compile(r"^[0-9a-f]{64}$")


def fail(message):
    raise SystemExit("package_release: " + message)


def sha256_file(path):
    h = hashlib.sha256()
    with open(path, "rb") as f:
        for chunk in iter(lambda: f.read(1024 * 1024), b""):
            h.update(chunk)
    return h.hexdigest()


def read_json(path):
    try:
        return json.loads(path.read_text(encoding="utf-8"))
    except Exception as exc:
        fail(f"invalid json {path}: {exc}")


def validate_source_manifest(path):
    manifest = read_json(path)
    required = [
        "manifest_version", "id", "kind", "name", "version", "plugin_api",
        "entry", "sha256", "credential_schema", "credential_requires",
        "network_hosts", "capabilities",
    ]
    missing = [key for key in required if key not in manifest]
    if missing:
        fail(f"{path} missing required fields: {', '.join(missing)}")
    if manifest["manifest_version"] != 1 or manifest["plugin_api"] != 1:
        fail(f"{path} unsupported manifest/plugin api")
    if not PLUGIN_ID.match(str(manifest["id"])):
        fail(f"{path} invalid plugin id")
    if manifest["kind"] not in ("bbs", "game.cn"):
        fail(f"{path} unsupported kind {manifest['kind']!r}")
    if not SEMVER.match(str(manifest["version"])):
        fail(f"{path} invalid semver version")
    entry = manifest["entry"]
    digest = manifest["sha256"]
    if not isinstance(entry, dict) or not isinstance(digest, dict):
        fail(f"{path} entry/sha256 must be objects")
    if "linux/amd64" not in entry:
        fail(f"{path} missing linux/amd64 entry")
    if set(entry) != set(digest):
        fail(f"{path} entry and sha256 platform keys differ")
    for platform, filename in entry.items():
        filename = str(filename)
        if Path(filename).name != filename or "/" in filename or "\\" in filename:
            fail(f"{path} entry for {platform} must be a single relative filename")
        value = str(digest.get(platform, ""))
        if not HEX64.match(value):
            fail(f"{path} sha256 for {platform} is not 64 lowercase hex")
        if value != "0" * 64:
            fail(f"{path} source sha256 for {platform} must be the zero placeholder; release packaging writes real artifact hashes")
    return manifest


def discover_plugins(repo):
    roots = sorted((repo / "plugins").glob("*/plugin.json"))
    if not roots:
        fail("no reference plugins found")
    plugins = []
    seen = set()
    for path in roots:
        manifest = validate_source_manifest(path)
        key = (manifest["kind"], manifest["id"])
        if key in seen:
            fail(f"duplicate reference plugin {key}")
        seen.add(key)
        plugins.append({
            "source": path.parent,
            "manifest": manifest,
            "id": manifest["id"],
            "kind": manifest["kind"],
            "version": manifest["version"],
        })
    return plugins


def kind_dir(kind):
    return "games" if kind == "game.cn" else kind


def run_go_build(repo, package, output):
    output.parent.mkdir(parents=True, exist_ok=True)
    env = os.environ.copy()
    env.update({"GOOS": "linux", "GOARCH": "amd64", "CGO_ENABLED": "0"})
    cmd = ["go", "build", "-o", str(output), package]
    proc = subprocess.run(cmd, cwd=str(repo), env=env, text=True, stdout=subprocess.PIPE, stderr=subprocess.STDOUT)
    if proc.returncode != 0:
        fail(f"go build {package} failed:\n{proc.stdout}")


def copy_tree(src, dst):
    if not src.is_dir():
        fail(f"required directory missing: {src}")
    shutil.copytree(src, dst)


def write_json(path, value):
    path.write_text(json.dumps(value, ensure_ascii=False, indent=2, sort_keys=True) + "\n", encoding="utf-8")


def add_tree_to_tar(tf, root, arcroot):
    root = Path(root)
    paths = [root] + sorted(root.rglob("*"))
    for path in paths:
        arcname = Path(arcroot) / path.relative_to(root)
        tf.add(path, arcname=str(arcname).replace("\\", "/"), recursive=False)


def release_tarinfo(info):
    # Windows 文件系统不保留 Unix executable bit；发布物目标固定是 Linux/amd64，
    # 因此显式规范宿主与插件入口的 tar mode，避免跨平台构建时丢失执行位。
    if info.isfile() and (info.name.endswith("/mhy-signin") or info.name == "mhy-signin" or info.name.endswith("/plugin-linux-amd64")):
        info.mode = 0o755
    return info


def make_tar(root, output):
    output.parent.mkdir(parents=True, exist_ok=True)
    with tarfile.open(output, "w:gz") as tf:
        for path in [Path(root)] + sorted(Path(root).rglob("*")):
            arcname = Path(".") / path.relative_to(root)
            tf.add(path, arcname=str(arcname).replace("\\", "/"), recursive=False, filter=release_tarinfo)


def tar_names(path):
    with tarfile.open(path, "r:gz") as tf:
        return set(tf.getnames())


def package_plugin(repo, plugin, staging, artifacts, emit_artifact=True):
    manifest = plugin["manifest"]
    version = plugin["version"]
    package_root = staging / f"plugin-{plugin['id']}-{version}"
    install_dir = package_root / "plus" / kind_dir(plugin["kind"]) / plugin["id"] / version
    install_dir.mkdir(parents=True, exist_ok=True)
    binary = staging / "bin" / f"{plugin['id']}-linux-amd64"
    run_go_build(repo, "./plugins/" + plugin["source"].name, binary)
    entry_name = manifest["entry"]["linux/amd64"]
    entry_path = install_dir / entry_name
    shutil.copy2(binary, entry_path)
    entry_path.chmod(0o755)
    artifact_sha = sha256_file(entry_path)
    packaged_manifest = dict(manifest)
    packaged_manifest["entry"] = {"linux/amd64": entry_name}
    packaged_manifest["sha256"] = {"linux/amd64": artifact_sha}
    write_json(install_dir / "plugin.json", packaged_manifest)
    profile = plugin["source"] / "profile.json"
    if profile.exists():
        shutil.copy2(profile, install_dir / "profile.json")
    if artifact_sha == "0" * 64:
        fail(f"{plugin['id']} retained placeholder zero sha256")
    if not emit_artifact:
        return None
    name = f"{plugin['id']}-{version}-linux-amd64.tar.gz"
    tar_path = artifacts / name
    make_tar(package_root, tar_path)
    names = tar_names(tar_path)
    prefix = f"plus/{kind_dir(plugin['kind'])}/{plugin['id']}/{version}"
    for required in (prefix + "/plugin.json", prefix + "/" + entry_name):
        if required not in names:
            fail(f"{name} missing required member {required}")
    return {
        "type": "plugin",
        "file": name,
        "plugin_id": plugin["id"],
        "kind": plugin["kind"],
        "version": version,
        "entry_sha256": artifact_sha,
        "sha256": sha256_file(tar_path),
        "size": tar_path.stat().st_size,
    }


def host_base(repo, staging):
    root = staging / "host-base"
    if root.exists():
        return root
    root.mkdir(parents=True, exist_ok=True)
    binary = staging / "bin" / "mhy-signin-linux-amd64"
    if not binary.exists():
        run_go_build(repo, "./cmd/mhy-signin", binary)
    shutil.copy2(binary, root / "mhy-signin")
    (root / "mhy-signin").chmod(0o755)
    copy_tree(repo / "static", root / "static")
    for rel in (".env.example", "VERSION"):
        shutil.copy2(repo / rel, root / rel)
    (root / "docs").mkdir(exist_ok=True)
    shutil.copy2(repo / "docs" / "DEPLOYMENT.md", root / "docs" / "DEPLOYMENT.md")
    return root


def package_host_only(repo, version, staging, artifacts):
    root = staging / "host-only"
    shutil.copytree(host_base(repo, staging), root)
    name = f"mhy-signin-v{version}-linux-amd64.tar.gz"
    tar_path = artifacts / name
    make_tar(root, tar_path)
    names = tar_names(tar_path)
    if "mhy-signin" not in names or "static" not in names:
        fail(f"{name} missing host binary or static directory")
    if any("/plus/" in item or item.startswith("plus/") for item in names):
        fail(f"{name} unexpectedly contains plugin plus/ tree")
    return {"type": "host", "file": name, "host_version": version, "sha256": sha256_file(tar_path), "size": tar_path.stat().st_size}


def package_full(repo, version, plugins, staging, artifacts):
    root = staging / "host-full"
    shutil.copytree(host_base(repo, staging), root)
    for plugin in plugins:
        source = staging / f"plugin-{plugin['id']}-{plugin['version']}" / "plus"
        if not source.exists():
            fail(f"internal error: plugin staging missing for {plugin['id']}")
        shutil.copytree(source, root / "plus", dirs_exist_ok=True)
    manifest_copy = {
        "host_version": version,
        "plugins": [{"id": p["id"], "kind": p["kind"], "version": p["version"]} for p in plugins],
    }
    write_json(root / "plus" / "REFERENCE_PLUGINS.json", manifest_copy)
    name = f"mhy-signin-v{version}-linux-amd64-full.tar.gz"
    tar_path = artifacts / name
    make_tar(root, tar_path)
    names = tar_names(tar_path)
    if "mhy-signin" not in names or "static" not in names:
        fail(f"{name} missing host binary or static directory")
    for plugin in plugins:
        prefix = f"plus/{kind_dir(plugin['kind'])}/{plugin['id']}/{plugin['version']}"
        if prefix + "/plugin.json" not in names:
            fail(f"{name} missing latest reference plugin {plugin['id']}@{plugin['version']}")
    return {
        "type": "full",
        "file": name,
        "host_version": version,
        "plugins": [{"plugin_id": p["id"], "kind": p["kind"], "version": p["version"]} for p in plugins],
        "sha256": sha256_file(tar_path),
        "size": tar_path.stat().st_size,
    }


def main(argv=None):
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("--repo", default=".", help="repository root")
    parser.add_argument("--out", required=True, help="empty/nonexistent output directory")
    parser.add_argument("--mode", choices=("all", "plugins", "host", "full"), default="all")
    parser.add_argument("--host-version", help="host semver; defaults to VERSION")
    parser.add_argument("--keep-staging", action="store_true")
    args = parser.parse_args(argv)

    repo = Path(args.repo).resolve()
    if not (repo / "go.mod").exists():
        fail(f"not a repository root: {repo}")
    version = args.host_version or (repo / "VERSION").read_text(encoding="utf-8").strip()
    if not SEMVER.match(version):
        fail(f"invalid host version {version!r}")
    out = Path(args.out).resolve()
    if out.exists() and any(out.iterdir()):
        fail(f"output directory is not empty: {out}")
    out.mkdir(parents=True, exist_ok=True)
    staging = out / ".staging"
    artifacts = out
    staging.mkdir(parents=True, exist_ok=True)

    plugins = discover_plugins(repo)
    records = []
    try:
        # full 包必须与独立插件包同源同次构建；host-only 模式不构建/输出插件。
        if args.mode != "host":
            emit = args.mode in ("all", "plugins")
            plugin_records = [record for record in (package_plugin(repo, plugin, staging, artifacts, emit) for plugin in plugins) if record]
            if args.mode in ("all", "plugins"):
                records.extend(plugin_records)
        if args.mode in ("all", "host"):
            records.append(package_host_only(repo, version, staging, artifacts))
        if args.mode in ("all", "full"):
            records.append(package_full(repo, version, plugins, staging, artifacts))
    finally:
        if not args.keep_staging and staging.exists():
            shutil.rmtree(staging)

    if args.mode == "plugins":
        wanted = {"plugin"}
    elif args.mode == "host":
        wanted = {"host"}
    elif args.mode == "full":
        wanted = {"full"}
    else:
        wanted = {"plugin", "host", "full"}
    records = [record for record in records if record["type"] in wanted]
    if {record["type"] for record in records} != wanted:
        fail(f"artifact type set mismatch: expected {sorted(wanted)}")
    if "plugin" in wanted and len([r for r in records if r["type"] == "plugin"]) != len(plugins):
        fail("not all reference plugins were packaged")

    sums = "".join(f"{record['sha256']}  {record['file']}\n" for record in sorted(records, key=lambda item: item["file"]))
    (out / "SHA256SUMS.txt").write_text(sums, encoding="utf-8")
    for record in records:
        (out / (record["file"] + ".sha256")).write_text(record["sha256"] + "  " + record["file"] + chr(10), encoding="utf-8")
    metadata = {
        "host_version": version,
        "plugin_policy": "reference plugins are always rebuilt from this commit; full bundles include every discovered reference plugin",
        "artifacts": sorted(records, key=lambda item: item["file"]),
    }
    write_json(out / "release-manifest.json", metadata)
    print(json.dumps({"out": str(out), "artifacts": [r["file"] for r in metadata["artifacts"]]}, ensure_ascii=False, indent=2))


if __name__ == "__main__":
    main()
