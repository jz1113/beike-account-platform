import type { ProFormInstance } from '@ant-design/pro-components';
import {
  ModalForm,
  ProForm,
  ProFormDependency,
  ProFormDigit,
  ProFormSelect,
  ProFormSwitch,
  ProFormText,
} from '@ant-design/pro-components';
import { Alert, App, Col, Flex, Row, Tag, Typography } from 'antd';
import React, { useRef } from 'react';
import type { QuarkGroup, UserProfile } from '@/services/manage/types';
import {
  BIZ_SCOPE_META,
  type ConcreteGovernanceBiz,
  isQuarkOnlyScope,
  type SupplierDeptKey,
} from '../components/GovernanceScopeBar';
import { updateMemberAiQuota } from './aiBudgetApi';
import { BizProjectTreeSelect } from './BizProjectTreeSelect';
import {
  resetGovernanceSupplierPasswordUnified,
  saveGovernanceSupplierUserUnified,
  type UnifiedSupplierMemberRow,
  type UnifiedSupplierOrgRow,
} from './supplierGovernanceApi';

const { Text } = Typography;

interface SupplierMemberModalsProps {
  allowedProjects: ConcreteGovernanceBiz[];
  defaultDeptKey: SupplierDeptKey | 'all';
  defaultProjectKey: ConcreteGovernanceBiz | 'all';
  isSupplier: boolean;
  currentUserId: number;
  supplierOrgId?: number;
  userOrgFilter: number;
  orgs: UnifiedSupplierOrgRow[];
  groups: QuarkGroup[];
  userModalOpen: boolean;
  editingMember: UnifiedSupplierMemberRow | null;
  onUserModalOpenChange: (open: boolean) => void;
  resetMember: UnifiedSupplierMemberRow | null;
  onResetMemberChange: (member: UnifiedSupplierMemberRow | null) => void;
  quotaMember?: UnifiedSupplierMemberRow | null;
  onQuotaMemberChange?: (member: UnifiedSupplierMemberRow | null) => void;
  canManageAiQuota?: boolean;
  onSaved: () => Promise<void>;
}

