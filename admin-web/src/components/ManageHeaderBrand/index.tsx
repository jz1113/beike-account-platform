import { RouteContext } from '@ant-design/pro-components';
import { Tooltip } from 'antd';
import React, { useContext } from 'react';
import {
  BrandShellMark,
  SidebarToggleIcon,
} from '@/components/UnifiedNavIcons';

export interface ManageHeaderBrandProps {
  title?: string;
  /** 仅用于单测显式覆盖；运行时以 ProLayout RouteContext.collapsed 为准（规避 GlobalHeader 硬编码传入 false） */
  collapsed?: boolean;
  onCollapse?: (collapsed: boolean) => void;
  onNavigateHome?: () => void;
}

/**
 * 管理端顶部品牌槽位：
 * 与创作端 AppSidebar 顶部 1:1 对齐，读取 RouteContext 真实收缩状态控制品牌标题显隐，
 * 并在收缩态通过纯 CSS 悬停/聚焦切换展开图标与原地切换侧栏（避免 hover 重渲染卸载点击目标并阻止冒泡）。
 */
export const ManageHeaderBrand: React.FC<ManageHeaderBrandProps> = ({
  title = '贝壳AGI',
  collapsed,
  onCollapse,
  onNavigateHome,
}) => {
  const routeCtx = useContext(RouteContext);
  const isCollapsed =
    collapsed !== undefined ? collapsed : Boolean(routeCtx.collapsed);

  if (isCollapsed) {
    return (
      <div className="beike-header-brand is-collapsed">
        <Tooltip title="展开侧边栏" placement="right">
          <button
            type="button"
            className="beike-header-brand-collapsed-btn"
            aria-label="展开侧边栏"
            aria-expanded={false}
            onClick={(e) => {
              e.preventDefault();
              e.stopPropagation();
              onCollapse?.(false);
            }}
          >
            <span className="beike-header-brand-mark">
              <BrandShellMark size={28} />
            </span>
            <span className="beike-header-brand-toggle-glyph">
              <SidebarToggleIcon size={18} />
            </span>
          </button>
        </Tooltip>
      </div>
    );
  }

  return (
    <div className="beike-header-brand">
      <button
        type="button"
        className="beike-header-brand-home"
        onClick={(e) => {
          e.preventDefault();
          e.stopPropagation();
          onNavigateHome?.();
        }}
      >
        <span className="beike-header-brand-mark">
          <BrandShellMark size={28} />
        </span>
        <span className="beike-header-brand-title">{title}</span>
      </button>
      <Tooltip title="收起侧边栏" placement="bottom">
        <button
          type="button"
          className="beike-header-brand-collapse-btn"
          aria-label="收起侧边栏"
          aria-expanded={true}
          onClick={(e) => {
            e.preventDefault();
            e.stopPropagation();
            onCollapse?.(true);
          }}
        >
          <SidebarToggleIcon size={17} />
        </button>
      </Tooltip>
    </div>
  );
};
