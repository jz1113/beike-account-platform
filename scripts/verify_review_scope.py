"""Batch preview and concurrency checks, called only in the isolated HTTP suite."""
from urllib.parse import urlencode


def verify(admin, supplier, check, book, header):
    check('机构用户不能预览批量审核范围', supplier.request('/reviews/batch/preview', 'POST', {})[0] == 403)
    code, org = admin.request('/organizations', 'POST', {'name': '审核范围回归机构', 'active': True})
    assert code == 200, org
    scope = {'org_id': org['id']}

    def preview(filters=scope):
        code, result = admin.request('/reviews/batch/preview', 'POST', filters)
        assert code == 200, result
        return result

    empty = preview()
    check('空审核范围返回零条且空账号集合', empty['count'] == empty['total'] == 0 and empty['account_ids'] == [])
    code, result = admin.request('/reviews/batch', 'POST', dict(scope, decision='APPROVED', account_ids=[], expected_count=0))
    check('空预览不能回退为全范围批量审核', code == 422)
    rows = [['', f'范围核对{i}', f'ui-scope-{i}', f'https://www.douyin.com/user/ui-scope-{i}', 100000, 80] for i in range(2001)]
    code, job = admin.upload('SUPPLIER', org['id'], book([header, *rows]))
    assert code == 202, job
    receipt = admin.wait(job['id'])
    assert receipt['accepted'] == 2001, receipt
    initial = preview()
    check('批量预览展示真实总数并明确单次两千条上限', initial['total'] == 2001 and initial['count'] == initial['limit'] == len(initial['account_ids']) == 2000)
    check('批量预览按账号顺序确定本次集合', initial['account_ids'] == sorted(set(initial['account_ids'])))
    actor = admin.request('/me')[1]['id']
    check('审核预览应用指定用户条件', preview(dict(scope, actor_ids=[actor]))['total'] == 2001 and preview(dict(scope, actor_ids=[99999999]))['total'] == 0)
    check('审核预览应用群组与日期条件', preview(dict(scope, group_id=99999999))['total'] == 0 and preview(dict(scope, dates=['2000-01-01']))['total'] == 0 and preview(dict(scope, start_date='2000-01-01', end_date='2000-01-01'))['total'] == 0)
    check('审核预览拒绝倒序日期', admin.request('/reviews/batch/preview', 'POST', dict(scope, start_date='2026-11-05', end_date='2026-11-04'))[0] == 422)
    code, late = admin.upload('SUPPLIER', org['id'], book([header, ['', '预览后新增', 'ui-scope-late', 'https://www.douyin.com/user/ui-scope-late', 100000, 80]]))
    assert code == 202, late
    admin.wait(late['id'])
    late_id = admin.request('/accounts?' + urlencode(dict(scope, q='ui-scope-late')))[1]['items'][0]['id']
    payload = dict(scope, decision='APPROVED', account_ids=initial['account_ids'], expected_count=initial['count'])
    first = initial['account_ids'][0]
    check('批量审核拒绝重复账号的伪造计数', admin.request('/reviews/batch', 'POST', dict(payload, account_ids=[first, first], expected_count=2))[0] == 422)
    check('其他审核先处理预览中的一条账号', admin.request(f'/accounts/{first}/review', 'POST', {'decision': 'REJECTED', 'note': '并发变更测试'})[0] == 200)
    code, result = admin.request('/reviews/batch', 'POST', payload)
    check('预览集合发生变化时整批停止且不处理其他账号', code == 422 and preview()['total'] == 2001)
    fresh = preview()
    check('新账号不会被悄悄加入原确认集合', late_id not in initial['account_ids'] and late_id not in fresh['account_ids'])
    code, result = admin.request('/reviews/batch', 'POST', dict(payload, account_ids=fresh['account_ids'], expected_count=fresh['count']))
    check('重新预览后处理精确数量并保留范围外账号', code == 200 and result['count'] == 2000 and preview()['account_ids'] == [late_id])
    code, result = admin.request('/reviews/batch', 'POST', dict(scope, decision='REJECTED', note='预览驳回测试', account_ids=[late_id], expected_count=1))
    check('批量驳回同样遵守预览集合并保存原因', code == 200 and result['count'] == 1 and preview()['total'] == 0 and admin.request('/review-logs?' + urlencode(dict(scope, decision='REJECTED')))[1][0]['note'] == '预览驳回测试')
