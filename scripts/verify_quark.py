"""授权登记、夸克授权库自动同步与匹配、覆盖更新及日期范围筛选。只由隔离 HTTP 回归调用。"""
import concurrent.futures
import io
import subprocess
import time
import uuid
import zipfile
from urllib.parse import quote, urlencode

import openpyxl


def upload(client, route, fields, file_field, filename, body):
    boundary = uuid.uuid4().hex
    parts = []
    for key, value in fields.items():
        parts.append(f'--{boundary}\r\nContent-Disposition: form-data; name="{key}"\r\n\r\n{value}\r\n'.encode())
    parts.append(f'--{boundary}\r\nContent-Disposition: form-data; name="{file_field}"; filename="{filename}"\r\n\r\n'.encode())
    parts.extend([body, f'\r\n--{boundary}--\r\n'.encode()])
    return client.request(route, 'POST', b''.join(parts), {'Content-Type': 'multipart/form-data; boundary=' + boundary})


def verify(admin, supplier, check, book, psql):
    url = 'https://www.douyin.com/user/confirmation'
    head = ['平台', '账号名称', '作者名称', '领域', '主页链接', '操作时间', '关联时间', '作者等级', '抖音授权状态', '小红书授权状态', '大众点评授权状态', '携程授权状态']

    def sheet(day, status, linked=''):
        return book([head, ['抖音', '账号', '作者', '美食', url, day, linked, '2', status, '', '', '']])

    def customer(body):
        code, result = upload(admin, '/quark/customer', {}, 'file', '客户表.xlsx', body)
        assert code == 200, result
        return result

    def items():
        return admin.request('/quark/authorizations?q=confirmation')[1]['items']

    def lib_items(q='confirmation'):
        return admin.request('/quark/library?q=' + quote(q))[1]['items']

    def queue():
        return admin.request('/quark/confirmations')[1]['items']

    current = sheet('2026-10-20', '授权成功')
    with concurrent.futures.ThreadPoolExecutor(2) as pool:
        receipts = list(pool.map(customer, [current, current]))
    check('在途相同客户表并发上传合并为同一批次', receipts[0]['batch_id'] == receipts[1]['batch_id'] and receipts[0]['created'] == 1)
    check('客户授权表上传后自动同步到夸克授权库', len(lib_items()) == 1 and lib_items()[0]['platform_auth'] == '授权成功')
    check('供应商禁止访问夸克授权库列表与导出', supplier.request('/quark/library')[0] == 403 and supplier.request('/quark/library.xlsx', raw=True)[0] == 403)

    # 覆盖更新验证：即使操作时间早于或等于原记录，也必须以新上传的数据覆盖旧数据（同时覆盖授权列表与夸克授权库）
    old_override = customer(sheet('2026-10-02', '授权失败', '2026-10-21 08:00:00'))
    check(
        '客户授权表支持新数据覆盖旧数据并同步覆盖夸克授权库',
        old_override['matched'] == 1 and old_override['rejected'] == 0
        and items()[0]['auth_douyin'] == '授权失败'
        and items()[0]['linked_at'] == '2026-10-21 08:00:00'
        and lib_items()[0]['auth_douyin'] == '授权失败'
        and lib_items()[0]['linked_at'] == '2026-10-21 08:00:00',
    )
    same_override = customer(sheet('2026-10-20', '授权成功', ''))
    check(
        '同时间客户授权表再次上传也可覆盖更新',
        same_override['matched'] == 1 and items()[0]['auth_douyin'] == '授权成功'
        and items()[0]['linked_at'] == '' and lib_items()[0]['auth_douyin'] == '授权成功',
    )

    # 异步接口与在途同文件合并
    alternate = io.BytesIO()
    with zipfile.ZipFile(io.BytesIO(current)) as src, zipfile.ZipFile(alternate, 'w') as dst:
        for entry in src.infolist():
            dst.writestr(entry, src.read(entry))
        dst.comment = b'async replay'

    def enqueue(body, name='任务.xlsx'):
        code, receipt = upload(admin, '/quark/customer?async=1', {}, 'file', name, body)
        assert code == 202, receipt
        return receipt['job_id']

    def wait_job(job):
        for _ in range(150):
            state = admin.request(f'/quark/customer/jobs/{job}')[1]
            if state['state'] in ('FAILED', 'COMPLETED'):
                return state
            time.sleep(.1)
        raise AssertionError('customer job timeout')

    # 先持有授权写锁，使后台任务在持有 quark_customer_jobs 行锁时阻塞，验证在途重复上传立即返回同一任务号
    with concurrent.futures.ThreadPoolExecutor() as pool:
        locked = pool.submit(psql, "BEGIN; SELECT pg_advisory_xact_lock(9811201); SELECT pg_advisory_xact_lock(842301); SELECT pg_sleep(15); ROLLBACK")
        lock_pid = ''
        try:
            deadline = time.monotonic() + 5
            while not lock_pid and time.monotonic() < deadline:
                lock_pid = psql("SELECT COALESCE((SELECT pid::text FROM pg_locks WHERE locktype='advisory' AND objid=842301 AND database=(SELECT oid FROM pg_database WHERE datname=current_database()) AND granted),'')")
            assert lock_pid.isdigit()
            job = enqueue(alternate.getvalue())
            # 等待后台 worker 进入 commitCustomerChunk 并持有行锁且阻塞在 9811201 上
            wait_deadline = time.monotonic() + 5
            while time.monotonic() < wait_deadline:
                if psql("SELECT EXISTS(SELECT 1 FROM pg_locks WHERE locktype='advisory' AND objid=9811201 AND database=(SELECT oid FROM pg_database WHERE datname=current_database()) AND NOT granted)") == 'true':
                    break
                time.sleep(.05)
            replay = enqueue(alternate.getvalue())
            check('在途任务行被锁定时重复上传立即返回原任务号', replay == job and not locked.done())
        finally:
            if lock_pid:
                psql(f'SELECT pg_cancel_backend({lock_pid})')
            try:
                locked.result()
            except subprocess.CalledProcessError:
                if not lock_pid:
                    raise
    finished = wait_job(job)
    check('后台任务完成后再次上传同文件可创建新任务继续覆盖', finished['state'] == 'COMPLETED' and enqueue(alternate.getvalue()) != job)
    # 等待新任务完成以免影响后续查询
    for _ in range(50):
        jobs_list = admin.request('/quark/customer/jobs')[1]['items']
        if all(j['state'] in ('COMPLETED', 'FAILED') for j in jobs_list):
            break
        time.sleep(.1)

    check('供应商不能查看任务或触发重试', supplier.request('/quark/customer/jobs')[0] == 403 and supplier.request(f'/quark/customer/jobs/{job}')[0] == 403 and supplier.request(f'/quark/customer/jobs/{job}/retry', 'POST', {})[0] == 403)
    broken = enqueue(b'not a workbook')
    check('损坏文件返回持久失败状态', wait_job(broken)['state'] == 'FAILED' and admin.request(f'/quark/customer/jobs/{broken}')[1]['processed'] == 0)
    check('已完成任务不能重新执行', admin.request(f'/quark/customer/jobs/{job}/retry', 'POST', {})[0] != 200)

    # 验证供应商新 11 列模板（已删除账号性质选择）
    t_code, t_bytes = supplier.request('/quark/template.xlsx', raw=True)
    t_wb = openpyxl.load_workbook(io.BytesIO(t_bytes))
    t_headers = [t_wb.active.cell(1, c).value for c in range(1, t_wb.active.max_column + 1)]
    t_wb.close()
    want_headers = ['建联人', '提交授权时间', '夸克昵称', '夸克ID', '领域选择', '平台', '外站昵称', '外站id', '外站主页链接', '账号等级', '私信截图']
    check('夸克供应商新11列模板表头正确且无账号性质列', t_code == 200 and t_headers == want_headers)

    target = items()[0]['id']
    params = dict(reporter='测试员', quark_nickname='账号', quark_id='q-one', platform='抖音', external_nickname='作者', external_id='confirmation', homepage=url + '?from_tab_name=main&vid=123')
    import struct
    import zlib

    def chunk(kind, data):
        return struct.pack('>I', len(data)) + kind + data + struct.pack('>I', zlib.crc32(kind + data))

    png = b'\x89PNG\r\n\x1a\n' + chunk(b'IHDR', struct.pack('>IIBBBBB', 1, 1, 8, 0, 0, 0, 0)) + chunk(b'IDAT', zlib.compress(b'\0\x7f')) + chunk(b'IEND', b'')

    def single(body):
        return upload(supplier, '/quark/supplier/single', params, 'screenshot', 'proof.png', body)

    check('文本和截断的图片均拒绝入库', single(b'plain text')[0] == single(png[:30])[0] == 422)
    code, claimed = single(png)
    assert code == 200, claimed
    check(
        '供应商登记直接自动认领并匹配夸克授权库，无需管理员确认',
        claimed['pending'] == 0 and claimed['matched'] == 1
        and items()[0]['id'] == target and items()[0]['nature'] == '普通账号'
        and items()[0]['auth_douyin'] == '授权成功' and items()[0]['homepage'] == url
        and not queue(),
    )
    check('同一登记重放返回首次回执和当前进度', single(png)[1]['batch_id'] == claimed['batch_id'] and not queue())

    # 客户授权表校准严格按主页链接匹配，且可以直接覆盖已认领档案
    receipt = customer(sheet('2026-10-25', '授权失败'))
    check('同主页客户表直接覆盖已认领档案及夸克授权库', receipt['matched'] == 1 and receipt['pending'] == 0 and items()[0]['auth_douyin'] == '授权失败' and lib_items()[0]['auth_douyin'] == '授权失败')
    diff_url_same_id = customer(book([head, ['抖音', '号2', '作者', '美食', 'https://www.douyin.com/user/different-url-confirmation', '2026-10-25', '', '2', '授权成功', '', '', '']]))
    check('客户校准不同主页不按外站ID误匹配而是新建档案', diff_url_same_id['created'] == 1 and diff_url_same_id['matched'] == 0)

    # 11 列批量登记上传：URL 自动截断 ? 后参数 + 昵称含表情符号打回 + 去掉表情后成功 + 自动匹配仅存在夸克授权库的数据
    lib_only_url = 'https://www.douyin.com/user/lib-only-auto-match'
    psql(f"""INSERT INTO quark_auth_library(platform,url_key,homepage,external_id,account_name,author_name,domain,customer_level,submit_auth_at,linked_at,auth_douyin,filename)
        VALUES('抖音','{lib_only_url}','{lib_only_url}','lib-only-auto-match','库内达人','库内达人','美食','2','2026-11-18 10:00:00+08','2026-11-18 10:05:00+08','授权成功','seed.xlsx')""")

    dy_raw = 'https://www.douyin.com/user/MS4wLjABAAAAsxu6kBovUbCyHo1aYXkvoQrM36uiI1ti-wyEPXrOY78oKaXBu8tr5XsZ7G2w-UHN?from_tab_name=main&vid=7676796725859749139'
    dy_clean = 'https://www.douyin.com/user/MS4wLjABAAAAsxu6kBovUbCyHo1aYXkvoQrM36uiI1ti-wyEPXrOY78oKaXBu8tr5XsZ7G2w-UHN'
    xhs_raw = 'https://www.xiaohongshu.com/user/profile/6904e69f0000000037033b4b?xsec_token=AB-3GDICTZQHlXhYM8BF6pkppkX7J39EB0ZBZeG3TEPPU=&xsec_source=pc_user'
    xhs_clean = 'https://www.xiaohongshu.com/user/profile/6904e69f0000000037033b4b'
    s_batch = book([
        want_headers,
        ['建联专员A', '2026-10-26', '黑俊❤️(六郎）', 'qk-emoji-1', '生活', '抖音', '黑俊❤️(六郎）', 'ext-e1', dy_raw, '', 'https://example.com/1.png'],
        ['建联专员A', '2026-10-26', '小红书夸克', 'qk-xhs-1', '美妆', '小红书', '黑俊(六郎）', '6904e69f0000000037033b4b', xhs_raw, '', 'https://example.com/2.png'],
        ['建联专员B', '2026-11-18', '库内自动匹配', 'qk-lib-1', '', '抖音', '库内达人', 'ext-lib-1', lib_only_url + '?from=share', 'A', 'https://example.com/3.png'],
    ])
    code, sres = upload(supplier, '/quark/supplier', {}, 'file', 'new11.xlsx', s_batch)
    assert code == 200, sres
    xhs_row = admin.request('/quark/authorizations?q=' + quote('6904e69f0000000037033b4b'))[1]['items'][0]
    lib_matched_row = admin.request('/quark/authorizations?q=' + quote('qk-lib-1'))[1]['items'][0]
    check(
        '新11列批量上传截断参数、打回表情，并自动匹配夸克授权库写入状态与时间',
        sres['created'] == 1 and sres['matched'] == 1 and sres['rejected'] == 1 and sres['pending'] == 0
        and xhs_row['homepage'] == xhs_clean
        and lib_matched_row['platform_auth'] == '授权成功'
        and lib_matched_row['linked_at'] == '2026-11-18 10:05:00'
        and lib_matched_row['submit_auth_at'] == '2026-11-18 10:00:00'
        and lib_matched_row['domain'] == '美食',
    )
    s_retry = book([
        want_headers,
        ['建联专员A', '2026-10-26', '黑俊(六郎）', 'qk-emoji-1', '生活', '抖音', '黑俊(六郎）', 'ext-e1', dy_raw, '', 'https://example.com/1.png'],
    ])
    code, sres2 = upload(supplier, '/quark/supplier', {}, 'file', 'new11_fixed.xlsx', s_retry)
    assert code == 200, sres2
    dy_row = admin.request('/quark/authorizations?q=' + quote('qk-emoji-1'))[1]['items'][0]
    check('去掉表情后重新导入成功且抖音链接已截断问号后字符', sres2['created'] == 1 and sres2['rejected'] == 0 and dy_row['homepage'] == dy_clean)

    # 再为统计检验准备 1 条未同步待结果档案
    code, out2 = upload(supplier, '/quark/supplier/single', dict(reporter='测试员', quark_nickname='账号2', quark_id='q-two', platform='抖音', external_nickname='作者2', external_id='confirmation-2', homepage='https://www.douyin.com/user/confirmation-2'), 'screenshot', 'proof.png', png)
    assert code == 200 and out2['created'] == 1, out2

    supplier_info = supplier.request('/me')[1]
    org = supplier_info['org_id']
    summary = admin.request(f'/quark/summary?org_id={org}')[1]
    for metric, status in (('authorizing', '授权中'), ('success', '授权成功'), ('failed', '授权失败'), ('revoked', '解除授权'), ('year_2025', '25年账号')):
        listed = admin.request(f'/quark/authorizations?org_id={org}&status=' + quote(status))[1]
        check('指定机构的看板与列表一致：' + status, listed['total'] == summary[metric] and all(x['org_name'] == supplier_info['org_name'] for x in listed['items']))
    check('待关联与渠道授权失败分别计数', summary['authorizing'] == 4 and summary['success'] == 1 and summary['failed'] == 1 and summary['total'] == 5)

    def filtered(**filters):
        code, result = admin.request('/quark/authorizations?' + urlencode(dict(org_id=org, **filters)))
        assert code == 200, result
        return result

    combined = filtered(linked='pending', channel_result='授权失败', tag='year_2025')
    check('关联渠道标签三项可组合且定位同一档案', combined['total'] == 1 and combined['items'][0]['id'] == target)
    check('已关联筛选包含自动匹配到关联时间的档案', filtered(linked='linked')['total'] == 1)
    check('待校准筛选只包含尚无渠道结果的档案', filtered(channel_result='uncalibrated')['total'] == 3 and filtered(channel_result='uncalibrated')['items'][0]['platform_auth'] == '')
    check('显式关联筛选覆盖旧状态参数', filtered(status='授权中', linked='linked')['total'] == 1)
    check('显式空渠道筛选可以清除旧状态参数', filtered(status='授权失败', channel_result='')['total'] == 5)
    code, visible = supplier.request('/quark/authorizations?linked=pending&channel_result=' + quote('授权失败') + '&tag=year_2025&org_id=999999')
    check('组合授权筛选仍保持供应商机构隔离', code == 200 and visible['total'] == 1 and all(row['org_name'] == supplier_info['org_name'] for row in visible['items']))

    empty = customer(book([head]))
    check('仅表头的工作簿可下载诊断且不虚增输入行', empty['sheet_issues'] == 1 and empty['total'] == empty['rejected'] == 0 and admin.request('/quark/batches/' + str(empty['batch_id']) + '/exceptions.xlsx', raw=True)[0] == 200)
    bad = customer(book([head] + [['抖音', '账号'] for _ in range(2001)]))
    code, binary = admin.request('/quark/batches/' + str(bad['batch_id']) + '/exceptions.xlsx', raw=True)
    wb = openpyxl.load_workbook(io.BytesIO(binary), read_only=True)
    try:
        check('全坏表仍有批次并可下载第 2001 条异常', code == 200 and bad['rejected'] == 2001 and sum(1 for _ in wb.active.values) == 2002)
    finally:
        wb.close()

    manual_payload = {
        'linked': True,
        'linked_at': '2026-10-26 12:30:00',
        'submit_auth_at': '2026-10-26 12:00:00',
        'auth_douyin': '授权成功',
        'auth_xiaohongshu': '',
        'auth_dianping': '',
        'auth_ctrip': '',
        'customer_level': '2',
        'note': '人工复核通过',
    }
    check('供应商禁止人工修改授权状态', supplier.request(f'/quark/authorizations/{target}', 'PUT', manual_payload)[0] == 403)
    code, updated = admin.request(f'/quark/authorizations/{target}', 'PUT', manual_payload)
    assert code == 200, updated
    saved_item = updated['item']
    events = admin.request(f'/quark/authorizations/{target}/events')[1]['items']
    check(
        '管理员人工修改授权状态、关联情况与时间并写入校准记录',
        saved_item['platform_auth'] == '授权成功'
        and saved_item['linked_at'] == '2026-10-26 12:30:00'
        and saved_item['submit_auth_at'] == '2026-10-26 12:00:00'
        and len(events) > 0
        and events[0]['action'] == '人工修改'
        and '人工复核通过' in events[0]['after'],
    )
    code, unlinked = admin.request(
        f'/quark/authorizations/{target}',
        'PUT',
        dict(manual_payload, linked=False, linked_at='2026-10-26 12:30:00', note='取消关联'),
    )
    check('人工取消关联会清空后台关联时间', code == 200 and unlinked['item']['linked_at'] == '')

    # 批量待认领客户表 -> 供应商登记自动认领并匹配夸克授权库（无需管理员审批），第二次同批号或跨机构校验正确
    batch_urls = [f'https://www.douyin.com/user/confirm-batch-{idx}' for idx in (1, 2)]
    batch_customer = book([head] + [
        ['抖音', f'批量作者{idx}', f'批量作者{idx}', '美食', u, '2026-10-27 10:00:00', '2026-10-27 10:30:00', '2', '授权成功', '', '', '']
        for idx, u in enumerate(batch_urls, start=1)
    ])
    code, c_res = upload(admin, '/quark/customer', {}, 'file', '批量自动认领客户表.xlsx', batch_customer)
    assert code == 200 and c_res['created'] == 2, c_res

    s_auto_rows = [want_headers] + [
        ['测试员', '2026-10-27', f'批量夸克{idx}', f'qb-{idx}', '美食', '抖音', f'批量作者{idx}', f'confirm-batch-{idx}', batch_urls[idx - 1], 'A', 'https://example.com/shot.png']
        for idx in (1, 2)
    ]
    code, s_auto = upload(supplier, '/quark/supplier', {}, 'file', '供应商自动认领匹配.xlsx', book(s_auto_rows))
    assert code == 200, s_auto
    a1 = admin.request('/quark/authorizations?q=confirm-batch-1')[1]['items'][0]
    a2 = admin.request('/quark/authorizations?q=confirm-batch-2')[1]['items'][0]
    check(
        '供应商批量登记直接自动认领并保留夸克授权库结果',
        s_auto['pending'] == 0 and s_auto['matched'] == 2 and s_auto['created'] == 0
        and not queue()
        and a1['nature'] == '普通账号' and a1['auth_douyin'] == '授权成功' and a1['linked_at'] == '2026-10-27 10:30:00'
        and a2['nature'] == '普通账号' and a2['auth_douyin'] == '授权成功',
    )


