import { warmWorkspaceAssets } from '@client/shared/browser/warmWorkspaceAssets';
import { useState } from 'react';
import { ChevronDown, ChevronRight, FolderKanban } from 'lucide-react';
import { resolveAigcManageBaseUrl } from '@client/shared/api/authClient';
import type { ManageShortcutItem } from './AppSidebar';
import { BizGovernanceIcon, PlatformBizIcon, SystemHubIcon } from './UnifiedSidebarIcons';

const PLATFORM_BIZ_KEYS = new Set(['ali', 'jd', 'meituan']);
const GOVERNANCE_KEYS = new Set(['suppliers', 'rules']);
const SYSTEM_HUB_KEYS = new Set(['datacenter', 'tech', 'platform', 'admin']);

function openManageTarget(path: string, event: React.MouseEvent<HTMLButtonElement>): void {
  const target = `${resolveAigcManageBaseUrl()}${path}`;
  if (event.metaKey || event.ctrlKey) {
    window.open(target, '_blank', 'noopener,noreferrer');
    return;
  }
  window.location.assign(target);
}

interface SidebarNavButtonProps {
  label: string;
  icon: React.ReactNode;
  showLabel: boolean;
  indentLevel?: 0 | 1 | 2;
  trailing?: React.ReactNode;
  expanded?: boolean;
  onHover?: () => void;
  onClick: (event: React.MouseEvent<HTMLButtonElement>) => void;
}

function SidebarNavButton({
  label,
  icon,
  showLabel,
  indentLevel = 0,
  trailing,
  onHover,
  expanded,
  onClick,
}: SidebarNavButtonProps) {
  const indented = indentLevel > 0;
  const paddingClass =
    indentLevel === 2
      ? 'md:h-[var(--shell-nav-sub-h,36px)] md:w-full md:justify-start md:gap-[9px] md:rounded-[9px] md:pl-[48px] md:pr-[12px]'
      : indentLevel === 1
        ? 'md:h-[var(--shell-nav-sub-h,36px)] md:w-full md:justify-start md:gap-[9px] md:rounded-[9px] md:pl-[30px] md:pr-[12px]'
        : 'md:h-[var(--shell-nav-h,39px)] md:w-full md:justify-start md:gap-[11px] md:rounded-[10px] md:px-[12px]';
  return (
    <button
      type="button"
      onClick={onClick}
      onMouseEnter={onHover}
      onFocus={onHover}
      title={showLabel ? undefined : label}
      aria-expanded={expanded}
      aria-label={label}
      className={`group relative flex h-10 w-10 shrink-0 items-center justify-center rounded-xl text-slate-700 transition-colors duration-100 hover:bg-black/[0.04] focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-slate-950/25 dark:text-zinc-200 dark:hover:bg-white/[0.06] ${
        showLabel ? paddingClass : ''
      }`}
    >
      <span
        className={`grid shrink-0 place-items-center ${
          showLabel
            ? indented
              ? 'h-5 w-5 md:h-[18px] md:w-[18px] [&_img]:h-[17px] [&_img]:w-[17px] [&_svg]:h-[17px] [&_svg]:w-[17px]'
              : 'h-5 w-5 md:h-[var(--shell-nav-icon,20px)] md:w-[var(--shell-nav-icon,20px)]'
            : 'h-5 w-5'
        }`}
      >
        {icon}
      </span>
      {showLabel && (
        <span className={`hidden min-w-0 flex-1 truncate text-left leading-[22px] font-medium md:inline ${indented ? 'text-[length:var(--shell-nav-sub-font,13.75px)]' : 'text-[length:var(--shell-nav-font,14.5px)]'}`}>
          {label}
        </span>
      )}
      {showLabel && trailing && (
        <span className="hidden shrink-0 text-slate-400 dark:text-zinc-400 md:inline-flex">{trailing}</span>
      )}
    </button>
  );
}

function findShortcutByKey(items: ManageShortcutItem[], key: string): ManageShortcutItem | undefined {
  for (const item of items) {
    if (item.key === key) return item;
    if (item.children) {
      const matched = findShortcutByKey(item.children, key);
      if (matched) return matched;
    }
  }
  return undefined;
}

