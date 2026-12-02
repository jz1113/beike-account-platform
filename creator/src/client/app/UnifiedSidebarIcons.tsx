import { useId, type ReactNode } from 'react';

interface IconProps {
  active?: boolean;
  className?: string;
}

/** 贝壳AGI 品牌高清矢量标志（五瓣珊瑚红云贝外廓 + 斜置胶囊点 + 琥珀金对称中空双弧核，无位图白边与缩放发虚）。 */
export function BrandShellMark({ className = 'h-[28px] w-[28px]' }: { className?: string }) {
  const uid = useId().replace(/:/g, '');
  const shellGradId = `beike-shell-grad-${uid}`;
  const coreTopGradId = `beike-core-top-grad-${uid}`;
  const coreBotGradId = `beike-core-bot-grad-${uid}`;
  return (
    <svg viewBox="24 24 464 464" fill="none" aria-hidden="true" className={className}>
      <defs>
        <linearGradient id={shellGradId} x1="56" y1="108" x2="452" y2="404" gradientUnits="userSpaceOnUse">
          <stop offset="0%" stopColor="#FF4D42" />
          <stop offset="55%" stopColor="#EC3030" />
          <stop offset="100%" stopColor="#D61F1F" />
        </linearGradient>
        <linearGradient id={coreTopGradId} x1="216" y1="240" x2="306" y2="160" gradientUnits="userSpaceOnUse">
          <stop offset="0%" stopColor="#DE5B24" />
          <stop offset="52%" stopColor="#EC8B26" />
          <stop offset="100%" stopColor="#F6D027" />
        </linearGradient>
        <linearGradient id={coreBotGradId} x1="216" y1="328" x2="306" y2="248" gradientUnits="userSpaceOnUse">
          <stop offset="0%" stopColor="#F6D027" />
          <stop offset="48%" stopColor="#EC8B26" />
          <stop offset="100%" stopColor="#DE5B24" />
        </linearGradient>
      </defs>
      <path
        d="M 380 363.8 L 254 410.5 Q 232 418 225 396 L 221 378 Q 219 369.5 208 368.5 L 102 358 C 43.3 350.8 44 274.9 89 251 C 87.1 214.9 99.4 156.8 158 160 C 178 113.4 224.6 98.1 269 119 C 311.6 77.3 354.6 112.5 386 145 C 431.5 131.4 479.6 190.6 440 233 L 410 265"
        stroke={`url(#${shellGradId})`}
        strokeWidth="34"
        strokeLinecap="round"
        strokeLinejoin="round"
      />
      <path
        d="M 363 315 L 373 304.5"
        stroke={`url(#${shellGradId})`}
        strokeWidth="32.5"
        strokeLinecap="round"
      />
      <path
        d="M 306 154 A 90 90 0 0 0 216 244 H 261 A 45 45 0 0 1 306 199 Z"
        fill={`url(#${coreTopGradId})`}
      />
      <path
        d="M 216 334 A 90 90 0 0 0 306 244 H 261 A 45 45 0 0 1 216 289 Z"
        fill={`url(#${coreBotGradId})`}
      />
    </svg>
  );
}

/** 顶部侧栏收起/展开胶囊框图标。 */
export function SidebarToggleIcon({ className = 'h-[18px] w-[18px]' }: { className?: string }) {
  return (
    <svg
      viewBox="0 0 24 24"
      fill="none"
      stroke="currentColor"
      strokeWidth={1.85}
      strokeLinecap="round"
      strokeLinejoin="round"
      aria-hidden="true"
      className={className}
    >
      <rect x="3" y="4.5" width="18" height="15" rx="4" />
      <line x1="8.8" y1="7.5" x2="8.8" y2="16.5" />
    </svg>
  );
}

/** 创作 · 双层高光四芒星图标（对标图3，选中态柔和填充不沉闷）。 */
export function CreateStarIcon({ active = false, className = 'h-[20px] w-[20px]' }: IconProps) {
  return (
    <svg
      viewBox="0 0 24 24"
      fill="none"
      stroke="currentColor"
      strokeWidth={1.9}
      strokeLinecap="round"
      strokeLinejoin="round"
      aria-hidden="true"
      className={className}
    >
      <path
        d="M12 3.1C13.65 7.95 16.05 10.35 20.9 12C16.05 13.65 13.65 16.05 12 20.9C10.35 16.05 7.95 13.65 3.1 12C7.95 10.35 10.35 7.95 12 3.1Z"
        fill={active ? 'currentColor' : 'none'}
        fillOpacity={active ? 0.16 : 0}
      />
      <circle cx="12" cy="12" r={active ? 1.55 : 0} fill="currentColor" stroke="none" />
    </svg>
  );
}

