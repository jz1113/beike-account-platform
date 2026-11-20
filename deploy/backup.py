#!/usr/bin/env python3
"""Versioned Beike backup and restore. Python 3 standard library and PostgreSQL clients."""
import argparse
import base64
import contextlib
import datetime
import email.utils
import fcntl
import hashlib
import hmac
import http.client
import json
import mimetypes
import os
from pathlib import Path
import re
import shutil
import ssl
import subprocess
import sys
import tarfile
import tempfile
from urllib.parse import quote, urlsplit

FORMAT = 1
MAX_IMAGE = 12 << 20
REFS = """
SELECT DISTINCT key FROM (
 SELECT screenshot_key AS key FROM public.quark_authorizations
 UNION ALL SELECT before->>'screenshot_key' FROM public.quark_auth_events
 UNION ALL SELECT after->>'screenshot_key' FROM public.quark_auth_events
) AS refs WHERE key <> '' ORDER BY key
"""


def file_hash(path):
    digest = hashlib.sha256()
    with path.open('rb') as f:
        for block in iter(lambda: f.read(1 << 20), b''):
            digest.update(block)
    return digest.hexdigest()


def pg(tool, database, *args):
    # Keep production peer authentication. Explicit PGUSER uses normal libpq settings.
    if os.geteuid() == 0 and not os.getenv('PGUSER'):
        return ['runuser', '-u', 'postgres', '--', tool, '-p', '55434', '-d', database, *args]
    return [tool, '-p', os.getenv('PGPORT', '55434'), '-d', database, *args]


def query(database, sql):
    return subprocess.check_output(pg('psql', database, '-XAtq', '-v', 'ON_ERROR_STOP=1', '-c', sql), text=True)


@contextlib.contextmanager
def snapshot(database):
    with subprocess.Popen(pg('psql', database, '-XAtq', '-v', 'ON_ERROR_STOP=1'),
                          stdin=subprocess.PIPE, stdout=subprocess.PIPE, text=True) as process:
        try:
            process.stdin.write("BEGIN ISOLATION LEVEL REPEATABLE READ READ ONLY;\nSELECT pg_export_snapshot();\n")
            process.stdin.flush()
            token = process.stdout.readline().strip()
            if not re.fullmatch(r'[\da-fA-F]+-[\da-fA-F]+-\d+', token):
                raise ValueError('无法导出 PostgreSQL 一致性快照')
            yield token
        finally:
            process.stdin.close()  # disconnect releases the snapshot


def references(database, token):
    tx = f"BEGIN ISOLATION LEVEL REPEATABLE READ READ ONLY; SET TRANSACTION SNAPSHOT '{token}'; SET LOCAL row_security=off;"
    present = query(database, tx + "SELECT num_nonnulls(to_regclass('public.quark_authorizations'),to_regclass('public.quark_auth_events'));").strip()
    if present == '0':  # Pre-0013 installations have no authorization domain.
        applied = query(database, tx + "SELECT EXISTS(SELECT 1 FROM public.schema_migrations WHERE version='0013_quark_authorization.sql');").strip()
        if applied == 'f':
            return []
    if present != '2':
        raise ValueError('授权表和事件表不完整')
    return [json.loads(line) for line in query(database, tx + f'SELECT to_json(key) FROM ({REFS}) q').split('\n') if line]


