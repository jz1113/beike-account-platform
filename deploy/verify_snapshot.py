#!/usr/bin/env python3
"""核验平台快照、创作库和历史对象的完整性。"""
import datetime
import hashlib
import json
import pathlib
import re
import shutil
import sqlite3
import sys

def sha256_file(path: pathlib.Path) -> str:
    digest = hashlib.sha256()
    with path.open('rb') as f:
        for block in iter(lambda: f.read(1 << 20), b''):
            digest.update(block)
    return digest.hexdigest()

def check_key(key):
    if not key.startswith('quark/') or any(part in ('.', '..', '') for part in key.split('/')):
        raise ValueError(f'无法识别截图键：{key}')

def check_digest_in_key(key, digest):
    parts = key.split('/')
    if len(parts) == 5 and re.fullmatch(r'[0-9a-f]{64}', parts[3]) and parts[3] != digest:
        raise ValueError(f'文件内容与版本键不符：{key}')

def verify_snapshot(source: pathlib.Path) -> dict:
    if sha256_file(source / 'manifest.json') != (source / 'COMPLETE').read_text().strip():
        raise ValueError('备份未完成或清单校验失败')
    manifest = json.loads((source / 'manifest.json').read_text())
    if manifest['format'] != 1:
        raise ValueError('不支持的备份版本')
    files = manifest['files']
    required = {'database.dump', 'files.tar.gz'}
    if not required.issubset(files) or not set(files).issubset(required | {'yuntu.db.dump'}):
        raise ValueError('备份文件清单不完整或含未知文件')
    creator_db = source / 'yuntu.db.dump'
    if creator_db.exists() and 'yuntu.db.dump' not in files:
        if 'database_engine' in manifest:
            raise ValueError('创作库缺少 SHA-256')
        with sqlite3.connect(creator_db.as_uri() + '?mode=ro&immutable=1', uri=True) as db:
            if db.execute('PRAGMA integrity_check').fetchall() != [('ok',)]:
                raise ValueError('旧版创作库未通过 SQLite 完整性检查')
        print('旧版快照创作库已通过结构检查，原清单缺少内容摘要', file=sys.stderr)
    for name in files:
        if sha256_file(source / name) != manifest['files'][name]:
            raise ValueError(f'备份文件校验失败：{name}')
    for key, entry in manifest['objects'].items():
        check_key(key)
        digest = entry['sha256']
        if not re.fullmatch(r'[0-9a-f]{64}', digest):
            raise ValueError('非法摘要')
        blob = source / 'objects' / digest
        if blob.stat().st_size != entry['size'] or sha256_file(blob) != digest:
            raise ValueError(f'备份对象校验失败：{key}')
        check_digest_in_key(key, digest)

    return manifest


def cleanup_old_snapshots(out_dir: pathlib.Path, latest_name: str, keep_count: int) -> int:
    """只轮转截至本次备份时间、由当前格式发布的完整快照。"""
    if not (out_dir / latest_name / 'COMPLETE').is_file():
        raise ValueError(f'最新快照缺少完成标记：{latest_name}')
    if keep_count <= 0:
        return 0

    retained = 1
    removed = 0
    for old in sorted(out_dir.iterdir(), reverse=True):
        if not re.fullmatch(r'20\d{6}T\d{6}Z', old.name) or old.name >= latest_name:
            continue
        if old.is_symlink() or not old.is_dir() or not (old / 'COMPLETE').is_file():
            continue
        try:
            if retained < keep_count:
                verify_snapshot(old)
                retained += 1
                continue
            # 仅清理已发布的本格式目录，其他格式与未完成的恢复现场单独保留。
            manifest = old / 'manifest.json'
            if sha256_file(manifest) != (old / 'COMPLETE').read_text().strip():
                continue
            if json.loads(manifest.read_text()).get('format') == 1:
                shutil.rmtree(old)
                removed += 1
        except (OSError, ValueError, KeyError, AttributeError, TypeError, sqlite3.Error) as exc:
            print(f'保留无法核验的历史快照 {old.name}：{exc}', file=sys.stderr)
    return removed


if __name__ == "__main__":
    source = pathlib.Path(sys.argv[1]).resolve(strict=True)
    manifest = verify_snapshot(source)
    timestamp = manifest.get('created_at') or source.name
    if re.fullmatch(r'20\d{6}T\d{6}Z', timestamp):
        stamp = datetime.datetime.strptime(timestamp, '%Y%m%dT%H%M%SZ').replace(tzinfo=datetime.timezone.utc)
        age_hours = (datetime.datetime.now(datetime.timezone.utc) - stamp).total_seconds() / 3600
        if age_hours > 36:
            print(f'警告：备份 {timestamp} 已滞后超过 36 小时，请检查 beike-aigc-backup.service！', file=sys.stderr)
