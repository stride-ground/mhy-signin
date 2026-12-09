#!/usr/bin/env python3
"""mhy-signin git worktree 并行开发辅助工具。

权威流程见 docs/WORKTREE.md。脚本只处理本地 worktree 布局、创建、同步和
push 前 freshness 检查；不执行 push、PR、merge 到 main 或分支删除。
"""

from __future__ import annotations

import argparse
import os
import re
import subprocess
import sys
from pathlib import Path

if hasattr(sys.stdout, "reconfigure"):
    sys.stdout.reconfigure(encoding="utf-8")
if hasattr(sys.stderr, "reconfigure"):
    sys.stderr.reconfigure(encoding="utf-8")

BRANCH_RE = re.compile(r"^(feat|fix|docs|chore|ci)/[a-z0-9][a-z0-9._-]{0,80}$")
ORIGIN_MAIN = "refs/remotes/origin/main"


class WorktreeError(RuntimeError):
    pass


def run_git(repo: Path, *args: str, check: bool = True) -> subprocess.CompletedProcess[str]:
    result = subprocess.run(
        ["git", *args],
        cwd=repo,
        text=True,
        encoding="utf-8",
        errors="replace",
        stdout=subprocess.PIPE,
        stderr=subprocess.PIPE,
    )
    if check and result.returncode != 0:
        detail = (result.stderr or result.stdout).strip()
        raise WorktreeError(f"git {' '.join(args)} 失败：{detail}")
    return result


def git_stdout(repo: Path, *args: str) -> str:
    return run_git(repo, *args).stdout.strip()


def repo_root_from_cwd() -> Path:
    try:
        return Path(git_stdout(Path.cwd(), "rev-parse", "--show-toplevel")).resolve()
    except (OSError, WorktreeError) as exc:
        raise WorktreeError(f"当前目录不在 git 工作区内：{exc}") from exc


def main_checkout_root(repo: Path) -> Path:
    common = git_stdout(repo, "rev-parse", "--path-format=absolute", "--git-common-dir")
    common_path = Path(common).resolve()
    if common_path.name != ".git":
        raise WorktreeError(
            "当前仓库看起来像 bare/common-git-dir 布局；本 helper 只支持"
            "普通主工作区 + linked worktrees 布局"
        )
    return common_path.parent.resolve()


def canonical_root(repo: Path) -> Path:
    main_root = main_checkout_root(repo)
    return (main_root.parent / f"{main_root.name}-worktrees").resolve()


def validate_branch(repo: Path, branch: str) -> None:
    if not BRANCH_RE.fullmatch(branch):
        raise WorktreeError(
            f"分支名 `{branch}` 不符合 worktree 约定；应为 "
            "feat|fix|docs|chore|ci/<scope>，scope 只含小写字母、数字、`.`、`_`、`-`"
        )
    result = run_git(repo, "check-ref-format", "--branch", branch, check=False)
    if result.returncode != 0:
        detail = (result.stderr or result.stdout).strip()
        raise WorktreeError(f"分支名 `{branch}` 不是合法 git branch：{detail}")


def worktree_dir_name(branch: str) -> str:
    branch_type, scope = branch.split("/", 1)
    return f"{branch_type}--{scope}"


def norm_path(path: Path) -> str:
    return os.path.normcase(os.path.normpath(str(path.resolve())))


def ref_exists(repo: Path, ref: str) -> bool:
    return run_git(repo, "show-ref", "--verify", "--quiet", ref, check=False).returncode == 0


def current_branch(repo: Path) -> str:
    branch = git_stdout(repo, "branch", "--show-current")
    if not branch:
        raise WorktreeError("当前处于 detached HEAD；worktree 并行开发必须使用短期分支")
    return branch


def ensure_clean(repo: Path) -> None:
    status = git_stdout(repo, "status", "--porcelain")
    if status:
        raise WorktreeError("工作区或暂存区不干净；请先提交、移出未跟踪文件或恢复后再同步/检查")


def fetch_origin(repo: Path) -> None:
    run_git(repo, "fetch", "origin")


def require_origin_main(repo: Path) -> None:
    if not ref_exists(repo, ORIGIN_MAIN):
        raise WorktreeError("缺少 refs/remotes/origin/main；请先执行 git fetch origin")


