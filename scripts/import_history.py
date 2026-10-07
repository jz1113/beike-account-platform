#!/usr/bin/env python3
"""Import only the user-provided full history workbook into the fresh instance."""
import json,pathlib,urllib.request,http.cookiejar,time,uuid
root=pathlib.Path(__file__).resolve().parent.parent
cfg=json.loads((root/'.runtime/config.json').read_text());op=urllib.request.build_opener(urllib.request.HTTPCookieProcessor(http.cookiejar.CookieJar()));base='http://127.0.0.1:8088/api'
def req(path,data=None,headers={}):
 r=urllib.request.Request(base+path,data=data,headers=headers);return json.load(op.open(r,timeout=180))
req('/login',json.dumps({'username':'admin','password':cfg['ADMIN_PASSWORD']}).encode(),{'Content-Type':'application/json'});me=req('/me');org=next(o for o in req('/organizations') if o['kind']=='BEIKE')
boundary=uuid.uuid4().hex;content=[]
for key,value in {'kind':'HISTORY','org_id':str(org['id'])}.items():content.append(f'--{boundary}\r\nContent-Disposition: form-data; name="{key}"\r\n\r\n{value}\r\n'.encode())
p=root/'docs/历史查重表.xlsx';content.append(f'--{boundary}\r\nContent-Disposition: form-data; name="file"; filename="history-full.xlsx"\r\nContent-Type: application/vnd.openxmlformats-officedocument.spreadsheetml.sheet\r\n\r\n'.encode()+p.read_bytes()+b'\r\n');content.append(f'--{boundary}--\r\n'.encode());start=time.monotonic();job=req('/imports',b''.join(content),{'Content-Type':'multipart/form-data; boundary='+boundary,'X-CSRF-Token':me['csrf']});print('历史文件已上传，任务',job['id'],flush=True)
for _ in range(240):
 batch=next(b for b in req('/imports') if b['id']==job['id'])
 if batch['state'] in ('FAILED','COMPLETED'):
  batch['elapsed_seconds']=round(time.monotonic()-start,2);(root/'.runtime/history-result.json').write_text(json.dumps(batch,ensure_ascii=False,indent=2));print(json.dumps(batch,ensure_ascii=False));break
 time.sleep(1)
else:raise SystemExit('任务仍在后台运行，请查看导入任务页面')
