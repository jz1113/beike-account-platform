"""授权登记、人工确认和重放。只由隔离 HTTP 回归调用。"""
import concurrent.futures
import io
import uuid
from urllib.parse import quote

import openpyxl


def upload(client, route, fields, file_field, filename, body):
    boundary = uuid.uuid4().hex
    parts = []
    for key, value in fields.items():
        parts.append(f'--{boundary}\r\nContent-Disposition: form-data; name="{key}"\r\n\r\n{value}\r\n'.encode())
    parts.append(f'--{boundary}\r\nContent-Disposition: form-data; name="{file_field}"; filename="{filename}"\r\n\r\n'.encode())
    parts.extend([body, f'\r\n--{boundary}--\r\n'.encode()])
    return client.request(route, 'POST', b''.join(parts), {'Content-Type': 'multipart/form-data; boundary=' + boundary})


def verify(admin, supplier, check, book):
    url = 'https://www.douyin.com/user/confirmation'
    head = ['平台','账号名称','作者名称','领域','主页链接','操作时间','关联时间','作者等级','抖音授权状态','小红书授权状态','大众点评授权状态','携程授权状态']
    def sheet(day, status):
        return book([head, ['抖音','账号','作者','美食',url,day,'','2',status,'','','']])
    def customer(body):
        code, result = upload(admin, '/quark/customer', {}, 'file', '客户表.xlsx', body)
        assert code == 200, result
        return result
    def items():
        return admin.request('/quark/authorizations?q=confirmation')[1]['items']
    def queue():
        return admin.request('/quark/confirmations')[1]['items']
    current = sheet('2026-10-20', '授权成功')
    with concurrent.futures.ThreadPoolExecutor(2) as pool:
        receipts = list(pool.map(customer, [current, current]))
    check('相同客户表并发上传返回同一批次', receipts[0] == receipts[1] and receipts[0]['created'] == 1)
    old = customer(sheet('2026-10-02','授权失败'))
    same = customer(sheet('2026-10-20','授权失败'))
    check('旧表与相同业务时间都不能覆盖', old['rejected'] == same['rejected'] == 1 and items()[0]['auth_douyin'] == '授权成功')
    # Async callers get a durable job ID even when a differently encoded file
    # has the same normalized contents as a previously completed batch.
    import time, zipfile
    alternate = io.BytesIO()
    with zipfile.ZipFile(io.BytesIO(current)) as src, zipfile.ZipFile(alternate, 'w') as dst:
        for entry in src.infolist():
            dst.writestr(entry,src.read(entry))
        dst.comment=b'async replay'
    def enqueue(body):
        code, receipt = upload(admin, '/quark/customer?async=1', {}, 'file', '任务.xlsx', body)
        assert code==202,receipt
        return receipt['job_id']
    job=enqueue(alternate.getvalue())
    check('相同工作簿后台提交复用任务号',job==enqueue(alternate.getvalue()))
    def wait_job(job):
        for _ in range(150):
            state=admin.request(f'/quark/customer/jobs/{job}')[1]
            if state['state'] in ('FAILED','COMPLETED'):return state
            time.sleep(.1)
        raise AssertionError('customer job timeout')
    finished=wait_job(job)
    check('不同文件同内容关联已有批次并返回完成进度',finished['state']=='COMPLETED' and finished['batch_id']==receipts[0]['batch_id'] and finished['processed']==finished['total']==1 and finished['replay_of'])
    check('供应商不能查看任务或触发重试',supplier.request('/quark/customer/jobs')[0]==403 and supplier.request(f'/quark/customer/jobs/{job}')[0]==403 and supplier.request(f'/quark/customer/jobs/{job}/retry','POST',{})[0]==403)
    broken=enqueue(b'not a workbook')
    check('损坏文件返回持久失败状态',wait_job(broken)['state']=='FAILED' and admin.request(f'/quark/customer/jobs/{broken}')[1]['processed']==0)
    check('已完成任务不能重新执行',admin.request(f'/quark/customer/jobs/{job}/retry','POST',{})[0] != 200)
    target = items()[0]['id']
    params = dict(nature='普通账号', reporter='测试员', quark_nickname='账号', quark_id='q-one', platform='抖音', external_nickname='作者', external_id='confirmation', homepage=url)
    # Generate a full PNG with valid chunk checksums, without external image dependencies.
    import struct, zlib
    def chunk(kind, data):
        return struct.pack('>I', len(data))+kind+data+struct.pack('>I',zlib.crc32(kind+data))
    png = b'\x89PNG\r\n\x1a\n'+chunk(b'IHDR',struct.pack('>IIBBBBB',1,1,8,0,0,0,0))+chunk(b'IDAT',zlib.compress(b'\0\x7f'))+chunk(b'IEND',b'')
    def single(body):
        return upload(supplier,'/quark/supplier/single',params,'screenshot','proof.png',body)
    check('文本和截断的图片均拒绝入库', single(b'plain text')[0] == single(png[:30])[0] == 422)
    code, waiting = single(png)
    assert code == 200, waiting
    check('供应商认领空性质档案只能进入待确认', waiting['pending'] == 1 and items()[0]['nature'] == '')
    check('供应商不能读取人工确认队列', supplier.request('/quark/confirmations')[0] == 403)
    review = queue()[0]
    route = '/quark/confirmations/' + str(review['id'])
    decision = dict(target_id=target,reason='核对机构和主页')
    check('供应商不能批准，管理员不能选择无关档案',supplier.request(route,'POST',decision)[0] == 403 and admin.request(route,'POST',dict(decision,target_id=99999))[0] == 422)
    code,out=admin.request(route,'POST',decision)
    assert code==200,out
    check('管理员确认认领后原档案保留客户结果', items()[0]['id']==target and items()[0]['nature']=='普通账号' and items()[0]['auth_douyin']=='授权成功' and not queue())
    check('同一确认不能重复执行', admin.request(route,'POST',decision)[0] != 200)
    check('同一登记重放返回首次回执和当前进度', single(png)[1]['batch_id']==waiting['batch_id'] and not queue())
    params.update(nature='高价值账号',quark_id='q-two')
    code,out=single(png)
    assert code==200,out
    check('另一性质建档不继承客户状态',out['created']==1 and items()[0]['auth_douyin']=='')
    receipt=customer(sheet('2026-10-25','授权失败'))
    check('同主页双性质仅登记待确认',receipt['pending']==1 and receipt['matched']==0 and {x['auth_douyin'] for x in items()}=={'','授权成功'})
    review=queue()[0]
    check('人工确认列出两个候选档案',len(review['choices'])==2)
    code,out=admin.request('/quark/confirmations/'+str(review['id']),'POST',decision)
    assert code==200,out
    check('只更新指定目标并保留同主页另一性质', {x['id']:x['auth_douyin'] for x in items()}[target]=='授权失败' and items()[0]['auth_douyin']=='')
    supplier_info = supplier.request('/me')[1]
    org = supplier_info['org_id']
    summary = admin.request(f'/quark/summary?org_id={org}')[1]
    for metric,status in (('authorizing','授权中'),('success','授权成功'),('failed','授权失败'),('revoked','解除授权'),('year_2025','25年账号')):
        listed=admin.request(f'/quark/authorizations?org_id={org}&status='+quote(status))[1]
        check('指定机构的看板与列表一致：'+status,listed['total']==summary[metric] and all(x['org_name']==supplier_info['org_name'] for x in listed['items']))
    check('待关联与渠道授权失败分别计数',summary['authorizing']==2 and summary['failed']==1 and summary['total']==2)
    def filtered(**filters):
        from urllib.parse import urlencode
        code, result = admin.request('/quark/authorizations?' + urlencode(dict(org_id=org, **filters)))
        assert code == 200, result
        return result
    combined = filtered(linked='pending', channel_result='授权失败', tag='year_2025')
    check('关联渠道标签三项可组合且定位同一档案', combined['total']==1 and combined['items'][0]['id']==target)
    check('已关联筛选不包含缺少关联时间的档案', filtered(linked='linked')['total']==0)
    check('待校准筛选只包含尚无渠道结果的档案', filtered(channel_result='uncalibrated')['total']==1 and filtered(channel_result='uncalibrated')['items'][0]['platform_auth']=='')
    check('显式关联筛选覆盖旧状态参数', filtered(status='授权中', linked='linked')['total']==0)
    check('显式空渠道筛选可以清除旧状态参数', filtered(status='授权失败', channel_result='')['total']==2)
    code, visible = supplier.request('/quark/authorizations?linked=pending&channel_result='+quote('授权失败')+'&tag=year_2025&org_id=999999')
    check('组合授权筛选仍保持供应商机构隔离', code==200 and visible['total']==1 and all(row['org_name']==supplier_info['org_name'] for row in visible['items']))

    empty=customer(book([head]))
    replay=customer(book([head]))
    check('仅表头的工作簿可下载诊断且不虚增输入行',empty==replay and empty['sheet_issues']==1 and empty['total']==empty['rejected']==0 and admin.request('/quark/batches/'+str(empty['batch_id'])+'/exceptions.xlsx',raw=True)[0]==200)
    bad=customer(book([head]+[['抖音','账号'] for _ in range(2001)]))
    code, binary=admin.request('/quark/batches/'+str(bad['batch_id'])+'/exceptions.xlsx',raw=True)
    wb=openpyxl.load_workbook(io.BytesIO(binary),read_only=True)
    try:
        check('全坏表仍有批次并可下载第 2001 条异常',code==200 and bad['rejected']==2001 and sum(1 for _ in wb.active.values)==2002)
    finally:
        wb.close()
