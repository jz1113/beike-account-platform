import {
  ArrowLeftOutlined,
  KeyOutlined,
  LineChartOutlined,
  SafetyCertificateOutlined,
  SettingOutlined,
  UploadOutlined,
  UserOutlined,
} from '@ant-design/icons';
import {
  ProForm,
  ProFormText,
  ProFormTextArea,
} from '@ant-design/pro-components';
import { useQuery, useQueryClient } from '@tanstack/react-query';
import { useAccess, useModel } from '@umijs/max';
import {
  Alert,
  App,
  Button,
  Col,
  Descriptions,
  Flex,
  Modal,
  Row,
  Segmented,
  Spin,
  Tag,
  Typography,
  theme,
  Upload,
} from 'antd';
import React, { useEffect, useState } from 'react';
import {
  clearSensitiveLocalStorage,
  redirectToUnifiedLogin,
  setAuthToken,
} from '@/requestErrorConfig';
import { adminApi } from '@/services/manage/admin';
import { clearUnifiedSessionSnapshot } from '@/utils/sessionSnapshot';
import { clearWorkspaceTabsStorage } from '@/utils/workspaceTabStorage';
import { AccountUsagePanel } from './AccountUsagePanel';

const { Text } = Typography;

export type AccountModalTab =
  | 'usage'
  | 'account'
  | 'overview'
  | 'profile'
  | 'security';

type PrimaryAccountTab = 'usage' | 'account';
type AccountSubMode = 'view' | 'profile' | 'security';

function resolveModalTabs(tab: AccountModalTab): {
  primary: PrimaryAccountTab;
  subMode: AccountSubMode;
} {
  if (tab === 'usage') return { primary: 'usage', subMode: 'view' };
  if (tab === 'profile') return { primary: 'account', subMode: 'profile' };
  if (tab === 'security') return { primary: 'account', subMode: 'security' };
  return { primary: 'account', subMode: 'view' };
}

type AccountProfileModalProps = {
  open: boolean;
  initialTab?: AccountModalTab;
  onClose: () => void;
};

const ROLE_NAME_MAP: Record<string, string> = {
  admin: '超级管理员（平台管理部）',
  biz_lead: '业务部负责人',
  biz_auditor: '业务审核运营',
  biz_uploader: '数据提报专员',
};

const UserAvatarFrame: React.FC<{ src: string; size?: number }> = ({
  src,
  size = 58,
}) => {
  const { token } = theme.useToken();
  return (
    <div
      style={{
        width: size,
        height: size,
        borderRadius: '50%',
        background: token.colorBgContainer,
        border: `1px solid ${token.colorBorderSecondary}`,
        boxShadow: '0 2px 8px rgba(15, 23, 42, 0.06)',
        display: 'flex',
        alignItems: 'center',
        justifyContent: 'center',
        overflow: 'hidden',
        flexShrink: 0,
        padding: size >= 72 ? 6 : 4,
      }}
    >
      <img
        src={src}
        alt="用户头像"
        style={{
          width: '100%',
          height: '100%',
          objectFit: 'contain',
          borderRadius: '50%',
          display: 'block',
        }}
      />
    </div>
  );
};