/** 画布 · 四角锚点连线画布框图标（对标图3第2个红框符号）。 */
export function CanvasNodesIcon({ className = 'h-[20px] w-[20px]' }: IconProps) {
  return (
    <svg
      viewBox="0 0 24 24"
      fill="none"
      stroke="currentColor"
      strokeWidth={1.85}
      strokeLinecap="round"
      strokeLinejoin="round"
      aria-hidden="true"
      className={className}
    >
      <rect x="3.5" y="3.5" width="3.6" height="3.6" rx="1" />
      <rect x="16.9" y="3.5" width="3.6" height="3.6" rx="1" />
      <rect x="3.5" y="16.9" width="3.6" height="3.6" rx="1" />
      <rect x="16.9" y="16.9" width="3.6" height="3.6" rx="1" />
      <path d="M7.1 5.3h9.8" />
      <path d="M7.1 18.7h9.8" />
      <path d="M5.3 7.1v9.8" />
      <path d="M18.7 7.1v9.8" />
    </svg>
  );
}

/** 技能 · 2×2 AI 工具微模块矩阵图标（与 AssistantSkillIcon 完全同源，对标图3第3个红框）。 */
export function SkillWandIcon({ className = 'h-[20px] w-[20px]' }: IconProps) {
  return (
    <svg
      viewBox="0 0 24 24"
      fill="none"
      stroke="currentColor"
      strokeWidth={1.85}
      strokeLinecap="round"
      strokeLinejoin="round"
      aria-hidden="true"
      className={className}
    >
      <circle cx="7" cy="7" r="3" />
      <path
        d="M17 3.3C17.65 5.45 18.55 6.35 20.7 7C18.55 7.65 17.65 8.55 17 10.7C16.35 8.55 15.45 7.65 13.3 7C15.45 6.35 16.35 5.45 17 3.3Z"
        fill="currentColor"
        stroke="none"
      />
      <rect x="3.9" y="13.9" width="6.2" height="6.2" rx="2" />
      <rect x="13.9" y="13.9" width="6.2" height="6.2" rx="2" />
    </svg>
  );
}

/** 资产 · 圆润分层文件夹图标（对标图3第4个红框）。 */
export function AssetsFolderIcon({ className = 'h-[20px] w-[20px]' }: IconProps) {
  return (
    <svg
      viewBox="0 0 24 24"
      fill="none"
      stroke="currentColor"
      strokeWidth={1.85}
      strokeLinecap="round"
      strokeLinejoin="round"
      aria-hidden="true"
      className={className}
    >
      <path d="M3.5 7.2A2.4 2.4 0 0 1 5.9 4.8h3.45a2 2 0 0 1 1.52.7l1.06 1.24a1.6 1.6 0 0 0 1.22.56h4.95A2.4 2.4 0 0 1 20.5 9.7v7.9A2.4 2.4 0 0 1 18.1 20H5.9A2.4 2.4 0 0 1 3.5 17.6V7.2Z" />
      <path d="M3.7 10.5h16.6" />
    </svg>
  );
}

/** 工作台 · Bento 三窗格指挥舱看板图标。 */
export function WorkplaceGridIcon({ className = 'h-[20px] w-[20px]' }: IconProps) {
  return (
    <svg
      viewBox="0 0 24 24"
      fill="none"
      stroke="currentColor"
      strokeWidth={1.85}
      strokeLinecap="round"
      strokeLinejoin="round"
      aria-hidden="true"
      className={className}
    >
      <rect x="3.4" y="3.6" width="7.4" height="16.8" rx="2.3" />
      <path d="M5.6 7.4h3" />
      <rect x="13.2" y="3.6" width="7.4" height="7.3" rx="2.2" />
      <rect x="13.2" y="13.1" width="7.4" height="7.3" rx="2.2" />
    </svg>
  );
}

