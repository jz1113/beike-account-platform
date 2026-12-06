#!/usr/bin/env python3
"""京东核心 Skill 仓内双目录（builtin_skills 与 uploads/skills）一致性校验与同步脚本（Python 3.9 兼容）。

默认仅对账仓内双目录：
1. backend/internal/server/builtin_skills/
2. backend/data/uploads/skills/
（仅在显式传入 --include-gemini 时才将 ~/.gemini/config/skills/ 纳入只读源对比，且绝不写入 ~/.gemini）

覆盖 Skill：
- jd-graphic-prompt-orchestrator
- wupin-duoshitu
- jd-smart-image-filter
- jd-seed-copywriting
- jd-video-prompt-orchestrator
- photographer-composition
"""
from __future__ import annotations

import argparse
import hashlib
import json
import os
import shutil
import sys
from pathlib import Path
from typing import Dict, List, Optional, Tuple

REPO_ROOT = Path(__file__).resolve().parent.parent
GEMINI_SKILLS_ROOT = Path.home() / ".gemini" / "config" / "skills"
BUILTIN_SKILLS_ROOT = REPO_ROOT / "backend" / "internal" / "server" / "builtin_skills"
UPLOADS_SKILLS_ROOT = REPO_ROOT / "backend" / "data" / "uploads" / "skills"

SKILL_SPECS: Dict[str, Dict[str, object]] = {
    "jd-graphic-prompt-orchestrator": {
        "required_roots": ["builtin", "uploads"],
        "split_frontmatter_skill_md": False,
    },
    "wupin-duoshitu": {
        "required_roots": ["builtin", "uploads"],
        "split_frontmatter_skill_md": True,
    },
    "jd-smart-image-filter": {
        "required_roots": ["builtin", "uploads"],
        "split_frontmatter_skill_md": False,
    },
    "jd-seed-copywriting": {
        "required_roots": ["builtin", "uploads"],
        "split_frontmatter_skill_md": True,
    },
    "jd-video-prompt-orchestrator": {
        "required_roots": ["builtin", "uploads"],
        "split_frontmatter_skill_md": False,
    },
    "photographer-composition": {
        "required_roots": ["builtin", "uploads"],
        "split_frontmatter_skill_md": False,
    },
}

IGNORED_DIR_NAMES = {"__pycache__", ".git", ".pytest_cache", ".mypy_cache", ".ruff_cache", "tests"}
IGNORED_FILE_NAMES = {".DS_Store", "TOOLS_MANIFEST.json", "TOOLS_CHECKLIST.md"}
IGNORED_SUFFIXES = {".pyc", ".pyo", ".tmp", "_bin"}


def get_root_map() -> Dict[str, Path]:
    return {
        "gemini": GEMINI_SKILLS_ROOT,
        "builtin": BUILTIN_SKILLS_ROOT,
        "uploads": UPLOADS_SKILLS_ROOT,
    }


def sha256_bytes(raw: bytes) -> str:
    return hashlib.sha256(raw).hexdigest()


def split_frontmatter(text: str) -> Tuple[str, str]:
    normalized = text.replace("\r\n", "\n")
    if not normalized.startswith("---\n"):
        return "", normalized
    end_idx = normalized.find("\n---\n", 4)
    if end_idx < 0:
        return "", normalized
    fm = normalized[: end_idx + len("\n---\n")]
    body = normalized[end_idx + len("\n---\n") :]
    return fm, body


def scan_skill_files(skill_dir: Path) -> Dict[str, Path]:
    result: Dict[str, Path] = {}
    if not skill_dir.exists() or not skill_dir.is_dir():
        return result
    for root, dirs, files in os.walk(str(skill_dir)):
        dirs[:] = sorted(
            d for d in dirs if d not in IGNORED_DIR_NAMES and not d.startswith(".")
        )
        for fname in sorted(files):
            if fname in IGNORED_FILE_NAMES or fname.startswith("."):
                continue
            fpath = Path(root) / fname
            if any(fname.endswith(sfx) for sfx in IGNORED_SUFFIXES):
                continue
            rel = fpath.relative_to(skill_dir).as_posix()
            result[rel] = fpath
    return result


def file_compare_digest(
    skill_name: str, rel_path: str, file_path: Path
) -> Tuple[str, str]:
    raw = file_path.read_bytes()
    full_sha = sha256_bytes(raw)
    split_fm = bool(SKILL_SPECS[skill_name].get("split_frontmatter_skill_md", False))
    if split_fm and rel_path == "SKILL.md":
        _, body = split_frontmatter(raw.decode("utf-8", errors="replace"))
        return sha256_bytes(body.strip().encode("utf-8")), full_sha
    return full_sha, full_sha


