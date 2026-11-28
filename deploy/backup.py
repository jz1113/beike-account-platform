#!/usr/bin/env python3
"""贝壳 AIGC 内容管理平台 · 在线热备份工具（Format-1 快照 + 每日替换保留最新份数）。

输出标准快照目录 <out>/<YYYYMMDDTHHMMSSZ>/：
- database.dump : PostgreSQL pg_dump 自定义格式热备（或 SQLite Backup API 快照）
- files.tar.gz  : uploads/、novels/、imports/ 压缩归档
- manifest.json : Format-1 清单及 SHA-256 校验值
- COMPLETE      : manifest.json 的 SHA-256 摘要标记

在确认新快照完整校验通过并写入 COMPLETE 后，自动清理旧快照（默认 --keep-count 1，即每天替换保留最新 1 份）。
"""

from __future__ import annotations

import argparse
import datetime as dt
import hashlib
import json
import os
import re
import shutil
import sqlite3
import subprocess
import sys
import tarfile
from pathlib import Path
from urllib.parse import urlparse


def sha256_file(path: Path) -> str:
    h = hashlib.sha256()
    with path.open("rb") as f:
        for chunk in iter(lambda: f.read(1024 * 1024), b""):
            h.update(chunk)
    return h.hexdigest()


def hot_backup_postgres(pg_url: str, dst_dump: Path) -> None:
    pg_dump = shutil.which("pg_dump")
    if not pg_dump:
        raise RuntimeError("未检测到 pg_dump 命令，请先安装 postgresql-client")
    parsed = urlparse(pg_url)
    safe_target = f"{parsed.hostname or 'localhost'}:{parsed.port or 5432}{parsed.path}"
    proc = subprocess.run(
        [pg_dump, "--format=custom", "--no-owner", "--no-acl", "--file", str(dst_dump), pg_url],
        capture_output=True,
        text=True,
        timeout=600,
    )
    if proc.returncode != 0:
        raise RuntimeError(f"pg_dump 备份 {safe_target} 失败: {proc.stderr.strip()}")
    if not dst_dump.exists() or dst_dump.stat().st_size == 0:
        raise RuntimeError(f"pg_dump 输出为空: {dst_dump}")


def hot_backup_sqlite(src_db: Path, dst_db: Path) -> None:
    if not src_db.exists():
        raise FileNotFoundError(f"数据库文件不存在: {src_db}")
    src_conn = sqlite3.connect(f"file:{src_db}?mode=ro", uri=True, timeout=30.0)
    dst_conn = sqlite3.connect(str(dst_db))
    try:
        with dst_conn:
            src_conn.backup(dst_conn)
        check_cur = dst_conn.execute("PRAGMA integrity_check;")
        row = check_cur.fetchone()
        if not row or row[0] != "ok":
            raise RuntimeError(f"备份库完整性校验失败: {row}")
    finally:
        dst_conn.close()
        src_conn.close()


def cleanup_old_snapshots(out_dir: Path, latest_name: str, keep_count: int) -> int:
    if not (out_dir / latest_name / "COMPLETE").is_file():
        raise RuntimeError(f"最新快照缺少 COMPLETE 标记，拒绝清理旧备份: {latest_name}")
    removed = 0
    # 清理早期单文件命名格式 backup-*.tar.gz*
    for child in list(out_dir.iterdir()):
        if child.name.startswith("backup-") and (child.name.endswith(".tar.gz") or child.name.endswith(".sha256")):
            try:
                child.unlink()
                removed += 1
            except OSError as exc:
                print(f"[WARN] 清理旧格式备份失败 {child}: {exc}", file=sys.stderr)

    if keep_count <= 0:
        return removed

    dirs = sorted(
        p for p in out_dir.iterdir()
        if re.fullmatch(r"20\d{6}T\d{6}Z", p.name) and p.is_dir() and not p.is_symlink()
    )
    if len(dirs) <= keep_count:
        return removed

    for old in dirs[:-keep_count]:
        if old.name == latest_name:
            continue
        try:
            shutil.rmtree(old)
            removed += 1
        except OSError as exc:
            print(f"[WARN] 清理旧快照失败 {old}: {exc}", file=sys.stderr)
    return removed


