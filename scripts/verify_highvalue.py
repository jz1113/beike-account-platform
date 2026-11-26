"""高价值账号专用数据库（导入、下发、收回改派）与夸克授权高价值自动校准回归测试。"""
import io
from urllib.parse import quote
import openpyxl

from verify_quark import upload


def verify(admin, s1, s2, o1, o2, check, book):
    check('供应商禁止下载高价值模板', s1.request('/high-value/template.xlsx')[0] == 403)
    code, _ = admin.request('/high-value/template.xlsx', raw=True)
    check('管理员可下载高价值标准模板', code == 200)

    text_payload = (
        '昵称,链接\n'
        '高价值抖音A,https://www.douyin.com/user/hv-dy-1?from=share\n'
        '高价值小红书B,https://www.xiaohongshu.com/user/profile/hv-xhs-1/\n'
        '冲突验证双档,https://www.douyin.com/user/confirmation\n'
        '错误网址,https://bad.invalid/user/1\n'
    )
    code, imp = admin.request('/high-value/import', 'POST', {'text': text_payload, 'note': '回归文本导入'})
    assert code == 200, imp
    check(
        '管理员按“昵称,链接”文本导入高价值专用库并记录异常',
        imp['total'] == 4 and imp['created'] == 3 and imp['rejected'] == 1,
    )
    check(
        '高价值导入异常明细可下载',
        admin.request(f"/high-value/batches/{imp['batch_id']}/exceptions.xlsx", raw=True)[0] == 200,
    )

    wb_bytes = book([
        ['昵称', '链接'],
        ['高价值抖音A-改名', 'https://www.douyin.com/user/hv-dy-1'],
        ['高价值小红书B', 'https://www.xiaohongshu.com/user/profile/hv-xhs-1'],
        ['冲突验证双档', 'https://www.douyin.com/user/confirmation'],
    ])
    code, xl_imp = upload(admin, '/high-value/import', {'note': 'Excel复传'}, 'file', 'hv.xlsx', wb_bytes)
    assert code == 200, xl_imp
    check('Excel 导入同主页幂等更新昵称而不产生重复档', xl_imp['created'] == 0 and xl_imp['updated'] == 3 and xl_imp['rejected'] == 0)

    check('未下发前供应商均无法看到专用库数据', s1.request('/high-value/accounts')[1]['total'] == 0 and s2.request('/high-value/accounts')[1]['total'] == 0)
    check('供应商禁止调用高价值导入或下发接口', s1.request('/high-value/import', 'POST', {'text': 'a,https://www.douyin.com/user/x'})[0] == 403 and s1.request('/high-value/assign', 'POST', {'ids': [1], 'org_id': o1})[0] == 403)

    listed = admin.request('/high-value/accounts?q=hv-dy-1')[1]['items']
    assert len(listed) == 1, listed
    hv_id = listed[0]['id']
    check('专用库已同步更新昵称', listed[0]['nickname'] == '高价值抖音A-改名')

    # 下发给供应商 1 -> 收回 -> 下发给供应商 2 -> 改派回供应商 1
    code, assigned1 = admin.request('/high-value/assign', 'POST', {'ids': [hv_id], 'org_id': o1, 'note': '首批下发A'})
    assert code == 200, assigned1
    check(
        '下发给A供应商后仅A可见并可导出',
        assigned1['affected'] == 1
        and s1.request('/high-value/accounts')[1]['total'] == 1
        and s2.request('/high-value/accounts')[1]['total'] == 0
        and openpyxl.load_workbook(io.BytesIO(s1.request('/high-value/accounts.xlsx', raw=True)[1])).active.max_row == 2,
    )

    code, reclaimed = admin.request('/high-value/reclaim', 'POST', {'ids': [hv_id], 'note': '测试收回'})
    assert code == 200, reclaimed
    check('从A收回后A立即不可见', reclaimed['affected'] == 1 and s1.request('/high-value/accounts')[1]['total'] == 0)

    code, assigned2 = admin.request('/high-value/assign', 'POST', {'ids': [hv_id], 'org_id': o2, 'note': '重发B'})
    assert code == 200, assigned2
    check('收回重发给B后仅B可见', assigned2['affected'] == 1 and s2.request('/high-value/accounts')[1]['total'] == 1 and s1.request('/high-value/accounts')[1]['total'] == 0)

    code, reassigned = admin.request('/high-value/assign', 'POST', {'ids': [hv_id], 'org_id': o1, 'note': '直接改派回A'})
    assert code == 200, reassigned
    events = admin.request(f'/high-value/accounts/{hv_id}/events')[1]['items']
    check(
        '直接改派保留完整下发与收回流转记录',
        reassigned['affected'] == 1
        and s1.request('/high-value/accounts')[1]['total'] == 1
        and s2.request('/high-value/accounts')[1]['total'] == 0
        and [e['action'] for e in events[:4]] == ['改派供应商', '下发供应商', '收回账号', '下发供应商'],
    )

    code, tmp_imp = admin.request('/high-value/import', 'POST', {'text': '待删高价账号,https://www.douyin.com/user/hv-del-temp'})
    assert code == 200 and tmp_imp['created'] == 1, tmp_imp
    tmp_id = admin.request('/high-value/accounts?q=hv-del-temp')[1]['items'][0]['id']
    check('已下发账号禁止直接删除且供应商禁止删除', admin.request(f'/high-value/accounts/{hv_id}', 'DELETE')[0] == 422 and s1.request(f'/high-value/accounts/{tmp_id}', 'DELETE')[0] == 403)
    check('管理员可删除未下发的高价值账号', admin.request(f'/high-value/accounts/{tmp_id}', 'DELETE')[0] == 200)

    # 跨业务联动：夸克授权读取“高价值账号专用数据库”并自动校准性质
    shead = ['建联人', '提交授权时间', '夸克昵称', '夸克ID', '领域选择', '平台', '外站昵称', '外站id', '外站主页链接', '账号等级', '私信截图']
    sbook = book([
        shead,
        ['测试员', '2026-10-27', '夸克高价同步1', 'qk-hv-1', '美食', '抖音', '达人hv1', 'hv-dy-1', 'https://www.douyin.com/user/hv-dy-1?from_tab_name=main', '', 'https://example.com/shot.png'],
    ])
    code, sbatch = upload(s1, '/quark/supplier', {}, 'file', 'hv_quark_supplier.xlsx', sbook)
    assert code == 200 and sbatch['created'] == 1, sbatch

    chead = ['平台', '账号名称', '作者名称', '领域', '主页链接', '操作时间', '关联时间', '作者等级', '抖音授权状态', '小红书授权状态', '大众点评授权状态', '携程授权状态']
    cbook = book([
        chead,
        ['小红书', '达人xhs1', '达人xhs1', '美妆', 'https://www.xiaohongshu.com/user/profile/hv-xhs-1', '2026-10-27 11:00:00', '', '', '', '授权成功', '', ''],
    ])
    code, cbatch = upload(admin, '/quark/customer', {}, 'file', 'hv_quark_customer.xlsx', cbook)
    assert code == 200 and cbatch['created'] == 1, cbatch

    check('供应商禁止触发高价值自动校准', s1.request('/quark/calibrate-high-value', 'POST', {})[0] == 403)
    code, sync_res = admin.request('/quark/calibrate-high-value', 'POST', {})
    assert code == 200, sync_res
    check(
        '夸克授权自动校准读取高价值专用库并更新命中记录性质',
        sync_res['hv_total'] == 3
        and sync_res['updated'] == 3
        and sync_res['already_marked'] == 0
        and sync_res['skipped'] == 0,
    )

    dy_item = admin.request('/quark/authorizations?q=' + quote('hv-dy-1'))[1]['items'][0]
    xhs_item = admin.request('/quark/authorizations?q=' + quote('hv-xhs-1'))[1]['items'][0]
    dy_events = admin.request(f"/quark/authorizations/{dy_item['id']}/events")[1]['items']
    check(
        '命中记录已标为高价值账号且保留原所属机构与渠道状态',
        dy_item['nature'] == '高价值账号'
        and dy_item['org_name'] != '贝壳'
        and xhs_item['nature'] == '高价值账号'
        and xhs_item['platform_auth'] == '授权成功'
        and dy_events[0]['action'] == '高价值自动校准',
    )

    # 同机构重新上传该已校准为高价值的记录时，更新资料并保留高价值性质不冲突
    re_sbook = book([
        shead,
        ['测试员复传', '2026-10-27', '夸克高价同步1-改名', 'qk-hv-1', '美食', '抖音', '达人hv1', 'hv-dy-1', 'https://www.douyin.com/user/hv-dy-1', '', 'https://example.com/shot2.png'],
    ])
    code, re_sbatch = upload(s1, '/quark/supplier', {}, 'file', 'hv_quark_reupload.xlsx', re_sbook)
    assert code == 200, re_sbatch
    dy_after_reupload = admin.request('/quark/authorizations?q=' + quote('hv-dy-1'))[1]['items'][0]
    check('已标高价值的账号被同供应商复传时更新成功并保留高价值性质', re_sbatch['matched'] == 1 and re_sbatch['rejected'] == 0 and dy_after_reupload['nature'] == '高价值账号' and dy_after_reupload['quark_nickname'] == '夸克高价同步1-改名')

    code, sync_again = admin.request('/quark/calibrate-high-value', 'POST', {})
    check('再次执行高价值自动校准保持幂等', code == 200 and sync_again['updated'] == 0 and sync_again['already_marked'] == 3 and sync_again['skipped'] == 0)