export const SupplierMemberModals: React.FC<SupplierMemberModalsProps> = ({
  allowedProjects,
  defaultDeptKey,
  defaultProjectKey,
  isSupplier,
  currentUserId,
  supplierOrgId,
  userOrgFilter,
  orgs,
  groups,
  userModalOpen,
  editingMember,
  onUserModalOpenChange,
  resetMember,
  onResetMemberChange,
  quotaMember = null,
  onQuotaMemberChange,
  canManageAiQuota = false,
  onSaved,
}) => {
  const { message } = App.useApp();
  const formRef = useRef<ProFormInstance>(undefined);

  const supplierOrgs = orgs.filter((o) => o.kind === 'SUPPLIER');
  const quotaStudioLocked =
    isQuarkOnlyScope(quotaMember?.resolvedProjects) ||
    isQuarkOnlyScope(allowedProjects);
  const allowedSet = new Set(allowedProjects);

  const editingOrg = editingMember
    ? supplierOrgs.find((o) => o.id === editingMember.orgId)
    : undefined;

  const selfOrg = isSupplier
    ? supplierOrgs.find((o) => o.id === supplierOrgId)
    : undefined;
  const selfAssignable = (selfOrg?.allowedProjects || allowedProjects).filter(
    (p) => allowedSet.has(p),
  );

  const resolveDefaultMemberProjects = (
    org?: UnifiedSupplierOrgRow,
  ): ConcreteGovernanceBiz[] => {
    if (!org) return [];
    const assignable = org.allowedProjects.filter((p) => allowedSet.has(p));
    if (assignable.length === 0) return [];
    if (defaultProjectKey !== 'all' && assignable.includes(defaultProjectKey)) {
      return [defaultProjectKey];
    }
    if (defaultDeptKey !== 'all') {
      const deptMatched = assignable.filter(
        (p) => BIZ_SCOPE_META[p].deptKey === defaultDeptKey,
      );
      if (deptMatched.length > 0) return deptMatched;
    }
    return assignable;
  };

  const getInitialState = () => {
    if (editingMember) {
      const assignable =
        editingOrg && editingOrg.allowedProjects.length > 0
          ? allowedProjects.filter((p) =>
              editingOrg.allowedProjects.includes(p),
            )
          : allowedProjects;
      const initProjects = editingMember.resolvedProjects.filter((p) =>
        assignable.includes(p),
      );
      const validProjects = initProjects.length > 0 ? initProjects : assignable;
      return {
        ...editingMember,
        orgId: editingMember.orgId,
        groupId: editingMember.groupId || 0,
        allowedProjects: validProjects,
        enabled: editingMember.status === 1,
      };
    }

    if (isSupplier) {
      return {
        orgId: supplierOrgId,
        groupId: 0,
        allowedProjects: selfAssignable,
        role: 'biz_uploader',
        password: '123456',
        enabled: true,
      };
    }

    const filterOrg =
      userOrgFilter > 1
        ? supplierOrgs.find((o) => o.id === userOrgFilter)
        : undefined;

    let presetOrg = filterOrg;
    if (!presetOrg) {
      const candidates = supplierOrgs.filter((o) => {
        if (defaultProjectKey !== 'all') {
          return o.allowedProjects.includes(defaultProjectKey);
        }
        if (defaultDeptKey !== 'all') {
          return o.allowedProjects.some(
            (p) => BIZ_SCOPE_META[p].deptKey === defaultDeptKey,
          );
        }
        return true;
      });
      if (candidates.length === 1) {
        presetOrg = candidates[0];
      }
    }

    return {
      orgId: presetOrg?.id,
      groupId: 0,
      allowedProjects: resolveDefaultMemberProjects(presetOrg),
      role: 'biz_uploader',
      password: '123456',
      enabled: true,
    };
  };

  const lockedExtra = editingMember
    ? editingMember.resolvedProjects.filter((p) => !allowedSet.has(p))
    : [];

  return (
    <>
      <ModalForm<
        Partial<UserProfile> & {
          allowedProjects: ConcreteGovernanceBiz[];
          password?: string;
          enabled?: boolean;
        }
      >
        formRef={formRef}
        key={
          editingMember ? `mem-${editingMember.id}` : `new-mem-${userModalOpen}`
        }
        title={
          editingMember
            ? `编辑成员：${editingMember.nickname || editingMember.username}`
            : isSupplier
              ? '新增本机构提报员子账号'
              : '新增供应商机构成员账号'
        }
        open={userModalOpen}
        onOpenChange={onUserModalOpenChange}
        width={620}
        modalProps={{ centered: true, destroyOnHidden: true }}
        initialValues={getInitialState()}
        onValuesChange={(changed) => {
          if (!isSupplier && !editingMember && 'orgId' in changed) {
            const nextOrg = supplierOrgs.find(
              (o) => o.id === Number(changed.orgId || 0),
            );
            formRef.current?.setFieldsValue({
              groupId: 0,
              allowedProjects: resolveDefaultMemberProjects(nextOrg),
            });
          }
        }}
        onFinish={async (vals) => {
          const finalOrgId = isSupplier
            ? Number(supplierOrgId || 0)
            : Number(vals.orgId || 0);
          if (finalOrgId <= 1) {
            message.error('请选择一个合作供应商机构');
            return false;
          }
          const targetOrg = supplierOrgs.find((o) => o.id === finalOrgId);
          const pickedProjects = isSupplier
            ? selfAssignable.length > 1
              ? Array.isArray(vals.allowedProjects)
                ? vals.allowedProjects
                : []
              : editingMember?.resolvedProjects ||
                targetOrg?.allowedProjects ||
                allowedProjects.slice(0, 1)
            : Array.isArray(vals.allowedProjects)
              ? vals.allowedProjects
              : [];

          if (pickedProjects.length === 0) {
            message.error('请至少勾选一个授权子项目');
            return false;
          }

          const finalProjects = Array.from(
            new Set([...pickedProjects, ...lockedExtra]),
          );

          const uname = String(vals.username || '').trim();
          const nick = String(vals.nickname || '').trim() || uname;
          const groupIdNum = Number(vals.groupId || 0);
          const validGroup = groups.some(
            (g) => g.id === groupIdNum && g.orgId === finalOrgId,
          );

          await saveGovernanceSupplierUserUnified({
            ...editingMember,
            username: uname,
            nickname: nick,
            role: vals.role || editingMember?.role || 'biz_uploader',
            orgId: finalOrgId,
            groupId: validGroup ? groupIdNum : 0,
            deptCode: 'supplier',
            projectScopes: finalProjects.join(','),
            allowedProjects: finalProjects,
            bizLine:
              finalProjects.length === 1 && finalProjects[0] === 'quark_account'
                ? 'quark_supplier'
                : (finalProjects[0] as UserProfile['bizLine']),
            password: vals.password,
            status: vals.enabled ? 1 : 0,
          });
          message.success(
            editingMember ? '成员账号信息已更新' : '供应商成员账号已创建',
          );
          await onSaved();
          return true;
        }}
      >
        {!isSupplier && (
          <>
            <Row gutter={12}>
              <Col span={13}>
                <ProFormSelect
                  name="orgId"
                  label="所属合作机构"
                  disabled={Boolean(editingMember)}
                  placeholder="请选择所属合作供应商机构"
                  fieldProps={{
                    showSearch: { optionFilterProp: 'label' },
                  }}
                  rules={[
                    {
                      required: true,
                      message: '请选择所属合作供应商机构',
                    },
                  ]}
                  options={supplierOrgs.map((o) => ({
                    label: `${o.name}（${o.allowedProjects
                      .map((p) => BIZ_SCOPE_META[p].shortLabel)
                      .join(' / ')}）${o.active ? '' : ' [已停用]'}`,
                    value: o.id,
                  }))}
                />
              </Col>

              <Col span={11}>
                <ProFormDependency name={['orgId']}>
                  {({ orgId }) => {
                    const orgNum = Number(orgId || 0);
                    const orgGroups = groups.filter((g) => g.orgId === orgNum);
                    return (
                      <ProFormSelect
                        name="groupId"
                        label="所属二级小组（选填）"
                        disabled={!orgNum}
                        placeholder={orgNum ? '不限小组' : '请先选择合作机构'}
                        options={
                          orgNum
                            ? [
                                { label: '不限小组', value: 0 },
                                ...orgGroups.map((g) => ({
                                  label: g.name,
                                  value: g.id,
                                })),
                              ]
                            : []
                        }
                      />
                    );
                  }}
                </ProFormDependency>
              </Col>
            </Row>

            <ProFormDependency name={['orgId']}>
              {({ orgId }) => {
                const orgNum = Number(orgId || 0);
                const selectedOrg = supplierOrgs.find((o) => o.id === orgNum);
                const orgAssignable = (
                  selectedOrg?.allowedProjects || []
                ).filter((p) => allowedSet.has(p));

                return (
                  <>
                    <ProForm.Item
                      name="allowedProjects"
                      label="授权业务与子项目"
                      rules={[
                        {
                          required: true,
                          type: 'array',
                          min: 1,
                          message: orgNum
                            ? '请至少选择一个授权子项目'
                            : '请先选择所属合作机构',
                        },
                      ]}
                    >
                      <BizProjectTreeSelect
                        availableProjects={orgAssignable}
                        disabled={!orgNum}
                        placeholder={
                          orgNum
                            ? '请选择该机构已签约的授权子项目'
                            : '请先在上方选择所属合作机构'
                        }
                        popupHint={
                          orgNum
                            ? '仅展示所属合作机构已签约的业务与子项目'
                            : undefined
                        }
                      />
                    </ProForm.Item>

                    {lockedExtra.length > 0 && (
                      <Flex
                        align="center"
                        wrap
                        gap={6}
                        style={{
                          marginBottom: 16,
                          padding: '8px 12px',
                          borderRadius: 8,
                          background: 'var(--ant-color-fill-tertiary)',
                          border: '1px solid var(--ant-color-border-secondary)',
                        }}
                      >
                        <Text type="secondary" style={{ fontSize: 12 }}>
                          该成员还拥有其他业务部授权项目（将自动保留）：
                        </Text>
                        {lockedExtra.map((pk) => (
                          <Tag key={pk} style={{ margin: 0 }}>
                            {BIZ_SCOPE_META[pk].label}
                          </Tag>
                        ))}
                      </Flex>
                    )}
                  </>
                );
              }}
            </ProFormDependency>

            <ProFormSelect
              name="role"
              label="供应商岗位角色"
              rules={[{ required: true, message: '请选择岗位角色' }]}
              options={[
                {
                  label: '机构管理员（管理本机构小组与成员）',
                  value: 'biz_lead',
                },
                {
                  label: '审核（负责本机构内容审核）',
                  value: 'biz_auditor',
                },
                {
                  label: '提报人（负责业务提报与授权登记）',
                  value: 'biz_uploader',
                },
              ]}
            />
          </>
        )}

        {isSupplier && (
          <>
            <Row gutter={12}>
              <Col span={12}>
                <ProFormSelect
                  name="groupId"
                  label="所属二级作业小组（选填）"
                  options={[
                    { label: '不限小组', value: 0 },
                    ...groups
                      .filter((g) => g.orgId === Number(supplierOrgId || 0))
                      .map((g) => ({
                        label: g.name,
                        value: g.id,
                      })),
                  ]}
                />
              </Col>
              <Col span={12}>
                <ProFormSelect
                  name="role"
                  label="岗位角色"
                  disabled={editingMember?.id === currentUserId}
                  rules={[{ required: true, message: '请选择岗位角色' }]}
                  options={
                    editingMember?.id === currentUserId
                      ? [{ label: '机构管理员', value: 'biz_lead' }]
                      : [
                          { label: '审核', value: 'biz_auditor' },
                          { label: '提报人', value: 'biz_uploader' },
                        ]
                  }
                />
              </Col>
            </Row>

            {selfAssignable.length > 1 && (
              <ProForm.Item
                name="allowedProjects"
                label="授权业务与子项目"
                rules={[
                  {
                    required: true,
                    type: 'array',
                    min: 1,
                    message: '请至少选择一个授权子项目',
                  },
                ]}
              >
                <BizProjectTreeSelect
                  availableProjects={selfAssignable}
                  placeholder="请选择授权业务与子项目"
                />
              </ProForm.Item>
            )}
          </>
        )}

        <Row gutter={12}>
          <Col span={12}>
            <ProFormText
              name="username"
              label="登录账号"
              disabled={Boolean(editingMember)}
              placeholder="用于登录的唯一账号名"
              rules={[{ required: true, message: '请输入登录账号' }]}
            />
          </Col>
          <Col span={12}>
            <ProFormText
              name="nickname"
              label={editingMember ? '成员姓名' : '成员姓名（选填）'}
              placeholder="留空默认与登录账号一致"
              rules={
                editingMember
                  ? [{ required: true, message: '请输入成员姓名' }]
                  : undefined
              }
            />
          </Col>
        </Row>

        <Row gutter={12} align="middle">
          {!editingMember && (
            <Col span={14}>
              <ProFormText.Password
                name="password"
                label="初始密码（至少 6 位）"
                rules={[
                  { required: true, message: '请输入初始密码' },
                  { min: 6, message: '密码至少 6 位' },
                ]}
              />
            </Col>
          )}
          <Col span={editingMember ? 24 : 10}>
            <ProFormSwitch
              name="enabled"
              label="启用状态"
              disabled={editingMember?.id === currentUserId}
            />
          </Col>
        </Row>
      </ModalForm>

      <ModalForm<{ newPassword: string }>
        key={resetMember ? `rp-${resetMember.id}` : 'rp-closed'}
        title={`重置「${resetMember?.nickname || resetMember?.username || ''}」的密码`}
        open={Boolean(resetMember)}
        onOpenChange={(open) => !open && onResetMemberChange(null)}
        width={460}
        modalProps={{ centered: true, destroyOnHidden: true }}
        onFinish={async (vals) => {
          if (!resetMember) return false;
          await resetGovernanceSupplierPasswordUnified(
            resetMember.id,
            vals.newPassword,
          );
          message.success('密码已重置');
          onResetMemberChange(null);
          return true;
        }}
      >
        <ProFormText.Password
          name="newPassword"
          label="新登录密码（至少 6 位）"
          rules={[
            { required: true, message: '请输入新密码' },
            { min: 6, message: '密码至少 6 位' },
          ]}
        />
      </ModalForm>

      {canManageAiQuota && (
        <ModalForm<{
          yuntuEnabled: boolean;
          aiQuotaPoints: number;
          reason?: string;
        }>
          key={quotaMember ? `quota-${quotaMember.id}` : 'quota-closed'}
          title={`配置供应商 AI 特批白名单：${quotaMember?.nickname || quotaMember?.username || ''}`}
          open={Boolean(quotaMember)}
          onOpenChange={(open) => !open && onQuotaMemberChange?.(null)}
          width={480}
          modalProps={{ centered: true, destroyOnHidden: true }}
          initialValues={{
            yuntuEnabled: Boolean(quotaMember?.yuntuEnabled),
            aiQuotaPoints: Number(quotaMember?.aiQuotaPoints ?? 0),
          }}
          onFinish={async (vals) => {
            if (!quotaMember) return false;
            try {
              const result = await updateMemberAiQuota(quotaMember.id, {
                yuntuEnabled: quotaStudioLocked
                  ? Boolean(quotaMember.yuntuEnabled)
                  : Boolean(vals.yuntuEnabled),
                aiQuotaPoints: Number(vals.aiQuotaPoints ?? 0),
                reason: vals.reason?.trim() || '',
              });
              if (result.pendingApproval) {
                message.info(
                  result.message ||
                    '额度变更已提交，等待平台超管二级审批后生效',
                );
              } else {
                message.success('供应商云图白名单与 AI 配额已更新');
              }
              onQuotaMemberChange?.(null);
              await onSaved();
              return true;
            } catch (err) {
              message.error(
                err instanceof Error ? err.message : '更新 AI 配额失败',
              );
              return false;
            }
          }}
        >
          <Alert
            type="warning"
            showIcon
            style={{ marginBottom: 16, borderRadius: 8 }}
            title={
              quotaStudioLocked
                ? '夸克引入不开放创作工具。'
                : '供应商需开通个人白名单、所属项目开放创作工具且积分充足。'
            }
          />
          {!quotaStudioLocked && (
            <ProFormSwitch
              name="yuntuEnabled"
              label="允许访问贝壳AGI创作工具（特批白名单）"
            />
          )}
          <ProFormDigit
            name="aiQuotaPoints"
            label="划拨 AI 算力总额上限（积分）"
            min={0}
            max={10000000}
            fieldProps={{ precision: 2, addonAfter: '积分' }}
            tooltip="已消耗额度：可在成员列表查看实时剩余可用积分"
            rules={[
              { required: true, message: '请输入限额积分（不允许无限制）' },
            ]}
          />
          <ProFormText
            name="reason"
            label="变更说明（reason）"
            fieldProps={{ maxLength: 200 }}
            placeholder="例如：Q4 短视频专项追加额度（非超管划拨需超管二级审批）"
          />
        </ModalForm>
      )}
    </>
  );
};
