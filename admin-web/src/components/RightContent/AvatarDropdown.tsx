import { useQueryClient } from '@tanstack/react-query';
import { useModel } from '@umijs/max';
import { Dropdown, Modal, Spin } from 'antd';
import React, { startTransition, useEffect, useRef, useState } from 'react';
import { clearWorkspaceTabsStorage } from '@/components/WorkspaceTabs';
import { useUnifiedTheme } from '@/hooks/useUnifiedTheme';
import {
  registerAuthExpiredCleaner,
  resolveUnifiedRootUrl,
  setAuthToken,
} from '@/requestErrorConfig';
import { outLogin } from '@/services/ant-design-pro/api';
import { clearUnifiedSessionSnapshot } from '@/utils/sessionSnapshot';
import {
  type AccountModalTab,
  AccountProfileModal,
} from './AccountProfileModal';
import { ManageAccountCard } from './ManageAccountCard';

type GlobalHeaderRightProps = {
  children?: React.ReactNode;
};

export const OPEN_MANAGE_ACCOUNT_EVENT = 'beike:open-manage-account';

export function openManageAccountModal(tab: AccountModalTab = 'usage') {
  if (typeof window === 'undefined') return;
  window.dispatchEvent(
    new CustomEvent<{ tab: AccountModalTab }>(OPEN_MANAGE_ACCOUNT_EVENT, {
      detail: { tab },
    }),
  );
}

const loginOut = async () => {
  try {
    await outLogin();
  } catch {
    // 忽略登出异常
  }
  setAuthToken('');
  clearUnifiedSessionSnapshot();
  Modal.destroyAll();
  clearWorkspaceTabsStorage();
  if (typeof window !== 'undefined') {
    window.location.replace(resolveUnifiedRootUrl('/'));
  }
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
  const pwdPromptedRef = useRef(false);
  const snapshotSyncedRef = useRef(false);

  // 快照秒开后，后台静默向服务端校准最新用户权限与积分；仅当核心展示或权限字段有实质变化时才刷新 initialState
  useEffect(() => {
    const stateAny = initialState as
      | (typeof initialState & { hydratedFromSnapshot?: boolean })
      | undefined;
    if (
      stateAny?.hydratedFromSnapshot &&
      !snapshotSyncedRef.current &&
      initialState?.fetchUserInfo
    ) {
      snapshotSyncedRef.current = true;
      void initialState.fetchUserInfo().then((fresh) => {
        if (!fresh) return;
        const prevUser = initialState.currentUser as
          | (API.CurrentUser & Record<string, unknown>)
          | undefined;
        const freshRec = fresh as API.CurrentUser & Record<string, unknown>;
        const buildUserSig = (
          u?: (API.CurrentUser & Record<string, unknown>) | undefined,
        ) =>
          JSON.stringify([
            u?.userid ?? '',
            u?.name ?? '',
            u?.avatar ?? '',
            u?.role ?? '',
            u?.bizLine ?? '',
            u?.deptCode ?? '',
            u?.orgId ?? 0,
            Boolean(u?.isSupplier),
            Boolean(u?.yuntuEnabled),
            Boolean(u?.mustChangePwd),
            Number(u?.aiAvailablePoints ?? 0),
            Array.isArray(u?.allowedProjects) ? u.allowedProjects : [],
            Array.isArray(u?.aiEnabledProjects) ? u.aiEnabledProjects : [],
          ]);
        if (buildUserSig(prevUser) === buildUserSig(freshRec)) {
          return;
        }
        startTransition(() => {
          setInitialState((s) => ({
            ...s,
            currentUser: fresh,
            hydratedFromSnapshot: false,
          }));
        });
      });
    }
  }, [initialState, setInitialState]);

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

  useEffect(() => {
    const handleOpen = (event: Event) => {
      const detail = (event as CustomEvent<{ tab?: AccountModalTab }>).detail;
      setModalTab(detail?.tab || 'usage');
      setModalOpen(true);
    };
    window.addEventListener(OPEN_MANAGE_ACCOUNT_EVENT, handleOpen);
    return () =>
      window.removeEventListener(OPEN_MANAGE_ACCOUNT_EVENT, handleOpen);
  }, []);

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
  const isSupplier = Boolean(
    cu &&
      cu.role !== 'admin' &&
      (cu.bizLine === 'quark_supplier' || Number(cu.orgId || 0) > 1),
  );

  const handleLogout = () => {
    setDropdownOpen(false);
    setModalOpen(false);
    Modal.destroyAll();
    clearWorkspaceTabsStorage();
    clearUnifiedSessionSnapshot();
    queryClient.clear();
    startTransition(() => {
      setInitialState((s) => ({ ...s, currentUser: undefined }));
    });
    void loginOut();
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
      <AccountProfileModal
        open={modalOpen}
        initialTab={modalTab}
        onClose={() => setModalOpen(false)}
      />
    </>
  );
};
