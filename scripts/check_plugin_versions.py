#!/usr/bin/env python3
"""检查 reference 插件不可变版本纪律。

规则：在 PR/功能分支相对 base 的 diff 中，只要插件自身源码或共享 pluginapi
发生变化，对应插件的 manifest version 就必须相对 base 提升。pluginapi 会被
编译进所有 reference 插件，因此它的变化视为影响全部插件。
"""

import argparse
import json
from pathlib import Path
import subprocess
import sys


def run_git(repo, args, check=True):
    proc = subprocess.run(["git", "-C", str(repo)] + args, text=True, encoding="utf-8", errors="replace", stdout=subprocess.PIPE, stderr=subprocess.PIPE)
    if check and proc.returncode != 0:
        raise SystemExit(f"git {' '.join(args)} failed: {proc.stderr.strip()}")
    return proc.stdout


def manifest_from_text(text, source):
    try:
        value = json.loads(text)
    except Exception as exc:
        raise SystemExit(f"{source} 不是合法 JSON: {exc}")
    return value


def current_manifest(path):
    return manifest_from_text(path.read_text(encoding="utf-8"), str(path))


def base_manifest(repo, base, rel):
    proc = subprocess.run(["git", "-C", str(repo), "show", f"{base}:{rel}"], text=True, encoding="utf-8", errors="replace", stdout=subprocess.PIPE, stderr=subprocess.PIPE)
    if proc.returncode != 0:
        return None
    return manifest_from_text(proc.stdout, f"{base}:{rel}")


def semver_parts(version):
    text = str(version)
    core_pre = text.split("+", 1)[0]
    core, _, pre = core_pre.partition("-")
    try:
        nums = tuple(int(part) for part in core.split("."))
    except ValueError:
        return None
    if len(nums) != 3:
        return None
    return nums, pre


def compare_prerelease(left, right):
    if left == right:
        return 0
    if left == "":
        return 1
    if right == "":
        return -1
    a = left.split(".")
    b = right.split(".")
    for i in range(max(len(a), len(b))):
        if i >= len(a):
            return -1
        if i >= len(b):
            return 1
        x, y = a[i], b[i]
        xnum = x.isdigit()
        ynum = y.isdigit()
        if xnum and ynum:
            xi, yi = int(x), int(y)
            if xi != yi:
                return 1 if xi > yi else -1
        elif xnum != ynum:
            return -1 if xnum else 1
        elif x != y:
            return 1 if x > y else -1
    return 0


def semver_compare(left, right):
    a = semver_parts(left)
    b = semver_parts(right)
    if a is None or b is None:
        raise SystemExit(f"无法比较语义化版本: {left!r} / {right!r}")
    if a[0] != b[0]:
        return 1 if a[0] > b[0] else -1
    return compare_prerelease(a[1], b[1])


def main():
    parser = argparse.ArgumentParser()
    parser.add_argument("--repo", default=".")
    parser.add_argument("--base", default="origin/main")
    args = parser.parse_args()
    repo = Path(args.repo).resolve()
    diff = run_git(repo, ["diff", "--name-only", f"{args.base}...HEAD"]).splitlines()
    if not diff:
        print("插件版本检查通过：相对 base 无 diff")
        return
    plugin_api_changed = any(path == "pluginapi" or path.startswith("pluginapi/") for path in diff)
    failures = []
    for manifest_path in sorted((repo / "plugins").glob("*/plugin.json")):
        plugin_dir = manifest_path.parent
        rel_dir = plugin_dir.relative_to(repo).as_posix()
        own_changed = any(path == rel_dir or path.startswith(rel_dir + "/") for path in diff)
        if not own_changed and not plugin_api_changed:
            continue
        current = current_manifest(manifest_path)
        rel_manifest = (Path(rel_dir) / "plugin.json").as_posix()
        base = base_manifest(repo, args.base, rel_manifest)
        if base is None:
            continue
        if semver_compare(current.get("version"), base.get("version")) <= 0:
            reason = "pluginapi 变化" if plugin_api_changed and not own_changed else "插件目录变化"
            failures.append(f"{rel_dir}: {reason}但 version 未提升（base={base.get('version')} current={current.get('version')}）")
    if failures:
        print("插件不可变版本检查失败：", file=sys.stderr)
        for item in failures:
            print("- " + item, file=sys.stderr)
        print("插件包是不可变 artifact；任何影响 artifact 的变更都必须提升 plugin.json version，并以新版本目录发布。", file=sys.stderr)
        raise SystemExit(1)
    print("插件不可变版本检查通过")


if __name__ == "__main__":
    main()
