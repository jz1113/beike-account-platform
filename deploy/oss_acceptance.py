#!/usr/bin/env python3
"""Run an isolated PG14 and OSS acceptance test with three test identities."""
import argparse
from contextlib import contextmanager
import hashlib
import http.cookiejar
import json
import os
from pathlib import Path
import re
import secrets
import shutil
import socket
import struct
import subprocess
import sys
import tempfile
import time
import urllib.error
import urllib.request
import zlib

import backup

HERE = Path(__file__).resolve().parent
ROLES = {'upload': ('source_bucket', ['oss:PutObject', 'oss:GetObject']),
         'backup': ('source_bucket', ['oss:GetObject']),
         'restore': ('restore_bucket', ['oss:GetObject', 'oss:PutObject'])}


def require(condition, message):
    if not condition:
        raise ValueError(message)


def targets(config):
    require(set(config) == {'region', 'endpoint', 'source_bucket', 'restore_bucket'}, '配置字段与示例不一致')
    region = config['region']
    require(re.fullmatch('[a-z0-9]+(?:-[a-z0-9]+)+', region), 'region 无效')
    require(config['endpoint'] in (f'oss-{region}.aliyuncs.com', f'oss-{region}-internal.aliyuncs.com'), 'endpoint 必须是对应地域的 OSS 默认域名或内网域名')
    source, dest = config['source_bucket'], config['restore_bucket']
    require(source != dest, '必须使用两个不同的专用测试桶')
    for bucket in (source, dest):
        require(re.fullmatch('[a-z0-9][a-z0-9-]{1,61}[a-z0-9]', bucket) and
                set(bucket.split('-')).intersection({'qa', 'test'}) and not {'prod', 'production', 'live'}.intersection(bucket.split('-')),
                '桶名须含独立的 qa 或 test 字段，禁止 prod')
    return {role: {'Version': '1', 'Statement': [{'Effect':'Allow', 'Action':actions,
            'Resource':[f'acs:oss:*:*:{config[field]}/quark/*']}]} for role,(field,actions) in ROLES.items()}


def role_envs(config, binary):
    # Do not inherit application DB settings, default OSS credentials or proxy settings.
    base = {k:os.environ[k] for k in ('PATH','HOME','TMPDIR','LANG','SSL_CERT_FILE','PYTHONPATH') if k in os.environ}
    out = {}
    for role,(field,_) in ROLES.items():
        prefix = 'BEIKE_QA_' + role.upper() + '_'
        env = dict(base, OSS_BUCKET=config[field], OSS_ENDPOINT=config['endpoint'], OSS_REGION=config['region'],
                   BEIKE_OSS_SIGNER=str(binary))
        for name in ('ACCESS_KEY_ID','ACCESS_KEY_SECRET','SECURITY_TOKEN'):
            value = os.getenv(prefix + name, '')
            require(value or name=='SECURITY_TOKEN', '缺少 '+prefix+name)
            if value:
                env['OSS_'+name] = value
        out[role] = env
    require(len({x['OSS_ACCESS_KEY_ID'] for x in out.values()})==3, '上传、备份、恢复必须使用不同凭据')
    return base, out


def port():
    with socket.socket() as sock:
        sock.bind(('127.0.0.1',0))
        return sock.getsockname()[1]


def run(args, env, **kw):
    return subprocess.run(args, env=env, check=True, **kw)


@contextmanager
def postgres(work, base):
    for name in ('initdb','pg_ctl','pg_dump','pg_restore','createdb','psql'):
        require(shutil.which(name, path=base['PATH']), '缺少 PG14 工具 '+name)
        version = subprocess.check_output([name,'--version'],env=base,text=True)
        require(re.search(r'\b14\.\d+', version), name+' 必须来自 PostgreSQL 14')
    require(os.geteuid()!=0,'请使用普通系统用户启动临时 PG14 实例')
    env = dict(base,PGHOST='127.0.0.1',PGPORT=str(port()),PGUSER='qa_owner',PGPASSWORD=secrets.token_hex(24))
    pw = work/'pw'
    pw.write_text(env['PGPASSWORD'])
    pg = work/'pg'
    try:
        run(['initdb','-D',pg,'-U','qa_owner','--pwfile',pw,'--auth=scram-sha-256','--encoding=UTF8','--no-locale'],env,stdout=subprocess.DEVNULL)
    finally:
        pw.unlink(missing_ok=True)
    run(['pg_ctl','-D',pg,'-l',work/'pg.log','-o',f"-h 127.0.0.1 -p {env['PGPORT']} -k /tmp",'start'],env,stdout=subprocess.DEVNULL)
    try:
        yield env
    finally:
        run(['pg_ctl','-D',pg,'-m','fast','stop'],env,stdout=subprocess.DEVNULL)


