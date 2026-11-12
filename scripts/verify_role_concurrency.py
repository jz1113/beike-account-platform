"""Real HTTP races using independent authenticated sessions, isolated-suite only."""
from concurrent.futures import ThreadPoolExecutor
from threading import Barrier


def verify(admin, supplier, other_supplier, check, book, header, Client):
    me = admin.request('/me')[1]
    code, reviewer = admin.request('/users', 'POST', {
        'org_id': me['org_id'], 'group_id': None, 'username': 'parallel-reviewer',
        'nickname': '并发审核测试员', 'role': 'SUPER_ADMIN', 'can_import': True, 'active': True,
    })
    assert code == 200, reviewer
    peer = Client()
    peer.login('parallel-reviewer', reviewer['activation_password'])
    supplier_peer = Client()
    supplier_peer.login('supplier1', 'unused-rotated-password')
    org = supplier.request('/me')[1]['org_id']

    def race(*actions):
        gate = Barrier(len(actions))
        def invoke(action):
            gate.wait(timeout=10)
            return action()
        with ThreadPoolExecutor(len(actions)) as pool:
            return list(pool.map(invoke, actions))

    content = book([header, ['', '同文件并发', 'parallel-same-file',
        'https://www.douyin.com/user/parallel-same-file', 100000, 80]])
    results = race(lambda: supplier.upload('SUPPLIER', org, content),
                   lambda: supplier_peer.upload('SUPPLIER', org, content))
    assert all(code == 202 for code, _ in results), results
    ids = [result['id'] for _, result in results]
    receipt = admin.wait(ids[0])
    check('独立供应商会话同时上传同一文件只创建一个批次和账号',
          ids[0] == ids[1] and receipt['accepted'] == 1 and
          admin.request('/accounts?q=parallel-same-file')[1]['total'] == 1)
    replay = supplier.upload('SUPPLIER', org, content)
    check('并发完成后再次上传仍返回原批次', replay[0] == 202 and replay[1]['id'] == ids[0])
    aid = admin.request('/accounts?q=parallel-same-file')[1]['items'][0]['id']
    check('另一供应商不能伪造机构读取该批次',
          other_supplier.request(f'/imports/{ids[0]}')[0] == 404 and
          other_supplier.request(f'/accounts?org_id={org}&q=parallel-same-file')[1]['total'] == 0)
    check('供应商不能审核他人或本机构账号',
          supplier.request(f'/accounts/{aid}/review', 'POST', {'decision': 'APPROVED'})[0] == 403 and
          other_supplier.request(f'/accounts/{aid}/review', 'POST', {'decision': 'REJECTED', 'note': '越权'})[0] == 403)
    outcomes = race(
        lambda: admin.request(f'/accounts/{aid}/review', 'POST', {'decision': 'APPROVED', 'note': '并发通过'}),
        lambda: peer.request(f'/accounts/{aid}/review', 'POST', {'decision': 'REJECTED', 'note': '并发驳回'}))
    check('两名管理员同时作相反单条审核仅一个成功', sorted(code for code, _ in outcomes) == [200, 422])
    row = admin.request('/accounts?q=parallel-same-file')[1]['items'][0]
    expected = 'APPROVED' if outcomes[0][0] == 200 else 'REJECTED'
    check('并发单条审核最终状态与获胜请求一致', row['review_state'] == expected)
    logs = admin.request(f'/review-logs?org_id={org}')[1]
    check('并发审核只记录一次有效审核日志', len([r for r in logs if r['account_id'] == 'parallel-same-file']) == 1)

    code, test_org = admin.request('/organizations', 'POST', {'name': '真实并发审核隔离机构', 'active': True})
    assert code == 200, test_org
    scope = {'org_id': test_org['id']}
    code, job = admin.upload('SUPPLIER', test_org['id'], book([header, *[
        ['', f'并发批量{i}', f'parallel-batch-{i}', f'https://www.douyin.com/user/parallel-batch-{i}', 100000, 80]
        for i in range(3)]]))
    assert code == 202, job
    assert admin.wait(job['id'])['accepted'] == 3
    code, preview = admin.request('/reviews/batch/preview', 'POST', scope)
    assert code == 200 and preview['count'] == 3, preview
    frozen = dict(scope, account_ids=preview['account_ids'], expected_count=3)
    outcomes = race(
        lambda: admin.request('/reviews/batch', 'POST', dict(frozen, decision='APPROVED')),
        lambda: peer.request('/reviews/batch', 'POST', dict(frozen, decision='REJECTED', note='并发整批驳回')))
    check('两名管理员同时审核同一批次仅整批一方成功', sorted(code for code, _ in outcomes) == [200, 422])
    states = {r['review_state'] for r in admin.request(f"/accounts?org_id={test_org['id']}")[1]['items']}
    check('并发批量审核没有部分成功或混合结论', states == ({'APPROVED'} if outcomes[0][0] == 200 else {'REJECTED'}))

    code, job = admin.upload('SUPPLIER', test_org['id'], book([header, *[
        ['', f'单批竞争{i}', f'parallel-mixed-{i}', f'https://www.douyin.com/user/parallel-mixed-{i}', 100000, 80]
        for i in range(3)]]))
    assert code == 202, job
    admin.wait(job['id'])
    code, preview = admin.request('/reviews/batch/preview', 'POST', scope)
    assert code == 200 and preview['count'] == 3, preview
    target = preview['account_ids'][0]
    outcomes = race(
        lambda: admin.request('/reviews/batch', 'POST', dict(scope, account_ids=preview['account_ids'], expected_count=3, decision='APPROVED')),
        lambda: peer.request(f'/accounts/{target}/review', 'POST', {'decision': 'REJECTED', 'note': '单批竞争'}))
    check('单条与批量同时审核重叠账号时冲突请求被拒绝', sorted(code for code, _ in outcomes) == [200, 422])
    pending = admin.request('/reviews/batch/preview', 'POST', scope)[1]['total']
    check('单批竞争保持批量原子性且不误处理其他账号', pending == (0 if outcomes[0][0] == 200 else 2))
