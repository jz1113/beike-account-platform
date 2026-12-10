#!/usr/bin/env python3
"""融合平台热备份。校验双库与本地文件后发布快照，数据骤降时保留上次完整备份。"""
from __future__ import annotations

import argparse
import datetime as dt
import fcntl
import json
import os
import re
import selectors
import shutil
import sqlite3
import subprocess
import sys
import tarfile
import tempfile
import time
import urllib.parse
from pathlib import Path

from verify_snapshot import cleanup_old_snapshots, sha256_file


STAGING_PREFIX = ".staging_"

CORE_TABLES = (
    "users",
    "quark_accounts",
    "quark_dedup_keys",
    "quark_authorizations",
    "books",
    "chapters",
    "jd_sku_pool",
    "jd_contents",
    "jd_visual_assets",
)


def resolve_default_data_root() -> Path:
    explicit = os.environ.get("BEIKE_DATA_DIR", "").strip()
    if explicit:
        return Path(explicit)
    for candidate in (Path("/mnt/data/beike-aigc/data"), Path("/var/lib/beike-aigc")):
        if candidate.is_dir():
            return candidate
    if os.environ.get("DATABASE_URL", "").strip() and Path("./data").is_dir():
        return Path("./data")
    return Path("/var/lib/beike-aigc")


def is_postgres_dsn(dsn: str) -> bool:
    if not dsn:
        return False
    if dsn.startswith(("postgres://", "postgresql://")) or re.match(r"^[A-Za-z_][A-Za-z_0-9]*\s*=", dsn):
        return True
    raise ValueError("DATABASE_URL 应为 PostgreSQL URI 或 libpq 的 key=value 连接串")


def _split_pg_uri_password(pg_url: str) -> tuple[str, str | None]:
    parsed = urllib.parse.urlsplit(pg_url)
    password: str | None = None
    netloc = parsed.netloc
    if "@" in netloc:
        userinfo, hostport = netloc.rsplit("@", 1)
        if ":" in userinfo:
            user_part, raw_pw = userinfo.split(":", 1)
            password = urllib.parse.unquote(raw_pw)
            netloc = f"{user_part}@{hostport}" if user_part else hostport
    query = parsed.query
    if query:
        pairs = urllib.parse.parse_qsl(query, keep_blank_values=True)
        kept_pairs: list[tuple[str, str]] = []
        removed_q_pw = False
        for k, v in pairs:
            if k == "password":
                password = v
                removed_q_pw = True
            else:
                kept_pairs.append((k, v))
        if removed_q_pw:
            query = urllib.parse.urlencode(kept_pairs)
    if password is None:
        return pg_url, None
    clean_url = urllib.parse.urlunsplit((parsed.scheme, netloc, parsed.path, query, parsed.fragment))
    return clean_url, password


def _split_pg_conninfo_password(dsn: str) -> tuple[str, str | None]:
    n = len(dsn)
    i = 0
    kept_segments: list[str] = []
    password: str | None = None
    while i < n:
        while i < n and dsn[i].isspace():
            i += 1
        if i >= n:
            break
        seg_start = i
        key_start = i
        while i < n and (dsn[i].isalnum() or dsn[i] == "_"):
            i += 1
        key = dsn[key_start:i]
        while i < n and dsn[i].isspace():
            i += 1
        if not key or i >= n or dsn[i] != "=":
            kept_segments.append(dsn[seg_start:])
            break
        i += 1
        while i < n and dsn[i].isspace():
            i += 1
        val_chars: list[str] = []
        if i < n and dsn[i] == "'":
            i += 1
            while i < n:
                ch = dsn[i]
                if ch == "\\" and i + 1 < n:
                    val_chars.append(dsn[i + 1])
                    i += 2
                elif ch == "'":
                    i += 1
                    break
                else:
                    val_chars.append(ch)
                    i += 1
        else:
            while i < n and not dsn[i].isspace():
                ch = dsn[i]
                if ch == "\\" and i + 1 < n:
                    val_chars.append(dsn[i + 1])
                    i += 2
                else:
                    val_chars.append(ch)
                    i += 1
        seg_end = i
        if key == "password":
            password = "".join(val_chars)
        else:
            kept_segments.append(dsn[seg_start:seg_end])
    if password is None:
        return dsn, None
    return " ".join(kept_segments), password