def layout_facts(repo: Path) -> tuple[Path, Path, str, Path]:
    branch = current_branch(repo)
    validate_branch(repo, branch)
    wt_root = canonical_root(repo)
    expected = (wt_root / worktree_dir_name(branch)).resolve()
    return wt_root, expected, branch, repo.resolve()


def ensure_current_layout(repo: Path) -> tuple[Path, Path, str, Path]:
    branch = current_branch(repo)
    if branch == "main":
        raise WorktreeError("main 只能在主工作区作为基准；不得在 main 上执行并行开发 push 检查")
    wt_root, expected, branch, actual = layout_facts(repo)
    try:
        actual.relative_to(wt_root)
    except ValueError as exc:
        raise WorktreeError(f"当前工作区 `{actual}` 不在 canonical worktree 根目录 `{wt_root}` 内") from exc
    if norm_path(actual) != norm_path(expected):
        raise WorktreeError(
            f"当前分支 `{branch}` 应使用工作区 `{expected}`，实际为 `{actual}`；"
            "请按 docs/WORKTREE.md 的命名契约重建或移动"
        )
    return wt_root, expected, branch, actual


def upstream_ref(repo: Path) -> str | None:
    result = run_git(
        repo,
        "rev-parse",
        "--abbrev-ref",
        "--symbolic-full-name",
        "@{u}",
        check=False,
    )
    if result.returncode != 0:
        return None
    return result.stdout.strip() or None


def cmd_root(_args: argparse.Namespace) -> int:
    repo = repo_root_from_cwd()
    main_root = main_checkout_root(repo)
    wt_root = canonical_root(repo)
    print(f"主工作区：{main_root}")
    print(f"canonical worktree 根目录：{wt_root}")
    print(f"根目录存在：{'是' if wt_root.is_dir() else '否'}")
    return 0


def cmd_list(_args: argparse.Namespace) -> int:
    repo = repo_root_from_cwd()
    main_root = main_checkout_root(repo)
    wt_root = canonical_root(repo)
    print(f"canonical worktree 根目录：{wt_root}")
    result = run_git(repo, "worktree", "list", "--porcelain")
    entries: list[dict[str, str]] = []
    current: dict[str, str] = {}
    for line in result.stdout.splitlines() + [""]:
        if not line:
            if current:
                entries.append(current)
                current = {}
            continue
        key, _, value = line.partition(" ")
        current[key] = value
    for entry in entries:
        raw_path = entry.get("worktree", "")
        path = Path(raw_path).resolve()
        branch = entry.get("branch", "<detached>").replace("refs/heads/", "")
        if norm_path(path) == norm_path(main_root):
            role = "main-checkout"
        else:
            try:
                path.relative_to(wt_root)
                role = "linked-managed"
            except ValueError:
                role = "linked-outside-root"
        print(f"{role:20s} {branch:40s} {path}")
    return 0


def cmd_create(args: argparse.Namespace) -> int:
    repo = repo_root_from_cwd()
    branch = args.branch
    validate_branch(repo, branch)
    wt_root = canonical_root(repo)
    target = (wt_root / worktree_dir_name(branch)).resolve()

    if ref_exists(repo, f"refs/heads/{branch}"):
        raise WorktreeError(f"本地分支 `{branch}` 已存在；本命令只创建新分支 worktree")
    if target.exists():
        raise WorktreeError(f"目标目录已存在：{target}；不要覆盖或复用未知目录")

    if not args.no_fetch:
        fetch_origin(repo)
    require_origin_main(repo)
    if ref_exists(repo, f"refs/remotes/origin/{branch}"):
        raise WorktreeError(f"远端分支 `origin/{branch}` 已存在；不要重复创建同名短期分支")

    wt_root.mkdir(parents=True, exist_ok=True)
    run_git(repo, "worktree", "add", "--no-track", "-b", branch, str(target), "origin/main")
    print(f"已创建 worktree：{target}")
    print(f"分支：{branch}（基点 origin/main，未设置 upstream）")
    print("下一步：进入该目录工作；push 前执行 python scripts/worktree.py sync && python scripts/worktree.py check")
    return 0


