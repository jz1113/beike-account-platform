#!/usr/bin/env python3
"""贝壳 AIGC 内容管理平台 · 在线热备份工具（Format-1 快照 + 每日替换保留最新份数 + 防删库覆盖熔断）。

输出标准快照目录 <out>/<YYYYMMDDTHHMMSSZ>/：
- database.dump : PostgreSQL pg_dump 自定义格式热备（含 pg_restore --list 归档完整性校验）
- files.tar.gz  : uploads/、novels/、imports/ 压缩归档
- manifest.json : Format-1 清单、核心表行数（row_counts）及 SHA-256 校验值
- COMPLETE      : manifest.json 的 SHA-256 摘要标记

在确认新快照写入 `.staging_<timestamp>` 临时目录、校验数据库文件存在且非空并写入 COMPLETE、再原子重命名为正式快照目录后，
先执行【防删库骤降熔断检查】：
若检测到当前数据库核心业务表行数/体积较上一份健康快照出现异常骤降，立即保留上一份健康快照不被覆盖并输出告警；
正常情况下才清理超出保留份数的旧快照（默认 --keep-count 7，即保留最新 7 份；严禁在新快照成功前删除旧备份）。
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


STAGING_PREFIX = ".staging_"

CORE_TABLES = (
    "users",
    "quark_accounts",
    "quark_dedup_keys",
    "quark_authorizations",
    "books",
    "chapters",
)


def sha256_file(path: Path) -> str:
    h = hashlib.sha256()
    with path.open("rb") as f:
        for chunk in iter(lambda: f.read(1024 * 1024), b""):
            h.update(chunk)
    return h.hexdigest()


def collect_db_row_counts(is_pg: bool, pg_url: str, src_db: Path) -> dict[str, int]:
    counts: dict[str, int] = {}
    if is_pg:
        psql = shutil.which("psql")
        if not psql:
            return counts
        sql = " UNION ALL ".join(
            f"SELECT '{tbl}' AS t, COUNT(*)::bigint AS c FROM {tbl}" for tbl in CORE_TABLES
        )
        proc = subprocess.run(
            [psql, pg_url, "-t", "-A", "-F", "|", "-c", sql],
            capture_output=True,
            text=True,
            timeout=60,
        )
        if proc.returncode == 0:
            for line in proc.stdout.splitlines():
                parts = line.strip().split("|")
                if len(parts) == 2 and parts[0] in CORE_TABLES:
                    try:
                        counts[parts[0]] = int(parts[1])
                    except ValueError:
                        pass
        return counts

    if src_db.exists():
        conn = sqlite3.connect(f"file:{src_db}?mode=ro", uri=True, timeout=30.0)
        try:
            for tbl in CORE_TABLES:
                try:
                    row = conn.execute(f"SELECT COUNT(*) FROM {tbl}").fetchone()
                    if row:
                        counts[tbl] = int(row[0])
                except sqlite3.Error:
                    pass
        finally:
            conn.close()
    return counts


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

    # 验证自定义格式归档目录结构完整可读，杜绝半截坏包写入 COMPLETE
    pg_restore = shutil.which("pg_restore")
    if pg_restore:
        chk = subprocess.run(
            [pg_restore, "--list", str(dst_dump)],
            capture_output=True,
            text=True,
            timeout=120,
        )
        if chk.returncode != 0 or not chk.stdout.strip():
            raise RuntimeError(f"pg_restore --list 归档校验失败: {chk.stderr.strip()}")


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


def validate_staged_snapshot(stage_dir: Path, has_yuntu: bool = False) -> None:
    """切换正式目录前校验：数据库备份（SQLite/PostgreSQL）与文件归档必须存在且非空。"""
    required = ["database.dump", "files.tar.gz"]
    if has_yuntu:
        required.append("yuntu.db.dump")
    for name in required:
        target = stage_dir / name
        if not target.is_file():
            raise RuntimeError(f"备份校验失败：缺少 {name}，已中止并保留既有备份")
        if target.stat().st_size == 0:
            raise RuntimeError(f"备份校验失败：{name} 为空文件，已中止并保留既有备份")


def should_preserve_previous_snapshot(
    out_dir: Path,
    latest_name: str,
    new_counts: dict[str, int],
    new_dump_size: int,
) -> tuple[bool, str]:
    """防删库覆盖熔断：比对上一份完整历史快照，若核心表行数或库体积发生断崖式暴跌则保留上一份历史备份。"""
    if new_counts.get("users", 1) <= 0:
        return True, "当前库 users 表记录为 0，疑似异常清空"

    prev_dirs = sorted(
        p
        for p in out_dir.iterdir()
        if re.fullmatch(r"20\d{6}T\d{6}Z", p.name)
        and p.name != latest_name
        and p.is_dir()
        and not p.is_symlink()
        and (p / "COMPLETE").is_file()
        and (p / "manifest.json").is_file()
    )
    if not prev_dirs:
        return False, ""

    prev = prev_dirs[-1]
    prev_dump = prev / "database.dump"
    if prev_dump.is_file():
        prev_sz = prev_dump.stat().st_size
        if prev_sz >= 10 * 1024 * 1024 and new_dump_size < int(prev_sz * 0.60):
            return True, f"database.dump 体积骤降超过 40%（{prev_sz} -> {new_dump_size} 字节）"

    try:
        prev_manifest = json.loads((prev / "manifest.json").read_text(encoding="utf-8"))
        prev_counts = prev_manifest.get("row_counts") or {}
    except Exception:
        prev_counts = {}

    if isinstance(prev_counts, dict) and prev_counts:
        prev_qk = int(prev_counts.get("quark_accounts", 0) or 0)
        new_qk = int(new_counts.get("quark_accounts", 0) or 0)
        if prev_qk >= 100 and new_qk < int(prev_qk * 0.80):
            return True, f"quark_accounts 行数骤降超过 20%（{prev_qk} -> {new_qk}）"

        prev_books = int(prev_counts.get("books", 0) or 0)
        new_books = int(new_counts.get("books", 0) or 0)
        if prev_books >= 10 and new_books < int(prev_books * 0.70):
            return True, f"books 行数骤降超过 30%（{prev_books} -> {new_books}）"

    return False, ""


def cleanup_old_snapshots(
    out_dir: Path,
    latest_name: str,
    keep_count: int,
    new_counts: dict[str, int],
    new_dump_size: int,
    force_rotate: bool = False,
) -> int:
    if not (out_dir / latest_name / "COMPLETE").is_file():
        raise RuntimeError(f"最新快照缺少 COMPLETE 标记，拒绝清理旧备份: {latest_name}")

    if not force_rotate:
        preserve, reason = should_preserve_previous_snapshot(out_dir, latest_name, new_counts, new_dump_size)
        if preserve:
            print(
                f"[SECURITY-CIRCUIT-BREAKER] 检测到核心数据异常骤降（{reason}），已触发防毁库覆盖熔断，保留历史健康快照！",
                file=sys.stderr,
            )
            return 0

    removed = 0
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
    parser = argparse.ArgumentParser(description="贝壳 AIGC 内容管理平台热备份工具（Format-1 + 防删库覆盖熔断）")
    parser.add_argument("--pg-url", default=os.environ.get("DATABASE_URL", ""), help="PostgreSQL 连接串（默认读取 DATABASE_URL）")
    parser.add_argument("--db", default=default_db, help="线上 SQLite 数据库路径")
    parser.add_argument("--uploads", default="", help="上传文件目录（若为空则取数据根目录下 uploads）")
    parser.add_argument("--novels", default="", help="小说标准 TXT 归档目录（若为空则取数据根目录下 novels）")
    parser.add_argument("--imports", default="", help="原始书单导入目录（若为空则取数据根目录下 imports）")
    parser.add_argument("--out", default="/mnt/data/beike-aigc-backups", help="备份输出根目录")
    parser.add_argument("--keep-count", type=int, default=7, help="保留最新 N 份完整快照（默认 7，新快照校验并原子切换成功后才清理更早的备份）")
    parser.add_argument("--force-rotate", action="store_true", help="强制跳过数据骤降保护并按 keep-count 轮转")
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

    for item in out_dir.iterdir():
        if item.is_dir() and item.name.startswith((STAGING_PREFIX, ".staging-", ".replaced_")):
            shutil.rmtree(item, ignore_errors=True)

    stamp = dt.datetime.now(dt.timezone.utc).strftime("%Y%m%dT%H%M%SZ")
    stage_dir = out_dir / f"{STAGING_PREFIX}{stamp}"
    stage_dir.mkdir(parents=True, exist_ok=True)
    final_dir = out_dir / stamp

    try:
        db_file = stage_dir / "database.dump"
        row_counts = collect_db_row_counts(is_pg, pg_url, src_db)
        if is_pg:
            hot_backup_postgres(pg_url, db_file)
        else:
            hot_backup_sqlite(src_db, db_file)

        yuntu_db = base_dir / "yuntu" / "yuntu.db"
        if yuntu_db.exists():
            hot_backup_sqlite(yuntu_db, stage_dir / "yuntu.db.dump")

        files_tar = stage_dir / "files.tar.gz"
        with tarfile.open(files_tar, "w:gz") as tar:
            if uploads_dir.exists():
                tar.add(uploads_dir, arcname="uploads")
            if novels_dir.exists():
                tar.add(novels_dir, arcname="novels")
            if imports_dir.exists():
                tar.add(imports_dir, arcname="imports")
            yuntu_storage = base_dir / "yuntu" / "storage"
            if yuntu_storage.exists():
                tar.add(yuntu_storage, arcname="yuntu_storage")
            jd_dir = base_dir / "jd"
            if jd_dir.exists():
                tar.add(jd_dir, arcname="jd")
            covers_dir = base_dir / "covers"
            if covers_dir.exists():
                tar.add(covers_dir, arcname="covers")
            materials_dir = base_dir / "materials"
            if materials_dir.exists():
                tar.add(materials_dir, arcname="materials")

        (stage_dir / "objects").mkdir(exist_ok=True)
        # 切换为正式目录前的最终校验：数据库备份文件必须存在且非空，否则中止（旧备份保持原样）
        validate_staged_snapshot(stage_dir, has_yuntu=yuntu_db.exists())
        dump_size = db_file.stat().st_size
        manifest = {
            "format": 1,
            "source_bucket": "",
            "data_dir": str(base_dir),
            "row_counts": row_counts,
            "dump_size": dump_size,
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

        # 原子切换：先将同名旧目录（仅同秒重复执行时出现）挪到旁路目录，新快照改名成功后再删除，
        # 任何一步失败都不会提前丢失已有备份
        replaced_dir: Path | None = None
        if final_dir.exists():
            replaced_dir = out_dir / f".replaced_{stamp}"
            if replaced_dir.exists():
                shutil.rmtree(replaced_dir, ignore_errors=True)
            final_dir.rename(replaced_dir)
        try:
            stage_dir.rename(final_dir)
        except OSError:
            if replaced_dir is not None and replaced_dir.exists() and not final_dir.exists():
                replaced_dir.rename(final_dir)
            raise
        if replaced_dir is not None:
            shutil.rmtree(replaced_dir, ignore_errors=True)

        # 仅在新快照已完成原子切换后才清理超出保留份数的旧备份
        removed = cleanup_old_snapshots(
            out_dir,
            stamp,
            args.keep_count,
            row_counts,
            dump_size,
            force_rotate=args.force_rotate,
        )
        print(f"[OK] Format-1 热备份完成: {final_dir} (manifest={manifest_hash[:16]}..., 行数={row_counts}, 清理旧备份={removed})")
        return 0
    finally:
        if stage_dir.exists():
            shutil.rmtree(stage_dir, ignore_errors=True)


if __name__ == "__main__":
    raise SystemExit(main())