def split_postgres_dsn_password(pg_url: str) -> tuple[str, str | None]:
    """从 PostgreSQL URI 或 libpq key=value 连接串中剥离密码，避免命令行参数暴露口令。"""
    if pg_url.startswith(("postgres://", "postgresql://")):
        return _split_pg_uri_password(pg_url)
    return _split_pg_conninfo_password(pg_url)


def build_pg_env(password: str | None) -> dict[str, str] | None:
    if password is None:
        return None
    env = os.environ.copy()
    env["PGPASSWORD"] = password
    return env


def run_pg_client(
    command: list[str],
    operation: str,
    timeout: int,
    env: dict[str, str] | None = None,
) -> subprocess.CompletedProcess:
    # 客户端命令与错误输出可能含有连接串，面向日志仅保留阶段、状态码与超时。
    try:
        result = subprocess.run(command, capture_output=True, text=True, timeout=timeout, env=env)
    except subprocess.TimeoutExpired:
        raise RuntimeError(f"{operation}超时，已有快照已保留") from None
    if result.returncode != 0:
        raise RuntimeError(f"{operation}失败（退出码 {result.returncode}），请检查数据库配置、权限和连接状态")
    return result


def sqlite_row_counts(src_db: Path) -> dict[str, int]:
    counts: dict[str, int] = {}
    if src_db.exists():
        conn = sqlite3.connect(f"{src_db.resolve().as_uri()}?mode=ro", uri=True, timeout=30.0)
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


def read_exported_snapshot(stream, timeout: int) -> tuple[str, dict[str, int]]:
    deadline = time.monotonic() + timeout
    data = bytearray()
    with selectors.DefaultSelector() as selector:
        selector.register(stream, selectors.EVENT_READ)
        while not data.endswith(b"\nBEIKE_SNAPSHOT_READY\n"):
            remaining = deadline - time.monotonic()
            if remaining <= 0 or not selector.select(remaining):
                raise RuntimeError("等待 PostgreSQL 导出事务快照超时")
            chunk = os.read(stream.fileno(), 4096)
            if not chunk or len(data) + len(chunk) > 8192:
                raise RuntimeError("PostgreSQL 未返回完整的事务快照和核心表行数")
            data.extend(chunk)
    lines = data.decode("ascii", errors="replace").splitlines()
    if not re.fullmatch(r"[0-9A-Fa-f]+-[0-9A-Fa-f]+-[0-9]+", lines[0]):
        raise RuntimeError("PostgreSQL 事务快照标识无效")
    counts = {}
    for line in lines[1:-1]:
        key, _, value = line.partition("|")
        if key not in CORE_TABLES or key in counts or not re.fullmatch(r"[0-9]+", value):
            raise RuntimeError("PostgreSQL 事务快照的核心表行数无效")
        counts[key] = int(value)
    if set(counts) != set(CORE_TABLES):
        raise RuntimeError("PostgreSQL 事务快照缺少核心表行数")
    return lines[0], counts


def hot_backup_postgres(pg_url: str, dst_dump: Path) -> dict[str, int]:
    psql = shutil.which("psql")
    if not psql:
        raise RuntimeError("PostgreSQL 一致性备份需要安装 psql")
    safe_dsn, pg_password = split_postgres_dsn_password(pg_url)
    pg_env = build_pg_env(pg_password)
    count_sql = " UNION ALL ".join(f"SELECT '{name}', COUNT(*) FROM {name}" for name in CORE_TABLES)
    command = [psql, "--dbname", safe_dsn, "--no-password", "-X", "-qAt", "-F", "|", "-v", "ON_ERROR_STOP=1", "-f", "-"]
    query = (
        "BEGIN ISOLATION LEVEL REPEATABLE READ READ ONLY;\n"
        "SET LOCAL statement_timeout='60s';\n"
        "SELECT pg_export_snapshot();\n"
        f"{count_sql};\n"
        "\\echo BEIKE_SNAPSHOT_READY\n"
    )
    # 保持只读导出事务存活，直到 pg_dump 读完该快照。关闭 psql 会自动结束事务。
    with subprocess.Popen(command, stdin=subprocess.PIPE, stdout=subprocess.PIPE, stderr=subprocess.DEVNULL, env=pg_env) as proc:
        try:
            proc.stdin.write(query.encode("ascii"))
            proc.stdin.flush()
            snapshot, counts = read_exported_snapshot(proc.stdout, 60)
            dump_postgres_snapshot(pg_url, dst_dump, snapshot)
            return counts
        except BrokenPipeError:
            raise RuntimeError("PostgreSQL 事务快照连接已关闭") from None
        finally:
            try:
                proc.stdin.close()
            except BrokenPipeError:
                pass
            try:
                proc.wait(timeout=2)
            except subprocess.TimeoutExpired:
                proc.kill()
                proc.wait()


