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
import { useModel } from '@umijs/max';
import { App, Col, Row } from 'antd';
import React, { useRef } from 'react';
import {
  BIZ_SCOPE_META,
  BIZ_SCOPE_ORDER,
  type ConcreteGovernanceBiz,
  isQuarkOnlyScope,
} from '@/pages/governance/components/GovernanceScopeBar';
import { BizProjectTreeSelect } from '@/pages/governance/suppliers/BizProjectTreeSelect';
import { adminApi } from '@/services/manage/admin';
import type { UserProfile, UserRole } from '@/services/manage/types';

export interface InternalUserRow extends UserProfile {
  isPlatformAdmin: boolean;
  resolvedProjects: ConcreteGovernanceBiz[];
  resolvedDepts: ('ali' | 'meituan' | 'jd')[];
}

interface InternalUserModalValues {
  accountScope: 'platform' | 'biz';
  role: UserRole;
  allowedProjects: ConcreteGovernanceBiz[];
  username: string;
  nickname?: string;
  phone?: string;
  password?: string;
  enabled?: boolean;
  yuntuEnabled?: boolean;
  aiQuotaPoints?: number;
}

interface InternalUserModalsProps {
  currentUserId: number;
  defaultProjects: ConcreteGovernanceBiz[];
  defaultScope: 'platform' | 'biz';
  modalOpen: boolean;
  editingUser: InternalUserRow | null;
  onModalOpenChange: (open: boolean) => void;
  resetPwdUser: InternalUserRow | null;
  onResetPwdUserChange: (user: InternalUserRow | null) => void;
  onSaved: () => Promise<void>;
}

const DEPT_COLOR_MAP: Record<string, string> = {
  platform: '#1677ff',
  ali: '#1677ff',
  meituan: '#722ed1',
  jd: '#e1251b',
};

