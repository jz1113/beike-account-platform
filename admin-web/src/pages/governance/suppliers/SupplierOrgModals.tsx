import { ShopOutlined, TeamOutlined } from '@ant-design/icons';
import {
  ModalForm,
  ProForm,
  ProFormDependency,
  ProFormSelect,
  ProFormText,
} from '@ant-design/pro-components';
import { App, Flex, Switch, Tag, Typography } from 'antd';
import React from 'react';
import type { QuarkGroup } from '@/services/manage/types';
import {
  BIZ_SCOPE_META,
  type ConcreteGovernanceBiz,
} from '../components/GovernanceScopeBar';
import { BizProjectTreeSelect } from './BizProjectTreeSelect';
import {
  saveGovernanceOrgUnified,
  saveGroupByBiz,
  type UnifiedSupplierOrgRow,
} from './supplierGovernanceApi';

const { Text } = Typography;

interface SupplierOrgModalsProps {
  allowedProjects: ConcreteGovernanceBiz[];
  defaultNewProjects: ConcreteGovernanceBiz[];
  isSupplier: boolean;
  supplierOrgId?: number;
  orgs: UnifiedSupplierOrgRow[];
  orgModalOpen: boolean;
  editingOrg: UnifiedSupplierOrgRow | null;
  onOrgModalOpenChange: (open: boolean) => void;
  groupModalOpen: boolean;
  editingGroup: QuarkGroup | null;
  presetOrgId?: number;
  onGroupModalOpenChange: (open: boolean) => void;
  onSaved: () => Promise<void>;
}