def resolve_active_roots(
    skill_name: str, root_map: Dict[str, Path], include_gemini: bool = False
) -> List[str]:
    required = list(SKILL_SPECS[skill_name]["required_roots"])  # type: ignore[arg-type]
    active = list(required)
    candidates = ("gemini", "builtin", "uploads") if include_gemini else ("builtin", "uploads")
    for rname in candidates:
        if rname not in active and (include_gemini or (root_map[rname] / skill_name).is_dir()):
            active.append(rname)
    return active


def choose_source_root(
    skill_name: str,
    active_roots: List[str],
    root_map: Dict[str, Path],
    preferred_source: str,
    include_gemini: bool = False,
) -> Optional[str]:
    if preferred_source != "auto":
        if (root_map[preferred_source] / skill_name).is_dir():
            return preferred_source
        return None
    order = ("gemini", "builtin", "uploads") if include_gemini else ("builtin", "uploads")
    for cand in order:
        if cand in active_roots and (root_map[cand] / skill_name).is_dir():
            return cand
    return None


def sync_single_file(
    skill_name: str,
    rel_path: str,
    src_file: Path,
    dst_file: Path,
) -> None:
    dst_file.parent.mkdir(parents=True, exist_ok=True)
    split_fm = bool(SKILL_SPECS[skill_name].get("split_frontmatter_skill_md", False))
    if split_fm and rel_path == "SKILL.md" and dst_file.exists():
        src_text = src_file.read_text(encoding="utf-8")
        dst_text = dst_file.read_text(encoding="utf-8")
        src_fm, src_body = split_frontmatter(src_text)
        dst_fm, _ = split_frontmatter(dst_text)
        if dst_fm and src_fm and dst_fm != src_fm:
            merged = dst_fm + src_body.lstrip("\n")
            dst_file.write_text(merged, encoding="utf-8")
            return
    shutil.copy2(str(src_file), str(dst_file))
    if rel_path.endswith(".py"):
        try:
            mode = src_file.stat().st_mode
            dst_file.chmod(mode | 0o111)
        except OSError:
            pass


def inspect_and_sync(
    apply_changes: bool,
    preferred_source: str,
    prune: bool,
    include_gemini: bool = False,
) -> Tuple[bool, Dict[str, object]]:
    root_map = get_root_map()
    all_in_sync = True
    report: Dict[str, object] = {
        "mode": "apply" if apply_changes else "check",
        "source_preference": preferred_source,
        "include_gemini": include_gemini,
        "roots": {k: str(v) for k, v in root_map.items()},
        "skills": {},
    }
    skills_report: Dict[str, object] = report["skills"]  # type: ignore[assignment]

    for skill_name in SKILL_SPECS:
        active_roots = resolve_active_roots(skill_name, root_map, include_gemini=include_gemini)
        source_root = choose_source_root(
            skill_name, active_roots, root_map, preferred_source, include_gemini=include_gemini
        )

        applied_actions: List[str] = []
        if apply_changes and source_root is not None:
            src_dir = root_map[source_root] / skill_name
            src_files = scan_skill_files(src_dir)
            for target_root in active_roots:
                # 绝不写入宿主 ~/.gemini 目录
                if target_root == source_root or target_root == "gemini":
                    continue
                dst_dir = root_map[target_root] / skill_name
                dst_dir.mkdir(parents=True, exist_ok=True)
                dst_files = scan_skill_files(dst_dir)
                for rel_path, src_file in src_files.items():
                    dst_file = dst_dir / rel_path
                    need_copy = rel_path not in dst_files
                    if not need_copy:
                        s_cmp, _ = file_compare_digest(skill_name, rel_path, src_file)
                        d_cmp, _ = file_compare_digest(skill_name, rel_path, dst_file)
                        need_copy = s_cmp != d_cmp
                    if need_copy:
                        sync_single_file(skill_name, rel_path, src_file, dst_file)
                        applied_actions.append(
                            "{} -> {}: {}".format(source_root, target_root, rel_path)
                        )
                if prune:
                    for rel_path, dst_file in dst_files.items():
                        if rel_path not in src_files:
                            dst_file.unlink()
                            applied_actions.append(
                                "prune {}: {}".format(target_root, rel_path)
                            )

        scanned_by_root: Dict[str, Optional[Dict[str, Path]]] = {}
        all_rel_paths = set()
        for rname in ("gemini", "builtin", "uploads"):
            sdir = root_map[rname] / skill_name
            if rname in active_roots:
                if sdir.is_dir():
                    files_map = scan_skill_files(sdir)
                    scanned_by_root[rname] = files_map
                    all_rel_paths.update(files_map.keys())
                else:
                    scanned_by_root[rname] = {}
            else:
                scanned_by_root[rname] = None

        skill_diffs: List[str] = []
        manifest_rows: List[Dict[str, object]] = []
        for rel_path in sorted(all_rel_paths):
            compare_digests: Dict[str, str] = {}
            full_sha_map: Dict[str, str] = {}
            missing_roots: List[str] = []
            for rname in active_roots:
                rmap = scanned_by_root[rname]
                if rmap is None or rel_path not in rmap:
                    missing_roots.append(rname)
                    full_sha_map[rname] = "MISSING"
                else:
                    cmp_sha, full_sha = file_compare_digest(
                        skill_name, rel_path, rmap[rel_path]
                    )
                    compare_digests[rname] = cmp_sha
                    full_sha_map[rname] = full_sha

            unique_cmp = set(compare_digests.values())
            row_in_sync = (not missing_roots) and (len(unique_cmp) == 1)
            if not row_in_sync:
                all_in_sync = False
                skill_diffs.append(rel_path)

            manifest_rows.append(
                {
                    "path": rel_path,
                    "status": "OK" if row_in_sync else "DIFF",
                    "compare_sha256": next(iter(unique_cmp), "") if len(unique_cmp) == 1 else "",
                    "sha256_by_root": full_sha_map,
                }
            )

        for rname in active_roots:
            if not (root_map[rname] / skill_name).is_dir():
                all_in_sync = False
                skill_diffs.append("DIR_MISSING:" + rname)

        skills_report[skill_name] = {
            "in_sync": len(skill_diffs) == 0,
            "active_roots": active_roots,
            "source_root": source_root,
            "applied": applied_actions,
            "diffs": skill_diffs,
            "files": manifest_rows,
        }

    report["in_sync"] = all_in_sync
    return all_in_sync, report


