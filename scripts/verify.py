#!/usr/bin/env python3
"""HTTP regression against a newly-created isolated test database, never the working data."""
import concurrent.futures,io,json,os,pathlib,subprocess,time,urllib.request,urllib.error,http.cookiejar,uuid,sys
from urllib.parse import urlsplit,urlunsplit
import openpyxl
import socket
root=pathlib.Path(__file__).resolve().parent.parent
cfg=json.loads((root/'.runtime/config.json').read_text());testdir=root/'.runtime/verification';testdir.mkdir(exist_ok=True)
for key in ('DATABASE_URL','OWNER_DATABASE_URL'):
 if urlsplit(cfg[key]).hostname not in ('127.0.0.1','localhost','::1'):
  raise SystemExit('HTTP 实测只允许连接本地数据库')
name='beike_verify_'+str(time.time_ns())
for key in ('DATABASE_URL','OWNER_DATABASE_URL'):
 p=urlsplit(cfg[key]);cfg[key]=urlunsplit((p.scheme,p.netloc,'/'+name,p.query,p.fragment))
with socket.socket() as port_probe:
 port_probe.bind(('127.0.0.1',0));port=port_probe.getsockname()[1]
cfg['TRUST_LOOPBACK_PROXY']='true';cfg['SEED_SAMPLE_ORGS']='true';cfg['ADDR']=f'127.0.0.1:{port}';cfg['DATA_DIR']=str(testdir);cfg['ADMIN_PASSWORD']='Test-admin-2026!'
binary=testdir/('server-'+name)
subprocess.run([str(root/'.dev-tools/go/bin/go'),'build','-o',str(binary),'./cmd/server'],cwd=root/'backend',check=True)
env=os.environ.copy();env.update(cfg)
# 隔离实测只使用本地文件，禁止继承外部对象存储配置。
for key in list(env):
 if key.startswith('OSS_'):env.pop(key)
log=(testdir/'server.log').open('w');process=subprocess.Popen([str(binary)],env=env,cwd=root/'backend',stdout=log,stderr=log)
base=f'http://127.0.0.1:{port}/api';checks=[];rotated={};verified=False
def psql(sql,database=None):
 sql_env=dict(env)
 if cfg.get('OWNER_DATABASE_URL'):sql_env['OWNER_DATABASE_URL']=cfg['OWNER_DATABASE_URL']
 if database is not None:
  for key in ('DATABASE_URL','OWNER_DATABASE_URL'):
   if sql_env.get(key):
    p=urlsplit(sql_env[key]);sql_env[key]=urlunsplit((p.scheme,p.netloc,'/'+database,p.query,p.fragment))
 return subprocess.run([str(root/'.dev-tools/go/bin/go'),'run',str(root/'scripts/verify_sql.go'),sql],check=True,capture_output=True,text=True,env=sql_env,cwd=root/'backend',timeout=60).stdout.strip()
class Client:
 def __init__(self):self.op=urllib.request.build_opener(urllib.request.HTTPCookieProcessor(http.cookiejar.CookieJar()));self.csrf=''
 def request(self,path,method='GET',data=None,headers=None,raw=False):
  h={'X-CSRF-Token':self.csrf};h.update(headers or {})
  if data is not None and not isinstance(data,bytes):data=json.dumps(data).encode();h['Content-Type']='application/json'
  try:
   r=self.op.open(urllib.request.Request(base+path,data=data,method=method,headers=h),timeout=120);b=r.read();return r.status,b if raw else json.loads(b)
  except urllib.error.HTTPError as e:return e.code,json.loads(e.read())
 def login(self,user,pw):
  pw=rotated.get(user,pw)
  code,d=self.request('/login','POST',{'username':user,'password':pw});assert code==200,(code,d);self.csrf=d['csrf']
  me=self.request('/me')[1]
  if me.get('must_change_password'):
   new='Changed-2026!'
   code,out=self.request('/password','PUT',{'current':pw,'password':new});assert code==200,out
   rotated[user]=new
   self.op=urllib.request.build_opener(urllib.request.HTTPCookieProcessor(http.cookiejar.CookieJar()));self.csrf=''
   code,d=self.request('/login','POST',{'username':user,'password':new});assert code==200,(code,d);self.csrf=d['csrf']
   me=self.request('/me')[1]
   assert me.get('must_change_password') is False
  return me
 def upload(self,kind,org,data):
  b=uuid.uuid4().hex;parts=[]
  for k,v in {'kind':kind,'org_id':str(org)}.items():parts.append(f'--{b}\r\nContent-Disposition: form-data; name="{k}"\r\n\r\n{v}\r\n'.encode())
  parts.append(f'--{b}\r\nContent-Disposition: form-data; name="file"; filename="fixture.xlsx"\r\nContent-Type: application/vnd.openxmlformats-officedocument.spreadsheetml.sheet\r\n\r\n'.encode()+data+b'\r\n');parts.append(f'--{b}--\r\n'.encode())
  return self.request('/imports','POST',b''.join(parts),{'Content-Type':'multipart/form-data; boundary='+b})
 def wait(self,id):
  for _ in range(150):
   jobs=self.request('/imports')[1];j=next(x for x in jobs if x['id']==id)
   if j['state']=='FAILED':raise AssertionError(j)
   if j['state']=='COMPLETED':return j
   time.sleep(.15)
  raise AssertionError('worker timeout')
 def check_duplicates(self,data):
  b=uuid.uuid4().hex
  body=f'--{b}\r\nContent-Disposition: form-data; name="file"; filename="fixture.xlsx"\r\n\r\n'.encode()+data+f'\r\n--{b}--\r\n'.encode()
  return self.request('/dedup-check.xlsx','POST',body,{'Content-Type':'multipart/form-data; boundary='+b},raw=True)
 def upload_distribution(self,data):
  b=uuid.uuid4().hex
  parts=[f'--{b}\r\nContent-Disposition: form-data; name="file"; filename="distribution.xlsx"\r\nContent-Type: application/vnd.openxmlformats-officedocument.spreadsheetml.sheet\r\n\r\n'.encode()+data+b'\r\n',f'--{b}--\r\n'.encode()]
  return self.request('/distribution/match','POST',b''.join(parts),{'Content-Type':'multipart/form-data; boundary='+b})
def book(rows):
 rows=[list(r) for r in rows]
 if rows and rows[0]==['提报日期','账号昵称','账号id','主页链接','粉丝量','作品数','类目','提报人']:
  for row in rows[1:]:
   if len(row)==6: row.extend(['美妆','张三'])
 w=openpyxl.Workbook();s=w.active
 for row in rows:s.append(row)
 b=io.BytesIO();w.save(b);return b.getvalue()
def distribution_book(rows):
 headers=['序号','平台','是否失效数据','账号昵称','主页链接','跨平台昵称重复','小红书号/抖音号','账号等级','粉丝总数','作品总数','审核状态','重复状态','提交时间','上传状态','机审不通过原因','备注']
 return book([headers,*rows])
def parse_iso_ts(value):
 ts=value.replace('Z','+00:00')
 if '.' in ts and '+' in ts.split('.',1)[1]:
  head,tail=ts.split('.',1);frac,tz=tail.split('+',1);ts=f'{head}.{frac[:6].ljust(6,"0")}+{tz}'
 return __import__('datetime').datetime.fromisoformat(ts)
def yellow_header(cell):
 fill=cell.fill
 if not fill or fill.fill_type!='solid' or not fill.fgColor:return False
 rgb=str(fill.fgColor.rgb or '').upper()
 return rgb in ('FFFFFF00','FFFF00') or rgb.endswith('FFFF00')
def check(name,ok):
 assert ok,name;checks.append(name);print('PASS',name,flush=True)
