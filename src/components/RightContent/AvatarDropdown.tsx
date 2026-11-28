import {
  KeyOutlined,
  LogoutOutlined,
  SettingOutlined,
  TeamOutlined,
  UserOutlined,
} from '@ant-design/icons';
import { useQueryClient } from '@tanstack/react-query';
import { history, useModel } from '@umijs/max';
import type { MenuProps } from 'antd';
import { Modal, Spin } from 'antd';
import React, { startTransition, useEffect, useRef, useState } from 'react';
import { clearWorkspaceTabsStorage } from '@/components/WorkspaceTabs';
import { registerAuthExpiredCleaner, setAuthToken } from '@/requestErrorConfig';
import { outLogin } from '@/services/ant-design-pro/api';
import HeaderDropdown from '../HeaderDropdown';
import {
  type AccountModalTab,
  AccountProfileModal,
} from './AccountProfileModal';

type GlobalHeaderRightProps = {
  children?: React.ReactNode;
};

const loginOut = async () => {
  try {
    await outLogin();
  } catch {
    // 忽略登出异常
  }
  setAuthToken('');
  Modal.destroyAll();
  clearWorkspaceTabsStorage();
  if (window.location.pathname !== '/user/login') {
    history.replace('/user/login');
  }
};

export const AvatarDropdown: React.FC<GlobalHeaderRightProps> = ({
  children,
}) => {
  const { initialState, setInitialState } = useModel('@@initialState');
  const queryClient = useQueryClient();
  const [modalOpen, setModalOpen] = useState(false);
  const [modalTab, setModalTab] = useState<AccountModalTab>('overview');
  const pwdPromptedRef = useRef(false);

  useEffect(
    () =>
      registerAuthExpiredCleaner(() => {
        queryClient.clear();
        startTransition(() => {
          setInitialState((s) => ({ ...s, currentUser: undefined }));
        });
      }),
    [queryClient, setInitialState],
  );

  useEffect(() => {
    const cu = initialState?.currentUser;
    if (cu?.mustChangePwd && !pwdPromptedRef.current) {
      pwdPromptedRef.current = true;
      setModalTab('security');
      setModalOpen(true);
    }
  }, [initialState?.currentUser]);

  if (!initialState?.currentUser) {
    return <Spin size="small" />;
  }

  const { currentUser } = initialState;

  const menuItems: MenuProps['items'] = [
    {
      key: 'overview',
      icon: <UserOutlined />,
      label: '个人中心',
    },
    {
      key: 'profile',
      icon: <SettingOutlined />,
      label: '个人设置',
    },
    {
      key: 'security',
      icon: <KeyOutlined />,
      label: '修改密码',
    },
    ...(currentUser.access === 'admin'
      ? [
          {
            key: 'admin-users',
            icon: <TeamOutlined />,
            label: '团队账号管理',
          },
        ]
      : []),
    {
      type: 'divider' as const,
    },
    {
      key: 'logout',
      icon: <LogoutOutlined />,
      label: '退出登录',
    },
  ];

  const onMenuClick: MenuProps['onClick'] = (event) => {
    const { key } = event;
    if (key === 'logout') {
      setModalOpen(false);
      Modal.destroyAll();
      clearWorkspaceTabsStorage();
      queryClient.clear();
      startTransition(() => {
        setInitialState((s) => ({ ...s, currentUser: undefined }));
      });
      void loginOut();
      return;
    }
    if (key === 'admin-users') {
      history.push('/admin/users');
      return;
    }
    setModalTab(key as AccountModalTab);
    setModalOpen(true);
  };

  return (
    <>
      <HeaderDropdown
        placement="bottomRight"
        menu={{
          selectedKeys: [],
          onClick: onMenuClick,
          items: menuItems,
        }}
        arrow
      >
        {children}
      </HeaderDropdown>
      <AccountProfileModal
        open={modalOpen}
        initialTab={modalTab}
        onClose={() => setModalOpen(false)}
      />
    </>
  );
};
