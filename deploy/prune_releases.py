#!/usr/bin/env python3
"""安全清理服务器历史发版目录与本地构建产物（默认仅保留当前最新 1 版）。"""
from __future__ import annotations

import argparse
import fcntl
import json
import pathlib
import re
import shutil
import sys
import time
import urllib.error
import urllib.request

RELEASE_DIR_RE = re.compile(r"^beike-aigc-[a-z0-9]+-[a-z0-9]+-\d{8}-\d{6}$")
RELEASE_TAR_RE = re.compile(r"^beike-aigc-[a-z0-9]+-[a-z0-9]+-\d{8}-\d{6}\.tar\.gz$")
TMP_ARTIFACT_RE = re.compile(
    r"^beike-aigc-[a-z0-9]+-[a-z0-9]+-\d{8}-\d{6}\.tar\.gz(\.sha256)?$"
)
TMP_STALE_DIR_RE = re.compile(r"^\.(beike-deploy|beike-unit-backup)-.+")


def verify_ready(url: str, timeout: float = 5.0) -> None:
    """校验服务就绪探针，非 HTTP 200 或未返回 success=true 时中止清理。"""
    try:
        with urllib.request.urlopen(url, timeout=timeout) as resp:
            status = getattr(resp, "status", resp.getcode())
            body = resp.read().decode("utf-8", errors="replace")
    except (urllib.error.URLError, TimeoutError, OSError) as exc:
        raise RuntimeError(f"就绪探针请求失败 ({url}): {exc}") from exc

    if status != 200:
        raise RuntimeError(f"就绪探针返回非 200 状态码 ({url}): {status}")

    try:
        payload = json.loads(body)
    except json.JSONDecodeError as exc:
        raise RuntimeError(f"就绪探针响应不是合法 JSON ({url}): {exc}") from exc

    if not isinstance(payload, dict) or payload.get("success") is not True:
        raise RuntimeError(f"就绪探针未返回 success=true ({url}): {body[:200]}")


def clean_tmp_artifacts(tmp_dir: pathlib.Path, min_age_seconds: float = 0.0) -> list[str]:
    """清理临时目录中残留的发布压缩包、校验文件以及过期发版暂存/unit备份目录。"""
    if not tmp_dir.is_dir():
        return []
    now = time.time()
    removed: list[str] = []
    for entry in sorted(tmp_dir.iterdir()):
        if entry.is_symlink():
            continue
        is_target_file = entry.is_file() and bool(TMP_ARTIFACT_RE.fullmatch(entry.name))
        is_target_dir = entry.is_dir() and bool(TMP_STALE_DIR_RE.fullmatch(entry.name))
        if not (is_target_file or is_target_dir):
            continue
        if min_age_seconds > 0:
            try:
                age = now - entry.stat().st_mtime
                if age < min_age_seconds:
                    continue
            except OSError:
                continue
        if is_target_file:
            entry.unlink()
        else:
            shutil.rmtree(entry)
        removed.append(entry.name)
    return removed


def _run_prune_server_releases(
    server_root: pathlib.Path,
    keep: int,
    require_ready: str | None,
    clean_tmp: bool,
    tmp_dir: pathlib.Path,
    tmp_min_age: float,
) -> tuple[bool, list[str], list[str]]:
    current_link = server_root / "current"
    if not current_link.is_symlink():
        raise RuntimeError(f"current 不是软链接，拒绝清理: {current_link}")

    releases_dir = (server_root / "releases").resolve(strict=True)
    active_dir = current_link.resolve(strict=True)
    if active_dir.parent != releases_dir or not active_dir.is_dir():
        raise RuntimeError(
            f"current 指向目录不在 releases 下，拒绝清理: {active_dir}"
        )

    binary_path = active_dir / "backend" / "novel-server"
    if not binary_path.is_file():
        raise RuntimeError(
            f"当前激活版本缺少 backend/novel-server，拒绝清理: {binary_path}"
        )

    if require_ready:
        verify_ready(require_ready)

    candidates: list[pathlib.Path] = []
    for entry in releases_dir.iterdir():
        if entry.is_symlink() or not entry.is_dir():
            continue
        if RELEASE_DIR_RE.fullmatch(entry.name):
            candidates.append(entry.resolve(strict=True))

    others = sorted(
        (p for p in candidates if p != active_dir),
        key=lambda p: p.name,
        reverse=True,
    )
    extra_keep = others[: max(0, keep - 1)]
    keep_set = {active_dir, *extra_keep}

    removed_dirs: list[str] = []
    for entry in others:
        if entry in keep_set:
            continue
        shutil.rmtree(entry)
        removed_dirs.append(entry.name)

    removed_tmp: list[str] = []
    if clean_tmp:
        removed_tmp = clean_tmp_artifacts(tmp_dir, min_age_seconds=tmp_min_age)

    print(
        f"[服务端清理完成] 保留版本={len(keep_set)} "
        f"(active={active_dir.name}), 删除旧版本={len(removed_dirs)} "
        f"{removed_dirs}, 清理临时包={len(removed_tmp)}"
    )
    return True, removed_dirs, removed_tmp