class Oss:
    def __init__(self, env=None):
        self.env = dict(os.environ if env is None else env)
        self.bucket = self.env.get('OSS_BUCKET', '').strip()
        endpoint = self.env.get('OSS_ENDPOINT', '').strip()
        self.access = self.env.get('OSS_ACCESS_KEY_ID', '').strip()
        self.secret = self.env.get('OSS_ACCESS_KEY_SECRET', '').strip()
        if any((self.bucket, endpoint, self.access, self.secret)) and not all((self.bucket, endpoint, self.access, self.secret)):
            raise ValueError('OSS 配置不完整')
        self.host = None
        if self.bucket:
            parsed = urlsplit(endpoint if '://' in endpoint else 'https://' + endpoint)
            if not re.fullmatch(r'[a-z0-9][a-z0-9.-]*', self.bucket) or not parsed.hostname or parsed.username or parsed.path not in ('', '/') or parsed.query or parsed.fragment:
                raise ValueError('OSS bucket 或 endpoint 无效')
            self.host = self.bucket + '.' + parsed.hostname
            self.port = parsed.port or 443
            self.tls = ssl.create_default_context(cafile=self.env.get('SSL_CERT_FILE') or None)

    def request(self, method, key, body=None, kind=''):
        date = email.utils.formatdate(usegmt=True)
        headers = {'Date': date}
        if method == 'PUT':
            headers.update({'x-oss-forbid-overwrite': 'true', 'Content-Type': kind})
        if self.env.get('OSS_REGION') or self.env.get('OSS_SECURITY_TOKEN'):
            binary = self.env.get('BEIKE_OSS_SIGNER') or str(Path(__file__).resolve().parents[1]/'beike-platform')
            request = {'Method': method, 'URL': f'https://{self.host}:{self.port}/'+quote(key, safe='/'),
                       'Key': key, 'Headers': headers}
            result = subprocess.run([binary, 'oss-sign-v4'], input=json.dumps(request), env=self.env,
                                    text=True, stdout=subprocess.PIPE, check=True, timeout=10)
            headers = json.loads(result.stdout)
        else:
            condition = 'x-oss-forbid-overwrite:true\n' if method == 'PUT' else ''
            signed = f'{method}\n\n{kind}\n{date}\n{condition}/{self.bucket}/{key}'.encode()
            signature = base64.b64encode(hmac.new(self.secret.encode(), signed, hashlib.sha1).digest()).decode()
            headers['Authorization'] = f'OSS {self.access}:{signature}'
        conn = http.client.HTTPSConnection(self.host, self.port, timeout=30, context=self.tls)
        try:
            conn.request(method, '/' + quote(key, safe='/'), body=body, headers=headers)
            rsp = conn.getresponse()
            data = rsp.read(MAX_IMAGE + 1)
            if len(data) > MAX_IMAGE:
                raise ValueError(f'截图超出大小限制：{key}')
            if rsp.status not in (200, 201, 204, 404, 409):
                raise ValueError(f'OSS {method} {key} 失败，HTTP {rsp.status}')
            return rsp.status, data, rsp.getheader('Content-Type', 'application/octet-stream')
        finally:
            conn.close()


def check_key(key):
    if not key.startswith('quark/') or any(part in ('.', '..', '') for part in key.split('/')):
        raise ValueError(f'无法识别截图键：{key}')


def check_digest_in_key(key, digest):
    parts = key.split('/')
    if len(parts) == 5 and re.fullmatch('[0-9a-f]{64}', parts[3]) and parts[3] != digest:
        raise ValueError(f'文件内容与版本键不符：{key}')


def archive_files(data_dir, archive):
    def regular(member):
        if not (member.isfile() or member.isdir()):
            raise ValueError(f'附件目录含非普通文件：{member.name}')
        return member
    with tarfile.open(archive, 'w:gz', dereference=False) as tar:
        tar.add(data_dir, arcname='.', filter=regular)


