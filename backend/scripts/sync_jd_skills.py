#!/usr/bin/env python3
"""
京东种草 7 大核心技能双/三端同步与校验工具：
  仓内目标 A：backend/internal/server/builtin_skills/<skill>（随 Go 二进制 //go:embed 打包）
  仓内目标 B：backend/data/uploads/skills/<skill>（运行时技能目录）
  可选只读源：~/.gemini/config/skills/<skill>（仅传 --include-gemini 时纳入，绝不写入 ~/.gemini）
"""

from __future__ import annotations

import argparse
import hashlib
import shutil
import sys
from pathlib import Path

SKILLS = [
    "jd-smart-image-filter",
    "wupin-duoshitu",
    "jd-seed-copywriting",
    "jd-graphic-prompt-orchestrator",
    "jd-video-prompt-orchestrator",
    "jd-seed-asset-distiller",
    "photographer-composition",
]

SKIP_DIR_NAMES = {
    "__pycache__",
    ".pytest_cache",
    ".mypy_cache",
    ".ruff_cache",
    ".git",
    "node_modules",
    ".venv",
    "venv",
}

SKIP_PREFIXES = ("._", ".DS_Store")
SKIP_SUFFIXES = (".pyc", ".pyo", "_bin")


def _should_skip_rel(rel: Path, include_tests: bool = False) -> bool:
    parts = rel.parts
    for p in parts:
        if p in SKIP_DIR_NAMES or any(p.startswith(pfx) for pfx in SKIP_PREFIXES):
            return True
    if not include_tests and parts and parts[0] == "tests":
        return True
    name = rel.name
    if any(name.endswith(sfx) for sfx in SKIP_SUFFIXES):
        return True
    if rel.as_posix().startswith("tests/") and not include_tests:
        return True
    return False


def _collect_files(root: Path, include_tests: bool = False) -> dict[str, Path]:
    files: dict[str, Path] = {}
    if not root.is_dir():
        return files
    for p in sorted(root.rglob("*")):
        if not p.is_file():
            continue
        rel = p.relative_to(root)
        if _should_skip_rel(rel, include_tests=include_tests):
            continue
        files[rel.as_posix()] = p
    return files


def _sha256_file(path: Path) -> str:
    return hashlib.sha256(path.read_bytes()).hexdigest()


def _sync_dir(src_root: Path, dst_root: Path, include_tests: bool = False) -> tuple[int, int]:
    src_files = _collect_files(src_root, include_tests=include_tests)
    dst_files = _collect_files(dst_root, include_tests=True)

    copied = 0
    removed = 0

    for rel_str, src_path in src_files.items():
        dst_path = dst_root / rel_str
        dst_path.parent.mkdir(parents=True, exist_ok=True)
        if not dst_path.is_file() or _sha256_file(src_path) != _sha256_file(dst_path):
            shutil.copy2(src_path, dst_path)
            copied += 1

    for rel_str, dst_path in dst_files.items():
        if rel_str not in src_files:
            dst_path.unlink(missing_ok=True)
            removed += 1

    # 主动清理目标端可能残留的 __pycache__ / .pyc / .pyo / .DS_Store / ._* 与空子目录
    if dst_root.is_dir():
        for p in sorted(dst_root.rglob("*"), reverse=True):
            try:
                if p.is_file() or p.is_symlink():
                    rel = p.relative_to(dst_root)
                    if _should_skip_rel(rel, include_tests=False) and (
                        any(part in SKIP_DIR_NAMES for part in rel.parts)
                        or any(p.name.startswith(pfx) for pfx in SKIP_PREFIXES)
                        or any(p.name.endswith(sfx) for sfx in SKIP_SUFFIXES)
                    ):
                        p.unlink(missing_ok=True)
                        removed += 1
                elif p.is_dir():
                    if p.name in SKIP_DIR_NAMES:
                        shutil.rmtree(p, ignore_errors=True)
                        removed += 1
                    elif not any(p.iterdir()):
                        p.rmdir()
            except OSError:
                pass
    return copied, removed