def prune_server_releases(
    server_root: pathlib.Path,
    keep: int,
    require_ready: str | None = None,
    clean_tmp: bool = False,
    tmp_dir: pathlib.Path = pathlib.Path("/tmp"),
    tmp_min_age: float = 0.0,
    held_lock: bool = False,
) -> tuple[bool, list[str], list[str]]:
    """在非阻塞排他锁下清理服务端 releases 旧版本，始终保留 current 所指版本。"""
    server_root = server_root.resolve(strict=True)
    if held_lock:
        return _run_prune_server_releases(
            server_root=server_root,
            keep=keep,
            require_ready=require_ready,
            clean_tmp=clean_tmp,
            tmp_dir=tmp_dir,
            tmp_min_age=tmp_min_age,
        )

    lock_path = server_root / ".release.lock"
    with lock_path.open("a+", encoding="utf-8") as lock_file:
        try:
            fcntl.flock(lock_file.fileno(), fcntl.LOCK_EX | fcntl.LOCK_NB)
        except BlockingIOError:
            print(f"[跳过] 检测到发版锁正被占用 ({lock_path})，本次不执行清理")
            return False, [], []

        try:
            return _run_prune_server_releases(
                server_root=server_root,
                keep=keep,
                require_ready=require_ready,
                clean_tmp=clean_tmp,
                tmp_dir=tmp_dir,
                tmp_min_age=tmp_min_age,
            )
        finally:
            fcntl.flock(lock_file.fileno(), fcntl.LOCK_UN)


def prune_local_releases(local_dir: pathlib.Path, keep: int) -> list[str]:
    """清理本地打包目录中的旧 .tar.gz 与 .sha256，严格忽略临时目录。"""
    if not local_dir.is_dir():
        raise RuntimeError(f"本地发布目录不存在: {local_dir}")

    tarballs = sorted(
        (
            entry
            for entry in local_dir.iterdir()
            if not entry.is_symlink()
            and entry.is_file()
            and RELEASE_TAR_RE.fullmatch(entry.name)
        ),
        key=lambda p: p.name,
        reverse=True,
    )
    if not tarballs:
        print(f"[本地清理] {local_dir} 中无可清理的发布包")
        return []

    latest_sha = tarballs[0].with_name(f"{tarballs[0].name}.sha256")
    if not latest_sha.is_file() or latest_sha.is_symlink() or latest_sha.stat().st_size == 0:
        raise RuntimeError(f"最新发布包缺少有效校验文件，拒绝清理旧包: {latest_sha}")

    removed: list[str] = []
    for old_tar in tarballs[keep:]:
        old_sha = old_tar.with_name(f"{old_tar.name}.sha256")
        old_tar.unlink()
        removed.append(old_tar.name)
        if old_sha.is_file() and not old_sha.is_symlink():
            old_sha.unlink()
            removed.append(old_sha.name)

    print(
        f"[本地清理完成] {local_dir}: 保留={min(len(tarballs), keep)} 份, "
        f"删除={len(removed)} 个文件 {removed}"
    )
    return removed


def build_parser() -> argparse.ArgumentParser:
    parser = argparse.ArgumentParser(description="清理历史发版包（默认仅保留当前 1 版）")
    parser.add_argument("--server-root", type=pathlib.Path, help="服务端根目录（如 /opt/beike-aigc）")
    parser.add_argument("--local-dir", type=pathlib.Path, help="本地发布包目录（如 ./release）")
    parser.add_argument("--keep", type=int, default=1, help="保留版本数（默认 1，必须 >= 1）")
    parser.add_argument("--require-ready", help="清理服务端前必须通过的就绪探针 URL")
    parser.add_argument("--clean-tmp", action="store_true", help="同步清理 /tmp 中残留发布压缩包")
    parser.add_argument("--tmp-min-age", type=float, default=0.0, help="仅清理超过该秒数的 /tmp 发布残留（避免误删刚上传包）")
    parser.add_argument("--tmp-dir", type=pathlib.Path, default=pathlib.Path("/tmp"), help=argparse.SUPPRESS)
    parser.add_argument("--held-lock", action="store_true", help=argparse.SUPPRESS)
    return parser


def main(argv: list[str] | None = None) -> int:
    parser = build_parser()
    args = parser.parse_args(argv)
    if args.keep < 1:
        parser.error("--keep 必须 >= 1")
    if args.server_root is None and args.local_dir is None:
        parser.error("至少需要指定 --server-root 或 --local-dir 之一")

    try:
        if args.server_root is not None:
            prune_server_releases(
                server_root=args.server_root,
                keep=args.keep,
                require_ready=args.require_ready,
                clean_tmp=args.clean_tmp,
                tmp_dir=args.tmp_dir,
                tmp_min_age=args.tmp_min_age,
                held_lock=args.held_lock,
            )
        if args.local_dir is not None:
            prune_local_releases(local_dir=args.local_dir, keep=args.keep)
    except Exception as exc:  # noqa: BLE001 - CLI 统一输出清晰错误码
        print(f"[清理中止] {exc}", file=sys.stderr)
        return 1
    return 0


if __name__ == "__main__":
    raise SystemExit(main())
