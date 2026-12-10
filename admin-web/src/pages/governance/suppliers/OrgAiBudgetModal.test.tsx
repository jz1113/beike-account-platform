import React from 'react';
import { renderToStaticMarkup } from 'react-dom/server';
import { afterEach, describe, expect, it, vi } from 'vitest';

vi.mock('@ant-design/pro-components', async () => {
  const actual = await vi.importActual<
    typeof import('@ant-design/pro-components')
  >('@ant-design/pro-components');
  const ProFormComp = actual.ProForm;
  return {
    ...actual,
    ModalForm: ({
      open,
      title,
      children,
      initialValues,
      onFinish,
    }: {
      open?: boolean;
      title?: React.ReactNode;
      children?: React.ReactNode;
      initialValues?: Record<string, unknown>;
      onFinish?: (
        values: Record<string, unknown>,
      ) => Promise<boolean | undefined>;
    }) =>
      open ? (
        <div data-testid="mock-modal-form">
          <div data-testid="modal-title">{title}</div>
          <ProFormComp
            initialValues={initialValues}
            onFinish={onFinish}
            submitter={false}
          >
            {children}
          </ProFormComp>
        </div>
      ) : null,
  };
});

import { App } from 'antd';
import { OrgAiBudgetModal } from './OrgAiBudgetModal';

describe('OrgAiBudgetModal', () => {
  afterEach(() => {
    vi.restoreAllMocks();
  });

  it('渲染预算池数字输入时绑定初始值、展示积分后缀且无 Antd v6 InputNumber 废弃警告', () => {
    const errorSpy = vi.spyOn(console, 'error').mockImplementation(() => {});
    const warnSpy = vi.spyOn(console, 'warn').mockImplementation(() => {});

    const html = renderToStaticMarkup(
      <App>
        <OrgAiBudgetModal
          org={{
            id: 42,
            name: '测试供应商机构',
            bizLine: 'jd_graphic',
            allowedProjects: ['jd_graphic'],
            projectScopes: 'jd_graphic',
            active: true,
            groupCount: 1,
            userCount: 5,
            totalSubmitted: 10,
            totalApproved: 8,
            totalOnline: 8,
            pendingReview: 2,
            passRate: 80,
            createdAt: 1700000000000,
            kind: 'SUPPLIER',
            aiBudgetPoints: 1234.5,
            aiAllocatedPoints: 300,
          }}
          onClose={vi.fn()}
          onSaved={vi.fn()}
        />
      </App>,
    );

    const diagnostics = [
      ...errorSpy.mock.calls.flat().map(String),
      ...warnSpy.mock.calls.flat().map(String),
    ];
    expect(
      diagnostics.filter(
        (msg) =>
          msg.includes('addonAfter') || msg.includes('antd: InputNumber'),
      ),
    ).toEqual([]);
    expect(html).toContain('value="1234.50"');
    expect(html).toContain('积分');
    expect(html).toContain('ant-input-number-suffix');
  });
});