try:
 admin=Client()
 for _ in range(80):
  if process.poll() is not None: raise RuntimeError('隔离 API 启动失败，请查看验收日志')
  try:
   if admin.request('/health')[0]==200:break
  except OSError:pass
  time.sleep(.15)
 for _ in range(100):
  ready_code,ready=admin.request('/ready')
  if ready_code==200:break
  time.sleep(.1)
 check('就绪检查覆盖业务连接、迁移和导入队列',ready_code==200 and all(ready[k] for k in ('ready','database','migrations','import_worker')))
 # Hide a single migration only in this new isolated verification database.
 psql("UPDATE schema_migrations SET version='qa_hidden' WHERE version='0015_quark_confirmation.sql'")
 try:
  code,state=admin.request('/ready')
  check('缺少迁移时就绪为503而存活仍为200',code==503 and not state['migrations'] and admin.request('/health')[0]==200)
 finally:
  psql("UPDATE schema_migrations SET version='0015_quark_confirmation.sql' WHERE version='qa_hidden'")
 worker_pid=psql("SELECT pid FROM pg_stat_activity WHERE datname=current_database() AND application_name='beike-import-ready'")
 assert worker_pid.isdigit()
 psql("SELECT pg_terminate_backend("+worker_pid+",2000)")
 code,state=admin.request('/ready')
 check('导入后台失去连接时就绪检查失败',code==503 and not state['import_worker'])
 for _ in range(150):
  if admin.request('/ready')[0]==200:break
  time.sleep(.1)
 check('导入后台自动重连后恢复就绪',admin.request('/ready')[0]==200)
 admin.login('金卓',cfg['ADMIN_PASSWORD']);orgs=admin.request('/organizations')[1];beike=orgs[0]['id'];o1,o2=orgs[1]['id'],orgs[2]['id']
 users=[];activation={}
 for org,username in [(o1,'supplier1'),(o2,'supplier2')]:
  data={'org_id':org,'group_id':None,'username':username,'nickname':username,'password':'Test-user-2026!','role':'ORG_ADMIN','can_import':True,'active':True};code,out=admin.request('/users','POST',data);assert code==200,out;users.append((out['id'],data));activation[username]=out['activation_password']
 s1=Client();s1.login('supplier1',activation['supplier1']);s2=Client();s2.login('supplier2',activation['supplier2'])
 code,_=admin.request('/users','POST',{'org_id':o1,'username':'SUPPLIER1','nickname':'重复账号','role':'OPERATOR','can_import':False,'active':True});check('账号创建不允许仅大小写不同的重复账号',code==422)
 check('供应商不能创建全局管理员',s1.request('/users','POST',{'org_id':o1,'group_id':None,'username':'evil','nickname':'x','password':'Test-user-2026!','role':'SUPER_ADMIN','can_import':True,'active':True})[0]==403)
 check('供应商不能修改准入规则',s1.request('/settings','PUT',{'min_followers_douyin':100,'min_followers_xiaohongshu':100,'min_works':50})[0]==403)
 h=book([['平台','账号昵称','主页链接','id'],['抖音','历史','https://www.douyin.com/user/history','history-id']]);code,j=admin.upload('HISTORY',beike,h);assert code==202,j;admin.wait(j['id']);check('供应商禁止导入历史库',s1.upload('HISTORY',beike,h)[0]==403)
 header=['提报日期','账号昵称','账号id','主页链接','粉丝量','作品数','类目','提报人']
 content=book([header,['4.27','文本ID','00123456789012345678','https://www.douyin.com/user/new','',50],['4.27','历史重复','history-id','https://www.douyin.com/user/history?from=share',0,50],['4.27','错误链接','bad','https://evil.test/user/1',0,None],['4.27','同机构重复','00123456789012345678','https://www.douyin.com/user/new?from=share',0,50]])
 code,j=s1.upload('SUPPLIER',o1,content);assert code==202,j;batch=s1.wait(j['id']);check('提报4行准确对账',batch['total']==4 and batch['accepted']==1 and batch['rejected']==1 and batch['duplicates']==2)
 check('新提报自动加入查重库',batch['keys_added']==2 and admin.request('/dashboard')[1]['history_keys']==4)
 code,replay=s1.upload('SUPPLIER',o1,content);check('重复上传幂等',replay['id']==j['id'])
 check('机构2看不到机构1账号',s2.request('/accounts')[1]['total']==0)
 check('机构2无法枚举机构1源行',s2.request(f"/imports/{j['id']}/rows")[1]==[])
 report=s2.request('/rejections.xlsx',raw=True)[1];check('机构2异常明细无机构1数据',openpyxl.load_workbook(io.BytesIO(report)).active.max_row==1)
 content2=book([header,['2026-10-06','跨机构重复','00123456789012345678','https://www.douyin.com/user/new',12,50]])
 code,j2=s2.upload('SUPPLIER',o2,content2);assert code==202,j2;batch2=s2.wait(j2['id'])
 check('跨机构重复提报被自动查重',batch2['accepted']==0 and batch2['duplicates']==1 and batch2['keys_added']==0)
 check('供应商不能导出全局数据',s1.request('/exports','POST',{'auto_confirm':True},{'Idempotency-Key':'x'})[0]==403)
 check('机构管理员不能进入终审队列',s1.request('/reviews')[0]==403)
 pending=admin.request('/reviews')[1];assert len(pending)==1,pending
 check('终审机构筛选准确',len(admin.request(f'/reviews?org_id={o1}')[1])==1 and admin.request(f'/reviews?org_id={o2}')[1]==[])
 check('终审日期范围外为空',admin.request('/reviews?start_date=2000-01-01&end_date=2000-01-01')[1]==[])
 check('终审拒绝无效日期',admin.request('/reviews?start_date=invalid')[0]==422)
 check('终审拒绝倒序日期',admin.request('/reviews?start_date=2026-10-08&end_date=2026-10-07')[0]==422)
 check('主页待审画廊包含未审核账号',admin.request('/accounts?pending_only=true')[1]['total']==1)
 aid=pending[0]['id']
 check('未终审不能导出',admin.request('/exports','POST',{'auto_confirm':True,'note':'未终审'},{'Idempotency-Key':uuid.uuid4().hex})[1]['accepted']==0)
 check('导出可不填批次描述',admin.request('/exports','POST',{'auto_confirm':True,'note':''},{'Idempotency-Key':uuid.uuid4().hex})[0]==200)
 check('待终审统计与待导出区分',admin.request('/dashboard')[1]['pending']==1 and admin.request('/dashboard')[1]['ready']==0)
 check('机构管理员不能提交终审',s1.request(f'/accounts/{aid}/review','POST',{'decision':'APPROVED'})[0]==403)
 check('驳回必须填写原因',admin.request(f'/accounts/{aid}/review','POST',{'decision':'REJECTED','note':' '})[0]==422)
 check('拒绝非法审核决定',admin.request(f'/accounts/{aid}/review','POST',{'decision':'OTHER'})[0]==422)
 check('高级管理员可以终审通过',admin.request(f'/accounts/{aid}/review','POST',{'decision':'APPROVED','note':'主页核验通过'})[0]==200)
 check('通过后主页数量与列表同步清空',admin.request('/accounts?pending_only=true')[1]['total']==0 and not admin.request('/accounts?pending_only=true')[1]['items'])
 check('看板待导出明细只含终审通过账号',admin.request('/accounts?review_filter=ready&time_basis=storage')[1]['total']==1 and admin.request('/accounts?review_filter=pending')[1]['total']==0)
 check('看板状态明细保持机构隔离',s2.request('/accounts?review_filter=ready')[1]['total']==0)
 check('看板拒绝无效状态',admin.request('/accounts?review_filter=invalid')[0]==422)
 check('看板拒绝无效状态导出',admin.request('/accounts.xlsx?review_filter=invalid')[0]==422)
 ready_total=admin.request('/accounts?review_filter=ready&time_basis=storage')[1]['total']
 code,ready_blob=admin.request('/accounts.xlsx?review_filter=ready&time_basis=storage',raw=True)
 check('贝壳数据明细导出与列表总数一致',code==200 and openpyxl.load_workbook(io.BytesIO(ready_blob)).active.max_row==ready_total+1)
 code,org2_blob=s2.request('/accounts.xlsx?review_filter=ready',raw=True)
 check('机构数据明细下载机构隔离',code==200 and openpyxl.load_workbook(io.BytesIO(org2_blob)).active.max_row==1)
 check('机构下载越权org_id无效',openpyxl.load_workbook(io.BytesIO(s2.request(f'/accounts.xlsx?org_id={o1}&review_filter=ready',raw=True)[1])).active.max_row==1)
 check('重复审核不可覆盖已有决定',admin.request(f'/accounts/{aid}/review','POST',{'decision':'REJECTED','note':'覆盖'})[0]==422)
 check('审核日志记录意见与审核人',admin.request('/review-logs')[1][0]['note']=='主页核验通过' and bool(admin.request('/review-logs')[1][0]['reviewer']))
 check('机构只能查看本机构审核日志',len(s1.request('/review-logs')[1])==1 and s2.request('/review-logs')[1]==[])
 check('审核日志按结果筛选',len(s1.request('/review-logs?decision=APPROVED')[1])==1 and s1.request('/review-logs?decision=REJECTED')[1]==[])
 check('审核日志拒绝无效结果',admin.request('/review-logs?decision=bad')[0]==422 and admin.request('/review-logs.xlsx?decision=bad')[0]==422)
 code,blob=s1.request('/review-logs.xlsx?decision=APPROVED',raw=True);wb=openpyxl.load_workbook(io.BytesIO(blob));sheet=wb.active
 check('审核日志下载包含结果和文本账号ID',code==200 and sheet.max_row==2 and [sheet.cell(1,c).value for c in range(1,10)]==['平台','机构','账号昵称','账号 ID','主页链接','审核人','审核结果','审核意见','审核时间'] and sheet.cell(2,7).value=='通过' and sheet.cell(2,4).data_type=='s')
 code,blob=s2.request('/review-logs.xlsx',raw=True);check('审核日志下载机构隔离',code==200 and openpyxl.load_workbook(io.BytesIO(blob)).active.max_row==1)
 code,blob=admin.request('/review-logs.xlsx?start_date=2000-01-01&end_date=2000-01-01',raw=True);check('审核日志日期范围外为空',admin.request('/review-logs?start_date=2000-01-01&end_date=2000-01-01')[1]==[] and code==200 and openpyxl.load_workbook(io.BytesIO(blob)).active.max_row==1)
 check('审核日志拒绝无效或倒序日期',admin.request('/review-logs?start_date=invalid')[0]==422 and admin.request('/review-logs.xlsx?end_date=bad')[0]==422 and admin.request('/review-logs?start_date=2026-10-08&end_date=2026-10-07')[0]==422 and admin.request('/review-logs.xlsx?start_date=2026-10-08&end_date=2026-10-07')[0]==422)
 day=time.strftime('%Y-%m-%d',time.gmtime(time.time()+8*3600));rows=admin.request(f'/review-logs?start_date={day}&end_date={day}&limit=20')[1];code,blob=admin.request(f'/review-logs.xlsx?start_date={day}&end_date={day}',raw=True);check('审核日志日期范围内下载与列表一致',code==200 and len(rows)>=1 and openpyxl.load_workbook(io.BytesIO(blob)).active.max_row==len(rows)+1)

 key=uuid.uuid4().hex
 code,ex=admin.request('/exports','POST',{'auto_confirm':False,'note':'查重批次'},{'Idempotency-Key':key});assert code==200,ex;check('导出历史+跨机构OR查重',ex['accepted']==1 and ex['rejected']==0)
 again=admin.request('/exports','POST',{'auto_confirm':False,'note':'查重批次'},{'Idempotency-Key':key})[1];check('重复导出请求不重复占用',again['id']==ex['id'])
 b=admin.request(f"/exports/{ex['id']}/file",raw=True)[1];wb=openpyxl.load_workbook(io.BytesIO(b),read_only=True);sheet=wb.active;exported=list(next(sheet.values));check('客户模板为四列且ID文本保真',exported==['平台','账号昵称','账号id','主页链接'] and sheet['C2'].value=='00123456789012345678' and sheet['C2'].data_type=='s' and len([c for c in exported if c is not None])==4)
 check('手动查重确认',admin.request(f"/exports/{ex['id']}/confirm",'POST')[0]==200)
 report=s1.request('/rejections.xlsx',raw=True)[1];check('供应商下载全部失败原因',len(list(openpyxl.load_workbook(io.BytesIO(report),read_only=True).active.values))==4)
 all_dash=admin.request('/dashboard')[1]
 check('全局看板汇总正确',all_dash['total']==1)
 check('看板按机构筛选准确且查重库仍全局',admin.request(f'/dashboard?org_id={o1}')[1]['total']==1 and admin.request(f'/dashboard?org_id={o2}')[1]['total']==0 and admin.request(f'/dashboard?org_id={o1}')[1]['history_keys']==all_dash['history_keys'])
 check('供应商看板隔离正确',s1.request('/dashboard')[1]['total']==1 and s2.request('/dashboard')[1]['total']==0)
 check('供应商看板忽略机构参数',s1.request(f'/dashboard?org_id={o2}')[1]['total']==1 and s2.request(f'/dashboard?org_id={o1}')[1]['total']==0)
 check('画廊机构筛选不越权',s2.request(f'/accounts?org_id={o1}&limit=24')[1]['total']==0)
 check('贝壳按机构筛选准确',admin.request(f'/accounts?org_id={o2}&limit=24')[1]['total']==0)
 gallery=book([header]+[['2026-10-06',f'画廊验证{i}',f'gallery-{i}',f'https://www.douyin.com/user/gallery-{i}',i*100,50+i] for i in range(13)])
 code,gj=s2.upload('SUPPLIER',o2,gallery);assert code==202,gj;s2.wait(gj['id'])
 first=s2.request('/accounts?q=gallery-&limit=12')[1];second=s2.request(f"/accounts?q=gallery-&limit=12&after={first['next']}")[1]
 check('画廊12条游标分页无遗漏',first['total']==13 and len(first['items'])==12 and len(second['items'])==1 and len({x['id'] for x in first['items']+second['items']})==13 and second['next']==0)
 check('作品数与粉丝数准确',first['items'][0]['works']=='50' and first['items'][0]['followers']==0)
 by_link=s2.request('/accounts?q='+urllib.parse.quote('https://www.douyin.com/user/gallery-0',safe=''))[1]
 by_share=s2.request('/accounts?q='+urllib.parse.quote('https://www.douyin.com/user/gallery-0?from=share',safe=''))[1]
 check('按主页链接与分享链接均可命中账号',by_link['total']==1 and by_share['total']==1 and by_link['items'][0]['account_id']=='gallery-0' and by_share['items'][0]['id']==by_link['items'][0]['id'])
 from datetime import timedelta,timezone
 day=parse_iso_ts(first['items'][0]['imported_at']).astimezone(timezone(timedelta(hours=8))).date().isoformat()
 dated=s2.request(f'/accounts?q=gallery-&limit=12&start_date={day}&end_date={day}')[1]
 check('按实际导入日期筛选含当天及分页总数',dated['total']==13 and len(dated['items'])==12)
 check('日期范围外无结果',s2.request('/accounts?start_date=2099-01-01&end_date=2099-01-02')[1]['total']==0)
 check('拒绝非法日期和倒序范围',s2.request('/accounts?start_date=bad')[0]==422 and s2.request('/accounts?start_date=2026-10-07&end_date=2026-10-06')[0]==422)
 check('日期机构组合筛选仍隔离',s2.request(f'/accounts?org_id={o1}&start_date={day}&end_date={day}')[1]['total']==0)
 # Mixed valid/invalid rows: only valid rows enter accounts; original date remains auditable.
 mixed=book([header,['1999-01-01','有效新账号','strict-good','https://www.douyin.com/user/strict-good',0,50],['1999-01-01','作品错误','strict-bad','https://www.douyin.com/user/strict-bad',0,-1]])
 code,mj=s2.upload('SUPPLIER',o2,mixed);assert code==202,mj;mr=s2.wait(mj['id'])
 check('错误行不入库且成功行正常入库',mr['accepted']==1 and mr['rejected']==1 and s2.request('/accounts?q=strict-')[1]['total']==1)
 detail=s2.request(f"/rejections.xlsx?batch_id={mj['id']}",raw=True)[1];vals=list(openpyxl.load_workbook(io.BytesIO(detail),read_only=True).active.values)
 check('失败明细含原数据原因及秒级服务器时间',len(vals)==2 and vals[1][5]=='strict-bad' and '作品数' in vals[1][7] and vals[1][8]=='1999-01-01' and len(vals[1][9])==19)
 acct=s2.request('/accounts?q=strict-good')[1]['items'][0]
 check('旧提报日期更新为服务器当日时间',acct['created_at']==acct['imported_at'] and acct['created_at'][:4]!='1999')
 # Two independent institutions submit the same new identity concurrently.
 def compete(client,org,nick):
  code,job=client.upload('SUPPLIER',org,book([header,['1900-01-01',nick,'race-id','https://www.douyin.com/user/race-id',0,50]]));assert code==202,job;return job
 with concurrent.futures.ThreadPoolExecutor() as pool:
  jobs=list(pool.map(lambda args:compete(*args),[(s1,o1,'机构一竞报'),(s2,o2,'机构二竞报')]))
 results=[admin.wait(job['id']) for job in jobs];winner=min(results,key=lambda x:x['id']);loser=max(results,key=lambda x:x['id'])
 check('并发跨机构重复仅首个有效提报入库',winner['accepted']==1 and loser['duplicates']==1 and admin.request('/accounts?q=race-id')[1]['total']==1)
 # Same URL with a different ID must also be rejected.
 code,uj=s2.upload('SUPPLIER',o2,book([header,['','主页重复','other-race-id','https://www.douyin.com/user/race-id?from=share',0,50]]));assert code==202,uj
 check('不同ID同主页同样拦截',s2.wait(uj['id'])['duplicates']==1)
 code,bj=s2.upload('SUPPLIER',o2,book([['错误表头'],['错误数据']]));assert code==202,bj
 for _ in range(100):
  bad=next(x for x in s2.request('/imports')[1] if x['id']==bj['id'])
  if bad['state']=='FAILED':break
  time.sleep(.1)
 badreport=s2.request(f"/rejections.xlsx?batch_id={bj['id']}",raw=True)[1];badvals=list(openpyxl.load_workbook(io.BytesIO(badreport),read_only=True).active.values)
 check('模板错误整批失败且可下载原因',bad['state']=='FAILED' and len(badvals)==2 and '表头' in badvals[1][7])
 cold=s2.request('/accounts?q=gallery-&limit=12&async_total=true&probe=cold')[1]
 check('冷首次分页只返回未知或正确总数',len(cold['items'])==12 and cold['next'] and cold['total'] in (None,13))
 exact=s2.request('/accounts?q=gallery-&limit=12&probe=cold')[1]
 hot=s2.request('/accounts?q=gallery-&limit=12&async_total=true&probe=cold')[1]
 check('同一筛选冷转热得到精确总数',exact['total']==hot['total']==13)
 from verify_quark import verify as verify_quark
 verify_quark(admin,s1,check,book,psql)
 from verify_highvalue import verify as verify_highvalue
 verify_highvalue(admin,s1,s2,o1,o2,check,book)
 uid,data=users[0];data['password']='';data['can_import']=False;code,_=admin.request('/users/'+str(uid),'PUT',data);assert code==200;check('撤销导入权限后会话读取最新权限',s1.request('/me')[1]['can_import'] is False);check('撤销导入权限立即生效',s1.upload('SUPPLIER',o1,content)[0]==403)
 code,emptyorg=admin.request('/organizations','POST',{'name':'删除验证机构','active':True});assert code==200
 oid=emptyorg['id']
 code,child=admin.request('/groups','POST',{'org_id':oid,'name':'删除验证二级机构'});assert code==200
 check('机构包含二级机构时拒绝删除',admin.request('/organizations/'+str(oid),'DELETE')[0]==422)
 check('禁止跨机构删除二级机构',s2.request('/groups/'+str(child['id']),'DELETE')[0]==403)
 check('空二级机构可删除',admin.request('/groups/'+str(child['id']),'DELETE')[0]==200)
 check('空一级机构可删除',admin.request('/organizations/'+str(oid),'DELETE')[0]==200)
 check('关联用户机构不可删除',admin.request('/organizations/'+str(o1),'DELETE')[0]==422)
 check('管理机构不可删除',admin.request('/organizations/'+str(beike),'DELETE')[0]==422)
 # Management validation and authorization regression (isolated database only).
 check('无效机构编辑ID不能创建机构',admin.request('/organizations/not-an-id','PUT',{'name':'不应创建','active':True})[0]==422)
 check('无效二级机构编辑ID不能创建记录',admin.request('/groups/0','PUT',{'org_id':o1,'name':'不应创建'})[0]==422)
 member={'org_id':o1,'group_id':None,'username':'audit-member','nickname':'普通成员','role':'OPERATOR','can_import':True,'active':True,'password':''}
 check('无效用户编辑ID不能创建用户',admin.request('/users/0','PUT',member)[0]==422)
 code,out=s1.request('/users','POST',member);check('机构管理员可创建普通用户',code==200);mid=out['id'];member_activation=out['activation_password']
 check('机构管理员不能读取其他机构成员',s2.request(f'/users?org_id={o1}')[1]==[])
 check('机构管理员不能编辑其他机构成员',s2.request(f'/users/{mid}','PUT',dict(member,org_id=o2))[0]==403)
 check('机构管理员不能编辑管理员账号',s1.request(f'/users/{users[0][0]}','PUT',dict(member,username='supplier1'))[0]==403)
 check('已取消的角色不能创建',admin.request('/users','POST',dict(member,username='invalid-role',role='VIEWER'))[0]==422)
 check('过长昵称被拒绝',admin.request('/users','POST',dict(member,username='long-name',nickname='名'*51))[0]==422)
 code,g=admin.request('/groups','POST',{'org_id':o2,'name':'跨机构验证'});assert code==200
 check('二级机构不能跨机构绑定',admin.request(f'/users/{mid}','PUT',dict(member,group_id=g['id']))[0]==422)
 check('已存在用户不能换机构',admin.request(f'/users/{mid}','PUT',dict(member,org_id=o2))[0]==422)
 ordinary=Client();ordinary.login('audit-member',member_activation)
 check('普通用户不能读取用户管理列表',ordinary.request('/users')[0]==403)
 check('普通用户不能创建机构',ordinary.request('/organizations','POST',{'name':'越权','active':True})[0]==403)
 check('重复用户名被拒绝',admin.request('/users','POST',member)[0]==422)
 check('二级机构名称长度受限',admin.request('/groups','POST',{'org_id':o1,'name':'组'*121})[0]==422)
 listed=admin.request('/organizations')[1]
 check('一级机构列出未分组的机构管理员','supplier1' in next(o for o in listed if o['id']==o1)['admin_usernames'] and 'audit-member' not in next(o for o in listed if o['id']==o1)['admin_usernames'])
 check('贝壳机构列出高级管理员为内审员',next(o for o in listed if o['id']==beike)['reviewer_usernames']=='金卓')
 code,shown=admin.request('/groups','POST',{'org_id':o1,'name':'管理员展示组'});assert code==200,shown
 code,gout=admin.request('/users','POST',{'org_id':o1,'group_id':shown['id'],'username':'grouped-admin','nickname':'分组管理员','role':'ORG_ADMIN','can_import':False,'active':True,'password':''});assert code==200,gout
 check('二级机构列出所属机构管理员',next(x for x in admin.request(f"/groups?org_id={o1}")[1] if x['id']==shown['id'])['admin_usernames']=='grouped-admin')
 check('已分组管理员不出现在一级机构行','grouped-admin' not in next(o for o in admin.request('/organizations')[1] if o['id']==o1)['admin_usernames'])
 me=admin.request('/me')[1]
 code,err=admin.request(f"/users/{me['id']}",'DELETE');check('不能删除最后一名启用的高级管理员',code==422 and '高级管理员' in err.get('error',''))
 code,spare=admin.request('/users','POST',{'org_id':beike,'group_id':None,'username':'spare-admin','nickname':'备用管理员','role':'SUPER_ADMIN','can_import':False,'active':True,'password':''});assert code==200,spare
 secretfile=testdir/(name+'-activation')
 def reissue(user):
  return subprocess.run([str(binary),'reissue-admin-activation','--username',user,'--output',str(secretfile)],env=env,capture_output=True)
 try:
  check('运维重新签发不会改动已激活的高级管理员',reissue('金卓').returncode!=0 and not secretfile.exists())
  psql("UPDATE users SET activation_expires_at=now()-interval '1 day' WHERE username='spare-admin'")
  result=reissue('spare-admin')
  check('过期的高级管理员激活凭据可以重新签发',result.returncode==0 and secretfile.stat().st_mode & 0o777 == 0o600)
  check('旧管理员激活凭据失效',Client().request('/login','POST',{'username':'spare-admin','password':spare['activation_password']})[0]==401)
  spare['activation_password']=secretfile.read_text().strip()
 finally:
  secretfile.unlink(missing_ok=True)
 spare_client=Client();spare_client.login('spare-admin',spare['activation_password'])
 check('不能删除自己',spare_client.request(f"/users/{spare['id']}",'DELETE')[0]==422)
 check('非最后一名高级管理员可删除',admin.request(f"/users/{spare['id']}",'DELETE')[0]==200)
 check('机构管理员不能删除自己',s1.request(f"/users/{users[0][0]}",'DELETE')[0]==422)
 check('机构管理员不能删除其他机构用户',s2.request(f'/users/{mid}','DELETE')[0]==403)
 check('机构管理员不能删除管理员账号',s1.request(f"/users/{gout['id']}",'DELETE')[0]==403)
 check('有提报记录的用户不能删除',admin.request(f"/users/{users[0][0]}",'DELETE')[0]==422)
 check('普通用户不能删除用户',ordinary.request(f"/users/{users[0][0]}",'DELETE')[0]==403)
 check('无业务记录的用户可删除',admin.request(f'/users/{mid}','DELETE')[0]==200)
 check('删除后用户列表不再包含该账号',all(u['id']!=mid for u in admin.request('/users')[1]))
 code,hist=admin.request('/history-accounts?platform='+urllib.parse.quote('抖音')+'&status=ACCEPTED&q=history-id')
 check('历史平台状态关键词组合筛选',code==200 and hist['total']==1 and len(hist['items'])==1 and hist['items'][0]['platform']=='抖音')
 code,hist=admin.request('/history-accounts?platform='+urllib.parse.quote('小红书'))
 check('历史平台空结果总数一致',code==200 and hist['total']==0 and hist['items']==[] and hist['next']==0)
 check('普通机构不能查询历史筛选接口',s1.request('/history-accounts?status=ACCEPTED')[0]==403)
 code,template=admin.request('/history-template.xlsx',raw=True)
 sheet=openpyxl.load_workbook(io.BytesIO(template)).active
 check('历史模板为空白且表头正确',code==200 and sheet.max_row==1 and list(next(sheet.values))==['平台','账号昵称','主页链接','id'])
 check('历史模板账号ID采用文本格式',sheet['D2'].number_format=='@' or sheet.column_dimensions['D'].number_format=='@')
 check('普通机构不能下载历史模板',s1.request('/history-template.xlsx')[0]==403)
 code,valid=admin.request('/history-valid.xlsx',raw=True)
 vs=openpyxl.load_workbook(io.BytesIO(valid)).active
 hist_id_cells=[vs.cell(r,3) for r in range(2,vs.max_row+1) if vs.cell(r,3).value=='history-id']
 check('全部有效历史数据下载及文本ID保真',code==200 and [vs.cell(1,c).value for c in range(1,7)]==['平台','账号昵称','账号 ID','主页链接','导入批次','导入时间'] and len(hist_id_cells)==1 and hist_id_cells[0].data_type=='s')
 code,failed=admin.request('/rejections.xlsx?kind=HISTORY',raw=True)
 check('历史失败下载不混入供应商失败数据',code==200 and openpyxl.load_workbook(io.BytesIO(failed)).active.max_row==1)
 check('普通机构不能下载全部有效历史数据',s1.request('/history-valid.xlsx')[0]==403)
 check('普通机构不能下载历史失败明细',s1.request('/rejections.xlsx?kind=HISTORY')[0]==403)
 code,overview=admin.request('/history-accounts?status=DUPLICATE&q=history-id')
 hist_summary=overview['summary']
 check('历史概览不受状态筛选影响且分项合计正确',code==200 and overview['total']==hist_summary['duplicate'] and hist_summary['accepted']>=1 and hist_summary['total']==hist_summary['accepted']+hist_summary['duplicate']+hist_summary['rejected'])
 code,overview=admin.request('/history-accounts?platform='+urllib.parse.quote('小红书'))
 check('历史概览随平台筛选更新',code==200 and overview['summary']['total']==0)
 dash_history=admin.request('/dashboard')[1]['history']
 check('全局看板展示历史记录分类统计',dash_history['accepted']>=1 and dash_history['total']==dash_history['accepted']+dash_history['duplicate']+dash_history['rejected'])
 check('机构看板不泄漏全局历史统计','history' not in s1.request('/dashboard')[1])
 code,d=admin.request('/dashboard?start_date=2000-01-01&end_date=2000-01-01')
 check('看板日期筛选同步更新指标及机构明细',code==200 and d['total']==0 and d['history']['accepted']==0 and all(o['total']==0 for o in d['organizations']))
 check('看板拒绝倒序日期',admin.request('/dashboard?start_date=2026-10-07&end_date=2026-10-06')[0]==422)
 check('看板拒绝非法日期',admin.request('/dashboard?start_date=invalid')[0]==422)
 retrybook=book([header,['2026-10-07','重试历史重复','history-id','https://www.douyin.com/user/history',0,50]])
 code,retry=admin.upload('SUPPLIER',o2,retrybook);assert code==202,retry
 first=admin.wait(retry['id']);assert first['accepted']==0 and first['duplicates']==1
 code,retry2=admin.upload('SUPPLIER',o2,retrybook);assert code==202,retry2
 second=admin.wait(retry2['id'])
 check('全未入库重复批次重新校验且更新处理时间',retry2['id']==retry['id'] and second['created_at']!=first['created_at'] and second['duplicates']==1)
 check('独立批次进度接口返回准确结果',admin.request(f"/imports/{retry['id']}")[1]['duplicates']==1)
 check('批次进度接口保持跨机构隔离',s1.request(f"/imports/{retry['id']}")[0]==404)
 check('不存在批次返回404',admin.request('/imports/999999999')[0]==404)
 code,op=admin.request('/users','POST',{'org_id':o2,'username':'retry_operator','nickname':'重试成员','role':'OPERATOR','can_import':True,'active':True})
 assert code==200,op
 retryop=Client();retryop.login('retry_operator',op['activation_password'])
 check('普通成员不能通过重传文件重试他人批次',retryop.upload('SUPPLIER',o2,retrybook)[0]==403)
 pending=admin.request('/reviews')[1];assert pending
 reject_id=pending[0]['id']
 keys_before_rejection=admin.request('/dashboard')[1]['history_keys']
 check('终审驳回正常保存',admin.request(f'/accounts/{reject_id}/review','POST',{'decision':'REJECTED','note':'账号内容不符合要求'})[0]==200)
 check('终审驳回释放自动登记的查重键',admin.request('/dashboard')[1]['history_keys']==keys_before_rejection-2)
 # Only the isolated database is seeded. The uploaded workbook itself must cause zero writes.
 rejected_id=psql(f"SELECT account_id FROM accounts WHERE id={reject_id}")
 rejected_org=psql(f"SELECT o.name FROM accounts a JOIN organizations o ON o.id=a.org_id WHERE a.id={reject_id}")
 worksheet=openpyxl.Workbook()
 sheet=worksheet.active
 sheet.append(['平台','账号ID','主页链接','备注'])
 sheet.append(['抖音','history-id','https://douyin.com/user/history/?from=share','原始数据'])
 sheet.append(['抖音','00123456789012345678',None,'文本长 ID'])
 sheet.append(['抖音',rejected_id,None,'已入库后驳回'])
 sheet.append([])
 sheet.append(['小红书','history-id',None,'不同平台'])
 sheet.append([None,None,'https://douyin.com/user/history?from=share','=1+1'])
 sheet.append(['抖音','unused-check-id',None,'仅查重'])
 sheet.append(['抖音','unused-check-id',None,'只对历史数据查重'])
 sheet.append(['抖音',123456789012345678,None,'长数字 ID'])
 sheet.append(['抖音','=1+1',None,'ID 公式'])
 sheet.append([None,'no-platform',None,'缺平台'])
 sheet.append(['抖音','history-id','https://invalid.example/user/1','主页无效，ID 仍命中'])
 sheet.append(['抖音','bad',None,'从未入库的失败行'])
 sheet['D2'].font=openpyxl.styles.Font(bold=True)
 notes=worksheet.create_sheet('说明')
 notes['A1']='隐藏说明'
 notes.sheet_state='hidden'
 upload=io.BytesIO();worksheet.save(upload)
 data=upload.getvalue()
 check('跨机构只读查重限高级管理员',s1.check_duplicates(data)[0]==403)
 check('只读查重拒绝无法识别的表头',admin.check_duplicates(book([['昵称'],['测试']]))[0]==422)
 # A near-expiry session would otherwise be extended by authenticated middleware.
 psql("UPDATE sessions SET expires_at=now()+interval '3 hours' WHERE user_id=(SELECT id FROM users WHERE role='SUPER_ADMIN')")
 tables=('accounts','dedup_keys','source_rows','imports','audit_logs','exports','sessions')
 snapshot="SELECT concat_ws(',',"+",".join(f"(SELECT md5(coalesce(string_agg(to_jsonb(t)::text,',' ORDER BY to_jsonb(t)::text),'')) FROM {table} t)" for table in tables)+")"
 before=psql(snapshot)
 code,result=admin.check_duplicates(data)
 assert code==200,(code,result)
 checked=openpyxl.load_workbook(io.BytesIO(result))
 check('只读查重返回历史库、提报入库与已驳回账号命中结果',
   [checked.active.cell(i,5).value for i in range(2,15)]==['重复','重复','重复',None,'未命中','重复','未命中','未命中','待核对','待核对','待核对','重复','未命中'])
 check('只读查重写明 ID 和主页命中依据并保留原表格',
   checked.active['F2'].value=='账号 ID 命中；主页链接命中' and checked.active['F7'].value=='主页链接命中'
   and checked.active['B3'].value=='00123456789012345678' and checked.active['D2'].font.bold
   and checked.active['D7'].value=='=1+1' and checked['说明']['A1'].value=='隐藏说明'
   and checked['说明'].sheet_state=='hidden')
 check('命中机构覆盖历史入库和已驳回账号且未命中留空',
   checked.active['G1'].value=='命中机构' and checked.active['G2'].value==orgs[0]['name']
   and checked.active['G4'].value==rejected_org and not checked.active['G6'].value)
 link_book=openpyxl.Workbook()
 link_book.active.title='已入驻汇总'
 link_book.active.append(['平台','主页链接'])
 link_book.create_sheet('问题汇总').append(['反馈日期','问题描述'])
 roster=link_book.create_sheet('高价值名单')
 roster.append(['昵称','主页url','夸克ID'])
 roster.append(['历史账号','https://douyin.com/user/history?from=share','无关ID'])
 other=link_book.create_sheet('补充名单')
 other.append(['主页链接'])
 other.append(['https://www.xiaohongshu.com/user/profile/new-profile'])
 combined=link_book.create_sheet('多机构命中')
 combined.append(['账号ID','主页链接'])
 combined.append([rejected_id,'https://douyin.com/user/history'])
 upload=io.BytesIO();link_book.save(upload)
 code,result=admin.check_duplicates(upload.getvalue())
 assert code==200,(code,result)
 checked=openpyxl.load_workbook(io.BytesIO(result))
 check('多工作表可仅凭主页链接查重并保留汇总表',
   checked.sheetnames==link_book.sheetnames and checked['已入驻汇总'].max_column==2
   and checked['问题汇总'].max_column==2 and checked['高价值名单']['D2'].value=='重复'
   and checked['高价值名单']['E2'].value=='主页链接命中' and checked['高价值名单']['F2'].value==orgs[0]['name']
   and checked['补充名单']['B2'].value=='未命中' and not checked['补充名单']['D2'].value)
 check('同一行命中的不同机构全部列出',
   checked['多机构命中']['E2'].value=='、'.join(sorted({orgs[0]['name'],rejected_org})))
 check('只读查重完成后业务表和会话内容完全一致',before==psql(snapshot))
 retry_rejected=book([header,['2026-10-08','驳回后重新提报','gallery-0','https://www.douyin.com/user/gallery-0',100,50]])
 code,after_rejection=admin.upload('SUPPLIER',o2,retry_rejected);assert code==202,after_rejection;after_rejection=admin.wait(after_rejection['id'])
 check('驳回账号释放后可重新提报',after_rejection['accepted']==1 and after_rejection['keys_added']==2)
 export_rel_id='export-rel-id'
 export_rel=book([header,['2026-10-09','导出释放',export_rel_id,'https://www.douyin.com/user/export-rel-id',100,50]])
 code,erj=s2.upload('SUPPLIER',o2,export_rel);assert code==202,erj;erj=s2.wait(erj['id'])
 check('导出释放测试账号入库',erj['accepted']==1 and erj['keys_added']==2)
 er_reviews=admin.request('/reviews?org_id='+str(o2))[1];assert er_reviews,er_reviews
 er_aid=next(x['id'] for x in er_reviews if x['account_id']==export_rel_id)
 check('导出释放测试账号终审通过',admin.request(f'/accounts/{er_aid}/review','POST',{'decision':'APPROVED','note':'导出释放测试'})[0]==200)
 history_source=psql("SELECT s.id FROM source_rows s JOIN imports i ON i.id=s.batch_id WHERE s.account_id='history-id' AND i.kind='HISTORY' LIMIT 1")
 psql(f"DELETE FROM dedup_keys WHERE platform='抖音' AND kind='ID' AND key='{export_rel_id}'")
 psql(f"INSERT INTO dedup_keys(platform,kind,key,source_row_id) VALUES('抖音','ID','{export_rel_id}',{history_source})")
 keys_before_export=admin.request('/dashboard')[1]['history_keys']
 code,ex_reject=admin.request('/exports','POST',{'auto_confirm':True,'note':'查重打回'},{'Idempotency-Key':uuid.uuid4().hex})
 check('导出查重命中后驳回',code==200 and ex_reject['rejected']>=1)
 keys_after_export=admin.request('/dashboard')[1]['history_keys']
 check('导出驳回释放导入登记键',keys_after_export<keys_before_export)
 check('导出驳回账号状态标记为REJECTED',any(row['status']=='REJECTED' for row in s2.request('/accounts?q='+export_rel_id)[1]['items']))
 psql(f"DELETE FROM dedup_keys WHERE platform='抖音' AND kind='ID' AND key='{export_rel_id}' AND source_row_id={history_source}")
 export_rel_retry=book([header,['2026-10-10','导出释放重提',export_rel_id,'https://www.douyin.com/user/export-rel-id',100,50]])
 code,errj=s2.upload('SUPPLIER',o2,export_rel_retry);assert code==202,errj;errj=s2.wait(errj['id'])
 check('导出驳回释放后可重新提报',errj['accepted']==1 and errj['keys_added']==2)
 check('驳回账号移出待审队列',all(row['id']!=reject_id for row in admin.request('/reviews')[1]))
 check('驳回账号移出主页画廊',all(row['id']!=reject_id for row in (admin.request('/accounts?pending_only=true')[1]['items'] or [])))
 check('驳回日志保留原因',any(row['note']=='账号内容不符合要求' for row in admin.request('/review-logs')[1]))
 check('机构管理员无权访问抽查筛选选项',s1.request('/reviews/filters')[0]==403)
 check('机构管理员无权调用批量审核',s1.request('/reviews/batch','POST',{'decision':'APPROVED'})[0]==403)
 f_code,f_data=admin.request(f'/reviews/filters?org_id={o2}')
 check('获取抽查筛选元数据成功',f_code==200 and 'total' in f_data and 'users' in f_data and 'dates' in f_data)
 check('批量驳回必须填写原因',admin.request('/reviews/batch','POST',{'decision':'REJECTED','note':''})[0]==422)
 cur_pending=admin.request('/reviews')[1]
 if cur_pending:
  test_acc_id=cur_pending[0]['id']
  batch_res=admin.request('/reviews/batch','POST',{'decision':'APPROVED','account_ids':[test_acc_id]})
  check('指定账号批量通过成功',batch_res[0]==200 and batch_res[1]['ok'] and batch_res[1]['count']==1)
  check('批量通过账号移出待审队列',all(r['id']!=test_acc_id for r in admin.request('/reviews')[1]))
 from verify_review_scope import verify as verify_review_scope
 verify_review_scope(admin,s1,check,book,header)
 check('供应商不能调用账号数据分发',s1.request('/distribution/match','POST')[0]==403)
 code,dayorg=admin.request('/organizations','POST',{'name':'日期批次机构','active':True});assert code==200,dayorg
 day_id=dayorg['id']
 code,j1=admin.upload('SUPPLIER',day_id,book([header,['2026-10-10','日期一','day-seq-1','https://www.douyin.com/user/day-seq-1',100,50]]));assert code==202,j1
 j1=admin.wait(j1['id'])
 code,j2=admin.upload('SUPPLIER',day_id,book([header,['2026-10-10','日期二','day-seq-2','https://www.douyin.com/user/day-seq-2',100,50]]));assert code==202,j2
 j2=admin.wait(j2['id'])
 check('同日连续导入按北京日期编号',j1['day_seq']==1 and j2['day_seq']==2 and j1['batch_day']==j2['batch_day'] and len(j1['batch_day'])==10 and j1['batch_label'].endswith('第1批') and j2['batch_label'].endswith('第2批') and j1['batch_label'].startswith(j1['batch_day']))
 template_code,template_bytes=admin.request('/distribution-template.xlsx',raw=True)
 template_sheet=openpyxl.load_workbook(io.BytesIO(template_bytes)).active
 check('分发模板下载成功且含16列表头',template_code==200 and template_sheet.max_row==1 and template_sheet.max_column==16 and template_sheet.cell(1,4).value=='账号昵称' and template_sheet.cell(1,16).value=='备注')
 check('供应商不能下载分发模板',s1.request('/distribution-template.xlsx',raw=True)[0]==403)
 before_batches=admin.request('/distribution/batches')[1]
 bad_code,bad_body=admin.upload_distribution(book([['错误表头'],['x']]))
 after_batches=admin.request('/distribution/batches')[1]
 check('评级表头不一致整批拒绝且不产生批次',bad_code==422 and '表头' in bad_body.get('error','') and len(after_batches)==len(before_batches))
 pending_code,pending_body=admin.upload_distribution(distribution_book([[1,'抖音','正常','待审核账号','https://www.douyin.com/user/pending','正常','pending-id','','100','10','待审核','正常','2026-10-08','未上传','-','']]))
 check('评级表接受待审核并计入待审核行',pending_code==200 and pending_body['summary']['pending_rows']==1)
 dist_fixture=distribution_book([[1,'抖音','正常','文本ID','https://www.douyin.com/user/new','正常','00123456789012345678','B','100','10','审核通过','正常','2026-10-08','未上传','-','']])
 d_code,d_match=admin.upload_distribution(dist_fixture)
 check('上传客户评级表并完成对准',d_code==200 and d_match['summary']['total_rows']==1 and d_match['summary']['matched_rows']==1 and '账号昵称' in d_match['summary']['highlight_columns'] and d_match['rows'][0]['distribute_time']==d_match['summary']['current_beijing_day'])
 sample_code,sample_match=admin.request('/distribution/match?sample=pass','POST')
 check('开发样例载入并对准',sample_code==200 and sample_match['summary']['total_rows']>0)
 export_code,export_bytes=admin.request('/distribution/export','POST',{'rows':d_match['rows'],'filter_org':'ALL','filter_status':'ALL','filter_level':'ALL','include_org_col':True},raw=True)
 export_sheet=openpyxl.load_workbook(io.BytesIO(export_bytes)).active
 check('分发表导出成功且标黄重点表头',export_code==200 and export_sheet.max_row==2 and all(yellow_header(export_sheet.cell(1,c)) for c in (4,5,7,8,11,12,17)) and export_sheet.cell(1,17).value=='分发时间' and str(export_sheet.cell(2,17).value)==d_match['summary']['current_beijing_day'])
 unmatched=distribution_book([[1,'抖音','正常','库外账号','https://www.douyin.com/user/not-in-db','正常','missing-id','C','1','1','审核通过','正常','2026-10-08','未上传','-','']])
 u_code,u_match=admin.upload_distribution(unmatched)
 check('库外账号标记未匹配',u_code==200 and u_match['rows'][0]['matched'] is False)
 check('对准结果标记 accounts 来源',d_match['rows'][0]['matched_from_accounts'] is True)
 c_code,c_res=admin.request('/distribution/confirm','POST',{'rows':d_match['rows'],'filter_org':'ALL','filter_status':'ALL','filter_level':'ALL','filename':'dist.xlsx'})
 check('确认分发写回账号评级',c_code==200 and c_res['synced']==1 and c_res['batch_id']>0 and c_res['day_seq']==1 and c_res['batch_label'].endswith('第1批') and c_res['batch_label'].startswith(c_res['batch_day']))
 auto_match=admin.upload_distribution(dist_fixture)
 auto_confirm=admin.request('/distribution/confirm','POST',{'rows':auto_match[1]['rows'],'filter_org':'ALL','filter_status':'ALL','filter_level':'ALL','filename':'auto-sync.xlsx'})
 check('上传后自动确认同步流程',auto_match[0]==200 and auto_confirm[0]==200 and auto_confirm[1]['synced']>=1 and auto_confirm[1]['day_seq']==2 and auto_confirm[1]['batch_label'].endswith('第2批'))
 dist_acct=admin.request('/accounts?review_filter=distributed')[1]
 check('看板已分发明细含客户评级',dist_acct['total']>=1 and dist_acct['items'][0]['customer_level']=='B' and dist_acct['items'][0]['customer_audit_status']=='审核通过')
 dash=admin.request('/dashboard')[1]
 check('看板分发统计正确',dash['distributed']>=1 and dash['customer_approved']>=1 and 'pending_distribution' in dash)
 check('看板评级分布正确',dash.get('level_stats',{}).get('B',0)>=1)
 check('看板审核通过评级统计',dash.get('approved_level_stats',{}).get('B',0)>=1)
 level_filter=admin.request('/accounts?review_filter=distributed&time_basis=distribute&customer_level=B')[1]
 check('看板按等级筛选分发账号',level_filter['total']>=1 and all(r['customer_level']=='B' for r in level_filter['items']))
 supplier_acct=s1.request('/accounts?review_filter=customer_approved')[1]
 check('供应商可见本机构客户评级',supplier_acct['total']>=1 and supplier_acct['items'][0]['customer_level']=='B')
 dist_total=dist_acct['total']
 code,dist_blob=admin.request('/accounts.xlsx?review_filter=distributed',raw=True)
 check('已分发明细导出与列表一致',code==200 and openpyxl.load_workbook(io.BytesIO(dist_blob)).active.max_row==dist_total+1)
 code,supplier_blob=s1.request('/accounts.xlsx?review_filter=customer_approved',raw=True)
 check('供应商客户审核通过明细导出',code==200 and openpyxl.load_workbook(io.BytesIO(supplier_blob)).active.max_row==supplier_acct['total']+1)
 check('供应商不能查看分发批次',s1.request('/distribution/batches')[0]==403)
 export_sync_code,_=admin.request('/distribution/export','POST',{'rows':d_match['rows'],'filter_org':'ALL','filter_status':'ALL','filter_level':'ALL','include_org_col':True,'sync_on_export':True},raw=True)
 check('导出并同步成功',export_sync_code==200)
 batches=admin.request('/distribution/batches')[1]
 check('分发批次历史可查',len(batches)>=1 and batches[0]['synced']>=1)
 u_confirm_code,u_confirm_res=admin.request('/distribution/confirm','POST',{'rows':u_match['rows'],'filter_org':'ALL','filter_status':'ALL','filter_level':'ALL'})
 check('库外未匹配确认不同步账号',u_confirm_code==200 and u_confirm_res['synced']==0)
 # ---- 客户评级人工修正与冲突确认 ----
 aid=d_match['rows'][0]['matched_internal_id']
 manual={'audit_status':'审核不通过','level':'A','reject_reason':'人工复核不合格','note':'客户给错等级','reason':'客户确认评级有误'}
 rating_url=f'/accounts/{aid}/customer-rating'
 check('供应商不能人工修正客户评级',s1.request(rating_url,'PUT',manual)[0]==403)
 check('人工修正必须填写修改原因',admin.request(rating_url,'PUT',{**manual,'reason':''})[0]==422)
 check('审核不通过必须填写原因',admin.request(rating_url,'PUT',{**manual,'reject_reason':''})[0]==422)
 check('人工修正拒绝非法等级',admin.request(rating_url,'PUT',{**manual,'level':'Z'})[0]==422)
 check('人工修正拒绝非法审核状态',admin.request(rating_url,'PUT',{**manual,'audit_status':'随便'})[0]==422)
 check('高级管理员人工修正客户评级',admin.request(rating_url,'PUT',manual)[0]==200)
 fixed=next(r for r in admin.request('/accounts?review_filter=distributed')[1]['items'] if r['id']==aid)
 check('人工修正后列表反映新值与标记',fixed['customer_level']=='A' and fixed['customer_audit_status']=='审核不通过' and fixed['customer_manual'] is True)
 hist=admin.request(rating_url+'/history')[1]
 check('人工修正写入修改历史',len(hist)==1 and hist[0]['source']=='MANUAL' and hist[0]['before']['level']=='B' and hist[0]['after']['level']=='A')
 check('供应商不能查看修改历史',s1.request(rating_url+'/history')[0]==403)
 check('内容未变化的修正被拒绝',admin.request(rating_url,'PUT',manual)[0]==422)
 re_code,re_match=admin.upload_distribution(dist_fixture)
 check('重新上传评级表识别人工修正冲突',re_code==200 and re_match['summary']['conflict_rows']==1 and re_match['rows'][0]['conflict'] is True and re_match['rows'][0]['current_rating']['level']=='A')
 skip_code,skip_res=admin.request('/distribution/confirm','POST',{'rows':re_match['rows'],'filter_org':'ALL','filter_status':'ALL','filter_level':'ALL','filename':'conflict.xlsx'})
 kept=next(r for r in admin.request('/accounts?review_filter=distributed')[1]['items'] if r['id']==aid)
 check('未勾选覆盖时保留人工修正',skip_code==200 and skip_res['skipped_manual']==1 and skip_res['synced']==0 and kept['customer_level']=='A')
 from verify_quark import upload
 bulk_code,bulk_result=upload(admin,'/distribution/match?sync=1',{},'file','manual-conflict.xlsx',dist_fixture)
 check('实际上传入口明确返回人工冲突跳过且零写回',bulk_code==200 and bulk_result['matched']==1 and bulk_result['synced']==0 and bulk_result['skipped_manual']==1 and bulk_result['skipped_unexported']==0)
 code,protected_blob=admin.request('/distribution/export','POST',{'rows':re_match['rows'],'sync_on_export':True},raw=True)
 assert code==200
 protected_sheet=openpyxl.load_workbook(io.BytesIO(protected_blob)).active
 check('导出同步使用实际保留的人工评级、审核状态、原因和备注',
       [protected_sheet.cell(2,col).value for col in (8,11,15,16)]==[manual[key] for key in ('level','audit_status','reject_reason','note')]
       and psql(f'SELECT customer_level FROM accounts WHERE id={aid}')=='A')
 code,filtered_blob=admin.request('/distribution/export','POST',{'rows':re_match['rows'],'sync_on_export':True,'filter_level':'B'},raw=True)
 check('导出按实际保留评级筛选，无匹配值时只输出表头',
       code==200 and len(list(openpyxl.load_workbook(io.BytesIO(filtered_blob)).active.values))==1)
 forged=[{**re_match['rows'][0],'conflict':False,'matched_internal_id':aid}]
 forged[0].update({'homepage':'https://www.douyin.com/user/forged-key','account_id':'forged-id','nickname':'伪造行','matched':True})
 forge_code,forge_res=admin.request('/distribution/confirm','POST',{'rows':forged,'filter_org':'ALL','filter_status':'ALL','filter_level':'ALL'})
 check('服务端忽略客户端伪造的账号ID',forge_code==200 and forge_res['synced']==0 and forge_res['matched']==0)
 ow_code,ow_res=admin.request('/distribution/confirm','POST',{'rows':re_match['rows'],'filter_org':'ALL','filter_status':'ALL','filter_level':'ALL','filename':'overwrite.xlsx','overwrite_account_ids':[aid]})
 over=next(r for r in admin.request('/accounts?review_filter=distributed')[1]['items'] if r['id']==aid)
 check('勾选覆盖后以评级表为准并清除人工标记',ow_code==200 and ow_res['overwritten']==1 and ow_res['synced']==1 and over['customer_level']=='B' and over['customer_manual'] is False)
 hist2=admin.request(rating_url+'/history')[1]
 check('覆盖操作写入修改历史',len(hist2)==2 and hist2[0]['source']=='SHEET_OVERRIDE')
 # Hold the distribution lock while a second session saves a manual edit.
 original_version={'level':over['customer_level'],'audit_status':over['customer_audit_status'],
                   'reject_reason':over['customer_reject_reason'],'note':over['customer_note'],
                   'manual_at':over['customer_manual_at'],'distributed_at':over['distributed_at']}
 second_admin=Client();second_admin.login('金卓',cfg['ADMIN_PASSWORD'])
 replacement={**manual,'level':'C','note':'另一管理员先保存','expected':original_version}
 hold_sql="DO $$ BEGIN PERFORM pg_advisory_xact_lock(9811102); PERFORM pg_sleep(15); END $$;"
 hold_env={**env,'PGAPPNAME':'verify-rating-lock'}
 lock_holder=subprocess.Popen([str(root/'.dev-tools/go/bin/go'),'run',str(root/'scripts/verify_sql.go'),hold_sql],
                              env=hold_env,cwd=root/'backend',stdout=subprocess.DEVNULL,stderr=subprocess.DEVNULL)
 lock_filter="FROM pg_locks l JOIN pg_stat_activity a ON a.pid=l.pid WHERE a.datname=current_database() AND l.locktype='advisory' AND l.classid=0 AND l.objid=9811102 AND l.objsubid=1"
 holder_pid=''
 try:
  for _ in range(10):
   holder_pid=psql("SELECT COALESCE(max(a.pid),0) "+lock_filter+" AND l.granted AND a.application_name='verify-rating-lock'")
   if holder_pid.isdigit() and int(holder_pid)>0: break
  assert holder_pid.isdigit() and int(holder_pid)>0, 'distribution lock holder was not ready'
  with concurrent.futures.ThreadPoolExecutor(max_workers=1) as executor:
   pending_sync=executor.submit(admin.request,'/distribution/confirm','POST',{'rows':d_match['rows']})
   try:
    for _ in range(8):
     waiting=psql("SELECT EXISTS(SELECT 1 "+lock_filter+" AND NOT l.granted)")
     if waiting=='true': break
    assert waiting=='true', 'distribution did not wait for the lock'
    assert second_admin.request(rating_url,'PUT',replacement)[0]==200
   finally:
    psql("SELECT pg_cancel_backend("+holder_pid+")")
   race_code,race_result=pending_sync.result(timeout=10)
 finally:
  lock_holder.wait(timeout=20)
 race_account=next(r for r in admin.request('/accounts?review_filter=distributed')[1]['items'] if r['id']==aid)
 race_level=psql("SELECT level FROM rating_calibration_levels WHERE url_key='https://www.douyin.com/user/new'")
 check('并发分发等待期间的人工评级保留在账号库和校准库',race_code==200 and race_result['synced']==0 and race_result['skipped_manual']==1 and race_account['customer_level']==race_level=='C' and race_account['customer_manual'])
 check('旧人工修正窗口不能覆盖其他用户先保存的评级',admin.request(rating_url,'PUT',{**replacement,'level':'D'})[0]==422)
 stale_code,_=admin.request('/distribution/confirm','POST',{'rows':re_match['rows'],'overwrite_account_ids':[aid]})
 check('过期的确认覆盖请求不能覆盖更新的人工评级',stale_code==422 and psql(f'SELECT customer_level FROM accounts WHERE id={aid}')=='C')
 latest_code,latest_match=admin.upload_distribution(dist_fixture)
 fresh_code,fresh_result=admin.request('/distribution/confirm','POST',{'rows':latest_match['rows'],'overwrite_account_ids':[aid]})
 check('重新预览后显式覆盖有效并写入审核记录',latest_code==200 and fresh_code==200 and fresh_result['overwritten']==1 and admin.request(rating_url+'/history')[1][0]['before']['level']=='C')
 raw_rating={'row_no':1,'platform':'抖音','nickname':'导出评级校验','homepage':'https://www.douyin.com/user/normalized-export','level':' d ','audit_status':''}
 code,blob=admin.request('/distribution/export','POST',{'rows':[raw_rating],'sync_on_export':True,'filter_level':'D','filter_status':'审核不通过'},raw=True)
 assert code==200, blob
 normalized_sheet=openpyxl.load_workbook(io.BytesIO(blob)).active
 stored_rating=psql("SELECT level||'/'||audit_status FROM rating_calibration_levels WHERE url_key='https://www.douyin.com/user/normalized-export'")
 check('导出同步先规范化再筛选，Excel 与校准库评级相同',normalized_sheet['H2'].value=='D' and normalized_sheet['K2'].value=='审核不通过' and stored_rating=='D/审核不通过')
 # 评级校准必须严格以截断后的主页链接为准：同主页改昵称改ID能命中，不同主页哪怕昵称和ID相同也不误命中
 strict_url_ok=admin.upload_distribution(distribution_book([[1,'抖音','正常','已改名达人','https://www.douyin.com/user/new?from_tab_name=main&vid=999','正常','changed-id-999','A','100','10','审核通过','正常','2026-10-08','未上传','-','']]))
 strict_url_diff=admin.upload_distribution(distribution_book([[1,'抖音','正常','文本ID','https://www.douyin.com/user/other-home-only','正常','00123456789012345678','A','100','10','审核通过','正常','2026-10-08','未上传','-','']]))
 check('账号评级校准严格按截断主页匹配且不用ID或昵称兜底',strict_url_ok[0]==200 and strict_url_ok[1]['summary']['matched_rows']==1 and strict_url_ok[1]['rows'][0]['matched_internal_id']==aid and strict_url_ok[1]['rows'][0]['homepage']=='https://www.douyin.com/user/new' and strict_url_diff[0]==200 and strict_url_diff[1]['summary']['matched_rows']==0)
 from verify_highvalue import verify_account_level_calibration
 verify_account_level_calibration(admin,s1,check,book)
 from verify_highvalue import verify_legacy_manual_levels
 verify_legacy_manual_levels(admin,check,psql,(root/'backend/migrations/0023_backfill_quark_manual_account_levels.sql').read_text())
 code,fout=admin.request('/users','POST',{'org_id':o1,'group_id':None,'username':'force-pwd','nickname':'强制改密','role':'OPERATOR','can_import':False,'active':True,'password':''});assert code==200,fout
 raw=Client();initial=fout['activation_password'];check('共享旧密码不能激活账号',raw.request('/login','POST',{'username':'force-pwd','password':'123456'})[0]==401);code,d=raw.request('/login','POST',{'username':'force-pwd','password':initial});assert code==200,d;raw.csrf=d['csrf']
 check('默认密码登录后需要修改',raw.request('/me')[1].get('must_change_password') is True)
 check('未改密不能访问其他接口',raw.request('/organizations')[0]==403)
 check('新密码不能是初始密码',raw.request('/password','PUT',{'current':initial,'password':'123456'})[0]==422)
 code,out=raw.request('/password','PUT',{'current':initial,'password':'Changed-2026!'});assert code==200,out
 check('激活密码在改密后不可再次使用',Client().request('/login','POST',{'username':'force-pwd','password':initial})[0]==401)
 fresh=Client();fresh.login('force-pwd','Changed-2026!')
 check('改密后可以正常使用',fresh.request('/me')[1].get('must_change_password') is False)
 check('新密码不能与原密码相同',fresh.request('/password','PUT',{'current':'Changed-2026!','password':'Changed-2026!'})[0]==422)
 reset_body={'org_id':o1,'group_id':None,'username':'force-pwd','nickname':'强制改密','role':'OPERATOR','can_import':False,'active':True,'password':'Reset-2026!'}
 code,_=admin.request('/users/'+str(fout['id']),'PUT',reset_body);assert code==200
 reset=Client();code,d=reset.request('/login','POST',{'username':'force-pwd','password':'Reset-2026!'});assert code==200,d;reset.csrf=d['csrf']
 check('管理员重置密码后需要改密',reset.request('/me')[1].get('must_change_password') is True and reset.request('/organizations')[0]==403)
 psql("UPDATE users SET activation_expires_at=now()-interval '1 minute' WHERE username='force-pwd'")
 check('过期激活密码和临时会话同时失效',Client().request('/login','POST',{'username':'force-pwd','password':'Reset-2026!'})[0]==401 and reset.request('/me')[0]==401)
 lock=Client()
 for _ in range(10):
  assert lock.request('/login','POST',{'username':'nobody-lock','password':'wrong'},{'X-Real-IP':'203.0.113.10'})[0]==401
 check('同一地址失败过多被限制',lock.request('/login','POST',{'username':'nobody-lock','password':'wrong'},{'X-Real-IP':'203.0.113.10'})[0]==429)
 check('其他地址不受该用户锁定影响',lock.request('/login','POST',{'username':'nobody-lock','password':'wrong'},{'X-Real-IP':'203.0.113.11'})[0]==401)
 check('同一出口未达地址上限时其他账号仍可尝试',lock.request('/login','POST',{'username':'other-lock','password':'wrong'},{'X-Real-IP':'203.0.113.10'})[0]==401)
 cleared=Client()
 for _ in range(9):
  assert cleared.request('/login','POST',{'username':'supplier1','password':'wrong'},{'X-Real-IP':'203.0.113.77'})[0]==401
 assert cleared.request('/login','POST',{'username':'Supplier1','password':rotated['supplier1']},{'X-Real-IP':'203.0.113.77'})[0]==200
 check('成功登录后失败次数清零',cleared.request('/login','POST',{'username':'supplier1','password':'wrong'},{'X-Real-IP':'203.0.113.77'})[0]==401)
 nick=dict(users[0][1]);nick['nickname']='supplier1-renamed';nick['password']=''
 code,_=admin.request('/users/'+str(users[0][0]),'PUT',nick);assert code==200
 me_code,me_body=s1.request('/me')
 check('只改昵称不踢下线',me_code==200 and me_body['nickname']=='supplier1-renamed')
 chain=book([header,*[['',f'链式查重{i}',aid,'https://www.douyin.com/user/'+url,100000,80] for i,(aid,url) in enumerate([('chain-a','chain-x'),('chain-a','chain-y'),('chain-b','chain-y'),('chain-c','chain-y'),('chain-c','chain-z')])]])
 code,job=s2.upload('SUPPLIER',o2,chain);assert code==202,job
 receipt=s2.wait(job['id'])
 check('被拒行不占用另一把查重键',receipt['accepted']==3 and receipt['duplicates']==2 and receipt['keys_added']==6)
 code,listing=s2.request('/accounts?q=chain-')
 check('只保留按原表顺序首次有效的账号',code==200 and {(r['account_id'],r['homepage'].rsplit('/',1)[-1]) for r in listing['items']}=={('chain-a','chain-x'),('chain-b','chain-y'),('chain-c','chain-z')})
 # Run concurrent fixtures after legacy exact-count assertions, before CSRF mutation.
 from verify_role_concurrency import verify as verify_role_concurrency
 uid,data=users[0];data['can_import']=True;data['password']=''
 code,out=admin.request('/users/'+str(uid),'PUT',data);assert code==200,out
 verify_role_concurrency(admin,s1,s2,check,book,header,Client)
 # Cover both pending sources and an overlapping historical row in the isolated database.
 psql(f"""UPDATE accounts SET status='EXPORTED',
   customer_audit_status=CASE WHEN account_id='chain-a' THEN '' ELSE '待审核' END,
   distribute_time=CASE WHEN account_id='chain-c' THEN now() ELSE NULL END
   WHERE org_id={o2} AND account_id IN ('chain-a','chain-b','chain-c')""")
 pending_params=f'review_filter=customer_review_pending&org_id={o2}&q=chain-'
 code,combined=admin.request('/accounts?'+pending_params)
 check('待客户审核合并待评级与客户待审，重叠账号仅计一次',code==200 and {r['account_id'] for r in combined['items']}=={'chain-a','chain-b','chain-c'} and len(combined['items'])==3)
 code,combined_blob=admin.request('/accounts.xlsx?'+pending_params,raw=True)
 check('合并后的待客户审核明细和导出一致',code==200 and openpyxl.load_workbook(io.BytesIO(combined_blob)).active.max_row==4)
 check('待客户审核合并明细保持机构隔离',s1.request('/accounts?'+pending_params)[1]['items']==[])
 code,combined_dash=admin.request(f'/dashboard?org_id={o2}')
 expected=int(psql(f"""SELECT count(*) FROM accounts WHERE org_id={o2}
   AND (customer_audit_status='待审核' OR (status='EXPORTED' AND distribute_time IS NULL))"""))
 check('看板待客户审核合并数量与数据库一致',code==200 and combined_dash['customer_review_pending']==expected and expected>=3)
 # 验证账号提报自动截断主页链接问号后字符 + 昵称含表情打回 + 去掉表情后重传成功
 dy_q='https://www.douyin.com/user/MS4wLjABAAAAsxu6kBovUbCyHo1aYXkvoQrM36uiI1ti-wyEPXrOY78oKaXBu8tr5XsZ7G2w-UHN?from_tab_name=main&vid=7676796725859749139'
 dy_want='https://www.douyin.com/user/MS4wLjABAAAAsxu6kBovUbCyHo1aYXkvoQrM36uiI1ti-wyEPXrOY78oKaXBu8tr5XsZ7G2w-UHN'
 xhs_q='https://www.xiaohongshu.com/user/profile/6904e69f0000000037033b4b?xsec_token=AB-3GDICTZQHlXhYM8BF6pkppkX7J39EB0ZBZeG3TEPPU=&xsec_source=pc_user'
 xhs_want='https://www.xiaohongshu.com/user/profile/6904e69f0000000037033b4b'
 emoji_batch=book([header,['2026-11-20','黑俊❤️(六郎）','emoji-dy-1',dy_q,1000,60],['2026-11-20','无表情小红书','clean-xhs-1',xhs_q,1000,60]])
 code,ej=s2.upload('SUPPLIER',o2,emoji_batch);assert code==202,ej
 er=s2.wait(ej['id'])
 xhs_saved=s2.request('/accounts?q=6904e69f0000000037033b4b')[1]['items'][0]
 check('提报包含表情昵称被打回且小红书长参数链接已截断存储',er['accepted']==1 and er['rejected']==1 and xhs_saved['homepage']==xhs_want)
 retry_clean=book([header,['2026-11-20','黑俊(六郎）','emoji-dy-1',dy_q,1000,60]])
 code,cj=s2.upload('SUPPLIER',o2,retry_clean);assert code==202,cj
 cr=s2.wait(cj['id'])
 dy_saved=s2.request('/accounts?q=emoji-dy-1')[1]['items'][0]
 check('去掉表情符号后重新提报成功且抖音长参数链接已截断存储',cr['accepted']==1 and cr['rejected']==0 and dy_saved['homepage']==dy_want)
 from verify_highvalue import verify_rating_clear, verify_rollback_claim_scope
 verify_rating_clear(admin,check,psql,book,distribution_book,aid)
 verify_rollback_claim_scope(admin,s1,s2,check,psql,book)
 from verify_import_templates import verify as verify_import_templates
 verify_import_templates(admin,s1,o1,check,book,psql,Client)
 from verify_quark import verify_dates_csv_export
 verify_dates_csv_export(admin,s1,check)
 # CSRF check via a client with valid cookies but wrong token.
 admin.csrf='bad';check('拒绝缺失CSRF凭据的修改请求',admin.request('/settings','PUT',{'min_followers_douyin':100,'min_followers_xiaohongshu':100,'min_works':50})[0]==403)
 verified=True