def dump_postgres_snapshot(pg_url: str, dst_dump: Path, snapshot: str) -> None:
    pg_dump = shutil.which("pg_dump")
    if not pg_dump:
        raise RuntimeError("未检测到 pg_dump 命令，请先安装 postgresql-client")
    safe_dsn, pg_password = split_postgres_dsn_password(pg_url)
    pg_env = build_pg_env(pg_password)
    run_pg_client(
        [pg_dump, "--dbname", safe_dsn, "--no-password", "--snapshot", snapshot, "--format=custom", "--no-owner", "--no-acl", "--file", str(dst_dump)],
        "pg_dump 备份", 600, env=pg_env,
    )
    if not dst_dump.exists() or dst_dump.stat().st_size == 0:
        raise RuntimeError(f"pg_dump 输出为空: {dst_dump}")

    # 验证自定义格式归档目录结构完整可读，杜绝半截坏包写入 COMPLETE
    pg_restore = shutil.which("pg_restore")
    if pg_restore:
        chk = run_pg_client([pg_restore, "--list", str(dst_dump)], "pg_restore 归档校验", 120)
        if not chk.stdout.strip():
            raise RuntimeError("pg_restore 返回空归档目录")


def hot_backup_sqlite(src_db: Path, dst_db: Path) -> None:
    if not src_db.exists():
        raise FileNotFoundError(f"数据库文件不存在: {src_db}")
    src_conn = sqlite3.connect(f"{src_db.resolve().as_uri()}?mode=ro", uri=True, timeout=30.0)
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


def tar_add_live_dir(tar: tarfile.TarFile, directory: Path, arcname: str) -> None:
    """打包活目录时对扫描到归档期间消失的临时文件/目录做 FileNotFoundError 容错，避免中止整次备份。"""
    root = directory.resolve()
    try:
        tar.add(root, arcname=arcname, recursive=False)
    except FileNotFoundError:
        return
    for dirpath, dirnames, filenames in os.walk(root, followlinks=False, onerror=lambda _err: None):
        dirnames.sort()
        filenames.sort()
        cur_dir = Path(dirpath)
        for entry_name in dirnames:
            entry_path = cur_dir / entry_name
            rel = entry_path.relative_to(root).as_posix()
            try:
                tar.add(entry_path, arcname=f"{arcname}/{rel}", recursive=False)
            except FileNotFoundError:
                continue
        for entry_name in filenames:
            entry_path = cur_dir / entry_name
            rel = entry_path.relative_to(root).as_posix()
            try:
                tar.add(entry_path, arcname=f"{arcname}/{rel}", recursive=False)
            except FileNotFoundError:
                continue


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
    has_creator: bool,
) -> tuple[bool, str]:
    """防删库覆盖熔断：比对上一份完整历史快照，若核心表行数或库体积发生断崖式暴跌则保留上一份历史备份。"""
    if new_counts.get("users", 0) <= 0:
        return True, "当前库缺少 users 核心表或没有账号记录"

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
    if (prev / "yuntu.db.dump").is_file() and not has_creator:
        return True, "历史快照含有创作数据库，本次未找到该库"
    prev_dump = prev / "database.dump"
    if prev_dump.is_file():
        prev_sz = prev_dump.stat().st_size
        if prev_sz >= 10 * 1024 * 1024 and new_dump_size < int(prev_sz * 0.60):
            return True, f"database.dump 体积骤降超过 40%（{prev_sz} -> {new_dump_size} 字节）"

    try:
        manifest_path = prev / "manifest.json"
        if sha256_file(manifest_path) != (prev / "COMPLETE").read_text().strip():
            return True, "上一份快照的清单校验失败，无法安全轮换"
        prev_manifest = json.loads(manifest_path.read_text(encoding="utf-8"))
        prev_counts = prev_manifest.get("row_counts") or {}
    except (OSError, ValueError, AttributeError):
        return True, "上一份快照清单无法读取，无法安全轮换"

    if isinstance(prev_counts, dict) and prev_counts:
        prev_qk = int(prev_counts.get("quark_accounts", 0) or 0)
        new_qk = int(new_counts.get("quark_accounts", 0) or 0)
        if prev_qk >= 100 and new_qk < int(prev_qk * 0.80):
            return True, f"quark_accounts 行数骤降超过 20%（{prev_qk} -> {new_qk}）"

        prev_books = int(prev_counts.get("books", 0) or 0)
        new_books = int(new_counts.get("books", 0) or 0)
        if prev_books >= 10 and new_books < int(prev_books * 0.70):
            return True, f"books 行数骤降超过 30%（{prev_books} -> {new_books}）"

        for tbl in ("jd_sku_pool", "jd_contents", "jd_visual_assets"):
            prev_n = int(prev_counts.get(tbl, 0) or 0)
            new_n = int(new_counts.get(tbl, 0) or 0)
            if prev_n >= 10 and new_n < int(prev_n * 0.70):
                return True, f"{tbl} 行数骤降超过 30%（{prev_n} -> {new_n}）"

    return False, ""