def print_text_report(report: Dict[str, object]) -> None:
    print("JD Skills Sync Report (mode={}, source={})".format(report["mode"], report["source_preference"]))
    skills = report["skills"]  # type: ignore[assignment]
    for skill_name, info in skills.items():
        status_tag = "IN_SYNC" if info["in_sync"] else "DRIFT"
        active_str = ",".join(info["active_roots"])
        print("\n[{}] {} (active_roots: {})".format(status_tag, skill_name, active_str))
        if info["applied"]:
            for act in info["applied"]:
                print("  [APPLIED] {}".format(act))
        for frow in info["files"]:
            sha_by_root = frow["sha256_by_root"]
            parts = []
            for rname in info["active_roots"]:
                val = sha_by_root.get(rname, "MISSING")
                short_val = val[:16] if val != "MISSING" else "MISSING"
                parts.append("{}={}".format(rname, short_val))
            print(
                "  [{}] {} | {}".format(
                    frow["status"], frow["path"], " ".join(parts)
                )
            )
    overall = "ALL_IN_SYNC" if report["in_sync"] else "DRIFT_DETECTED"
    print("\nOverall: {}".format(overall))


def main() -> int:
    parser = argparse.ArgumentParser(
        description="Check and sync JD graphic skills across ~/.gemini/config/skills, builtin_skills, and uploads/skills."
    )
    mode_group = parser.add_mutually_exclusive_group()
    mode_group.add_argument(
        "--check",
        action="store_true",
        help="Check diffs and print SHA256 manifest without modifying files (default).",
    )
    mode_group.add_argument(
        "--apply",
        action="store_true",
        help="Sync files across active roots from canonical source, then verify.",
    )
    parser.add_argument(
        "--source",
        choices=["auto", "gemini", "uploads", "builtin"],
        default="auto",
        help="Canonical source root for --apply (default: auto).",
    )
    parser.add_argument(
        "--prune",
        action="store_true",
        help="When --apply is set, remove files in target roots absent from source.",
    )
    parser.add_argument(
        "--include-gemini",
        action="store_true",
        help="Include ~/.gemini/config/skills as a read-only comparison/source root (never written).",
    )
    parser.add_argument(
        "--json",
        action="store_true",
        help="Output machine-readable JSON SHA256 manifest.",
    )
    args = parser.parse_args()

    in_sync, report = inspect_and_sync(
        apply_changes=bool(args.apply),
        preferred_source=args.source,
        prune=bool(args.prune),
        include_gemini=bool(args.include_gemini),
    )
    if args.json:
        print(json.dumps(report, ensure_ascii=False, indent=2))
    else:
        print_text_report(report)
    return 0 if in_sync else 1


if __name__ == "__main__":
    sys.exit(main())