def backup(args):
    if args.keep < 1:
        raise ValueError('--keep 必须至少为 1')
    root = args.root.resolve()
    if root == Path('/srv/beike-platform/backups'):
        subprocess.run(['mountpoint','-q','/srv/beike-platform'],check=True)
    data = args.data_dir.resolve(strict=True)
    if not data.is_dir() or data == root or data in root.parents:
        raise ValueError('备份目录必须位于附件目录之外')
    root.mkdir(mode=0o700, parents=True, exist_ok=True)
    oss = Oss()
    with (root/'.backup.lock').open('a') as lock:
        fcntl.flock(lock, fcntl.LOCK_EX | fcntl.LOCK_NB)
        # 在排他锁内清理上次异常中断残留的临时目录，避免堆积占满空间。
        for stale in root.glob('.incomplete-*'):
            if stale.is_dir() and not stale.is_symlink():
                shutil.rmtree(stale)
        stamp = datetime.datetime.now(datetime.timezone.utc).strftime('%Y%m%dT%H%M%SZ')
        dest = root/stamp
        if dest.exists():
            raise FileExistsError(dest)
        with tempfile.TemporaryDirectory(prefix='.incomplete-', dir=root) as temp:
            stage = Path(temp)
            with snapshot(args.database) as token:
                keys = references(args.database, token)
                with (stage/'database.dump').open('wb') as dump:
                    subprocess.run(pg('pg_dump', args.database, '-Fc', '--snapshot', token), stdout=dump, check=True)
            archive_files(data, stage/'files.tar.gz')
            objects = {}
            external = []
            (stage/'objects').mkdir()
            for key in keys:
                if key.lower().startswith(('https://', 'http://')):
                    external.append(key)
                    continue
                check_key(key)
                if oss.bucket:
                    code, body, kind = oss.request('GET', key)
                    if code != 200:
                        raise ValueError(f'快照引用的对象不可读：{key}（HTTP {code}）')
                else:
                    body = (data/key).read_bytes()
                    kind = mimetypes.guess_type(key)[0] or 'application/octet-stream'
                digest = hashlib.sha256(body).hexdigest()
                check_digest_in_key(key, digest)
                path = stage/'objects'/digest
                if not path.exists():
                    path.write_bytes(body)
                objects[key] = {'sha256': digest, 'size': len(body), 'content_type': kind}
            manifest = {'format': FORMAT, 'source_bucket': oss.bucket, 'data_dir': str(data),
                        'objects': objects, 'external_urls': external,
                        'files': {name: file_hash(stage/name) for name in ('database.dump', 'files.tar.gz')}}
            (stage/'manifest.json').write_text(json.dumps(manifest, ensure_ascii=False, indent=2))
            (stage/'COMPLETE').write_text(file_hash(stage/'manifest.json')+'\n')
            os.rename(stage, dest)
        # 只有新备份完成完整 SHA-256 自检后才删除旧备份，确保始终至少有一份可用副本。
        read_backup(dest)
        completed = sorted(
            p for p in root.iterdir()
            if re.fullmatch(r'20\d{6}T\d{6}Z', p.name)
            and p.is_dir() and not p.is_symlink()
            and (p / 'COMPLETE').is_file()
        )
        for old in completed[:-args.keep]:
            shutil.rmtree(old)
    print(f'{dest}，已保存 {len(objects)} 个截图键，{len(external)} 个外链仅保留引用')


def read_backup(source):
    if file_hash(source/'manifest.json') != (source/'COMPLETE').read_text().strip():
        raise ValueError('备份未完成或清单校验失败')
    manifest = json.loads((source/'manifest.json').read_text())
    if manifest['format'] != FORMAT:
        raise ValueError('不支持的备份版本')
    for name in ('database.dump', 'files.tar.gz'):
        if file_hash(source/name) != manifest['files'][name]:
            raise ValueError(f'备份文件校验失败：{name}')
    for key, entry in manifest['objects'].items():
        check_key(key)
        digest = entry['sha256']
        if not re.fullmatch('[0-9a-f]{64}', digest):
            raise ValueError('非法摘要')
        blob = source/'objects'/digest
        if blob.stat().st_size != entry['size'] or file_hash(blob) != digest:
            raise ValueError(f'备份对象校验失败：{key}')
        check_digest_in_key(key, digest)
    return manifest


def restore_object(oss, key, entry, blob):
    code, existing, _ = oss.request('GET', key)
    if code == 404:
        code, _, _ = oss.request('PUT', key, blob, entry['content_type'])
        if code not in (200, 201, 204, 409):
            raise ValueError(f'写入目标对象失败：{key}')
        code, existing, _ = oss.request('GET', key)
    if code != 200 or hashlib.sha256(existing).hexdigest() != entry['sha256']:
        raise ValueError(f'目标对象读取失败或内容冲突：{key}')