def main() -> int:
    data_root = resolve_default_data_root()
    preferred_db = data_root / "beike_aigc.db"
    legacy_db = data_root / "novel.db"
    default_db = os.environ.get("DB_PATH") or (legacy_db if legacy_db.exists() and not preferred_db.exists() else preferred_db)
    parser = argparse.ArgumentParser(description="贝壳 AIGC 内容管理平台热备份工具（Format-1 + 防删库覆盖熔断）")
    parser.add_argument("--pg-url", default=os.environ.get("DATABASE_URL", ""), help="PostgreSQL 连接串（默认读取 DATABASE_URL）")
    parser.add_argument("--db", default=None, help="线上 SQLite 数据库路径")
    parser.add_argument("--uploads", default="", help="上传文件目录（若为空则取数据根目录下 uploads）")
    parser.add_argument("--novels", default="", help="小说标准 TXT 归档目录（若为空则取数据根目录下 novels）")
    parser.add_argument("--imports", default="", help="原始书单导入目录（若为空则取数据根目录下 imports）")
    parser.add_argument("--out", default="/var/backups/beike-aigc", help="备份输出根目录")
    parser.add_argument("--keep-count", type=int, default=7, help="保留最新 N 份完整快照（默认 7，新快照校验并原子切换成功后才清理更早的备份）")
    parser.add_argument("--force-rotate", action="store_true", help="强制跳过数据骤降保护并按 keep-count 轮转")
    args = parser.parse_args()
    args._db_explicit = args.db is not None or bool(os.environ.get("DB_PATH", "").strip())
    if args.db is None:
        args.db = default_db

    if args.keep_count < 0:
        parser.error("--keep-count 必须大于或等于 0")
    out_dir = Path(args.out).resolve()
    out_dir.mkdir(parents=True, exist_ok=True, mode=0o700)
    with (out_dir / ".backup.lock").open("a") as lock:
        fcntl.flock(lock, fcntl.LOCK_EX)
        return create_snapshot(args, data_root, out_dir)