def main() -> int:
    data_root = Path(os.environ.get("BEIKE_DATA_DIR", "/mnt/data/beike-aigc/data") or "/mnt/data/beike-aigc/data")
    default_db = os.environ.get("DB_PATH") or str(data_root / "novel.db")
    parser = argparse.ArgumentParser(description="贝壳 AIGC 内容管理平台热备份工具（Format-1）")
    parser.add_argument("--pg-url", default=os.environ.get("DATABASE_URL", ""), help="PostgreSQL 连接串（默认读取 DATABASE_URL）")
    parser.add_argument("--db", default=default_db, help="线上 SQLite 数据库路径")
    parser.add_argument("--uploads", default="", help="上传文件目录（若为空则取数据根目录下 uploads）")
    parser.add_argument("--novels", default="", help="小说标准 TXT 归档目录（若为空则取数据根目录下 novels）")
    parser.add_argument("--imports", default="", help="原始书单导入目录（若为空则取数据根目录下 imports）")
    parser.add_argument("--out", default="/mnt/data/beike-aigc-backups", help="备份输出根目录")
    parser.add_argument("--keep-count", type=int, default=1, help="保留最新 N 份完整快照（默认 1，即每天替换保留最新 1 份）")
    args = parser.parse_args()

    pg_url = (args.pg_url or "").strip()
    is_pg = pg_url.startswith(("postgres://", "postgresql://"))
    src_db = Path(args.db).resolve()
    base_dir = data_root.resolve() if os.environ.get("BEIKE_DATA_DIR") else src_db.parent
    uploads_dir = Path(args.uploads).resolve() if args.uploads else base_dir / "uploads"
    novels_dir = Path(args.novels).resolve() if args.novels else base_dir / "novels"
    imports_dir = Path(args.imports).resolve() if args.imports else base_dir / "imports"
    out_dir = Path(args.out).resolve()
    out_dir.mkdir(parents=True, exist_ok=True)
    os.chmod(out_dir, 0o700)

    # 清理上次异常中断遗留的临时目录
    for item in out_dir.iterdir():
        if item.is_dir() and item.name.startswith(".staging-"):
            shutil.rmtree(item, ignore_errors=True)

    stamp = dt.datetime.now(dt.timezone.utc).strftime("%Y%m%dT%H%M%SZ")
    stage_dir = out_dir / f".staging-{stamp}"
    stage_dir.mkdir(parents=True, exist_ok=True)
    final_dir = out_dir / stamp

    try:
        db_file = stage_dir / "database.dump"
        if is_pg:
            hot_backup_postgres(pg_url, db_file)
        else:
            hot_backup_sqlite(src_db, db_file)

        files_tar = stage_dir / "files.tar.gz"
        with tarfile.open(files_tar, "w:gz") as tar:
            if uploads_dir.exists():
                tar.add(uploads_dir, arcname="uploads")
            if novels_dir.exists():
                tar.add(novels_dir, arcname="novels")
            if imports_dir.exists():
                tar.add(imports_dir, arcname="imports")

        (stage_dir / "objects").mkdir(exist_ok=True)
        manifest = {
            "format": 1,
            "source_bucket": "",
            "data_dir": str(base_dir),
            "files": {
                "database.dump": sha256_file(db_file),
                "files.tar.gz": sha256_file(files_tar),
            },
            "objects": {},
            "external_urls": [],
        }
        manifest_path = stage_dir / "manifest.json"
        manifest_path.write_text(json.dumps(manifest, ensure_ascii=False, indent=2) + "\n", encoding="utf-8")
        manifest_hash = sha256_file(manifest_path)
        (stage_dir / "COMPLETE").write_text(manifest_hash + "\n", encoding="utf-8")

        for p in stage_dir.rglob("*"):
            os.chmod(p, 0o700 if p.is_dir() else 0o600)
        os.chmod(stage_dir, 0o700)

        if final_dir.exists():
            shutil.rmtree(final_dir)
        stage_dir.rename(final_dir)

        removed = cleanup_old_snapshots(out_dir, stamp, args.keep_count)
        print(f"[OK] Format-1 热备份完成: {final_dir} (manifest={manifest_hash[:16]}..., 清理旧备份={removed})")
        return 0
    finally:
        if stage_dir.exists():
            shutil.rmtree(stage_dir, ignore_errors=True)


if __name__ == "__main__":
    raise SystemExit(main())