def cmd_sync(args: argparse.Namespace) -> int:
    repo = repo_root_from_cwd()
    ensure_current_layout(repo)
    ensure_clean(repo)
    if not args.no_fetch:
        fetch_origin(repo)
    require_origin_main(repo)

    branch = current_branch(repo)
    remote_branch_exists = ref_exists(repo, f"refs/remotes/origin/{branch}")
    if remote_branch_exists:
        command = ("merge", "--no-edit", "origin/main")
        strategy = "merge（远端分支已存在，避免改写已推送历史）"
    else:
        command = ("rebase", "origin/main")
        strategy = "rebase（远端分支尚不存在，本地未推送提交保持线性）"

    print(f"同步策略：{strategy}")
    result = run_git(repo, *command, check=False)
    if result.stdout.strip():
        print(result.stdout.strip())
    if result.returncode != 0:
        if result.stderr.strip():
            print(result.stderr.strip(), file=sys.stderr)
        print(
            "同步暂停：请先解决冲突；rebase 用 git add + git rebase --continue，"
            "merge 用 git add + git merge --continue；放弃本次同步可用对应 --abort。",
            file=sys.stderr,
        )
        return result.returncode
    print("同步完成；重新运行项目验证后，再执行 python scripts/worktree.py check")
    return 0


def cmd_check(args: argparse.Namespace) -> int:
    repo = repo_root_from_cwd()
    _wt_root, _expected, branch, _actual = ensure_current_layout(repo)
    ensure_clean(repo)

    upstream = upstream_ref(repo)
    if upstream in {"main", "refs/heads/main", "origin/main", "refs/remotes/origin/main"}:
        raise WorktreeError(f"分支 `{branch}` 不得跟踪 main；请执行 git branch --unset-upstream {branch}")

    if not args.no_fetch:
        fetch_origin(repo)
    require_origin_main(repo)

    ancestor = run_git(repo, "merge-base", "--is-ancestor", "origin/main", "HEAD", check=False)
    if ancestor.returncode != 0:
        raise WorktreeError(
            "`origin/main` 不是当前 HEAD 的 ancestor；说明 main 已前进或分支未同步。"
            "请先执行 python scripts/worktree.py sync，解决冲突并重新验证后再 push"
        )

    print("worktree push 前检查通过")
    print(f"- 分支：{branch}")
    print("- 工作区位于 canonical root 且命名匹配")
    print("- 工作区干净")
    print("- 分支未跟踪 origin/main")
    print("- origin/main 是 HEAD 的 ancestor")
    if args.no_fetch:
        print("- 注意：本次使用 --no-fetch，只检查了本地已抓取的 origin/main")
    return 0


def build_parser() -> argparse.ArgumentParser:
    parser = argparse.ArgumentParser(description=__doc__)
    subparsers = parser.add_subparsers(dest="command", required=True)

    root_parser = subparsers.add_parser("root", help="显示主工作区和 canonical worktree 根目录")
    root_parser.set_defaults(func=cmd_root)

    list_parser = subparsers.add_parser("list", help="列出 worktree 并标记是否在 canonical root 内")
    list_parser.set_defaults(func=cmd_list)

    create_parser = subparsers.add_parser("create", help="从最新 origin/main 创建新分支 worktree")
    create_parser.add_argument("branch", help="新短期分支，如 docs/worktree-governance")
    create_parser.add_argument("--no-fetch", action="store_true", help="不执行 git fetch origin（仅离线/调试使用）")
    create_parser.set_defaults(func=cmd_create)

    sync_parser = subparsers.add_parser("sync", help="把当前 worktree 分支同步到最新 origin/main")
    sync_parser.add_argument("--no-fetch", action="store_true", help="不执行 git fetch origin（仅离线/调试使用）")
    sync_parser.set_defaults(func=cmd_sync)

    check_parser = subparsers.add_parser("check", help="push 前检查布局、清洁状态和 origin/main freshness")
    check_parser.add_argument("--no-fetch", action="store_true", help="不执行 git fetch origin（仅离线/调试使用）")
    check_parser.set_defaults(func=cmd_check)
    return parser


def main() -> int:
    parser = build_parser()
    args = parser.parse_args()
    try:
        return int(args.func(args))
    except WorktreeError as exc:
        print(f"worktree 检查/操作失败：{exc}", file=sys.stderr)
        return 1
    except OSError as exc:
        print(f"worktree 检查/操作失败：{exc}", file=sys.stderr)
        return 1


if __name__ == "__main__":
    sys.exit(main())