def verify_dates_csv_export(admin, supplier, check):
    import csv

    header = ['平台', '账号名称', '作者名称', '领域', '主页链接', '操作时间', '关联时间', '作者等级',
              '抖音授权状态', '小红书授权状态', '大众点评授权状态', '携程授权状态']
    marker = 'quark-date-export'
    large_id = '001234567890123456789'

    def row(key, submit, linked, nickname=''):
        return ['抖音', key, nickname, '美食', f'https://www.douyin.com/user/{key}', submit,
                linked, '', '授权成功', '', '', '']

    def customer_csv(rows, encoding='utf-8-sig'):
        buf = io.StringIO(newline='')
        csv.writer(buf).writerows([header, *rows])
        return buf.getvalue().encode(encoding)

    route = '/quark/customer?async=1'

    def enqueue(name, content):
        status, data = upload(admin, route, {}, 'file', name, content)
        assert status == 202, (status, data)
        return data['job_id']

    def wait(job_id):
        for _ in range(150):
            _, job = admin.request(f'/quark/customer/jobs/{job_id}')
            if job['state'] in ('COMPLETED', 'FAILED'):
                return job
            time.sleep(.1)
        raise AssertionError('customer job timeout')

    csv_bytes = customer_csv([
        row(large_id, '2026-11-25 00:00:00', '2026-11-26 00:00:00', marker + ', "A"'),
        row(marker + '-b', '2026-11-25 23:59:59', '2026-11-25 23:59:59'),
        row(marker + '-c', '2026-11-24 23:59:59', '2026-11-25 00:00:00'),
        row(marker + '-d', '2026-11-26 00:00:00', ''),
    ])
    old_job = enqueue('renamed.xlsx', csv_bytes)
    assert wait(old_job)['state'] == 'FAILED'
    job_id = enqueue('客户结果.CSV', csv_bytes)
    job = wait(job_id)
    check('CSV可在改名成Excel失败后按正确后缀重新提交并创建新任务',
          job_id != old_job and job['state'] == 'COMPLETED' and job['created'] == 4 and job['sheet_issues'] == 0)
    gb = customer_csv([row('quark-gb', '2026-11-25 00:00:00', '', '中文创作者')], 'gb18030')
    gb_job = wait(enqueue('GB18030.csv', gb))
    gb_item = admin.request('/quark/authorizations?q=quark-gb')[1]['items'][0]
    check('CSV支持GB18030中文字段并沿用授权状态校准',
          gb_job['state'] == 'COMPLETED' and gb_job['created'] == 1
          and gb_item['external_nickname'] == '中文创作者' and gb_item['platform_auth'] == '授权成功')
    status, _ = upload(supplier, route, {}, 'file', '客户结果.csv', csv_bytes)
    check('CSV沿用客户表上传权限，供应商不能提交', status == 403)

    scope = f'q={marker}'
    submit = 'submit_auth_date=2026-11-25'
    linked = 'linked_date=2026-11-25'
    listing = '/quark/authorizations?'

    def external_ids(query):
        status, result = admin.request(listing + query)
        assert status == 200, result
        return {item['external_id'] for item in result['items']}

    check('提交日期筛选兼容单日参数，包含零点与日末',
          external_ids(f'{scope}&{submit}') == {large_id, marker + '-b'})
    check('关联日期筛选兼容单日参数，包含当天边界',
          external_ids(f'{scope}&{linked}') == {marker + '-b', marker + '-c'})
    check('提交授权时间与后台关联时间均支持日期范围筛选',
          external_ids(f'{scope}&submit_auth_start=2026-11-25&submit_auth_end=2026-11-26') == {large_id, marker + '-b', marker + '-d'}
          and external_ids(f'{scope}&linked_start=2026-11-25&linked_end=2026-11-26') == {large_id, marker + '-b', marker + '-c'}
          and external_ids(f'{scope}&submit_auth_start=2026-11-25&submit_auth_end=2026-11-25&linked_start=2026-11-25&linked_end=2026-11-25') == {marker + '-b'})
    check('两种日期取交集，并可与渠道结果组合',
          external_ids(f'{scope}&{submit}&{linked}&channel_result=' + quote('授权成功'))
          == {marker + '-b'})

    download = '/quark/authorizations.xlsx'
    check('列表与导出都拒绝错误或倒序日期，防止意外导出全库',
          admin.request(listing + 'submit_auth_date=2026-11-31')[0] == 422
          and admin.request(listing + 'submit_auth_start=2026-11-26&submit_auth_end=2026-11-01')[0] == 422
          and admin.request(download + '?linked_date=bad')[0] == 422
          and admin.request(download + '?linked_start=2026-11-26&linked_end=2026-11-25')[0] == 422)

    # 夸克授权库同样支持日期范围筛选和导出
    lib_res = admin.request(f'/quark/library?{scope}&submit_auth_start=2026-11-25&submit_auth_end=2026-11-26')[1]
    check('夸克授权库支持日期范围筛选与总数统计',
          lib_res['total'] == 3 and lib_res['summary']['total'] >= 4)
    lib_dl_status, lib_dl_bytes = admin.request(f'/quark/library.xlsx?{scope}&linked_start=2026-11-25&linked_end=2026-11-26', raw=True)
    lib_wb = openpyxl.load_workbook(io.BytesIO(lib_dl_bytes), read_only=True)
    try:
        lib_rows = list(lib_wb['夸克授权库'].values)
        check('夸克授权库导出遵循日期范围筛选', lib_dl_status == 200 and len(lib_rows) == 4)
    finally:
        lib_wb.close()

    def workbook_rows(client, query=''):
        status, data = client.request(download + query, raw=True)
        assert status == 200, status
        workbook = openpyxl.load_workbook(io.BytesIO(data), read_only=True)
        try:
            sheet = workbook['夸克授权库']
            headers, *rows = list(sheet.values)
            return [dict(zip(headers, row)) for row in rows]
        finally:
            workbook.close()

    filtered = workbook_rows(admin, f'?{scope}&submit_auth_start=2026-11-25&submit_auth_end=2026-11-25&limit=1&after=1')
    tagged = next(r for r in filtered if r['外站 ID'] == large_id)
    check('导出沿用日期范围与搜索且忽略分页，长ID保持文本',
          {r['外站 ID'] for r in filtered} == {large_id, marker + '-b'}
          and tagged['外站昵称'] == marker + ', "A"'
          and tagged['提交授权时间'] == '2026-11-25 00:00:00'
          and tagged['后台关联时间'] == '2026-11-26 00:00:00')
    all_rows = workbook_rows(admin)
    check('无筛选导出全库，零命中时生成仅有表头的Excel',
          len(all_rows) == admin.request(listing)[1]['total']
          and [int(r['档案 ID']) for r in all_rows] == sorted((int(r['档案 ID']) for r in all_rows), reverse=True)
          and any(r['外站 ID'] == 'quark-gb' for r in all_rows)
          and workbook_rows(admin, '?q=quark-export-no-such-record') == [])
    visible = supplier.request(listing + 'limit=48')[1]
    scoped_rows = workbook_rows(supplier)
    check('供应商导出限于自己的授权列表权限',
          visible['total'] > 0 and len(scoped_rows) == visible['total'] == len(visible['items'])
          and {r['档案 ID'] for r in scoped_rows} == {str(item['id']) for item in visible['items']})