class Api:
    def __init__(self, address):
        self.url = 'http://'+address+'/api/'
        self.client = urllib.request.build_opener(urllib.request.ProxyHandler({}), urllib.request.HTTPCookieProcessor(http.cookiejar.CookieJar()))
        self.csrf = ''

    def request(self, path, method='GET', body=None, kind='application/json', raw=False):
        headers = {'X-CSRF-Token':self.csrf, 'Content-Type':kind}
        if body is not None and not isinstance(body,bytes):
            body = json.dumps(body).encode()
        req = urllib.request.Request(self.url+path,method=method,data=body,headers=headers)
        with self.client.open(req,timeout=60) as rsp:
            return rsp.read() if raw else json.load(rsp)

    def login(self, password):
        self.csrf = self.request('login','POST',{'username':'金卓','password':password})['csrf']

    def upload(self, org, tag, body):
        boundary = secrets.token_hex(16)
        fields = dict(org_id=org, nature='普通账号', reporter='OSS验收', quark_id=tag,
                      quark_nickname=tag, external_id=tag, external_nickname=tag,
                      homepage='https://www.douyin.com/user/'+tag, platform='抖音')
        parts = [f'--{boundary}\r\nContent-Disposition: form-data; name="{k}"\r\n\r\n{v}\r\n'.encode() for k,v in fields.items()]
        parts += [f'--{boundary}\r\nContent-Disposition: form-data; name="screenshot"; filename="{tag}.png"\r\nContent-Type: image/png\r\n\r\n'.encode(),body,f'\r\n--{boundary}--\r\n'.encode()]
        return self.request('quark/supplier/single','POST',b''.join(parts),'multipart/form-data; boundary='+boundary)


@contextmanager
def service(binary, db, data, pg, role, app_pw, admin_pw, log):
    address = '127.0.0.1:'+str(port())
    host = f"@127.0.0.1:{pg['PGPORT']}/{db}?sslmode=disable"
    env = dict(role, ADDR=address, DATA_DIR=str(data), SEED_SAMPLE_ORGS='true',
            OWNER_DATABASE_URL='postgres://qa_owner:'+pg['PGPASSWORD']+host,
            DATABASE_URL='postgres://beike_app:'+app_pw+host,APP_PASSWORD=app_pw,ADMIN_PASSWORD=admin_pw)
    with log.open('ab') as output:
        proc = subprocess.Popen([binary],env=env,stdout=output,stderr=output)
        api = Api(address)
        try:
            for _ in range(150):
                require(proc.poll() is None, 'API 启动失败，请查看 api.log')
                try:
                    api.request('health')
                    break
                except OSError:
                    time.sleep(.1)
            else:
                raise ValueError('API 启动超时')
            yield api
        finally:
            if proc.poll() is None:
                proc.terminate()
                try:
                    proc.wait(timeout=10)
                except subprocess.TimeoutExpired:
                    proc.kill()
                    proc.wait()


def png():
    def chunk(kind, data):
        return struct.pack('>I',len(data))+kind+data+struct.pack('>I',zlib.crc32(kind+data))
    return (b'\x89PNG\r\n\x1a\n'+chunk(b'IHDR',struct.pack('>IIBBBBB',8,1,8,0,0,0,0))+
            chunk(b'IDAT',zlib.compress(b'\0'+secrets.token_bytes(8)))+chunk(b'IEND',b''))


