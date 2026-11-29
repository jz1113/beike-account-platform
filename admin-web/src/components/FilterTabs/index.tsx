import { createStyles } from 'antd-style';
import type { ReactNode } from 'react';

export interface FilterTabItem<K extends string = string> {
  key: K;
  label: string;
  count?: number;
  icon?: ReactNode;
}

interface FilterTabsProps<K extends string = string> {
  items: FilterTabItem<K>[];
  value: K;
  onChange: (key: K) => void;
  showCounts?: boolean;
  nowrap?: boolean;
}

const useStyles = createStyles(({ token }) => ({
  track: {
    display: 'inline-flex',
    flexWrap: 'wrap',
    alignItems: 'center',
    gap: 4,
    padding: 3,
    borderRadius: 9,
    background: token.colorFillTertiary,
    border: `1px solid ${token.colorBorderSecondary}`,
    boxSizing: 'border-box',
  },
  nowrap: {
    flexWrap: 'nowrap',
    height: 36,
    whiteSpace: 'nowrap',
  },
  tab: {
    display: 'inline-flex',
    alignItems: 'center',
    gap: 6,
    padding: '3px 11px',
    borderRadius: 6,
    border: '1px solid transparent',
    cursor: 'pointer',
    fontSize: 13,
    fontWeight: 500,
    color: token.colorTextSecondary,
    background: 'transparent',
    lineHeight: '20px',
    height: 28,
    whiteSpace: 'nowrap',
    '&:hover': {
      background: token.colorFillSecondary,
      color: token.colorText,
    },
    '&[aria-selected="true"]': {
      background: token.blue1,
      borderColor: token.blue4,
      color: token.blue8,
      fontWeight: 600,
    },
    '&:focus-visible': {
      outline: `2px solid ${token.blue7}`,
      outlineOffset: 1,
    },
  },
  count: {
    padding: '0 6px',
    borderRadius: 999,
    fontSize: 11.5,
    fontWeight: 600,
    fontVariantNumeric: 'tabular-nums',
    color: token.colorTextSecondary,
    background: token.colorFillSecondary,
    '[aria-selected="true"] &': {
      color: token.blue8,
      background: token.blue2,
    },
  },
}));

/** 统一展示业务筛选状态与计数。 */
export function FilterTabs<K extends string = string>({
  items,
  value,
  onChange,
  showCounts = true,
  nowrap = false,
}: FilterTabsProps<K>) {
  const { styles, cx } = useStyles();
  return (
    <div role="tablist" className={cx(styles.track, nowrap && styles.nowrap)}>
      {items.map((item) => (
        <button
          key={item.key}
          type="button"
          role="tab"
          aria-selected={value === item.key}
          onClick={() => onChange(item.key)}
          className={styles.tab}
        >
          {item.icon}
          <span>{item.label}</span>
          {showCounts && item.count !== undefined && (
            <span className={styles.count}>{item.count.toLocaleString()}</span>
          )}
        </button>
      ))}
    </div>
  );
}
