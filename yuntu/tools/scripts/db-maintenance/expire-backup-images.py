#!/usr/bin/env python3
"""Expire image payloads in the explicitly supplied Beike SQLite backup directories."""

import argparse
from pathlib import PurePosixPath
import os
from pathlib import Path
import re
import sqlite3
import time
from urllib.parse import unquote

IMAGE_EXTENSIONS = frozenset(
    ".jpg .jpeg .png .webp .gif .avif .bmp .tif .tiff .heic .heif .svg .ico .jxl".split()
)
TRANSIENT_TABLES = frozenset(
    {"_BeikeMigration", "CollectionCache", "KeywordLookupCache", "GenerationSubmission"}
)
STORAGE_REF_RE = re.compile(r"/storage/([^\s\"'\\<>)?#]+)")
PROTECTED_SEGMENTS = frozenset({"official", "assistant-attachments", "pets"})


def database_rules(db):
    def columns(table):
        return {row[1] for row in db.execute(f'PRAGMA table_info("{table}")')}

    tasks = columns("ImageTask")
    if {"mediaType", "status", "updatedAt"} <= tasks:
        # 仅清理过期的临时图片生成任务记录，保留资产库与官方种子。
        yield "ImageTask", """COALESCE("mediaType",'image') = 'image'
            AND "status" IN ('SUCCESS', 'FAILURE')
            AND julianday("updatedAt") <= julianday(?, 'unixepoch')"""


def collect_db_storage_refs(db, refs):
    tables = [
        row[0]
        for row in db.execute(
            "SELECT name FROM sqlite_master WHERE type = 'table' AND name NOT LIKE 'sqlite_%'"
        )
        if row[0] not in TRANSIENT_TABLES
    ]
    for table in tables:
        escaped_table = table.replace('"', '""')
        cols = [
            row[1]
            for row in db.execute(f'PRAGMA table_info("{escaped_table}")')
            if "BLOB" not in (row[2] or "").upper()
        ]
        if not cols:
            continue
        select_exprs = ", ".join(
            f'COALESCE(CAST("{c.replace(chr(34), chr(34)*2)}" AS TEXT), \'\')' for c in cols
        )
        where_exprs = " OR ".join(
            f'COALESCE(instr("{c.replace(chr(34), chr(34)*2)}", \'/storage/\'), 0) > 0'
            for c in cols
        )
        for row in db.execute(f'SELECT {select_exprs} FROM "{escaped_table}" WHERE {where_exprs}'):
            for val in row:
                if not val:
                    continue
                for match in STORAGE_REF_RE.finditer(val):
                    raw_rel = match.group(1).lstrip("/")
                    for variant in (raw_rel, unquote(raw_rel)):
                        norm = str(PurePosixPath("/" + variant)).lstrip("/")
                        if norm and norm != ".":
                            refs.add(norm)


def expire_database(path, cutoff, apply):
    with path.open("rb") as stream:
        if stream.read(16) != b"SQLite format 3\0":
            return 0
    if path.stat().st_nlink != 1:
        raise ValueError("snapshot has multiple hard links")
    mode = "rw" if apply else "ro"
    db = sqlite3.connect(f"{path.resolve().as_uri()}?mode={mode}", uri=True, timeout=10)
    try:
        if apply:
            db.execute("PRAGMA foreign_keys = ON")
            db.execute("PRAGMA secure_delete = ON")
            db.execute("BEGIN IMMEDIATE")
        count = 0
        for table, predicate in database_rules(db):
            query = f'FROM "{table}" WHERE {predicate}'
            if apply:
                count += db.execute("DELETE " + query, (cutoff,)).rowcount
            else:
                count += db.execute("SELECT count(*) " + query, (cutoff,)).fetchone()[0]
        if apply:
            if count and db.execute("PRAGMA quick_check").fetchall() != [("ok",)]:
                raise ValueError("SQLite integrity check failed")
            db.commit()
            if count:
                db.execute("VACUUM")
                busy, _, _ = db.execute("PRAGMA wal_checkpoint(TRUNCATE)").fetchone()
                if busy:
                    raise ValueError("SQLite checkpoint is busy")
        return count
    finally:
        db.close()


def walk(root):
    for directory, directories, files in os.walk(root):
        directories[:] = [name for name in directories if name not in {".git", "node_modules"}]
        folder = Path(directory)
        for name in files:
            path = folder / name
            if not path.is_symlink() and path.is_file():
                yield path


def storage_rel_from_backup(root, path):
    rel_parts = path.relative_to(root).parts
    if root.name == "storage":
        return PurePosixPath(*rel_parts).as_posix()
    if "storage" in rel_parts:
        idx = rel_parts.index("storage")
        sub = rel_parts[idx + 1 :]
        if sub:
            return PurePosixPath(*sub).as_posix()
    return None


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("--apply", action="store_true")
    parser.add_argument("roots", nargs="+", type=Path)
    args = parser.parse_args()
    cutoff = time.time() - 24 * 60 * 60
    records = images = errors = 0
    for root in args.roots:
        if root.is_symlink() or not root.is_dir():
            continue
        all_paths = list(walk(root))
        db_paths = [p for p in all_paths if p.suffix == ".db" or p.name.endswith(".db.catalog-reset")]
        other_paths = [p for p in all_paths if p not in set(db_paths)]
        referenced = set()
        for path in db_paths:
            try:
                records += expire_database(path, cutoff, args.apply)
                conn = sqlite3.connect(f"{path.resolve().as_uri()}?mode=ro", uri=True, timeout=10)
                try:
                    collect_db_storage_refs(conn, referenced)
                finally:
                    conn.close()
            except (OSError, sqlite3.Error, ValueError) as error:
                print(f"{path}: {error}", flush=True)
                errors += 1
        for path in other_paths:
            try:
                rel = storage_rel_from_backup(root, path)
                if not rel or path.suffix.lower() not in IMAGE_EXTENSIONS:
                    continue
                if set(PurePosixPath(rel).parts) & PROTECTED_SEGMENTS:
                    continue
                if rel in referenced:
                    continue
                if path.stat().st_mtime <= cutoff:
                    if args.apply:
                        path.unlink()
                    images += 1
            except (OSError, ValueError) as error:
                print(f"{path}: {error}", flush=True)
                errors += 1
    print(f"{'applied' if args.apply else 'preview'}: images={images} records={records} errors={errors}")
    return 1 if errors else 0


if __name__ == "__main__":
    raise SystemExit(main())