function CollapsibleManageGroup({
  label,
  icon,
  items,
  open,
  onToggle,
  openGroups,
  onToggleGroup,
  showLabel,
}: {
  label: string;
  icon: React.ReactNode;
  items: ManageShortcutItem[];
  open: boolean;
  onToggle: () => void;
  openGroups: Record<string, boolean>;
  onToggleGroup: (key: string) => void;
  showLabel: boolean;
}) {
  if (!showLabel) {
    return (
      <label title={label} className="relative grid h-10 w-10 place-items-center rounded-xl text-slate-700 hover:bg-black/[0.04] focus-within:ring-2 focus-within:ring-blue-500 dark:text-zinc-200 dark:hover:bg-white/[0.06]">
        <span aria-hidden="true">{icon}</span>
        <select
          aria-label={label}
          value=""
          className="absolute inset-0 h-full w-full cursor-pointer opacity-0"
          onChange={(event) => {
            const target = findShortcutByKey(items, event.target.value);
            if (target) window.location.assign(`${resolveAigcManageBaseUrl()}${target.path}`);
          }}
        >
          <option value="" hidden>{label}</option>
          {items.map((item) => (
            item.children && item.children.length > 0 ? (
              <optgroup key={item.key} label={item.label}>
                {item.children.map((leaf) => <option key={leaf.key} value={leaf.key}>{leaf.label}</option>)}
              </optgroup>
            ) : (
              <option key={item.key} value={item.key}>{item.label}</option>
            )
          ))}
        </select>
      </label>
    );
  }
  return (
    <div className="flex w-full flex-col items-center gap-0.5 md:items-stretch">
      <SidebarNavButton
        label={label}
        icon={icon}
        showLabel={showLabel}
        expanded={open}
        onClick={onToggle}
        trailing={open ? <ChevronDown className="h-3.5 w-3.5" /> : <ChevronRight className="h-3.5 w-3.5" />}
      />
      {showLabel && open && items.map((sub) => {
        const hasChildren = Boolean(sub.children && sub.children.length > 0);
        const subGroupKey = `sub:${sub.key}`;
        const subOpen = Boolean(openGroups[subGroupKey]);
        if (hasChildren) {
          return (
            <div key={sub.key} className="flex w-full flex-col items-center gap-0.5 md:items-stretch">
              <SidebarNavButton
                label={sub.label}
                icon={sub.icon}
                indentLevel={1}
                showLabel={showLabel}
                expanded={subOpen}
                onClick={() => onToggleGroup(subGroupKey)}
                trailing={subOpen ? <ChevronDown className="h-3.5 w-3.5" /> : <ChevronRight className="h-3.5 w-3.5" />}
              />
              {subOpen && sub.children?.map((leaf) => (
                <SidebarNavButton
                  key={leaf.key}
                  label={leaf.label}
                  icon={leaf.icon}
                  indentLevel={2}
                  showLabel={showLabel}
                  onHover={() => warmWorkspaceAssets(`${resolveAigcManageBaseUrl()}${leaf.path}`)}
                  onClick={(event) => openManageTarget(leaf.path, event)}
                />
              ))}
            </div>
          );
        }
        return (
          <SidebarNavButton
            key={sub.key}
            label={sub.label}
            icon={sub.icon}
            indentLevel={1}
            showLabel={showLabel}
            onHover={() => warmWorkspaceAssets(`${resolveAigcManageBaseUrl()}${sub.path}`)}
            onClick={(event) => openManageTarget(sub.path, event)}
          />
        );
      })}
    </div>
  );
}

export function ManageSidebarSection({
  items,
  collapsed,
  showLabel,
}: {
  items: ManageShortcutItem[];
  collapsed: boolean;
  showLabel: boolean;
}) {
  const [openGroups, setOpenGroups] = useState<Record<string, boolean>>({});
  if (items.length === 0) return null;

  const platformBizItems = items.filter((item) => PLATFORM_BIZ_KEYS.has(item.key));
  const governanceItems = items.filter((item) => GOVERNANCE_KEYS.has(item.key));
  const systemHubItems = items.filter((item) => SYSTEM_HUB_KEYS.has(item.key));
  const toggleGroup = (key: string) => setOpenGroups((prev) => ({ ...prev, [key]: !prev[key] }));

  let renderedBiz = false;
  let renderedGovernance = false;
  let renderedSystemHub = false;

  return (
    <div className={`mt-2 flex w-full flex-col items-center gap-1 border-t border-slate-200 pt-1.5 dark:border-zinc-700 ${collapsed ? '' : 'md:items-stretch md:gap-[3px]'}`}>
      {showLabel && <div className="px-3 pt-[5px] pb-[3px] text-xs font-semibold leading-[18px] text-slate-600 dark:text-zinc-400">管理中心</div>}
      {items.map((item) => {
        if (PLATFORM_BIZ_KEYS.has(item.key)) {
          if (renderedBiz) return null;
          renderedBiz = true;
          return (
            <CollapsibleManageGroup
              key="platform-biz"
              label="平台业务"
              icon={<PlatformBizIcon className="h-[var(--shell-nav-icon,20px)] w-[var(--shell-nav-icon,20px)]" />}
              items={platformBizItems}
              open={Boolean(openGroups['platform-biz'])}
              onToggle={() => toggleGroup('platform-biz')}
              openGroups={openGroups}
              onToggleGroup={toggleGroup}
              showLabel={showLabel}
            />
          );
        }
        if (GOVERNANCE_KEYS.has(item.key) && governanceItems.length >= 2) {
          if (renderedGovernance) return null;
          renderedGovernance = true;
          return (
            <CollapsibleManageGroup
              key="biz-governance"
              label="业务治理"
              icon={<BizGovernanceIcon className="h-[var(--shell-nav-icon,20px)] w-[var(--shell-nav-icon,20px)]" />}
              items={governanceItems}
              open={Boolean(openGroups['biz-governance'])}
              onToggle={() => toggleGroup('biz-governance')}
              openGroups={openGroups}
              onToggleGroup={toggleGroup}
              showLabel={showLabel}
            />
          );
        }
        if (SYSTEM_HUB_KEYS.has(item.key) && systemHubItems.length >= 2) {
          if (renderedSystemHub) return null;
          renderedSystemHub = true;
          return (
            <CollapsibleManageGroup
              key="system-hub"
              label="中台与系统"
              icon={<SystemHubIcon className="h-[var(--shell-nav-icon,20px)] w-[var(--shell-nav-icon,20px)]" />}
              items={systemHubItems}
              open={Boolean(openGroups['system-hub'])}
              onToggle={() => toggleGroup('system-hub')}
              openGroups={openGroups}
              onToggleGroup={toggleGroup}
              showLabel={showLabel}
            />
          );
        }
        return (
          <SidebarNavButton
            key={item.key}
            label={item.label}
            icon={item.icon ?? <FolderKanban className="h-[var(--shell-nav-icon,20px)] w-[var(--shell-nav-icon,20px)]" strokeWidth={1.85} />}
            showLabel={showLabel}
            onHover={() => warmWorkspaceAssets(`${resolveAigcManageBaseUrl()}${item.path}`)}
            onClick={(event) => openManageTarget(item.path, event)}
          />
        );
      })}
    </div>
  );
}