def verify_account_level_calibration(admin, s1, check, book):
    # 账号等级自动校准：读取「账号评级校准数据库」，严格按主页链接更新夸克授权 account_level
    chead = ['平台', '账号名称', '作者名称', '领域', '主页链接', '操作时间', '关联时间', '作者等级', '抖音授权状态', '小红书授权状态', '大众点评授权状态', '携程授权状态']
    check('供应商禁止触发账号等级自动校准', s1.request('/quark/calibrate-account-level', 'POST', {})[0] == 403)
    dist_headers = ['序号', '平台', '是否失效数据', '账号昵称', '主页链接', '跨平台昵称重复', '小红书号/抖音号', '账号等级', '粉丝总数', '作品总数', '审核状态', '重复状态', '提交时间', '上传状态', '机审不通过原因', '备注']
    dist_book = book([
        dist_headers,
        [1, '抖音', '正常', '故意改名1', 'https://www.douyin.com/user/hv-dy-1?from_tab_name=main', '正常', 'wrong-id-1', 'S', '100', '10', '审核通过', '正常', '2026-10-27', '已上传', '-', ''],
        [2, '小红书', '正常', '故意改名2', 'https://www.xiaohongshu.com/user/profile/hv-xhs-1?xsec_token=abc', '正常', 'wrong-id-2', 'A', '100', '10', '审核通过', '正常', '2026-10-27', '已上传', '-', ''],
    ])
    code, dist_sync = upload(admin, '/distribution/match?sync=1', {}, 'file', 'level_cal.xlsx', dist_book)
    assert code == 200, dist_sync

    code, lvl_res = admin.request('/quark/calibrate-account-level', 'POST', {})
    assert code == 200, lvl_res
    dy_lvl_item = admin.request('/quark/authorizations?q=' + quote('hv-dy-1'))[1]['items'][0]
    xhs_lvl_item = admin.request('/quark/authorizations?q=' + quote('hv-xhs-1'))[1]['items'][0]
    dy_lvl_events = admin.request(f"/quark/authorizations/{dy_lvl_item['id']}/events")[1]['items']
    check(
        '账号等级自动校准严格按主页匹配并写入等级和事件',
        lvl_res['rating_total'] >= 2
        and lvl_res['matched'] == 2
        and lvl_res['updated'] == 2
        and dy_lvl_item['account_level'] == 'S'
        and xhs_lvl_item['account_level'] == 'A'
        and dy_lvl_events[0]['action'] == '账号等级自动校准',
    )
    code, lvl_again = admin.request('/quark/calibrate-account-level', 'POST', {})
    check('再次执行账号等级自动校准保持幂等', code == 200 and lvl_again['updated'] == 0 and lvl_again['already_matched'] == 2)
    filtered_s = admin.request('/quark/authorizations?account_level=S')[1]
    check('夸克授权列表支持按账号等级筛选', filtered_s['total'] >= 1 and all(x['account_level'] == 'S' for x in filtered_s['items']))

    # 更新的客户授权表同步渠道状态后不覆盖已校准的账号等级
    cbook_newer = book([
        chead,
        ['抖音', '新名字', '新名字', '美食', 'https://www.douyin.com/user/hv-dy-1', '2026-10-28 12:00:00', '2026-10-28 12:05:00', '2', '授权成功', '', '', ''],
    ])
    code, cnewer = upload(admin, '/quark/customer', {}, 'file', 'hv_quark_customer_newer.xlsx', cbook_newer)
    assert code == 200 and cnewer['matched'] == 1, cnewer
    dy_after_cust = admin.request('/quark/authorizations?q=' + quote('hv-dy-1'))[1]['items'][0]
    check('后续客户授权表同步保留已校准的账号等级', dy_after_cust['auth_douyin'] == '授权成功' and dy_after_cust['account_level'] == 'S')


