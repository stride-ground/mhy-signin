#!/usr/bin/env python3
"""检查 Markdown 本地相对链接是否存在。"""
from __future__ import annotations

import argparse
import re
from pathlib import Path
from urllib.parse import unquote

LINK_RE = re.compile(r"(?<!!)\[[^\]]*\]\(([^)]+)\)")
SKIP_PREFIXES = ("http://", "https://", "mailto:", "tel:")
DEFAULT_EXCLUDES = {".git", "node_modules", ".venv", "venv", "dist", "build", "__pycache__"}


def excluded(rel: Path, patterns: list[str]) -> bool:
    posix = rel.as_posix()
    for pattern in patterns:
        if rel.match(pattern) or posix.startswith(pattern.rstrip("/**") + "/"):
            return True
    return False


def iter_markdown(root: Path, patterns: list[str]) -> list[Path]:
    result = []
    for path in root.rglob("*.md"):
        rel = path.relative_to(root)
        if any(part in DEFAULT_EXCLUDES for part in rel.parts):
            continue
        if excluded(rel, patterns):
            continue
        result.append(path)
    return sorted(result)


def clean_target(raw: str) -> str | None:
    target = raw.strip()
    if not target or target.startswith("#"):
        return None
    if target.startswith("<") and target.endswith(">"):
        target = target[1:-1]
    target = target.split()[0]
    if target.startswith(SKIP_PREFIXES):
        return None
    target = target.split("#", 1)[0]
    if not target:
        return None
    return unquote(target)


def scan(root: Path, exclude_patterns: list[str] | None = None) -> list[str]:
    errors: list[str] = []
    for md in iter_markdown(root, exclude_patterns or []):
        try:
            text = md.read_text(encoding="utf-8")
        except UnicodeDecodeError:
            continue
        for lineno, line in enumerate(text.splitlines(), 1):
            for match in LINK_RE.finditer(line):
                target = clean_target(match.group(1))
                if target is None:
                    continue
                candidate = (md.parent / target).resolve()
                if not candidate.exists():
                    errors.append(f"{md.relative_to(root)}:{lineno}: 缺失本地链接 {target}")
    return errors


def main() -> int:
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("root", nargs="?", default=".")
    parser.add_argument("--exclude", action="append", default=[], help="排除的 glob，例如 skill/*/assets/**；可重复")
    args = parser.parse_args()
    root = Path(args.root).resolve()
    errors = scan(root, args.exclude)
    if errors:
        print("Markdown 本地链接检查失败：")
        print("\n".join(errors))
        return 1
    print("Markdown 本地链接检查通过")
    return 0


if __name__ == "__main__":
    raise SystemExit(main())