/** 平台业务 · 等轴测三层业务矩阵叠层图标。 */
export function PlatformBizIcon({ className = 'h-[20px] w-[20px]' }: IconProps) {
  return (
    <svg
      viewBox="0 0 24 24"
      fill="none"
      stroke="currentColor"
      strokeWidth={1.85}
      strokeLinecap="round"
      strokeLinejoin="round"
      aria-hidden="true"
      className={className}
    >
      <path d="M12 3.2 3.8 7.6 12 12l8.2-4.4L12 3.2Z" />
      <path d="m3.8 12 8.2 4.4 8.2-4.4" />
      <path d="m3.8 16.4 8.2 4.4 8.2-4.4" />
    </svg>
  );
}

/** 业务治理 · 精密审校护盾与对勾徽标图标。 */
export function BizGovernanceIcon({ className = 'h-[20px] w-[20px]' }: IconProps) {
  return (
    <svg
      viewBox="0 0 24 24"
      fill="none"
      stroke="currentColor"
      strokeWidth={1.85}
      strokeLinecap="round"
      strokeLinejoin="round"
      aria-hidden="true"
      className={className}
    >
      <path d="M12 3.2 4.6 6.1v5.6c0 4.5 3.1 7.6 7.4 9.1 4.3-1.5 7.4-4.6 7.4-9.1V6.1L12 3.2Z" />
      <path d="m8.8 12.1 2.2 2.2 4.3-4.5" />
    </svg>
  );
}

/** 中台与系统 · 六边形算力中枢晶格图标。 */
export function SystemHubIcon({ className = 'h-[20px] w-[20px]' }: IconProps) {
  return (
    <svg
      viewBox="0 0 24 24"
      fill="none"
      stroke="currentColor"
      strokeWidth={1.85}
      strokeLinecap="round"
      strokeLinejoin="round"
      aria-hidden="true"
      className={className}
    >
      <path d="M12 2.9 19.7 7.3v9.4L12 21.1 4.3 16.7V7.3L12 2.9Z" />
      <circle cx="12" cy="12" r="2.1" />
      <path d="M12 14.1v6.8" />
      <path d="M13.8 11 19.5 7.6" />
      <path d="M10.2 11 4.5 7.6" />
    </svg>
  );
}

/** 供应商管理 / 团队管理 · 圆角双子楼宇协同图标。 */
export function SupplierBuildingIcon({ className = 'h-[18px] w-[18px]' }: IconProps) {
  return (
    <svg
      viewBox="0 0 24 24"
      fill="none"
      stroke="currentColor"
      strokeWidth={1.85}
      strokeLinecap="round"
      strokeLinejoin="round"
      aria-hidden="true"
      className={className}
    >
      <path d="M4.5 20.5V6.5a2 2 0 0 1 2-2h6a2 2 0 0 1 2 2v14" />
      <path d="M14.5 10.5h3a2 2 0 0 1 2 2v8" />
      <path d="M3 20.5h18" />
      <path d="M8 8.5h3M8 12h3M8 15.5h3" />
    </svg>
  );
}

/** 业务规则 · 精密三轨调节器图标。 */
export function RulesSlidersIcon({ className = 'h-[18px] w-[18px]' }: IconProps) {
  return (
    <svg
      viewBox="0 0 24 24"
      fill="none"
      stroke="currentColor"
      strokeWidth={1.85}
      strokeLinecap="round"
      strokeLinejoin="round"
      aria-hidden="true"
      className={className}
    >
      <line x1="4" y1="6.5" x2="11" y2="6.5" />
      <circle cx="13.5" cy="6.5" r="2.2" />
      <line x1="16" y1="6.5" x2="20" y2="6.5" />
      <line x1="4" y1="12" x2="7.5" y2="12" />
      <circle cx="10" cy="12" r="2.2" />
      <line x1="12.5" y1="12" x2="20" y2="12" />
      <line x1="4" y1="17.5" x2="12.5" y2="17.5" />
      <circle cx="15" cy="17.5" r="2.2" />
      <line x1="17.5" y1="17.5" x2="20" y2="17.5" />
    </svg>
  );
}