export const AccountProfileModal: React.FC<AccountProfileModalProps> = ({
  open,
  initialTab = 'usage',
  onClose,
}) => {
  const { message } = App.useApp();
  const { token } = theme.useToken();
  const access = useAccess();
  const queryClient = useQueryClient();
  const { initialState, setInitialState } = useModel('@@initialState');
  const currentUser = initialState?.currentUser as
    | (API.CurrentUser & {
        orgName?: string;
        groupName?: string;
        yuntuEnabled?: boolean;
      })
    | undefined;
  const canUseCreator = currentUser?.yuntuEnabled !== false;

  const [activeTab, setActiveTab] = useState<PrimaryAccountTab>(() => {
    const resolved = resolveModalTabs(initialTab).primary;
    return canUseCreator ? resolved : 'account';
  });
  const [subMode, setSubMode] = useState<AccountSubMode>(
    () => resolveModalTabs(initialTab).subMode,
  );
  const [customAvatar, setCustomAvatar] = useState<string>('');

  useEffect(() => {
    if (open) {
      const next = resolveModalTabs(initialTab);
      setActiveTab(canUseCreator ? next.primary : 'account');
      setSubMode(next.subMode);
    }
  }, [open, initialTab, canUseCreator]);

  const effectiveTab: PrimaryAccountTab = canUseCreator ? activeTab : 'account';

  const { data: me, isLoading } = useQuery({
    queryKey: ['auth-me'],
    queryFn: () => adminApi.getMe(),
    enabled: open,
  });

  const displayAvatar =
    customAvatar ||
    (me?.avatarColor?.startsWith('http') || me?.avatarColor?.startsWith('data:')
      ? me.avatarColor
      : currentUser?.avatar || '/manage/logo.png');

  const handleSaveProfile = async (values: {
    nickname: string;
    email?: string;
    phone?: string;
    department?: string;
    title?: string;
    bio?: string;
  }) => {
    await adminApi.updateProfile({
      nickname: values.nickname,
      email: values.email || '',
      phone: values.phone || '',
      department: values.department || me?.department || '',
      title: values.title || '',
      bio: values.bio || '',
      avatarColor: displayAvatar,
    });
    const freshUser = await initialState?.fetchUserInfo?.();
    if (freshUser) {
      setInitialState((s) => ({ ...s, currentUser: freshUser }));
    }
    await queryClient.invalidateQueries({ queryKey: ['auth-me'] });
    message.success('个人资料已保存');
    setSubMode('view');
  };

  const handleChangePassword = async (values: {
    oldPassword: string;
    newPassword: string;
    confirmPassword: string;
  }) => {
    if (values.newPassword !== values.confirmPassword) {
      message.error('两次输入的新密码不一致');
      return false;
    }
    await adminApi.changePassword(values.oldPassword, values.newPassword);
    message.success('登录密码已更新，请使用新密码重新登录');
    onClose();
    setAuthToken('');
    clearSensitiveLocalStorage();
    clearUnifiedSessionSnapshot();
    Modal.destroyAll();
    clearWorkspaceTabsStorage();
    queryClient.clear();
    setInitialState((s) => ({ ...s, currentUser: undefined }));
    redirectToUnifiedLogin('/manage/');
    return true;
  };

  const deptText = access.isSupplier
    ? `${
        access.canViewQuark
          ? '阿里业务部 · 夸克引入供应商'
          : access.canViewMeituan
            ? '美团业务部 · 美团小说供应商'
            : access.canViewJdGraphic
              ? '京东业务部 · 图文供应商'
              : '京东业务部 · 视频供应商'
      }${me?.orgName ? ` · ${me.orgName}` : ''}`
    : me?.department || currentUser?.group || '-';

  return (
    <Modal
      title="个人中心"
      open={open}
      onCancel={onClose}
      footer={null}
      width={680}
      centered
      destroyOnHidden
      styles={{
        body: { paddingTop: 10, paddingBottom: 6 },
      }}
    >
      {isLoading && !me ? (
        <Flex justify="center" align="center" style={{ minHeight: 260 }}>
          <Spin />
        </Flex>
      ) : (
        <Flex vertical gap={16}>
          <Segmented
            block
            value={effectiveTab}
            onChange={(val) => {
              const next = val as PrimaryAccountTab;
              if (next === 'usage' && !canUseCreator) return;
              setActiveTab(next);
              if (next === 'account') setSubMode('view');
            }}
            options={[
              {
                value: 'usage',
                disabled: !canUseCreator,
                label: (
                  <Flex align="center" justify="center" gap={6}>
                    <LineChartOutlined />
                    <span>创作算力</span>
                  </Flex>
                ),
              },
              {
                value: 'account',
                label: (
                  <Flex align="center" justify="center" gap={6}>
                    <UserOutlined />
                    <span>账号与安全</span>
                  </Flex>
                ),
              },
            ]}
          />

          {effectiveTab === 'usage' && <AccountUsagePanel />}

          {effectiveTab === 'account' && subMode === 'view' && (
            <Flex vertical gap={14}>
              <Flex
                align="center"
                justify="space-between"
                gap={12}
                wrap
                style={{
                  padding: '14px 16px',
                  background: token.colorFillAlter,
                  border: `1px solid ${token.colorBorderSecondary}`,
                  borderRadius: 12,
                }}
              >
                <Flex align="center" gap={14}>
                  <UserAvatarFrame src={displayAvatar} size={56} />
                  <div>
                    <Flex align="center" gap={8} wrap>
                      <Text
                        strong
                        style={{ fontSize: 16, color: token.colorTextHeading }}
                      >
                        {me?.nickname || currentUser?.name || '-'}
                      </Text>
                      <Tag
                        color={access.isPlatformAdmin ? 'blue' : 'cyan'}
                        style={{ marginInlineEnd: 0 }}
                      >
                        {ROLE_NAME_MAP[access.role || ''] || access.role}
                      </Tag>
                    </Flex>
                    <Text
                      type="secondary"
                      style={{ fontSize: 12.5, display: 'block', marginTop: 3 }}
                    >
                      登录账号：{me?.username || '-'}
                      {me?.phone ? ` · 手机：${me.phone}` : ''}
                    </Text>
                  </div>
                </Flex>
                <Flex gap={8}>
                  <Button
                    size="small"
                    icon={<SettingOutlined />}
                    onClick={() => setSubMode('profile')}
                  >
                    编辑资料
                  </Button>
                  <Button
                    size="small"
                    icon={<KeyOutlined />}
                    onClick={() => setSubMode('security')}
                  >
                    改密
                  </Button>
                </Flex>
              </Flex>

              <Descriptions
                bordered
                column={2}
                size="small"
                styles={{
                  label: {
                    width: 112,
                    whiteSpace: 'nowrap',
                    background: token.colorFillAlter,
                    color: token.colorTextSecondary,
                    fontWeight: 500,
                  },
                }}
              >
                <Descriptions.Item label="所属部门">
                  {deptText}
                </Descriptions.Item>
                <Descriptions.Item label="岗位职务">
                  {me?.title || currentUser?.title || '-'}
                </Descriptions.Item>
                {me?.orgName ? (
                  <Descriptions.Item label="绑定合作机构" span={2}>
                    {me.orgName}
                    {me.groupName ? ` · ${me.groupName}` : ''}
                  </Descriptions.Item>
                ) : null}
                <Descriptions.Item label="工作邮箱">
                  {me?.email || '未绑定'}
                </Descriptions.Item>
                <Descriptions.Item label="联系电话">
                  {me?.phone || '未登记'}
                </Descriptions.Item>
                {access.isPlatformAdmin ? (
                  <Descriptions.Item label="权限范围" span={2}>
                    全平台权限
                  </Descriptions.Item>
                ) : (
                  <Descriptions.Item label="授权子项目" span={2}>
                    <Flex gap={6} wrap>
                      {(currentUser as { yuntuEnabled?: boolean })
                        ?.yuntuEnabled && (
                        <Tag color="geekblue" style={{ marginInlineEnd: 0 }}>
                          AI 创作空间
                        </Tag>
                      )}
                      {access.deptAllProjects && (
                        <Tag color="processing" style={{ marginInlineEnd: 0 }}>
                          本部门全部子项目
                        </Tag>
                      )}
                      {access.canViewAli && (
                        <Tag
                          color={access.isSupplier ? 'orange' : 'cyan'}
                          style={{ marginInlineEnd: 0 }}
                        >
                          {access.isSupplier
                            ? `阿里业务部 · 夸克引入（${me?.orgName || '供应商空间'}）`
                            : '阿里业务部 · 夸克引入'}
                        </Tag>
                      )}
                      {access.canViewMeituan && (
                        <Tag color="purple" style={{ marginInlineEnd: 0 }}>
                          美团业务部 · 美团小说
                        </Tag>
                      )}
                      {access.canViewJdGraphic && (
                        <Tag color="red" style={{ marginInlineEnd: 0 }}>
                          京东业务部 · 京东图文
                        </Tag>
                      )}
                      {access.canViewJdVideo && (
                        <Tag color="volcano" style={{ marginInlineEnd: 0 }}>
                          京东业务部 · 京东视频
                        </Tag>
                      )}
                      {access.canViewDataCenter && (
                        <Tag color="blue" style={{ marginInlineEnd: 0 }}>
                          AGI中心（本业务）
                        </Tag>
                      )}
                    </Flex>
                  </Descriptions.Item>
                )}
                {!access.isPlatformAdmin && (
                  <Descriptions.Item label="操作权限" span={2}>
                    <Flex gap={6} wrap>
                      {access.canUploadData && (
                        <Tag
                          icon={<SafetyCertificateOutlined />}
                          color="success"
                          style={{ marginInlineEnd: 0 }}
                        >
                          数据提报与编辑
                        </Tag>
                      )}
                      {access.canAuditData && (
                        <Tag color="processing" style={{ marginInlineEnd: 0 }}>
                          运营终审与导出
                        </Tag>
                      )}
                      {access.canDeleteData && (
                        <Tag color="error" style={{ marginInlineEnd: 0 }}>
                          异常档案清理
                        </Tag>
                      )}
                    </Flex>
                  </Descriptions.Item>
                )}
                {me?.bio ? (
                  <Descriptions.Item label="职责备注" span={2}>
                    {me.bio}
                  </Descriptions.Item>
                ) : null}
              </Descriptions>
            </Flex>
          )}

          {effectiveTab === 'account' && subMode === 'profile' && me && (
            <Flex vertical gap={14}>
              <div>
                <Button
                  size="small"
                  icon={<ArrowLeftOutlined />}
                  onClick={() => setSubMode('view')}
                >
                  返回账号概览
                </Button>
              </div>
              <Flex
                vertical
                align="center"
                gap={10}
                style={{
                  padding: '12px 16px',
                  background: token.colorFillAlter,
                  border: `1px solid ${token.colorBorderSecondary}`,
                  borderRadius: 12,
                }}
              >
                <UserAvatarFrame src={displayAvatar} size={74} />
                <Upload
                  accept="image/*"
                  showUploadList={false}
                  beforeUpload={(file) => {
                    if (file.size > 2 * 1024 * 1024) {
                      message.warning('头像图片不能超过 2MB');
                      return false;
                    }
                    const reader = new FileReader();
                    reader.onload = () => {
                      if (typeof reader.result === 'string') {
                        setCustomAvatar(reader.result);
                        message.info('头像已预览，点击「保存基本资料」生效');
                      }
                    };
                    reader.readAsDataURL(file);
                    return false;
                  }}
                >
                  <Button size="small" icon={<UploadOutlined />}>
                    更换头像
                  </Button>
                </Upload>
              </Flex>

              <ProForm
                layout="vertical"
                initialValues={me}
                onFinish={handleSaveProfile}
                requiredMark={false}
                submitter={{
                  searchConfig: { submitText: '保存基本资料' },
                  render: (_, dom) => (
                    <Flex justify="center" gap={12} style={{ paddingTop: 6 }}>
                      <Button onClick={() => setSubMode('view')}>取消</Button>
                      {dom[1]}
                    </Flex>
                  ),
                }}
              >
                <Row gutter={14}>
                  <Col xs={24} sm={12}>
                    <ProFormText
                      name="username"
                      label="登录账号（不可修改）"
                      disabled
                    />
                  </Col>
                  <Col xs={24} sm={12}>
                    <ProFormText
                      name="nickname"
                      label="姓名 / 昵称"
                      rules={[{ required: true, message: '请输入姓名或昵称' }]}
                    />
                  </Col>
                  <Col xs={24} sm={12}>
                    <ProFormText name="phone" label="联系电话" />
                  </Col>
                  <Col xs={24} sm={12}>
                    <ProFormText
                      name="email"
                      label="工作邮箱"
                      rules={[{ type: 'email', message: '邮箱格式不正确' }]}
                    />
                  </Col>
                  <Col xs={24} sm={12}>
                    <ProFormText
                      name="department"
                      label="所属部门"
                      disabled={!access.isPlatformAdmin}
                    />
                  </Col>
                  <Col xs={24} sm={12}>
                    <ProFormText name="title" label="岗位职务" />
                  </Col>
                </Row>
                <ProFormTextArea
                  name="bio"
                  label="个人职责简介"
                  fieldProps={{ rows: 2 }}
                />
              </ProForm>
            </Flex>
          )}

          {effectiveTab === 'account' && subMode === 'security' && (
            <Flex vertical gap={12}>
              <div>
                <Button
                  size="small"
                  icon={<ArrowLeftOutlined />}
                  onClick={() => setSubMode('view')}
                >
                  返回账号概览
                </Button>
              </div>
              <div
                style={{ width: '100%', maxWidth: 420, margin: '6px auto 4px' }}
              >
                {currentUser?.mustChangePwd ? (
                  <Alert
                    type="warning"
                    showIcon
                    style={{ marginBottom: 14 }}
                    title="当前账号仍在使用系统初始密码，请立即修改密码以保障数据安全"
                  />
                ) : (
                  <Alert
                    type="info"
                    showIcon
                    style={{ marginBottom: 14 }}
                    title="建议定期更换高强度密码，修改成功后需重新登录"
                  />
                )}
                <ProForm<{
                  oldPassword: string;
                  newPassword: string;
                  confirmPassword: string;
                }>
                  layout="vertical"
                  onFinish={handleChangePassword}
                  requiredMark={false}
                  submitter={{
                    searchConfig: { submitText: '确认修改密码' },
                    render: (_, dom) => (
                      <Flex justify="center" gap={12} style={{ paddingTop: 6 }}>
                        <Button onClick={() => setSubMode('view')}>取消</Button>
                        {dom[1]}
                      </Flex>
                    ),
                  }}
                >
                  <ProFormText.Password
                    name="oldPassword"
                    label="当前登录密码"
                    rules={[{ required: true, message: '请输入当前密码' }]}
                  />
                  <ProFormText.Password
                    name="newPassword"
                    label="新登录密码"
                    rules={[
                      { required: true, message: '请输入新密码' },
                      { min: 6, message: '新密码不少于 6 位' },
                    ]}
                  />
                  <ProFormText.Password
                    name="confirmPassword"
                    label="确认新密码"
                    rules={[{ required: true, message: '请再次输入新密码' }]}
                  />
                </ProForm>
              </div>
            </Flex>
          )}
        </Flex>
      )}
    </Modal>
  );
};