def acceptance(config, args, evidence, report):
    tag = 'ossqa-'+secrets.token_hex(12)
    binary = args.binary.resolve(strict=True)
    require(os.access(binary,os.X_OK),'候选程序不可执行')
    base,roles = role_envs(config,binary)
    with tempfile.TemporaryDirectory(prefix='oss-qa-') as tmp, postgres(Path(tmp),base) as pg:
        data = Path(tmp)/'app'
        data.mkdir()
        src, dst = 'qa_source','qa_restore'
        app_pw, initial, password = secrets.token_hex(24),secrets.token_urlsafe(20),secrets.token_urlsafe(20)
        versions = [png(),png()]
        expected = [hashlib.sha256(b).hexdigest() for b in versions]
        report.update(tag=tag,expected_versions=expected)
        report['step']='upload'
        with service(binary,src,data,pg,roles['upload'],app_pw,initial,evidence/'api.log') as api:
            api.login(initial)
            api.request('password','PUT',{'current':initial,'password':password})
            api.login(password)
            org = next(o['id'] for o in api.request('organizations') if o['kind']=='SUPPLIER')
            require(api.upload(org,tag,versions[0])['created']==1,'第一版未建档')
            require(api.upload(org,tag,versions[1])['matched']==1,'第二版未更新原档案')
            row = api.request('quark/authorizations?q='+tag)['items'][0]
            route = 'quark/authorizations/'+str(row['id'])
            require(api.request(route+'/screenshot',raw=True)==versions[1],'源截图字节不符')
            events = api.request(route+'/events')['items']
            require(len(events)==2,'源档案事件数不符')
        report['step']='backup'
        root = evidence/'backups'
        pgopts = {k:v for k,v in pg.items() if k.startswith('PG')}
        run([HERE/'backup.sh','--database',src,'--root',root,'--data-dir',data],dict(roles['backup'],**pgopts))
        [source] = root.glob('20*T*Z')
        manifest = backup.read_backup(source)
        objects = manifest['objects']
        require(len(objects)==2 and {v['sha256'] for v in objects.values()}==set(expected),'清单未覆盖两版截图')
        target = backup.Oss(roles['restore'])
        report['step']='check-empty-target'
        for key in objects:
            require(target.request('GET',key)[0]==404,'本次生成的测试键已在目标桶存在，停止')
        report['step']='restore'
        data.rename(data.with_name('source-offline'))
        data.mkdir()
        run(['createdb',dst],pg)
        run([sys.executable,HERE/'backup.py','restore',source,'--database',dst,'--data-dir',data],dict(roles['restore'],**pgopts))
        report['step']='readback'
        for key, obj in objects.items():
            status,body,_ = target.request('GET',key)
            require(status==200 and hashlib.sha256(body).hexdigest()==obj['sha256'],'目标对象摘要不符：'+key)
        with service(binary,dst,data,pg,roles['restore'],app_pw,initial,evidence/'api.log') as api:
            api.login(password)
            require(api.request('me')['role']=='SUPER_ADMIN','恢复后管理员身份错误')
            require(api.request(route+'/screenshot',raw=True)==versions[1],'恢复后的应用截图错误')
            require(api.request(route+'/events')['items']==events,'历史事件回读不一致')
        report.update(step='complete',status='PASS',objects={k:v['sha256'] for k,v in objects.items()},
                      historical_events=len(events),screenshot_http=200)


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument('--config',type=Path,required=True)
    parser.add_argument('--binary',type=Path,default=HERE.parent/'beike-platform')
    parser.add_argument('--output',type=Path,default=Path.cwd())
    mode = parser.add_mutually_exclusive_group(required=True)
    mode.add_argument('--plan',action='store_true')
    mode.add_argument('--run',action='store_true')
    args = parser.parse_args()
    config = json.loads(args.config.read_text())
    policies = targets(config)
    if args.plan:
        print(json.dumps(policies,ensure_ascii=False,indent=2))
        return
    require(not any('replace' in config[k] for k in ('source_bucket','restore_bucket')),'请先替换示例桶名')
    os.umask(0o077)
    args.output.mkdir(parents=True,exist_ok=True)
    evidence = Path(tempfile.mkdtemp(prefix='oss-acceptance-',dir=args.output)).resolve()
    report = dict(status='FAIL',step='preflight',targets=config)
    try:
        acceptance(config,args,evidence,report)
    except Exception as exc:
        report.update(status='FAIL', error=str(exc))
        raise
    finally:
        (evidence/'result.json').write_text(json.dumps(report,ensure_ascii=False,indent=2))
        print('验收记录',evidence/'result.json')


if __name__=='__main__':
    try:
        main()
    except (OSError, ValueError, subprocess.SubprocessError) as exc:
        sys.exit(str(exc))