def verify_legacy_manual_levels(admin, check, psql, migration):
    def lookup(key):
        return admin.request('/quark/authorizations?q=' + quote(key))[1]['items'][0]

    manual = lookup('hv-dy-1')
    automatic = lookup('hv-xhs-1')
    manual_path = f"/quark/authorizations/{manual['id']}"
    automatic_path = f"/quark/authorizations/{automatic['id']}"
    code, saved = admin.request(manual_path, 'PUT', {
        'account_level': 'C',
        'expected_updated_at': manual['updated_at'],
        'note': '模拟历史人工评级',
    })
    assert code == 200 and saved['item']['account_level'] == 'C', saved
    stale, _ = admin.request(manual_path, 'PUT', {
        'account_level': 'D',
        'expected_updated_at': manual['updated_at'],
    })
    check('并发夸克授权编辑不会覆盖较新的人工等级', stale == 422 and lookup('hv-dy-1')['account_level'] == 'C')
    assert admin.request(manual_path, 'PUT', {'note': '人工评级后的备注'})[0] == 200
    assert admin.request(automatic_path, 'PUT', {'note': '只改备注，等级仍为自动校准值'})[0] == 200

    # Recreate 0022 defaults for records whose audit events were written by the earlier version.
    psql(f"UPDATE quark_authorizations SET account_level_manual=DEFAULT WHERE id IN ({manual['id']},{automatic['id']})")
    psql(migration)
    psql(migration)
    flags = psql(f"SELECT string_agg(account_level_manual::text, ',' ORDER BY id={manual['id']} DESC) FROM quark_authorizations WHERE id IN ({manual['id']},{automatic['id']})")
    code, result = admin.request('/quark/calibrate-account-level', 'POST', {})
    check('历史人工等级按最后一次等级变更回填保护，纯备注编辑不锁定等级',
          flags == 'true,false' and code == 200 and result['skipped_manual'] == 1
          and lookup('hv-dy-1')['account_level'] == 'C' and lookup('hv-xhs-1')['account_level'] == 'A')


