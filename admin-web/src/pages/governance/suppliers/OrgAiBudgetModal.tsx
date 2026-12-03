import {
  ModalForm,
  ProFormDigit,
  ProFormText,
} from '@ant-design/pro-components';
import { Alert, App } from 'antd';
import React from 'react';
import { setOrgAiBudget } from './aiBudgetApi';
import type { UnifiedSupplierOrgRow } from './supplierGovernanceApi';

interface Props {
  org: UnifiedSupplierOrgRow | null;
  onClose: () => void;
  onSaved: () => Promise<void>;
}

/** 超管设置供应商机构「算力预算池」弹窗（成员划拨总和不得超过预算池）。 */
export const OrgAiBudgetModal: React.FC<Props> = ({
  org,
  onClose,
  onSaved,
}) => {
  const { message } = App.useApp();
  return (
    <ModalForm<{ aiBudgetPoints: number; note?: string }>
      key={org ? `budget-${org.id}` : 'budget-closed'}
      title={`设置算力预算池：${org?.name || ''}`}
      open={Boolean(org)}
      onOpenChange={(open) => !open && onClose()}
      width={460}
      modalProps={{ centered: true, destroyOnHidden: true }}
      initialValues={{ aiBudgetPoints: Number(org?.aiBudgetPoints ?? 0) }}
      onFinish={async (vals) => {
        if (!org) return false;
        try {
          await setOrgAiBudget(org.id, {
            aiBudgetPoints: Number(vals.aiBudgetPoints ?? 0),
            note: vals.note?.trim() || '',
          });
          message.success('机构算力预算池已更新');
          onClose();
          await onSaved();
          return true;
        } catch (err) {
          message.error(err instanceof Error ? err.message : '设置预算池失败');
          return false;
        }
      }}
    >
      <Alert
        type="info"
        showIcon
        style={{ marginBottom: 16 }}
        title={`当前已划拨 ${Number(org?.aiAllocatedPoints ?? 0).toFixed(2)} 积分，预算池不得低于已划拨总额。`}
      />
      <ProFormDigit
        name="aiBudgetPoints"
        label="机构算力预算池总额（积分）"
        min={0}
        max={1000000000}
        fieldProps={{ precision: 2, addonAfter: '积分' }}
        rules={[{ required: true, message: '请输入预算池总额' }]}
      />
      <ProFormText
        name="note"
        label="变更说明（选填）"
        fieldProps={{ maxLength: 200 }}
        placeholder="例如：2025Q4 合作框架追加预算"
      />
    </ModalForm>
  );
};