/** AGI中心 · 智能核心星芒芯片图标。 */
export function AgiCpuIcon({ className = 'h-[18px] w-[18px]' }: IconProps) {
  return (
    <svg
      viewBox="0 0 24 24"
      fill="none"
      stroke="currentColor"
      strokeWidth={1.85}
      strokeLinecap="round"
      strokeLinejoin="round"
      aria-hidden="true"
      className={className}
    >
      <rect x="4.5" y="4.5" width="15" height="15" rx="3.4" />
      <path
        d="M12 8.2c.65 1.9 1.9 3.15 3.8 3.8-1.9.65-3.15 1.9-3.8 3.8-.65-1.9-1.9-3.15-3.8-3.8 1.9-.65 3.15-1.9 3.8-3.8Z"
        fill="currentColor"
        stroke="none"
      />
      <path d="M9 2.5v2M15 2.5v2M9 19.5v2M15 19.5v2M2.5 9h2M2.5 15h2M19.5 9h2M19.5 15h2" />
    </svg>
  );
}

/** API · 双向接口网关终端框图标。 */
export function ApiPlugIcon({ className = 'h-[18px] w-[18px]' }: IconProps) {
  return (
    <svg
      viewBox="0 0 24 24"
      fill="none"
      stroke="currentColor"
      strokeWidth={1.85}
      strokeLinecap="round"
      strokeLinejoin="round"
      aria-hidden="true"
      className={className}
    >
      <rect x="3.5" y="5" width="17" height="14" rx="3.2" />
      <path d="m9.2 9.5-2.5 2.5 2.5 2.5" />
      <path d="m14.8 9.5 2.5 2.5-2.5 2.5" />
      <path d="m12.8 8.8-1.6 6.4" />
    </svg>
  );
}

/** 系统管理 · 安全防护盾锁图标。 */
export function AdminShieldIcon({ className = 'h-[18px] w-[18px]' }: IconProps) {
  return (
    <svg
      viewBox="0 0 24 24"
      fill="none"
      stroke="currentColor"
      strokeWidth={1.85}
      strokeLinecap="round"
      strokeLinejoin="round"
      aria-hidden="true"
      className={className}
    >
      <path d="M19.5 12.2c0 4.6-3.2 7.2-7.1 8.6a1.1 1.1 0 0 1-.8 0c-3.9-1.4-7.1-4-7.1-8.6V6.2a1 1 0 0 1 .9-.95C7.4 5.1 9.8 4 11.4 2.7a1 1 0 0 1 1.2 0c1.6 1.3 4 2.4 6 2.55a1 1 0 0 1 .9.95v6Z" />
      <circle cx="12" cy="11" r="1.6" />
      <path d="M12 12.6v2.6" />
    </svg>
  );
}

/** 创作对话 · 圆润对话气泡图标。 */
export function ChatSessionIcon({ className = 'h-[16px] w-[16px]' }: IconProps) {
  return (
    <svg
      viewBox="0 0 24 24"
      fill="none"
      stroke="currentColor"
      strokeWidth={1.85}
      strokeLinecap="round"
      strokeLinejoin="round"
      aria-hidden="true"
      className={className}
    >
      <path d="M5.2 6.5A3.2 3.2 0 0 1 8.4 3.3h7.2a3.2 3.2 0 0 1 3.2 3.2v6.6a3.2 3.2 0 0 1-3.2 3.2h-4.7l-3.9 3.3c-.5.4-1.2.05-1.2-.6v-2.7H8.4a3.2 3.2 0 0 1-3.2-3.2V6.5Z" />
      <path d="M9.5 9.8h5" />
    </svg>
  );
}

/** 新建创作对话 · 圆角画板提笔图标。 */
export function NewChatPenIcon({ className = 'h-[15px] w-[15px]' }: IconProps) {
  return (
    <svg
      viewBox="0 0 24 24"
      fill="none"
      stroke="currentColor"
      strokeWidth={1.9}
      strokeLinecap="round"
      strokeLinejoin="round"
      aria-hidden="true"
      className={className}
    >
      <path d="M12 4.5H6.5a2.5 2.5 0 0 0-2.5 2.5v10.5A2.5 2.5 0 0 0 6.5 20h10.5a2.5 2.5 0 0 0 2.5-2.5V12" />
      <path d="M16.8 3.8a1.9 1.9 0 0 1 2.7 2.7L11.8 14.2 8.5 15l.8-3.3 7.5-7.9Z" />
    </svg>
  );
}