def create_customer_authorization(admin, book, key):
    url = f'https://www.douyin.com/user/{key}'
    headers = ['平台', '账号名称', '作者名称', '领域', '主页链接', '操作时间', '关联时间', '作者等级', '抖音授权状态', '小红书授权状态', '大众点评授权状态', '携程授权状态']
    rows = [headers, ['抖音', key, key, '美食', url, '2026-11-22 12:00:00', '2026-11-22 12:05:00', '2', '授权成功', '', '', '']]
    code, result = upload(admin, '/quark/customer', {}, 'file', key + '.xlsx', book(rows))
    assert code == 200 and result['created'] == 1, result
    return url


def verify_rating_clear(admin, check, psql, book, distribution_book, account_id):
    key = 'new'
    url = create_customer_authorization(admin, book, key)
    assert admin.request('/quark/calibrate-account-level', 'POST', {})[0] == 200
    assert psql(f"SELECT account_level FROM quark_authorizations WHERE url_key='{url}'") == 'B'
    cleared_book = distribution_book([[1, '抖音', '正常', key, url, '正常', '', '', '100', '10', '审核通过', '正常', '2026-10-08', '未上传', '-', '']])
    code, sync = upload(admin, '/distribution/match?sync=1', {}, 'file', 'cleared-rating.xlsx', cleared_book)
    assert code == 200 and sync['synced'] == 1, sync
    levels = psql(f"SELECT a.customer_level||'/'||r.level FROM accounts a JOIN rating_calibration_levels r USING(url_key) WHERE a.id={account_id}")
    code, result = admin.request('/quark/calibrate-account-level', 'POST', {})
    check('空等级在账号库、评级校准库和夸克同步清空', levels == '/' and code == 200 and result['cleared'] == 1
          and psql(f"SELECT account_level FROM quark_authorizations WHERE url_key='{url}'") == '')

    # 模拟历史版本已清空账号库，但校准库与夸克留下旧值。
    psql(f"UPDATE rating_calibration_levels SET level='B',updated_at='2020-01-01' WHERE url_key='{url}'; UPDATE quark_authorizations SET account_level='B' WHERE url_key='{url}'")
    code, legacy = admin.request('/quark/calibrate-account-level', 'POST', {})
    check('自动校准识别历史上未传播的较新空等级', code == 200 and legacy['cleared'] == 1
          and psql(f"SELECT account_level FROM quark_authorizations WHERE url_key='{url}'") == '')
    item = admin.request('/quark/authorizations?q=' + quote(url))[1]['items'][0]
    assert admin.request(f"/quark/authorizations/{item['id']}", 'PUT', {'account_level': 'C'})[0] == 200
    code, again = admin.request('/quark/calibrate-account-level', 'POST', {})
    check('客户评级清空时继续保护夸克人工等级', code == 200 and again['skipped_manual'] >= 1
          and psql(f"SELECT account_level FROM quark_authorizations WHERE url_key='{url}'") == 'C')

    missing_key = 'quark-missing-calibration'
    missing_url = create_customer_authorization(admin, book, missing_key)
    psql(f"UPDATE quark_authorizations SET supplier_level='A',customer_level='S',account_level='B' WHERE url_key='{missing_url}'")
    code, result = admin.request('/quark/calibrate-account-level', 'POST', {})
    path = '/quark/authorizations?q=' + quote(missing_key)
    ungraded = admin.request(path)[1]['items'][0]
    check('评级库未命中时清空旧自动等级且筛选不回退到供应商或客户等级',
          code == 200 and result['cleared'] == 1 and ungraded['account_level'] == ''
          and all(admin.request(path + '&account_level=' + level)[1]['total'] == 0 for level in ('A', 'B', 'S')))


