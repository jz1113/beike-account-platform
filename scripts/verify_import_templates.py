"""Template publication and all six importing routes against the isolated HTTP test database."""

import concurrent.futures
import io
import json
import uuid

import openpyxl
from openpyxl.styles import PatternFill


def multipart(client, route, method, workbook, mapping=None):
    boundary = uuid.uuid4().hex
    parts = []
    if mapping is not None:
        parts.append(
            f'--{boundary}\r\nContent-Disposition: form-data; name="mapping"\r\n\r\n'
            f'{json.dumps(mapping)}\r\n'.encode()
        )
    parts.extend([
        f'--{boundary}\r\nContent-Disposition: form-data; name="file"; filename="template.xlsx"\r\n\r\n'.encode(),
        workbook,
        f'\r\n--{boundary}--\r\n'.encode(),
    ])
    return client.request(route, method, b''.join(parts), {'Content-Type': 'multipart/form-data; boundary=' + boundary})


def verify(admin, supplier, org, check, book, psql, new_client):
    beike = admin.request('/me')[1]['org_id']

    def create_user(name, org_id, role):
        code, result = admin.request('/users', 'POST', {
            'org_id': org_id, 'group_id': None, 'username': name, 'nickname': name,
            'role': role, 'can_import': False, 'active': True, 'password': '',
        })
        assert code == 200, result
        client = new_client()
        assert not client.login(name, result['activation_password'])['can_import']
        return client

    operator = create_user('template-operator', org, 'OPERATOR')
    manager = create_user('template-manager', beike, 'SUPER_ADMIN')
    route = '/import-templates'
    code, listed = admin.request(route)
    paths = {
        'SUPPLIER': '/supplier-template.xlsx',
        'HISTORY': '/history-template.xlsx',
        'DISTRIBUTION': '/distribution-template.xlsx',
        'QUARK_SUPPLIER': '/quark/template.xlsx',
        'QUARK_CUSTOMER': '/quark/customer-template.xlsx',
        'HIGH_VALUE': '/high-value/template.xlsx',
    }
    templates = {item['kind']: item for item in listed}
    check('贝壳管理员可管理六类导入模板', code == 200 and set(templates) == set(paths))
    high = route + '/HIGH_VALUE'
    check('未开启账号导入的贝壳管理员仍能管理模板',
          manager.request(route)[0] == 200 and manager.request(high + '/download', raw=True)[0] == 200)
    check('机构管理员和普通用户无权读取、下载、预检或修改模板设置', all(
        client.request(path, method, body)[0] == 403
        for client in (supplier, operator)
        for method, path, body in (
            ('GET', route, None), ('GET', high + '/download', None),
            ('POST', high + '/inspect', None), ('PUT', high, {'restore': True}),
        )
    ))
    check('供货机构保留下载本业务模板的权限', all(
        supplier.request(paths[kind], raw=True)[0] == 200 for kind in ('SUPPLIER', 'QUARK_SUPPLIER')
    ))
    layouts = {}
    for kind, template in templates.items():
        path = route + '/' + kind
        columns = [{'field': field, 'header': '新版' + field} for field in reversed(template['fields'])]
        layout = {'expected_version': template['version'], 'columns': columns}
        layouts[kind] = layout
        if kind == 'HIGH_VALUE':
            workbook = openpyxl.Workbook()
            sheet = workbook.active
            sheet.append([c['header'] for c in columns])
            sheet['A1'].fill = PatternFill('solid', fgColor='7EC1F4')
            sheet.column_dimensions['A'].width = 48
            data = io.BytesIO()
            workbook.save(data)
            original = data.getvalue()
            code, inspected = multipart(admin, path + '/inspect', 'POST', original)
            check('替换 Excel 可预检表头并确认字段对应', code == 200 and inspected == [c['header'] for c in columns])
            bad = book([inspected, ['真实数据', '不可分发']])
            check('替换模板拒绝包含数据行的工作簿',
                  multipart(admin, path, 'PUT', bad, layout)[0] == 422)
            formula = book([inspected, ['=SUM(1,2)', '']])
            check('替换模板拒绝公式单元格',
                  multipart(admin, path + '/inspect', 'POST', formula)[0] == 422)
            code, saved = multipart(admin, path, 'PUT', original, layout)
            check('上传替换 Excel 后业务入口原样提供格式',
                  code == 200 and saved['uploaded'] and admin.request(paths[kind], raw=True) == (200, original))
        else:
            code, saved = manager.request(path, 'PUT', layout)
            assert code == 200 and saved['version'] == template['version'] + 1, saved
        status, data = admin.request(paths[kind], raw=True)
        sheet = openpyxl.load_workbook(io.BytesIO(data)).active
        check(f'{template["title"]}业务下载可获得新版空白模板', status == 200 and
              list(next(sheet.values)) == [c['header'] for c in columns] and sheet.max_row == 1)

    check('旧页面不能覆盖其他管理员已发布的模板',
          admin.request(high, 'PUT', layouts['HIGH_VALUE'])[0] == 422)
    invalid = {'expected_version': 1, 'columns': [{'header': '链接', 'field': '昵称'}, {'header': '昵称', 'field': '链接'}]}
    check('发布拒绝与原有系统字段语义冲突的列名', admin.request(high, 'PUT', invalid)[0] == 422)
    old_layout = layouts['HIGH_VALUE']['columns']
    ambiguous = {'expected_version': 1, 'columns': [dict(c, field=other['field']) for c, other in zip(old_layout, reversed(old_layout))]}
    check('已发布的表头顺序不能重绑到其他字段', admin.request(high, 'PUT', ambiguous)[0] == 422)

    def edited(kind, row):
        return book([[c['header'] for c in layouts[kind]['columns']], list(reversed(row))])

    def douyin(key):
        return 'https://www.douyin.com/user/' + key

    code, job = supplier.upload('SUPPLIER', org, edited('SUPPLIER', [
        '2026-11-01', '模板提报作者', 'template-supplier', douyin('template-supplier'), 500000, 201, '影视', '模板提报人',
    ]))
    assert code == 202, job
    assert supplier.wait(job['id'])['accepted'] == 1
    account = supplier.request('/accounts?q=template-supplier')[1]['items'][0]
    check('供应商换列后账号 ID、作品数和提报人准确入库',
          account['account_id'] == 'template-supplier' and str(account['works']) == '201' and account['reporter'] == '模板提报人')
    code, job = supplier.upload('SUPPLIER', org, edited('SUPPLIER', [
        '2026-11-01', '数字账号精度', 1234567890123456, douyin('template-supplier-numeric'), 500000, 201, '影视', '模板提报人',
    ]))
    assert code == 202, job
    check('账号 ID 换列后仍拦截数值精度风险', supplier.wait(job['id'])['rejected'] == 1)

    code, job = admin.upload('HISTORY', beike, edited('HISTORY', [
        '抖音', '模板历史作者', douyin('template-history'), '000000000000002025',
    ]))
    assert code == 202, job
    assert admin.wait(job['id'])['accepted'] == 1
    rows = admin.request('/history-accounts?q=template-history')[1]['items']
    check('历史换列后账号文本 ID 保留前导零', len(rows) == 1 and rows[0]['account_id'] == '000000000000002025')

    code, receipt = admin.upload_distribution(edited('DISTRIBUTION', [
        1, '抖音', '正常', '模板评级作者', douyin('template-supplier'), '正常', 'template-supplier',
        'A', '500000', '201', '审核通过', '正常', '2026-11-01', '未上传', '-', '模板评级备注',
    ]))
    check('客户评级换列后准确解析通过状态、评级和备注', code == 200 and
          receipt['summary']['approved_rows'] == 1 and receipt['summary']['level_stats']['A'] == 1 and
          receipt['rows'][0]['note'] == '模板评级备注')

    code, receipt = multipart(supplier, '/quark/supplier', 'POST', edited('QUARK_SUPPLIER', [
        '模板建联人', '2026-11-02', '夸克模板作者', 'template-quark', '影音', '抖音', '外站模板作者',
        'template-quark-supplier', douyin('template-quark-supplier'), '', 'https://example.com/screenshot.png',
    ]))
    assert code == 200 and receipt['created'] == 1, receipt
    rows = supplier.request('/quark/authorizations?q=template-quark-supplier')[1]['items']
    check('夸克供应商授权换列后账号和截图字段准确入库',
          len(rows) == 1 and rows[0]['quark_id'] == 'template-quark' and rows[0]['reporter'] == '模板建联人')

    code, receipt = multipart(admin, '/quark/customer', 'POST', edited('QUARK_CUSTOMER', [
        '抖音', '客户模板作者', '客户模板作者', '影音', douyin('template-quark-customer'),
        '2026-11-03', '', '2', '授权成功', '', '', '',
    ]))
    assert code == 200 and receipt['created'] == 1, receipt
    rows = admin.request('/quark/authorizations?q=template-quark-customer')[1]['items']
    check('夸克客户换列后后台任务保存正确授权状态', len(rows) == 1 and rows[0]['auth_douyin'] == '授权成功')
    code, receipt = multipart(admin, '/high-value/import', 'POST', edited('HIGH_VALUE', [
        '模板高价值作者', douyin('template-high-value'),
    ]))
    assert code == 200 and receipt['created'] == 1, receipt
    rows = admin.request('/high-value/accounts?q=template-high-value')[1]['items']
    check('高价值账号按上传版列序正确入库', len(rows) == 1 and rows[0]['nickname'] == '模板高价值作者')

    def reset():
        return admin.request(high, 'PUT', {'expected_version': 1, 'restore': True})[0]
    with concurrent.futures.ThreadPoolExecutor(2) as executor:
        check('两个请求同时发布时只有一个版本生效', sorted(executor.map(lambda _: reset(), range(2))) == [200, 422])
    old = templates['HIGH_VALUE']['fields']
    code, receipt = multipart(admin, '/high-value/import', 'POST', book([old, ['旧模板作者', douyin('template-legacy')]]))
    code2, receipt2 = multipart(admin, '/high-value/import', 'POST', edited('HIGH_VALUE', [
        '已下架模板作者', douyin('template-retired'),
    ]))
    check('恢复默认后系统默认版和已发布过的新版都可导入',
          code == code2 == 200 and receipt['created'] == receipt2['created'] == 1)
    check('模板发布和恢复均记入审计日志', int(psql(
        "SELECT count(*) FROM audit_logs WHERE action='PUBLISH_IMPORT_TEMPLATE'"
    )) == len(paths) + 1)

    # 1. 带未使用共享字符串（Excel 清空数据行后残留）+ 新增自定义列（13 列夸克客户授权表）上传并发布
    import zipfile
    qc_path = route + '/QUARK_CUSTOMER'
    qc_headers = [
        '平台', '账号名称', '作者名称', '领域', '主页链接', '操作时间', '关联时间', '作者等级',
        '哔哩哔哩授权状态', '抖音授权状态', '小红书授权状态', '大众点评授权状态', '携程授权状态',
    ]
    qc_wb = openpyxl.Workbook()
    qc_wb.active.append(qc_headers)
    qc_buf = io.BytesIO()
    qc_wb.save(qc_buf)
    # 注入一个未被引用的 sharedString 模拟 Excel 清除数据行后残留文字记录
    qc_dirty = io.BytesIO()
    with zipfile.ZipFile(io.BytesIO(qc_buf.getvalue())) as zin, zipfile.ZipFile(qc_dirty, 'w') as zout:
        for entry in zin.infolist():
            raw = zin.read(entry.filename)
            if entry.filename == 'xl/sharedStrings.xml':
                raw = raw.replace(b'</sst>', '<si><t>残留的旧数据文本</t></si></sst>'.encode('utf-8'))
            zout.writestr(entry, raw)

    code, inspected_13 = multipart(admin, qc_path + '/inspect', 'POST', qc_dirty.getvalue())
    check('含未使用文字记录和新增列的 Excel 模板预检成功', code == 200 and inspected_13 == qc_headers)
    qc_version = next(t for t in admin.request(route)[1] if t['kind'] == 'QUARK_CUSTOMER')['version']
    qc_cols_13 = [
        {'field': '' if h == '哔哩哔哩授权状态' else h, 'header': h}
        for h in qc_headers
    ]
    code, saved_13 = multipart(admin, qc_path, 'PUT', qc_dirty.getvalue(), {'expected_version': qc_version, 'columns': qc_cols_13})
    assert code == 200 and saved_13['uploaded'], saved_13
    dl_code, dl_13 = admin.request(paths['QUARK_CUSTOMER'], raw=True)
    check('发布后的 13 列模板自动剥离残留文字记录并完整提供下载',
          dl_code == 200 and '残留的旧数据文本'.encode('utf-8') not in dl_13)

    code, receipt_13 = multipart(admin, '/quark/customer', 'POST', book([
        qc_headers,
        ['抖音', '十三列作者', '十三列作者', '影视', douyin('template-quark-13col'),
         '2026-11-26 10:00:00', '', '2', 'B站授权成功', '授权成功', '', '', ''],
    ]))
    assert code == 200 and receipt_13['created'] == 1, receipt_13
    rows_13 = admin.request('/quark/authorizations?q=template-quark-13col')[1]['items']
    check('含新增自定义忽略列的 13 列客户表准确导入并忽略自定义列',
          len(rows_13) == 1 and rows_13[0]['auth_douyin'] == '授权成功')

    # 2. 在线编辑增删列、调序与必填字段校验
    missing_req = {'expected_version': saved_13['version'], 'columns': [{'field': '操作时间', 'header': '操作时间'}, {'field': '', 'header': '备注'}]}
    check('在线编辑删除必填字段时被拒绝', admin.request(qc_path, 'PUT', missing_req)[0] == 422)
    trimmed_cols = [
        {'field': '操作时间', 'header': '提交操作时间'},
        {'field': '主页链接', 'header': '达人主页'},
        {'field': '', 'header': '哔哩哔哩授权状态'},
        {'field': '抖音授权状态', 'header': '抖音结果'},
    ]
    code, saved_trim = admin.request(qc_path, 'PUT', {'expected_version': saved_13['version'], 'columns': trimmed_cols})
    assert code == 200 and len(saved_trim['columns']) == 4, saved_trim
    code, receipt_trim = multipart(admin, '/quark/customer', 'POST', book([
        ['提交操作时间', '达人主页', '哔哩哔哩授权状态', '抖音结果'],
        ['2026-11-26 11:00:00', douyin('template-quark-trimmed'), '忽略', '授权失败'],
    ]))
    rows_trim = admin.request('/quark/authorizations?q=template-quark-trimmed')[1]['items']
    check('在线删减可选列并添加自定义列后可正常发布并导入',
          code == 200 and receipt_trim['created'] == 1 and len(rows_trim) == 1 and rows_trim[0]['auth_douyin'] == '授权失败')