export const SupplierOrgModals: React.FC<SupplierOrgModalsProps> = ({
  allowedProjects,
  defaultNewProjects,
  isSupplier,
  supplierOrgId,
  orgs,
  orgModalOpen,
  editingOrg,
  onOrgModalOpenChange,
  groupModalOpen,
  editingGroup,
  presetOrgId,
  onGroupModalOpenChange,
  onSaved,
}) => {
  const { message } = App.useApp();

  const supplierOrgs = orgs.filter((o) => o.kind === 'SUPPLIER');
  const allowedSet = new Set(allowedProjects);

  const editingInitialProjects = editingOrg
    ? editingOrg.allowedProjects.filter((p) => allowedSet.has(p))
    : defaultNewProjects.filter((p) => allowedSet.has(p));

  const initProjects =
    editingInitialProjects.length > 0
      ? editingInitialProjects
      : allowedProjects.length === 1
        ? allowedProjects
        : [];

  const extraLockedProjects = editingOrg
    ? editingOrg.allowedProjects.filter((p) => !allowedSet.has(p))
    : [];

  return (
    <>
      <ModalForm<{
        name: string;
        allowedProjects: ConcreteGovernanceBiz[];
        active: boolean;
      }>
        key={editingOrg ? `org-${editingOrg.id}` : `new-org-${orgModalOpen}`}
        title={
          <Flex align="center" gap={12}>
            <Flex
              align="center"
              justify="center"
              style={{
                width: 38,
                height: 38,
                borderRadius: 10,
                background: 'var(--ant-color-primary-bg)',
                color: 'var(--ant-blue-7)',
                fontSize: 18,
                flexShrink: 0,
              }}
            >
              <ShopOutlined />
            </Flex>
            <div>
              <div
                style={{
                  fontSize: 16.5,
                  fontWeight: 600,
                  lineHeight: 1.35,
                  color: 'var(--ant-color-text-heading)',
                }}
              >
                {editingOrg
                  ? `编辑合作机构：${editingOrg.name}`
                  : '新增合作供应商机构'}
              </div>
              <div
                style={{
                  fontSize: 12.5,
                  fontWeight: 400,
                  color: 'var(--ant-color-text-secondary)',
                  marginTop: 2,
                }}
              >
                同一家合作公司只需创建一个机构档案，可跨业务线多选签约子项目
              </div>
            </div>
          </Flex>
        }
        open={orgModalOpen}
        onOpenChange={onOrgModalOpenChange}
        width={640}
        modalProps={{
          centered: true,
          destroyOnHidden: true,
          styles: {
            container: { padding: '24px 28px', borderRadius: 14 },
            header: {
              paddingBottom: 14,
              marginBottom: 18,
              borderBottom: '1px solid var(--ant-color-border-secondary)',
            },
            body: { paddingBlock: 2 },
            footer: {
              marginTop: 22,
              paddingTop: 14,
              borderTop: '1px solid var(--ant-color-border-secondary)',
            },
          },
        }}
        submitter={{
          searchConfig: {
            submitText: editingOrg ? '保存修改' : '确认创建',
            resetText: '取消',
          },
          submitButtonProps: {
            size: 'large',
            style: { minWidth: 104, borderRadius: 8 },
          },
          resetButtonProps: {
            size: 'large',
            style: { minWidth: 84, borderRadius: 8 },
          },
        }}
        initialValues={{
          name: editingOrg?.name || '',
          allowedProjects: initProjects,
          active: editingOrg ? editingOrg.active : true,
        }}
        onFinish={async (vals) => {
          const picked = Array.isArray(vals.allowedProjects)
            ? vals.allowedProjects
            : [];
          if (picked.length === 0) {
            message.error('请至少勾选一个签约业务子项目');
            return false;
          }
          const finalProjects = Array.from(
            new Set([...picked, ...extraLockedProjects]),
          );
          await saveGovernanceOrgUnified({
            id: editingOrg?.id,
            name: vals.name,
            kind: editingOrg?.kind || 'SUPPLIER',
            bizLine: finalProjects[0],
            projectScopes: finalProjects.join(','),
            allowedProjects: finalProjects,
            active: vals.active,
          });
          message.success(
            editingOrg ? '合作机构信息已更新' : '合作供应商机构已创建',
          );
          await onSaved();
          return true;
        }}
      >
        <ProFormText
          name="name"
          label="供应商机构名称"
          placeholder="请输入合作供应商企业或机构名称（如：予安、惠塔尔）"
          formItemProps={{ style: { marginBottom: 22 } }}
          fieldProps={{
            size: 'large',
            maxLength: 50,
            showCount: true,
          }}
          rules={[{ required: true, message: '请输入供应商机构名称' }]}
        />

        <ProForm.Item
          name="allowedProjects"
          label="签约业务与子项目"
          extra="默认按业务部收缩展示，点击业务线可展开子项目，支持跨业务部多选"
          style={{ marginBottom: 22 }}
          rules={[
            {
              required: true,
              type: 'array',
              min: 1,
              message: '请至少选择一个签约业务子项目',
            },
          ]}
        >
          <BizProjectTreeSelect
            size="large"
            availableProjects={allowedProjects}
            placeholder="请选择签约业务与子项目（支持跨业务多选）"
          />
        </ProForm.Item>

        {extraLockedProjects.length > 0 && (
          <Flex
            align="center"
            wrap
            gap={6}
            style={{
              marginBottom: 18,
              padding: '10px 14px',
              borderRadius: 10,
              background: 'var(--ant-color-fill-tertiary)',
              border: '1px solid var(--ant-color-border-secondary)',
            }}
          >
            <Text type="secondary" style={{ fontSize: 12 }}>
              该机构还签约了其他业务部项目（将自动保留）：
            </Text>
            {extraLockedProjects.map((pk) => (
              <Tag key={pk} style={{ margin: 0 }}>
                {BIZ_SCOPE_META[pk].label}
              </Tag>
            ))}
          </Flex>
        )}

        <ProFormDependency name={['active']}>
          {({ active }) => {
            const isActive = active !== false;
            return (
              <Flex
                align="center"
                justify="space-between"
                gap={16}
                style={{
                  padding: '14px 18px',
                  borderRadius: 10,
                  background: isActive
                    ? 'var(--ant-color-fill-tertiary)'
                    : 'var(--ant-color-fill-quaternary)',
                  border: `1px solid ${isActive ? 'var(--ant-color-border-secondary)' : 'var(--ant-color-border-secondary)'}`,
                }}
              >
                <div style={{ minWidth: 0 }}>
                  <Flex align="center" gap={8}>
                    <Text strong style={{ fontSize: 14 }}>
                      机构合作启用状态
                    </Text>
                    <Tag
                      color={isActive ? 'success' : 'default'}
                      style={{ margin: 0, fontSize: 12, lineHeight: '18px' }}
                    >
                      {isActive ? '合作启用中' : '已停用'}
                    </Tag>
                  </Flex>
                  <div
                    style={{
                      fontSize: 12.5,
                      color: 'var(--ant-color-text-secondary)',
                      marginTop: 4,
                    }}
                  >
                    {isActive
                      ? '启用后，该机构下辖小组及成员账号可正常登录并参与签约项目提报'
                      : '停用后将暂停该机构下辖成员的作业提报权限，历史业务数据仍完整保留'}
                  </div>
                </div>
                <ProForm.Item name="active" valuePropName="checked" noStyle>
                  <Switch />
                </ProForm.Item>
              </Flex>
            );
          }}
        </ProFormDependency>
      </ModalForm>

      <ModalForm<{
        orgId: number;
        name: string;
      }>
        key={
          editingGroup ? `grp-${editingGroup.id}` : `new-grp-${groupModalOpen}`
        }
        title={
          <Flex align="center" gap={12}>
            <Flex
              align="center"
              justify="center"
              style={{
                width: 36,
                height: 36,
                borderRadius: 10,
                background: 'var(--ant-color-primary-bg)',
                color: 'var(--ant-blue-7)',
                fontSize: 17,
                flexShrink: 0,
              }}
            >
              <TeamOutlined />
            </Flex>
            <div>
              <div
                style={{
                  fontSize: 16,
                  fontWeight: 600,
                  lineHeight: 1.35,
                  color: 'var(--ant-color-text-heading)',
                }}
              >
                {editingGroup ? '编辑二级作业小组' : '新增二级作业小组'}
              </div>
              <div
                style={{
                  fontSize: 12.5,
                  fontWeight: 400,
                  color: 'var(--ant-color-text-secondary)',
                  marginTop: 2,
                }}
              >
                用于按团队或作业批次对合作机构成员进行分组管理
              </div>
            </div>
          </Flex>
        }
        open={groupModalOpen}
        onOpenChange={onGroupModalOpenChange}
        width={520}
        modalProps={{
          centered: true,
          destroyOnHidden: true,
          styles: {
            container: { padding: '24px 28px', borderRadius: 14 },
            header: {
              paddingBottom: 14,
              marginBottom: 18,
              borderBottom: '1px solid var(--ant-color-border-secondary)',
            },
            body: { paddingBlock: 2 },
            footer: {
              marginTop: 20,
              paddingTop: 14,
              borderTop: '1px solid var(--ant-color-border-secondary)',
            },
          },
        }}
        submitter={{
          searchConfig: {
            submitText: editingGroup ? '保存修改' : '确认创建',
            resetText: '取消',
          },
          submitButtonProps: {
            size: 'large',
            style: { minWidth: 100, borderRadius: 8 },
          },
          resetButtonProps: {
            size: 'large',
            style: { minWidth: 84, borderRadius: 8 },
          },
        }}
        initialValues={{
          orgId: editingGroup?.orgId || presetOrgId || supplierOrgs[0]?.id,
          name: editingGroup?.name || '',
        }}
        onFinish={async (vals) => {
          const finalOrgId = isSupplier
            ? Number(supplierOrgId || 0)
            : Number(vals.orgId || 0);
          const matchedOrg = orgs.find((o) => o.id === finalOrgId);
          const targetBiz =
            matchedOrg?.allowedProjects.find((p) => allowedSet.has(p)) ||
            matchedOrg?.allowedProjects[0] ||
            'quark_account';
          await saveGroupByBiz(targetBiz, {
            id: editingGroup?.id,
            orgId: finalOrgId,
            name: vals.name,
          });
          message.success('二级作业小组已保存');
          await onSaved();
          return true;
        }}
      >
        {!isSupplier && (
          <ProFormSelect
            name="orgId"
            label="所属合作供应商机构"
            formItemProps={{ style: { marginBottom: 20 } }}
            rules={[{ required: true, message: '请选择合作供应商机构' }]}
            fieldProps={{
              size: 'large',
              showSearch: { optionFilterProp: 'label' },
            }}
            options={supplierOrgs.map((o) => ({
              label: `${o.name}（${o.allowedProjects
                .map((p) => BIZ_SCOPE_META[p].shortLabel)
                .join(' / ')}）`,
              value: o.id,
            }))}
          />
        )}
        <ProFormText
          name="name"
          label="二级小组名称"
          placeholder="例如：第一作业组 / 华东采编组"
          fieldProps={{ size: 'large', maxLength: 40, showCount: true }}
          rules={[{ required: true, message: '请输入二级小组名称' }]}
        />
      </ModalForm>
    </>
  );
};
