import {
  CheckOutlined,
  CopyOutlined,
  LogoutOutlined,
  RightOutlined,
} from '@ant-design/icons';
import { Button, Divider, Flex, Typography, theme } from 'antd';
import React, { useEffect, useRef, useState } from 'react';
import type { AccountModalTab } from './AccountProfileModal';

const { Text } = Typography;

const MoonSmallIcon: React.FC = () => (
  <svg
    width={15}
    height={15}
    viewBox="0 0 24 24"
    fill="none"
    stroke="currentColor"
    strokeWidth={2}
    strokeLinecap="round"
    strokeLinejoin="round"
    aria-hidden="true"
  >
    <path d="M12 3a6 6 0 0 0 9 9 9 9 0 1 1-9-9Z" />
  </svg>
);

const SunSmallIcon: React.FC = () => (
  <svg
    width={15}
    height={15}
    viewBox="0 0 24 24"
    fill="none"
    stroke="#f59e0b"
    strokeWidth={2}
    strokeLinecap="round"
    strokeLinejoin="round"
    aria-hidden="true"
  >
    <circle cx="12" cy="12" r="4" />
    <path d="M12 2v2M12 20v2M4.93 4.93l1.41 1.41M17.66 17.66l1.41 1.41M2 12h2M20 12h2M6.34 17.66l-1.41 1.41M19.07 4.93l-1.41 1.41" />
  </svg>
);

const ROLE_LABEL: Record<string, string> = {
  admin: '超级管理员',
  biz_lead: '业务负责人',
  biz_auditor: '审核运营',
  biz_uploader: '提报专员',
};

export interface ManageAccountCardProps {
  displayName: string;
  uidText: string;
  avatarSrc?: string;
  role?: string;
  isSupplier?: boolean;
  yuntuEnabled?: boolean;
  pointsText: string;
  isDark: boolean;
  onOpenModal: (tab: AccountModalTab) => void;
  onToggleTheme: () => void;
  onLogout: () => void;
}

