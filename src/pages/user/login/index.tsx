import { LockOutlined, UserOutlined } from '@ant-design/icons';
import { useQueryClient } from '@tanstack/react-query';
import { Helmet, history, useModel } from '@umijs/max';
import { Alert, App, Button, Checkbox, Form, Input, Modal } from 'antd';
import { createStyles } from 'antd-style';
import React, { useState } from 'react';
import { flushSync } from 'react-dom';
import { clearWorkspaceTabsStorage } from '@/components/WorkspaceTabs';
import { setAuthToken } from '@/requestErrorConfig';
import { login } from '@/services/ant-design-pro/api';
import Settings from '../../../../config/defaultSettings';

const getSafeRedirectUrl = (redirect: string | null): string => {
  if (!redirect?.startsWith('/')) return '/';
  if (redirect.startsWith('//')) return '/';
  try {
    const parsed = new URL(redirect, window.location.origin);
    if (parsed.origin !== window.location.origin) return '/';
    return `${parsed.pathname}${parsed.search}${parsed.hash}`;
  } catch {
    return '/';
  }
};

const useStyles = createStyles(({ token }) => {
  return {
    lang: {
      width: 42,
      height: 42,
      lineHeight: '42px',
      position: 'fixed',
      top: 16,
      right: 20,
      textAlign: 'center',
      borderRadius: token.borderRadius,
      zIndex: 10,
      ':hover': {
        backgroundColor: token.colorBgTextHover,
      },
    },
    container: {
      minHeight: '100vh',
      width: '100%',
      display: 'flex',
      alignItems: 'center',
      justifyContent: 'center',
      padding: '24px 16px',
      boxSizing: 'border-box',
      background:
        'radial-gradient(circle at 50% 28%, #f0f5ff 0%, #f7f9fc 52%, #ffffff 100%)',
    },
    panel: {
      width: '100%',
      maxWidth: 368,
      transform: 'translateY(-3vh)',
    },
    header: {
      textAlign: 'center',
      marginBottom: 36,
    },
    brandRow: {
      display: 'inline-flex',
      alignItems: 'center',
      justifyContent: 'center',
      gap: 12,
    },
    logo: {
      width: 44,
      height: 44,
      objectFit: 'contain',
      flexShrink: 0,
    },
    title: {
      fontSize: 30,
      fontWeight: 600,
      color: token.colorTextHeading,
      lineHeight: 1.25,
      letterSpacing: '0.5px',
      whiteSpace: 'nowrap',
    },
    subTitle: {
      marginTop: 12,
      fontSize: 14,
      color: token.colorTextDescription,
      lineHeight: 1.6,
    },
    input: {
      height: 42,
      borderRadius: 8,
    },
    helperRow: {
      display: 'flex',
      alignItems: 'center',
      justifyContent: 'space-between',
      marginBottom: 24,
    },
    submitBtn: {
      height: 42,
      borderRadius: 8,
      fontSize: 15,
      fontWeight: 500,
      letterSpacing: '2px',
    },
  };
});

const resolvePostLoginPath = (
  redirect: string | null,
  userInfo?: API.CurrentUser & {
    role?: string;
    bizLine?: string;
    orgId?: number;
    allowedProjects?: string[];
  },
): string => {
  const safe = getSafeRedirectUrl(redirect);
  if (!safe || safe === '/' || safe.startsWith('/user/login')) {
    return '/dashboard/workplace';
  }
  const role = userInfo?.role || userInfo?.access || '';
  if (role === 'admin') {
    return safe;
  }
  const isInternalBizLead =
    role === 'biz_lead' &&
    userInfo?.bizLine !== 'quark_supplier' &&
    Number(userInfo?.orgId || 0) <= 1;
  if (
    safe.startsWith('/admin') ||
    safe.startsWith('/tech') ||
    (safe.startsWith('/datacenter') && !isInternalBizLead)
  ) {
    return '/dashboard/workplace';
  }
  const allowed = Array.isArray(userInfo?.allowedProjects)
    ? userInfo.allowedProjects
    : userInfo?.bizLine
      ? [
          userInfo.bizLine === 'quark_supplier'
            ? 'quark_account'
            : userInfo.bizLine,
        ]
      : [];
  if (safe.startsWith('/suppliers/overview')) {
    return '/suppliers/orgs';
  }
  if (
    /^\/rules\/(databank|distribution|history|dedup-check|library|templates)/.test(
      safe,
    ) &&
    !allowed.includes('quark_account')
  ) {
    return '/rules/config';
  }
  if (
    safe.startsWith('/ali/quark/distribution') &&
    !allowed.includes('quark_account')
  ) {
    return '/dashboard/workplace';
  }
  if (safe.startsWith('/ali') && !allowed.includes('quark_account')) {
    return '/dashboard/workplace';
  }
  if (safe.startsWith('/meituan') && !allowed.includes('meituan_novel')) {
    return '/dashboard/workplace';
  }
  if (safe.startsWith('/jd/graphic') && !allowed.includes('jd_graphic')) {
    return '/dashboard/workplace';
  }
  if (safe.startsWith('/jd/video') && !allowed.includes('jd_video')) {
    return '/dashboard/workplace';
  }
  return safe;
};

