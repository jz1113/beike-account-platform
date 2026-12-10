import { useQueryClient } from '@tanstack/react-query';
import { useModel } from '@umijs/max';
import { Dropdown, Modal, Spin } from 'antd';
import React, { startTransition, useEffect, useRef, useState } from 'react';
import { useUnifiedTheme } from '@/hooks/useUnifiedTheme';
import {
  clearSensitiveLocalStorage,
  registerAuthExpiredCleaner,
  resolveUnifiedRootUrl,
  setAuthToken,
} from '@/requestErrorConfig';
import { outLogin } from '@/services/ant-design-pro/api';
import { fetchManageUser } from '@/services/manageSession';
import { clearUnifiedSessionSnapshot } from '@/utils/sessionSnapshot';
import { isExternalSupplier } from '@/utils/supplier';
import { clearWorkspaceTabsStorage } from '@/utils/workspaceTabStorage';
import type { AccountModalTab } from './AccountProfileModal';
import { ManageAccountCard } from './ManageAccountCard';

const AccountProfileModal = React.lazy(async () => ({
  default: (await import('./AccountProfileModal')).AccountProfileModal,
}));

type GlobalHeaderRightProps = {
  children?: React.ReactNode;
};

export const AvatarDropdown: React.FC<GlobalHeaderRightProps> = ({
  children,
}) => {
  const { initialState, setInitialState } = useModel('@@initialState');
  const queryClient = useQueryClient();
  const { isDark, toggleTheme } = useUnifiedTheme();
  const [dropdownOpen, setDropdownOpen] = useState(false);
  const [modalOpen, setModalOpen] = useState(false);
  const [modalTab, setModalTab] = useState<AccountModalTab>('usage');
  const currentUser = initialState?.currentUser;
  useEffect(() => {
    if (!currentUser) return;
    let mounted = true;
    let checking = false;
    async function checkVisibleSession() {
      if (document.visibilityState !== 'visible' || checking) return;
      checking = true;
      try {
        const fresh = await fetchManageUser();
        if (!mounted || !fresh) return;
        if (currentUser?.userid !== fresh.userid) {
          queryClient.clear();
          window.location.reload();
        } else if (JSON.stringify(fresh) !== JSON.stringify(currentUser)) {
          queryClient.clear();
          setInitialState((state) => ({ ...state, currentUser: fresh }));
        }
      } catch {
        // 暂时断网时保留当前登录态，由请求层处理后续请求。
      } finally {
        checking = false;
      }
    }
    document.addEventListener('visibilitychange', checkVisibleSession);
    return () => {
      mounted = false;
      document.removeEventListener('visibilitychange', checkVisibleSession);
    };
  }, [currentUser, queryClient, setInitialState]);
  const pwdPromptedRef = useRef(false);
  // 从浏览器往返缓存恢复时，重新校验 Cookie 对应账号再挂载业务页面。
  useEffect(() => {
    const checkRestoredSession = (event: PageTransitionEvent) => {
      if (event.persisted) window.location.reload();
    };
    window.addEventListener('pageshow', checkRestoredSession);
    return () => window.removeEventListener('pageshow', checkRestoredSession);
  }, []);

  useEffect(
    () =>
      registerAuthExpiredCleaner(() => {
        clearUnifiedSessionSnapshot();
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

  const cu = initialState?.currentUser as
    | (API.CurrentUser & {
        role?: string;
        bizLine?: string;
        orgId?: number;
        yuntuEnabled?: boolean;
        aiAvailablePoints?: number;
      })
    | undefined;
  const avail = Number(cu?.aiAvailablePoints || 0);
  const pointsText = Number.isInteger(avail)
    ? `${avail} 积分`
    : `${avail.toFixed(1)} 积分`;
  const uidText = String(cu?.userid || '').replace(/^ent_(?:u_)?/, '') || '-';
  const isSupplier = isExternalSupplier(cu);

  const handleLogout = async () => {
    try {
      await outLogin();
    } catch {
      // 请求层展示失败原因；保留当前会话以便重试退出。
      return;
    }
    setAuthToken('');
    clearSensitiveLocalStorage();
    setDropdownOpen(false);
    setModalOpen(false);
    Modal.destroyAll();
    clearWorkspaceTabsStorage();
    clearUnifiedSessionSnapshot();
    queryClient.clear();
    startTransition(() => {
      setInitialState((s) => ({ ...s, currentUser: undefined }));
    });
    window.location.replace(resolveUnifiedRootUrl('/'));
  };

  return (
    <>
      <Dropdown
        open={dropdownOpen}
        onOpenChange={setDropdownOpen}
        trigger={['click']}
        placement="bottomRight"
        popupRender={() => (
          <ManageAccountCard
            displayName={cu?.name || '运营用户'}
            uidText={uidText}
            avatarSrc={cu?.avatar}
            role={cu?.role}
            isSupplier={isSupplier}
            yuntuEnabled={cu?.yuntuEnabled}
            pointsText={pointsText}
            isDark={isDark}
            onOpenModal={(tab) => {
              setDropdownOpen(false);
              setModalTab(tab);
              setModalOpen(true);
            }}
            onToggleTheme={toggleTheme}
            onLogout={handleLogout}
          />
        )}
      >
        {children}
      </Dropdown>
      {modalOpen && (
        <React.Suspense fallback={null}>
          <AccountProfileModal
            open
            initialTab={modalTab}
            onClose={() => setModalOpen(false)}
          />
        </React.Suspense>
      )}
    </>
  );
};