finally:
 try:
  process.terminate()
  try:process.wait(timeout=10)
  except subprocess.TimeoutExpired:process.kill();process.wait(timeout=10)
 finally:log.close();binary.unlink(missing_ok=True)
 result={'database':name,'checks':checks,'passed':len(checks),'status':'PASS' if verified else 'FAILED','database_cleanup':'PRESERVED'}
 cleanup_failed=False
 if verified:
  try:
   # The generated name belongs only to this run; FORCE closes its remaining connections.
   if not (name.startswith('beike_verify_') and name.removeprefix('beike_verify_').isdigit()):raise ValueError('invalid test database name')
   psql('DROP DATABASE IF EXISTS "'+name+'" WITH (FORCE)',database='postgres')
   result['database_cleanup']='REMOVED'
  except (OSError,subprocess.SubprocessError,ValueError):
   result['status']='CLEANUP_FAILED';cleanup_failed=True
   print('验证已通过，但测试数据库清理失败；已保留 '+name+'，请检查后清理。',file=sys.stderr)
 else:
  print('验证失败，已保留测试数据库 '+name+' 和 .runtime/verification/server.log 供排查。',file=sys.stderr)
 (testdir/'results.json').write_text(json.dumps(result,ensure_ascii=False,indent=2))
 if verified:print(json.dumps(result,ensure_ascii=False))
 if cleanup_failed:raise SystemExit(1)