export const InternalUserModals: React.FC<InternalUserModalsProps> = ({
  currentUserId,
  defaultProjects,
  defaultScope,
  modalOpen,
  editingUser,
  onModalOpenChange,
  resetPwdUser,
  onResetPwdUserChange,
  onSaved,
}) => {
  const { message } = App.useApp();
  const { initialState, setInitialState } = useModel('@@initialState');
  const formRef = useRef<ProFormInstance>(undefined);

  const isEditingSelf = Boolean(
    editingUser && editingUser.id === currentUserId,
  );

  const initialValues: InternalUserModalValues = editingUser
    ? {
        accountScope: editingUser.isPlatformAdmin ? 'platform' : 'biz',
        role: editingUser.isPlatformAdmin ? 'admin' : editingUser.role,
        allowedProjects: editingUser.isPlatformAdmin
          ? []
          : editingUser.resolvedProjects,
        username: editingUser.username,
        nickname: editingUser.nickname || '',
        phone: editingUser.phone || '',
        enabled: editingUser.status === 1,
        yuntuEnabled: editingUser.yuntuEnabled ?? true,
        aiQuotaPoints: Number(editingUser.aiQuotaPoints ?? 0),
      }
    : {
        accountScope: defaultScope,
        role: defaultScope === 'platform' ? 'admin' : 'biz_auditor',
        allowedProjects: defaultScope === 'platform' ? [] : defaultProjects,
        username: '',
        nickname: '',
        phone: '',
        password: '',
        enabled: true,
        yuntuEnabled: true,
        aiQuotaPoints: defaultScope === 'platform' ? 50000 : 1000,
      };

  return (
    <>
      <ModalForm<InternalUserModalValues>
        formRef={formRef}
        key={
          editingUser
            ? `edit-internal-${editingUser.id}`
            : `new-internal-${modalOpen}`
        }
        title={
          editingUser
            ? `编辑内部账号：${editingUser.nickname || editingUser.username}`
            : '新建内部账号'
        }
        open={modalOpen}
        onOpenChange={onModalOpenChange}
        width={560}
        modalProps={{ centered: true, destroyOnHidden: true }}
        initialValues={initialValues}
        onValuesChange={(changed, all) => {
          if ('accountScope' in changed) {
            if (changed.accountScope === 'platform') {
              formRef.current?.setFieldsValue({
                role: 'admin',
              });
            } else {
              const nextProjects =
                Array.isArray(all.allowedProjects) &&
                all.allowedProjects.length > 0
                  ? all.allowedProjects
                  : defaultProjects;
              formRef.current?.setFieldsValue({
                role:
                  all.role === 'admin' || !all.role ? 'biz_auditor' : all.role,
                allowedProjects: nextProjects,
              });
            }
          }
        }}
        onFinish={async (values) => {
          const isPlatform = values.accountScope === 'platform';
          const uname = String(values.username || '').trim();
          const nick =
            String(values.nickname || '').trim() ||
            editingUser?.nickname ||
            uname;
          const phone = String(values.phone || '').trim();

          let payload: Partial<UserProfile>;
          if (isPlatform) {
            payload = {
              ...editingUser,
              username: uname,
              nickname: nick,
              phone,
              role: 'admin',
              deptCode: 'platform',
              projectScopes: '*',
              allowedProjects: BIZ_SCOPE_ORDER,
              bizLine: 'ALL',
              orgId: 0,
              groupId: 0,
              avatarColor: editingUser?.avatarColor || DEPT_COLOR_MAP.platform,
              status: editingUser
                ? values.enabled
                  ? 1
                  : 0
                : values.enabled
                  ? 1
                  : 0,
              yuntuEnabled: Boolean(values.yuntuEnabled),
              aiQuotaPoints: Number(values.aiQuotaPoints ?? 0),
            };
          } else {
            const rawPicked = Array.isArray(values.allowedProjects)
              ? values.allowedProjects
              : [];
            const pickedSet = new Set(rawPicked);
            const orderedProjects = BIZ_SCOPE_ORDER.filter((pk) =>
              pickedSet.has(pk),
            );
            if (orderedProjects.length === 0) {
              message.error('请至少选择一个授权业务子项目');
              return false;
            }
            const primaryProject = orderedProjects[0];
            const primaryDept = BIZ_SCOPE_META[primaryProject].deptKey;
            const finalRole: UserRole =
              values.role === 'admin'
                ? 'biz_auditor'
                : values.role || 'biz_auditor';

            payload = {
              ...editingUser,
              username: uname,
              nickname: nick,
              phone,
              role: finalRole,
              deptCode: primaryDept,
              projectScopes: orderedProjects.join(','),
              allowedProjects: orderedProjects,
              bizLine: primaryProject,
              orgId: orderedProjects.includes('quark_account') ? 1 : 0,
              groupId: 0,
              avatarColor:
                editingUser?.avatarColor ||
                DEPT_COLOR_MAP[primaryDept] ||
                '#1677ff',
              status: editingUser
                ? values.enabled
                  ? 1
                  : 0
                : values.enabled
                  ? 1
                  : 0,
              yuntuEnabled:
                !isQuarkOnlyScope(orderedProjects) &&
                Boolean(values.yuntuEnabled),
              aiQuotaPoints: Number(values.aiQuotaPoints ?? 0),
            };
          }

          if (editingUser) {
            await adminApi.updateUser(editingUser.id, payload);
            message.success('内部账号信息已更新');
            if (editingUser.id === currentUserId) {
              const freshUser = await initialState?.fetchUserInfo?.();
              if (freshUser) {
                setInitialState((s) => ({ ...s, currentUser: freshUser }));
              }
            }
          } else {
            await adminApi.createUser({
              ...payload,
              password: values.password || '',
            });
            message.success('新内部账号已创建');
          }

          await onSaved();
          return true;
        }}
      >
        <Row gutter={12}>
          <Col span={10}>
            <ProFormSelect
              name="accountScope"
              label="部门类型"
              disabled={isEditingSelf}
              rules={[{ required: true, message: '请选择部门类型' }]}
              options={[
                { label: '内部业务部门', value: 'biz' },
                { label: '平台管理部（超管）', value: 'platform' },
              ]}
            />
          </Col>

          <Col span={14}>
            <ProFormDependency name={['accountScope']}>
              {({ accountScope }) =>
                accountScope === 'platform' ? (
                  <ProFormSelect
                    name="role"
                    label="岗位角色"
                    disabled
                    options={[
                      {
                        label: '超级管理员（全平台总控）',
                        value: 'admin',
                      },
                    ]}
                  />
                ) : (
                  <ProFormSelect
                    name="role"
                    label="岗位角色"
                    rules={[{ required: true, message: '请选择岗位角色' }]}
                    options={[
                      {
                        label: '业务主管（上传、终审、规则与供应商管理）',
                        value: 'biz_lead',
                      },
                      {
                        label: '审核运营（上传、终审、导出与分发）',
                        value: 'biz_auditor',
                      },
                      {
                        label: '上传运营（数据录入、导入与提审）',
                        value: 'biz_uploader',
                      },
                    ]}
                  />
                )
              }
            </ProFormDependency>
          </Col>
        </Row>

        <ProFormDependency name={['accountScope']}>
          {({ accountScope }) =>
            accountScope === 'platform' ? (
              <div
                style={{
                  marginBottom: 18,
                  padding: '9px 12px',
                  borderRadius: 8,
                  background: 'var(--ant-color-primary-bg)',
                  border: '1px solid var(--ant-color-primary-border)',
                  color: 'var(--ant-blue-8)',
                  fontSize: 12.5,
                  lineHeight: 1.6,
                }}
              >
                平台管理部账号默认拥有全平台全部业务子项目，以及数据中心、技术中心与系统管理权限。
              </div>
            ) : (
              <ProForm.Item
                name="allowedProjects"
                label="授权业务与子项目"
                rules={[
                  {
                    required: true,
                    type: 'array',
                    min: 1,
                    message: '请至少选择一个授权业务子项目',
                  },
                ]}
              >
                <BizProjectTreeSelect
                  availableProjects={BIZ_SCOPE_ORDER}
                  placeholder="请选择授权的业务线与子项目（支持跨业务多选）"
                  popupHint="勾选业务线可一键全选下辖子项目，所属部门按授权项目自动归属"
                />
              </ProForm.Item>
            )
          }
        </ProFormDependency>

        <Row gutter={12}>
          <Col span={12}>
            <ProFormText
              name="username"
              label="登录账号"
              disabled={Boolean(editingUser)}
              placeholder="用于登录的唯一账号名"
              rules={[{ required: true, message: '请输入登录账号' }]}
            />
          </Col>
          <Col span={12}>
            <ProFormText
              name="nickname"
              label={editingUser ? '成员姓名' : '成员姓名（选填）'}
              placeholder="留空默认与登录账号一致"
              rules={
                editingUser
                  ? [{ required: true, message: '请输入成员姓名' }]
                  : undefined
              }
            />
          </Col>
        </Row>

        {!editingUser ? (
          <>
            <ProFormText
              name="phone"
              label="手机号（选填）"
              placeholder="选填，支持手机号直接登录"
            />
            <Row gutter={12} align="middle">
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
              <Col span={10}>
                <ProFormSwitch name="enabled" label="启用状态" />
              </Col>
            </Row>
          </>
        ) : (
          <Row gutter={12} align="middle">
            <Col span={14}>
              <ProFormText
                name="phone"
                label="手机号（选填）"
                placeholder="选填，支持手机号直接登录"
              />
            </Col>
            <Col span={10}>
              <ProFormSwitch
                name="enabled"
                label="启用状态"
                disabled={isEditingSelf}
              />
            </Col>
          </Row>
        )}

        <Row gutter={12} align="middle">
          <Col span={10}>
            <ProFormDependency name={['accountScope', 'allowedProjects']}>
              {({ accountScope, allowedProjects }) =>
                accountScope === 'biz' && isQuarkOnlyScope(allowedProjects) ? (
                  <span>夸克引入不开放创作工具</span>
                ) : (
                  <ProFormSwitch
                    name="yuntuEnabled"
                    label="创作工具权限"
                    tooltip="账号和所属项目均开放时可使用创作工具"
                  />
                )
              }
            </ProFormDependency>
          </Col>
          <Col span={14}>
            <ProFormDigit
              name="aiQuotaPoints"
              label="AI 算力上限（积分）"
              min={0}
              max={100000000}
              fieldProps={{ precision: 2, addonAfter: '积分' }}
              tooltip="内部员工同样实行有限额度管控，调大可补充总额"
              rules={[{ required: true, message: '请输入 AI 算力总额度' }]}
            />
          </Col>
        </Row>
      </ModalForm>

      <ModalForm<{ newPassword: string }>
        key={resetPwdUser ? `pwd-${resetPwdUser.id}` : 'pwd-closed'}
        title={`重置「${resetPwdUser?.nickname || resetPwdUser?.username || ''}」密码`}
        open={Boolean(resetPwdUser)}
        onOpenChange={(open) => !open && onResetPwdUserChange(null)}
        width={400}
        modalProps={{ centered: true, destroyOnHidden: true }}
        onFinish={async (values) => {
          if (!resetPwdUser) return false;
          await adminApi.resetUserPassword(resetPwdUser.id, values.newPassword);
          message.success('密码已重置');
          onResetPwdUserChange(null);
          return true;
        }}
      >
        <ProFormText.Password
          name="newPassword"
          label="新密码（至少 6 位）"
          rules={[
            { required: true, message: '请输入新密码' },
            { min: 6, message: '密码至少 6 位' },
          ]}
        />
      </ModalForm>
    </>
  );
};