def restore(args):
    src = args.source.resolve(strict=True)
    manifest = read_backup(src)
    data = args.data_dir.resolve(strict=True)
    if str(data) != manifest['data_dir'] or not data.is_dir() or any(data.iterdir()):
        raise ValueError('请在恢复主机预建与源 DATA_DIR 同路径的空目录，以保留数据库文件引用')
    used = query(args.database, "SELECT count(*) FROM pg_namespace WHERE nspname <> 'public' AND nspname <> 'information_schema' AND nspname NOT LIKE 'pg_%'").strip()
    relations = query(args.database, "SELECT count(*) FROM pg_class WHERE relnamespace='public'::regnamespace").strip()
    if (used, relations) != ('0','0'):
        raise ValueError('目标数据库必须为空')
    oss = Oss()
    if bool(oss.bucket) != bool(manifest['source_bucket']) or (oss.bucket and oss.bucket == manifest['source_bucket']):
        raise ValueError('请指定独立恢复桶；本地存储的备份须恢复到本地模式')
    owner = data.stat()
    with tempfile.TemporaryDirectory(prefix='.restore-', dir=data.parent) as tmp:
        stage = Path(tmp)/'files'
        stage.mkdir()
        with tarfile.open(src/'files.tar.gz') as tar:
            for m in tar:
                if Path(m.name).is_absolute() or '..' in Path(m.name).parts or not (m.isfile() or m.isdir()):
                    raise ValueError('附件归档含不安全条目')
                tar.extract(m, stage, set_attrs=False)
        for key, entry in manifest['objects'].items():
            blob = (src/'objects'/entry['sha256']).read_bytes()
            if oss.bucket:
                restore_object(oss, key, entry, blob)
            else:
                path = stage/key
                path.parent.mkdir(parents=True, exist_ok=True)
                path.write_bytes(blob)
        if os.geteuid() == 0:
            for path in [stage, *stage.rglob('*')]:
                os.chown(path, owner.st_uid, owner.st_gid)
        stage.chmod(owner.st_mode & 0o777)
        os.replace(stage, data)
        try:
            with (src/'database.dump').open('rb') as dump:
                subprocess.run(pg('pg_restore',args.database,'--single-transaction','--exit-on-error'),stdin=dump,check=True)
        except BaseException:
            os.rename(data, stage)
            data.mkdir(mode=owner.st_mode & 0o777)
            if os.geteuid()==0:
                os.chown(data, owner.st_uid, owner.st_gid)
            raise
    print(f"恢复完成，已校验 {len(manifest['objects'])} 个截图键")


def verify_cmd(args):
    """校验指定备份目录的清单与全部文件的 SHA-256 完整性。"""
    source = args.source.resolve(strict=True)
    manifest = read_backup(source)
    print(f"校验通过：{source}（{len(manifest['objects'])} 个截图键）")


def main():
    os.umask(0o077)
    parser = argparse.ArgumentParser(description=__doc__)
    commands = parser.add_subparsers(dest='mode',required=True)
    b = commands.add_parser('backup')
    b.add_argument('--root',type=Path,default=Path('/srv/beike-platform/backups'))
    b.add_argument('--database',default='beike_platform')
    b.add_argument('--keep',type=int,default=1)
    r = commands.add_parser('restore')
    r.add_argument('source',type=Path)
    r.add_argument('--database',required=True)
    for p in (b,r):
        p.add_argument('--data-dir',type=Path,default=Path(os.getenv('DATA_DIR','/srv/beike-platform/app')))
    v = commands.add_parser('verify')
    v.add_argument('source',type=Path)
    args = parser.parse_args()
    {'backup': backup, 'restore': restore, 'verify': verify_cmd}[args.mode](args)


if __name__=='__main__':
    try:
        main()
    except (OSError, ValueError, KeyError, subprocess.SubprocessError, http.client.HTTPException, tarfile.TarError) as exc:
        sys.exit(f'备份/恢复失败：{exc}')