export const ManageAccountCard: React.FC<ManageAccountCardProps> = ({
  displayName,
  uidText,
  avatarSrc,
  role,
  isSupplier,
  yuntuEnabled,
  pointsText,
  isDark,
  onOpenModal,
  onToggleTheme,
  onLogout,
}) => {
  const { token } = theme.useToken();
  const [copiedUid, setCopiedUid] = useState(false);
  const copyTimerRef = useRef<number | null>(null);

  useEffect(() => {
    return () => {
      if (copyTimerRef.current !== null) {
        window.clearTimeout(copyTimerRef.current);
      }
    };
  }, []);

  const roleText =
    isSupplier && !ROLE_LABEL[role || '']
      ? '合作供应商'
      : ROLE_LABEL[role || ''] || '平台成员';

  const handleCopyUid = () => {
    if (!uidText || uidText === '-') return;
    if (typeof navigator !== 'undefined' && navigator.clipboard?.writeText) {
      void navigator.clipboard.writeText(uidText).catch(() => {});
    }
    setCopiedUid(true);
    if (copyTimerRef.current !== null) {
      window.clearTimeout(copyTimerRef.current);
    }
    copyTimerRef.current = window.setTimeout(() => {
      copyTimerRef.current = null;
      setCopiedUid(false);
    }, 1600);
  };

  const rowStyle: React.CSSProperties = {
    display: 'flex',
    alignItems: 'center',
    justifyContent: 'space-between',
    width: '100%',
    height: 40,
    padding: '0 10px',
    border: 'none',
    borderRadius: 10,
    background: 'transparent',
    color: token.colorText,
    fontSize: 14,
    fontWeight: 500,
    cursor: 'pointer',
    transition: 'background-color 0.14s ease',
  };

  return (
    <div
      style={{
        width: 'clamp(348px, 22vw, 364px)',
        padding: 15,
        borderRadius: 20,
        background: isDark ? '#1f2024' : '#ffffff',
        border: `1px solid ${isDark ? 'rgba(255,255,255,0.1)' : 'rgba(226,232,240,0.95)'}`,
        boxShadow: isDark
          ? '0 24px 60px -12px rgba(0,0,0,0.72)'
          : '0 20px 50px -12px rgba(15,23,42,0.18)',
      }}
    >
      {/* 顶部身份区：第一行 昵称 + 角色徽章，第二行 独立单行 UID 复制，右侧 个人中心 */}
      <Flex
        align="center"
        justify="space-between"
        gap={12}
        style={{ padding: '2px 4px 14px' }}
      >
        <Flex align="center" gap={12} style={{ minWidth: 0, flex: 1 }}>
          <div
            style={{
              width: 44,
              height: 44,
              borderRadius: '50%',
              overflow: 'hidden',
              flexShrink: 0,
              border: `1px solid ${token.colorBorderSecondary}`,
              background: isDark ? '#18181b' : '#ffffff',
              display: 'flex',
              alignItems: 'center',
              justifyContent: 'center',
              fontWeight: 600,
              fontSize: 16,
            }}
          >
            {avatarSrc ? (
              <img
                src={avatarSrc}
                alt=""
                style={{ width: '100%', height: '100%', objectFit: 'cover' }}
              />
            ) : (
              displayName.slice(0, 1)
            )}
          </div>
          <div style={{ minWidth: 0, flex: 1 }}>
            <Flex align="center" gap={8}>
              <span
                style={{
                  fontSize: 16,
                  fontWeight: 600,
                  lineHeight: 1.35,
                  color: token.colorTextHeading,
                  overflow: 'hidden',
                  textOverflow: 'ellipsis',
                  whiteSpace: 'nowrap',
                }}
              >
                {displayName}
              </span>
              <span
                style={{
                  padding: '1px 8px',
                  borderRadius: 6,
                  background: isDark ? 'rgba(59,130,246,0.16)' : '#eff6ff',
                  color: isDark ? '#93c5fd' : '#1d4ed8',
                  fontSize: 11.5,
                  fontWeight: 500,
                  lineHeight: '16px',
                  whiteSpace: 'nowrap',
                  flexShrink: 0,
                }}
              >
                {roleText}
              </span>
            </Flex>
            <div style={{ marginTop: 4 }}>
              <button
                type="button"
                onClick={handleCopyUid}
                title="点击复制 UID"
                style={{
                  display: 'inline-flex',
                  alignItems: 'center',
                  gap: 6,
                  padding: '2px 6px',
                  marginLeft: -6,
                  border: 'none',
                  borderRadius: 6,
                  background: 'transparent',
                  color: token.colorTextSecondary,
                  fontSize: 12.5,
                  whiteSpace: 'nowrap',
                  cursor: 'pointer',
                }}
              >
                <span style={{ fontVariantNumeric: 'tabular-nums' }}>
                  UID {uidText}
                </span>
                {copiedUid ? (
                  <CheckOutlined style={{ fontSize: 12, color: '#10b981' }} />
                ) : (
                  <CopyOutlined style={{ fontSize: 12, opacity: 0.75 }} />
                )}
              </button>
            </div>
          </div>
        </Flex>
        <Button
          type="text"
          size="small"
          onClick={() => onOpenModal('overview')}
          style={{
            color: token.colorTextSecondary,
            fontSize: 13,
            fontWeight: 500,
            paddingInline: 8,
            flexShrink: 0,
            whiteSpace: 'nowrap',
            alignSelf: 'center',
          }}
        >
          个人中心 <RightOutlined style={{ fontSize: 11 }} />
        </Button>
      </Flex>

      {/* 内嵌创作算力卡片 */}
      {yuntuEnabled !== false && (
        <div
          style={{
            marginBottom: 10,
            padding: 13,
            borderRadius: 14,
            background: isDark ? 'rgba(255,255,255,0.055)' : '#f1f5f9',
            border: `1px solid ${isDark ? 'rgba(255,255,255,0.06)' : 'rgba(226,232,240,0.85)'}`,
          }}
        >
          <Flex align="baseline" gap={8}>
            <Text
              style={{
                fontSize: 13.5,
                fontWeight: 500,
                color: token.colorTextSecondary,
              }}
            >
              创作算力
            </Text>
            <Text
              strong
              style={{
                fontSize: 16.5,
                fontVariantNumeric: 'tabular-nums',
                color: token.colorTextHeading,
              }}
            >
              {pointsText}
            </Text>
          </Flex>
          <Flex
            align="center"
            justify="space-between"
            gap={8}
            style={{ marginTop: 10 }}
          >
            <Text style={{ fontSize: 12.5, color: token.colorTextSecondary }}>
              企业统配算力 · 实时结算
            </Text>
            <button
              type="button"
              onClick={() => onOpenModal('usage')}
              style={{
                height: 30,
                padding: '0 12px',
                borderRadius: 9,
                border: 'none',
                background: isDark ? '#ffffff' : '#0f172a',
                color: isDark ? '#0f172a' : '#ffffff',
                fontSize: 12.5,
                fontWeight: 600,
                cursor: 'pointer',
              }}
            >
              调用明细
            </button>
          </Flex>
        </div>
      )}

      {/* 极简底部操作区：深浅模式 + 退出登录 */}
      <button
        type="button"
        style={rowStyle}
        onClick={onToggleTheme}
        onMouseEnter={(e) => {
          e.currentTarget.style.background = isDark
            ? 'rgba(255,255,255,0.07)'
            : 'rgba(15,23,42,0.045)';
        }}
        onMouseLeave={(e) => {
          e.currentTarget.style.background = 'transparent';
        }}
      >
        <Flex align="center" gap={10}>
          {isDark ? <SunSmallIcon /> : <MoonSmallIcon />}
          <span>{isDark ? '切换为浅色模式' : '切换为深色模式'}</span>
        </Flex>
        <Flex
          align="center"
          gap={6}
          style={{ fontSize: 12, color: token.colorTextQuaternary }}
        >
          <span>{isDark ? '深色' : '浅色'}</span>
          <RightOutlined style={{ fontSize: 11 }} />
        </Flex>
      </button>

      <Divider style={{ margin: '8px 0' }} />

      <button
        type="button"
        style={{
          ...rowStyle,
          color: '#e11d48',
        }}
        onClick={onLogout}
        onMouseEnter={(e) => {
          e.currentTarget.style.background = isDark
            ? 'rgba(244,63,94,0.14)'
            : 'rgba(244,63,94,0.08)';
        }}
        onMouseLeave={(e) => {
          e.currentTarget.style.background = 'transparent';
        }}
      >
        <Flex align="center" gap={10}>
          <LogoutOutlined style={{ fontSize: 15 }} />
          <span>退出登录</span>
        </Flex>
      </button>
    </div>
  );
};