/** 为第三方业务品牌 Logo 统一包裹亮/暗双模自适应圆角微描边底托。 */
export function BrandSquareBadge({ children }: { children: ReactNode }) {
  return (
    <span className="inline-flex h-[20px] w-[20px] shrink-0 items-center justify-center overflow-hidden rounded-[6px] bg-white/95 p-[2px] ring-1 ring-slate-200/85 shadow-[0_1px_2px_rgba(15,23,42,0.06)] dark:bg-white/[0.94] dark:ring-white/25">
      {children}
    </span>
  );
}

/** 美团小说 · 紫罗兰双页书本徽标（与管理端 BrandLogo 保持同源视觉）。 */
export function MeituanNovelBadgeIcon({ className = 'h-[18px] w-[18px]' }: { className?: string }) {
  const gradId = `beike-creator-meituan-novel-${useId().replace(/:/g, '')}`;
  return (
    <svg viewBox="0 0 24 24" fill="none" aria-hidden="true" className={className}>
      <defs>
        <linearGradient id={gradId} x1="0" y1="0" x2="24" y2="24" gradientUnits="userSpaceOnUse">
          <stop offset="0%" stopColor="#A855F7" />
          <stop offset="100%" stopColor="#6D28D9" />
        </linearGradient>
      </defs>
      <rect width="24" height="24" rx="5.6" fill={`url(#${gradId})`} />
      <path d="M5.5 7.2C5.5 6.4 6.15 5.8 6.95 5.8H10.5C11.33 5.8 12 6.47 12 7.3V17.4C11.35 16.92 10.55 16.65 9.7 16.65H6.5C5.95 16.65 5.5 16.2 5.5 15.65V7.2Z" fill="#FFFFFF" fillOpacity="0.95" />
      <path d="M18.5 7.2C18.5 6.4 17.85 5.8 17.05 5.8H13.5C12.67 5.8 12 6.47 12 7.3V17.4C12.65 16.92 13.45 16.65 14.3 16.65H17.5C18.05 16.65 18.5 16.2 18.5 15.65V7.2Z" fill="#FFFFFF" fillOpacity="0.78" />
    </svg>
  );
}

/** 京东图文 · 玫瑰红山景画框徽标（与管理端 BrandLogo 保持同源视觉）。 */
export function JdGraphicBadgeIcon({ className = 'h-[18px] w-[18px]' }: { className?: string }) {
  const gradId = `beike-creator-jd-graphic-${useId().replace(/:/g, '')}`;
  return (
    <svg viewBox="0 0 24 24" fill="none" aria-hidden="true" className={className}>
      <defs>
        <linearGradient id={gradId} x1="0" y1="0" x2="24" y2="24" gradientUnits="userSpaceOnUse">
          <stop offset="0%" stopColor="#F43F5E" />
          <stop offset="100%" stopColor="#E11D48" />
        </linearGradient>
      </defs>
      <rect width="24" height="24" rx="5.6" fill={`url(#${gradId})`} />
      <rect x="5.2" y="6" width="13.6" height="12" rx="2.6" fill="#FFFFFF" fillOpacity="0.22" stroke="#FFFFFF" strokeWidth="1.6" />
      <circle cx="9.2" cy="10" r="1.4" fill="#FFFFFF" />
      <path d="M6.8 16L10.4 12.4L13.1 14.9L15.1 12.9L17.4 16H6.8Z" fill="#FFFFFF" />
    </svg>
  );
}

/** 京东视频 · 活力橙播放视窗徽标（与管理端 BrandLogo 保持同源视觉）。 */
export function JdVideoBadgeIcon({ className = 'h-[18px] w-[18px]' }: { className?: string }) {
  const gradId = `beike-creator-jd-video-${useId().replace(/:/g, '')}`;
  return (
    <svg viewBox="0 0 24 24" fill="none" aria-hidden="true" className={className}>
      <defs>
        <linearGradient id={gradId} x1="0" y1="0" x2="24" y2="24" gradientUnits="userSpaceOnUse">
          <stop offset="0%" stopColor="#FB923C" />
          <stop offset="100%" stopColor="#EA580C" />
        </linearGradient>
      </defs>
      <rect width="24" height="24" rx="5.6" fill={`url(#${gradId})`} />
      <rect x="5" y="6.2" width="14" height="11.6" rx="2.8" fill="#FFFFFF" fillOpacity="0.2" stroke="#FFFFFF" strokeWidth="1.6" />
      <path d="M10.2 9.4L15.2 12L10.2 14.6V9.4Z" fill="#FFFFFF" />
    </svg>
  );
}
