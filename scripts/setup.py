#!/usr/bin/env python3
"""Create a fresh local development database. Never reads the old .local directory."""
import json,os,pathlib,secrets,subprocess
root=pathlib.Path(__file__).resolve().parent.parent
runtime=root/'.runtime';runtime.mkdir(exist_ok=True);runtime.chmod(0o700)
pg=root/'.dev-tools/postgres/node_modules/@embedded-postgres/darwin-arm64/native/bin'
data=runtime/'postgres';config=runtime/'config.json'
if not config.exists():
 owner=secrets.token_hex(24);app=secrets.token_hex(24);admin=secrets.token_urlsafe(20)
 cfg={'DATABASE_URL':f'postgres://beike_app:{app}@127.0.0.1:55433/beike','OWNER_DATABASE_URL':f'postgres://beike:{owner}@127.0.0.1:55433/beike','ADMIN_PASSWORD':admin,'ADDR':'127.0.0.1:8088','DATA_DIR':str(runtime),'APP_PASSWORD':app}
 config.write_text(json.dumps(cfg,indent=2));config.chmod(0o600)
else:cfg=json.loads(config.read_text());owner=cfg['OWNER_DATABASE_URL'].split(':')[2].split('@')[0]
if not (data/'PG_VERSION').exists():
 pw=runtime/'pg-password';pw.write_text(owner);pw.chmod(0o600)
 subprocess.run([str(pg/'initdb'),'-D',str(data),'-U','beike','--pwfile',str(pw),'--auth=scram-sha-256','--encoding=UTF8','--no-locale'],check=True,stdout=subprocess.DEVNULL)
 pw.unlink()
if subprocess.run([str(pg/'pg_ctl'),'-D',str(data),'status'],stdout=subprocess.DEVNULL).returncode:
 subprocess.run([str(pg/'pg_ctl'),'-D',str(data),'-l',str(runtime/'postgres.log'),'-o',f'-h 127.0.0.1 -p 55433 -k {runtime}','start'],check=True)
print('全新 PostgreSQL 已启动；程序首次运行将创建空数据库和管理员。')