def create_snapshot(args, data_root: Path, out_dir: Path) -> int:
    pg_url = (args.pg_url or "").strip()
    is_pg = is_postgres_dsn(pg_url)
    src_db = Path(args.db).resolve()
    explicit_data_dir = os.environ.get("BEIKE_DATA_DIR", "").strip()
    if explicit_data_dir:
        base_dir = data_root.resolve()
    elif getattr(args, "_db_explicit", False):
        base_dir = src_db.parent
    else:
        base_dir = data_root.resolve()
    uploads_dir = Path(args.uploads).resolve() if args.uploads else base_dir / "uploads"
    novels_dir = Path(args.novels).resolve() if args.novels else base_dir / "novels"
    imports_dir = Path(args.imports).resolve() if args.imports else base_dir / "imports"
    creator_options = {}
    config_file = os.environ.get("BEIKE_CONFIG_FILE")
    if config_file:
        creator_options = json.loads(Path(config_file).read_text(encoding="utf-8"))
    def creator_path(key: str, default: Path) -> Path:
        return Path(os.environ.get(key, creator_options.get(key, "")).strip() or default)
    creator_data = creator_path("AZHUO_DATA_DIR", base_dir / "yuntu")
    yuntu_storage = creator_path("AZHUO_CACHE_DIR", creator_data / "storage")
    while True:
        stamp = dt.datetime.now(dt.timezone.utc).strftime("%Y%m%dT%H%M%SZ")
        final_dir = out_dir / stamp
        if not final_dir.exists():
            break
        time.sleep(0.2)
    stage_dir = Path(tempfile.mkdtemp(prefix=STAGING_PREFIX, dir=out_dir))

    try:
        db_file = stage_dir / "database.dump"
        if is_pg:
            row_counts = hot_backup_postgres(pg_url, db_file)
        else:
            hot_backup_sqlite(src_db, db_file)
            row_counts = sqlite_row_counts(db_file)
        yuntu_db = creator_data / "yuntu.db"
        has_yuntu = yuntu_db.exists()
        if has_yuntu:
            hot_backup_sqlite(yuntu_db, stage_dir / "yuntu.db.dump")

        files_tar = stage_dir / "files.tar.gz"
        archive_dirs = {
            "uploads": uploads_dir,
            "novels": novels_dir,
            "imports": imports_dir,
            "yuntu_channel_secrets": creator_data / "channel-secrets",
            "yuntu_media_review": creator_data / "media-review",
            "yuntu_storage": yuntu_storage,
            "jd": base_dir / "jd",
            "covers": base_dir / "covers",
            "materials": base_dir / "materials",
        }
        with tarfile.open(files_tar, "w:gz") as tar:
            for name, directory in archive_dirs.items():
                if out_dir.is_relative_to(directory.resolve()):
                    raise ValueError("备份输出目录不可位于被归档的素材目录中")
                if directory.exists():
                    tar_add_live_dir(tar, directory, name)

        (stage_dir / "objects").mkdir(exist_ok=True)
        # 切换为正式目录前的最终校验：数据库备份文件必须存在且非空，否则中止（旧备份保持原样）
        validate_staged_snapshot(stage_dir, has_yuntu=has_yuntu)
        dump_size = db_file.stat().st_size
        manifest = {
            "format": 1,
            "created_at": stamp,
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
        if (stage_dir / "yuntu.db.dump").is_file():
            manifest["files"]["yuntu.db.dump"] = sha256_file(stage_dir / "yuntu.db.dump")
        manifest["database_engine"] = "postgres" if is_pg else "sqlite"
        if not args.force_rotate:
            preserve, reason = should_preserve_previous_snapshot(out_dir, stamp, row_counts, dump_size, "yuntu.db.dump" in manifest["files"])
            if preserve:
                raise RuntimeError(f"数据骤降保护：{reason}。新快照未发布，保留已有备份。")
        manifest_path = stage_dir / "manifest.json"
        manifest_path.write_text(json.dumps(manifest, ensure_ascii=False, indent=2) + "\n", encoding="utf-8")
        manifest_hash = sha256_file(manifest_path)
        (stage_dir / "COMPLETE").write_text(manifest_hash + "\n", encoding="utf-8")

        for p in stage_dir.rglob("*"):
            os.chmod(p, 0o700 if p.is_dir() else 0o600)
        os.chmod(stage_dir, 0o700)

        stage_dir.rename(final_dir)
        removed = cleanup_old_snapshots(out_dir, stamp, args.keep_count)
        print(f"[OK] Format-1 热备份完成: {final_dir} (manifest={manifest_hash[:16]}..., 行数={row_counts}, 清理旧备份={removed})")
        return 0
    finally:
        if stage_dir.exists():
            shutil.rmtree(stage_dir, ignore_errors=True)


if __name__ == "__main__":
    try:
        raise SystemExit(main())
    except subprocess.TimeoutExpired:
        raise SystemExit("数据库备份命令超时，已有快照已保留") from None
