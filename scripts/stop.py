#!/usr/bin/env python3
"""Stop only processes recorded by fresh scripts/start.py; keep the new DB running."""
import pathlib,os,signal,subprocess,time
root=pathlib.Path(__file__).resolve().parent.parent
for name,expected in [('api',str(root/'.runtime/beike')),('frontend',str(root/'frontend/node_modules/vite/bin/vite.js'))]:
 p=root/'.runtime'/f'{name}.pid'
 if not p.exists():continue
 pid=int(p.read_text());command=subprocess.run(['ps','-p',str(pid),'-o','command='],capture_output=True,text=True).stdout.strip()
 if expected not in command:continue
 os.kill(pid,signal.SIGTERM)
 for _ in range(40):
  try:os.kill(pid,0)
  except ProcessLookupError:break
  time.sleep(.1)
print('已停止本项目记录的前后端进程。')