const Login: React.FC = () => {
  const [userLoginState, setUserLoginState] = useState<API.LoginResult>({});
  const [submitting, setSubmitting] = useState(false);
  const { initialState, setInitialState } = useModel('@@initialState');
  const queryClient = useQueryClient();
  const { styles } = useStyles();
  const { message } = App.useApp();

  const fetchUserInfo = async (): Promise<API.CurrentUser | undefined> => {
    const userInfo = await initialState?.fetchUserInfo?.();
    if (userInfo) {
      flushSync(() => {
        setInitialState((s) => ({
          ...s,
          currentUser: userInfo,
        }));
      });
    }
    return userInfo;
  };

  const handleSubmit = async (values: API.LoginParams) => {
    setSubmitting(true);
    try {
      const msg = (await login({
        ...values,
        type: 'account',
      })) as API.LoginResult & {
        token?: string;
      };
      if (msg.status === 'ok') {
        if (msg.token) {
          setAuthToken(msg.token, values.autoLogin !== false);
        }
        Modal.destroyAll();
        clearWorkspaceTabsStorage();
        queryClient.clear();
        const userInfo = await fetchUserInfo();
        message.success('登录成功！');
        const urlParams = new URL(window.location.href).searchParams;
        const targetPath = resolvePostLoginPath(
          urlParams.get('redirect'),
          userInfo,
        );
        history.replace(targetPath);
        return;
      }
      setUserLoginState(msg);
    } catch {
      message.error('登录失败，请重试！');
    } finally {
      setSubmitting(false);
    }
  };

  return (
    <div className={styles.container}>
      <Helmet>
        <title>{`登录 - ${Settings.title}`}</title>
      </Helmet>

      <div className={styles.panel}>
        {/* 居中品牌头部 */}
        <div className={styles.header}>
          <div className={styles.brandRow}>
            <img
              alt="贝壳AIGC内容管理平台"
              src="/logo.png"
              className={styles.logo}
            />
            <span className={styles.title}>贝壳AIGC内容管理平台</span>
          </div>
          <div className={styles.subTitle}>
            AIGC 数字内容生产与三方渠道标准化分发网关
          </div>
        </div>

        {userLoginState.status === 'error' && (
          <Alert
            style={{ marginBottom: 20, borderRadius: 8 }}
            title="账号或密码错误，请重新输入"
            type="error"
            showIcon
          />
        )}

        <Form<API.LoginParams>
          size="large"
          initialValues={{ autoLogin: true }}
          onFinish={handleSubmit}
        >
          <Form.Item
            name="username"
            rules={[{ required: true, message: '请输入账号！' }]}
          >
            <Input
              className={styles.input}
              prefix={<UserOutlined style={{ color: 'rgba(0,0,0,0.42)' }} />}
              placeholder="请输入账号"
              autoComplete="username"
            />
          </Form.Item>

          <Form.Item
            name="password"
            rules={[{ required: true, message: '请输入密码！' }]}
          >
            <Input.Password
              className={styles.input}
              prefix={<LockOutlined style={{ color: 'rgba(0,0,0,0.42)' }} />}
              placeholder="请输入密码"
              autoComplete="current-password"
            />
          </Form.Item>

          <div className={styles.helperRow}>
            <Form.Item name="autoLogin" valuePropName="checked" noStyle>
              <Checkbox>自动登录</Checkbox>
            </Form.Item>
          </div>

          <Form.Item style={{ marginBottom: 0 }}>
            <Button
              type="primary"
              htmlType="submit"
              block
              loading={submitting}
              className={styles.submitBtn}
            >
              登录
            </Button>
          </Form.Item>
        </Form>
      </div>
    </div>
  );
};

export default Login;
