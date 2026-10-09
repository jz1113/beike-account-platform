#!/usr/bin/env python3
"""Start only the fresh application, never the previous .local installation."""
import json,os,pathlib,subprocess,sys,time,urllib.request
root=pathlib.Path(__file__).resolve().parent.parent
subprocess.run([sys.executable,str(root/'scripts/setup.py')],check=True)
runtime=root/'.runtime';cfg=json.loads((runtime/'config.json').read_text());env=os.environ.copy();env.update(cfg)
node=pathlib.Path.home()/'.nvm/versions/node/v22.23.3/bin/node'
if not node.exists():node=pathlib.Path.home()/'.cache/codex-runtimes/codex-primary-runtime/dependencies/node/bin/node'
def responds(url):
 try:
  with urllib.request.urlopen(url,timeout=2) as r:return r.status==200
 except OSError:return False
def launch(name,cmd,cwd):
 with (runtime/(name+'.log')).open('ab') as log:
  p=subprocess.Popen(cmd,cwd=cwd,env=env,stdin=subprocess.DEVNULL,stdout=log,stderr=log,start_new_session=True)
 (runtime/(name+'.pid')).write_text(str(p.pid));return p
if not responds('http://127.0.0.1:8088/api/health'):
 binary=runtime/'beike'
 subprocess.run([str(root/'.dev-tools/go/bin/go'),'build','-o',str(binary),'./cmd/server'],cwd=root/'backend',check=True)
 launch('api',[str(binary)],root/'backend')
if not responds('http://127.0.0.1:5178'):
 launch('frontend',[str(node),str(root/'frontend/node_modules/vite/bin/vite.js'),'--host','127.0.0.1','--port','5178','--strictPort'],root/'frontend')
for _ in range(50):
 if responds('http://127.0.0.1:8088/api/health') and responds('http://127.0.0.1:5178'):break
 time.sleep(.2)
else:raise SystemExit('启动尚未就绪，请查看 .runtime/api.log 和 frontend.log')
credentials=runtime/'登录信息.txt';credentials.write_text('全新贝壳供应商协作平台\n地址：http://127.0.0.1:5178\n账号：admin\n初始密码：'+cfg['ADMIN_PASSWORD']+'\n\n若已在页面修改密码，请使用修改后的密码。\n此文件只保存在本机，请勿分享。\n');credentials.chmod(0o600)
print('全新系统：http://127.0.0.1:5178\n登录信息：.runtime/登录信息.txt')