def main() -> int:
    parser = argparse.ArgumentParser(description="仓内双目录 / 三端同步并校验京东种草 7 大核心技能（以 builtin_skills 为 Git 唯一真源）")
    parser.add_argument("--check", action="store_true", help="仅校验文件与 SHA256 是否完全一致")
    parser.add_argument(
        "--include-gemini",
        action="store_true",
        help="将 --source-root（默认 ~/.gemini/config/skills）纳入三端对比（--check）或作为只读来源同步至仓内",
    )
    parser.add_argument(
        "--sync-to-gemini",
        action="store_true",
        help="以仓内 builtin_skills 为唯一真源，同步更新 uploads/skills 与 --source-root（显式传参才写入 ~/.gemini）",
    )
    parser.add_argument(
        "--source-root",
        default=str(Path.home() / ".gemini" / "config" / "skills"),
        help="宿主技能目录（默认 ~/.gemini/config/skills）",
    )
    args = parser.parse_args()

    backend_dir = Path(__file__).resolve().parent.parent
    src_base = Path(args.source_root).expanduser().resolve()
    embed_base = backend_dir / "internal" / "server" / "builtin_skills"
    uploads_base = backend_dir / "data" / "uploads" / "skills"

    if args.check:
        mismatches: list[str] = []
        for sk in SKILLS:
            if args.include_gemini:
                s_dir = src_base / sk
                if not (s_dir / "SKILL.md").is_file():
                    mismatches.append(f"{sk}: 缺少源 SKILL.md ({s_dir})")
                    continue
                s_files = _collect_files(s_dir, include_tests=False)
                targets = (("builtin_skills", embed_base), ("uploads/skills", uploads_base))
            else:
                s_dir = embed_base / sk
                if not (s_dir / "SKILL.md").is_file():
                    mismatches.append(f"{sk}: 缺少 builtin_skills SKILL.md ({s_dir})")
                    continue
                s_files = _collect_files(s_dir, include_tests=False)
                targets = (("uploads/skills", uploads_base),)

            for label, target_base in targets:
                t_dir = target_base / sk
                t_files = _collect_files(t_dir, include_tests=False)
                if set(s_files.keys()) != set(t_files.keys()):
                    diff_a = sorted(set(s_files.keys()) - set(t_files.keys()))
                    diff_b = sorted(set(t_files.keys()) - set(s_files.keys()))
                    mismatches.append(f"{sk} [{label}] 文件列表不一致 missing={diff_a} extra={diff_b}")
                    continue
                for rel in sorted(s_files.keys()):
                    if _sha256_file(s_files[rel]) != _sha256_file(t_files[rel]):
                        mismatches.append(f"{sk} [{label}] {rel} 哈希不一致")
        if mismatches:
            for m in mismatches:
                print(f"[DRIFT] {m}", file=sys.stderr)
            return 2
        scope = "三端" if args.include_gemini else "仓内双目录"
        print(f"OK: 全部 {len(SKILLS)} 个系统技能{scope} SHA256 100% 一致")
        return 0

    for sk in SKILLS:
        if args.sync_to_gemini:
            s_dir = embed_base / sk
            if not (s_dir / "SKILL.md").is_file():
                print(f"[SKIP] 未找到 builtin_skills 技能 {s_dir}", file=sys.stderr)
                continue
            c1, r1 = _sync_dir(s_dir, uploads_base / sk, include_tests=False)
            c2, r2 = _sync_dir(s_dir, src_base / sk, include_tests=False)
            print(f"[SYNC] {sk}: builtin_skills -> uploads(+{c1}/-{r1}), gemini(+{c2}/-{r2})")
        elif args.include_gemini:
            s_dir = src_base / sk
            if not (s_dir / "SKILL.md").is_file():
                print(f"[SKIP] 未找到源技能 {s_dir}", file=sys.stderr)
                continue
            c1, r1 = _sync_dir(s_dir, embed_base / sk, include_tests=False)
            c2, r2 = _sync_dir(s_dir, uploads_base / sk, include_tests=False)
            print(f"[SYNC] {sk}: builtin_skills(+{c1}/-{r1}), uploads(+{c2}/-{r2})")
        else:
            s_dir = embed_base / sk
            if not (s_dir / "SKILL.md").is_file():
                print(f"[SKIP] 未找到 builtin_skills 技能 {s_dir}", file=sys.stderr)
                continue
            c2, r2 = _sync_dir(s_dir, uploads_base / sk, include_tests=False)
            print(f"[SYNC] {sk}: builtin_skills -> uploads(+{c2}/-{r2})")

    return 0


if __name__ == "__main__":
    sys.exit(main())