def verify_rollback_claim_scope(admin, supplier, other_supplier, check, psql, book):
    key = 'rollback-claim-scope'
    url = create_customer_authorization(admin, book, key)
    assert admin.request('/high-value/import', 'POST', {'text': f'待认领高价值,{url}'})[0] == 200
    assert admin.request('/quark/calibrate-high-value', 'POST', {})[0] == 200
    item = admin.request('/quark/authorizations?q=' + quote(url))[1]['items'][0]
    assert item['nature'] == '高价值账号' and item['quark_id'] == ''
    path = '/quark/authorizations?q=' + quote(url)
    check('待认领的高价值档案仅管理员可见，供应商列表及明细均隐藏',
          supplier.request(path)[1]['total'] == other_supplier.request(path)[1]['total'] == 0
          and supplier.request(f"/quark/authorizations/{item['id']}/events")[0] == 404)
    member = supplier.request('/me')[1]
    # 以旧程序的机构上下文和列表谓词查询，并模拟旧程序未命中候选后的新增。
    psql(f"""DO $$
    DECLARE rejected_constraint text;
    BEGIN
      PERFORM set_config('app.org','{member['org_id']}',true);
      PERFORM set_config('app.global','false',true);
      SET LOCAL ROLE beike_app;
      IF EXISTS(SELECT 1 FROM quark_authorizations WHERE nature<>'' AND id={item['id']}) THEN
        RAISE EXCEPTION 'Legacy list would disclose an unclaimed record';
      END IF;
      BEGIN
        INSERT INTO quark_authorizations(org_id,actor_id,nature,source,platform,url_key,quark_id)
        VALUES ({member['org_id']},{member['id']},'普通账号','SUPPLIER','抖音','{url}','legacy-{key}');
        RAISE EXCEPTION 'Legacy insert created a duplicate pending authorization';
      EXCEPTION WHEN unique_violation THEN
        GET STACKED DIAGNOSTICS rejected_constraint = CONSTRAINT_NAME;
        IF rejected_constraint <> 'quark_pending_claim' THEN RAISE; END IF;
      END;
    END $$;""")
    check('旧程序的读取谓词无法跨机构查看，误建重复档案也会被数据库拦截', True)
    code, template = supplier.request('/quark/template.xlsx', raw=True)
    assert code == 200
    headers = next(openpyxl.load_workbook(io.BytesIO(template)).active.values)
    rows = [headers, ['测试员', '2026-11-22', key, key, '美食', '抖音', key, key, url, '', 'https://example.com/proof.png']]
    code, claimed = upload(supplier, '/quark/supplier', {}, 'file', key + '-supplier.xlsx', book(rows))
    assert code == 200 and claimed['pending'] == 0 and claimed['matched'] == 1 and claimed['created'] == 0, claimed
    claimed_row = supplier.request(path)[1]['items'][0]
    choices = admin.request('/quark/confirmations')[1]['items']
    check('新版供应商登记直接自动认领并匹配夸克授权库，保留高价值性质且不进人工确认队列',
          not any(entry['batch_id'] == claimed['batch_id'] for entry in choices)
          and claimed_row['id'] == item['id']
          and claimed_row['nature'] == '高价值账号'
          and claimed_row['auth_douyin'] == '授权成功')
