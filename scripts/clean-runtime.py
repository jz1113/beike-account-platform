#!/usr/bin/env python3
"""Prune generated release files only; default to a read-only preview."""
import argparse
import pathlib
import re
import shutil
import tarfile


VERSION = re.compile(r"[A-Za-z0-9][A-Za-z0-9._-]*")


def disk_size(path):
    if path.is_file():
        return path.stat().st_blocks * 512
    return sum(p.lstat().st_blocks * 512 for p in path.rglob("*"))


def matches_archive(staging, archive):
    """Compare every payload byte without extracting an untrusted tar path."""
    files = {}
    for path in staging.rglob("*"):
        if path.is_symlink():
            return False
        if path.is_file() and path.name != ".DS_Store" and not path.name.startswith("._"):
            files[path.relative_to(staging).as_posix()] = path
    seen = set()
    try:
        with tarfile.open(archive, "r|gz") as bundle:
            for member in bundle:
                if member.isdir() and member.name in (".", "./"):
                    continue
                parts = pathlib.PurePosixPath(member.name).parts
                if not parts or ".." in parts or parts[0] == "/":
                    return False
                if parts[0] == staging.name:
                    parts = parts[1:]
                if not parts or member.isdir():
                    continue
                if parts[-1] == ".DS_Store" or parts[-1].startswith("._"):
                    continue
                key = "/".join(parts)
                path = files.get(key)
                if not member.isfile() or path is None or key in seen:
                    return False
                if member.size != path.stat().st_size:
                    return False
                with bundle.extractfile(member) as packed, path.open("rb") as original:
                    while True:
                        chunk = packed.read(1024 * 1024)
                        if chunk != original.read(len(chunk) if chunk else 1):
                            return False
                        if not chunk:
                            break
                seen.add(key)
        return seen == files.keys()
    except (OSError, tarfile.TarError, EOFError):
        return False


TARGET_SPECS = (
    ("beike-platform-release-", "deploy-", "release-staging-"),
    ("beike-platform-test-release-", "deploy-test-", "test-release-staging-"),
)


def collect_target(runtime, archive_prefix, deploy_prefix, staging_prefix, keep_releases):
    releases = []
    for archive in runtime.glob(archive_prefix + "*.tar.gz"):
        version = archive.name[len(archive_prefix):-len(".tar.gz")]
        deploy = runtime / (deploy_prefix + version + ".sh")
        if (VERSION.fullmatch(version) and archive.is_file() and not archive.is_symlink()
                and deploy.is_file() and not deploy.is_symlink()):
            releases.append((archive.stat().st_mtime_ns, version, archive, deploy))
    releases.sort(reverse=True)
    planned = []
    skipped = []
    for _, version, archive, _ in releases:
        staging = runtime / (staging_prefix + version)
        if staging.is_symlink():
            skipped.append(staging.name)
        elif staging.is_dir():
            if matches_archive(staging, archive):
                planned.append(staging)
            else:
                skipped.append(staging.name)
    for _, version, archive, deploy in releases[keep_releases:]:
        # Keep a mismatched staging directory and its archive for manual review.
        if staging_prefix + version not in skipped:
            planned.extend((archive, deploy))
    return releases, planned, skipped


def cleanup(runtime, keep_releases=5, apply=False):
    if keep_releases < 1:
        raise ValueError("至少保留 1 份发布包")
    if runtime.is_symlink() or not runtime.is_dir():
        raise ValueError("运行目录不存在或为符号链接")
    all_releases = []
    planned = []
    skipped = []
    for archive_prefix, deploy_prefix, staging_prefix in TARGET_SPECS:
        releases, target_planned, target_skipped = collect_target(
            runtime, archive_prefix, deploy_prefix, staging_prefix, keep_releases
        )
        all_releases.extend(releases[:keep_releases])
        planned.extend(target_planned)
        skipped.extend(target_skipped)
    reclaimed = sum(disk_size(path) for path in planned)
    print("{}：{} 个暂存目录，{} 个旧发布包及配套脚本，约 {:.2f} GB".format(
        "清理" if apply else "预览", sum(p.is_dir() for p in planned),
        sum(p.name.endswith(".tar.gz") for p in planned), reclaimed / 1e9))
    print("保留版本：" + "、".join(r[1] for r in all_releases))
    for name in skipped:
        print("保留内容不一致的暂存目录及其归档：" + name)
    if apply:
        for path in planned:
            if path.is_symlink() or path.parent != runtime:
                raise ValueError("拒绝清理非预期路径：" + str(path))
            if path.is_dir():
                shutil.rmtree(path)
            else:
                path.unlink()
    return planned, skipped


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("--apply", action="store_true", help="实际清理；默认只预览")
    parser.add_argument("--keep-releases", type=int, default=5, help="保留最近几份完整发布包（默认 5）")
    args = parser.parse_args()
    if args.keep_releases < 1:
        parser.error("--keep-releases 必须至少为 1")
    runtime = pathlib.Path(__file__).resolve().parent.parent / ".runtime"
    cleanup(runtime, args.keep_releases, args.apply)


if __name__ == "__main__":
    main()
