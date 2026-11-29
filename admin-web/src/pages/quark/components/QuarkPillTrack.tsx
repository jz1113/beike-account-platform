import React from 'react';

export interface QuarkPillItem<K extends string = string> {
  key: K;
  label: string;
  count?: number;
  icon?: React.ReactNode;
}

interface QuarkPillTrackProps<K extends string = string> {
  items: QuarkPillItem<K>[];
  value: K;
  onChange: (key: K) => void;
  showCounts?: boolean;
  nowrap?: boolean;
}

/**
 * 复刻夸克原项目一体化胶囊切换轨道（统一收拢状态筛选，避免零散圆角按钮堆叠）
 */
export function QuarkPillTrack<K extends string = string>({
  items,
  value,
  onChange,
  showCounts = true,
  nowrap = false,
}: QuarkPillTrackProps<K>) {
  return (
    <div
      role="tablist"
      style={{
        display: 'inline-flex',
        flexWrap: nowrap ? 'nowrap' : 'wrap',
        alignItems: 'center',
        gap: 4,
        padding: 3,
        borderRadius: 9,
        background: '#f1f5f9',
        border: '1px solid #e2e8f0',
        height: nowrap ? 36 : undefined,
        boxSizing: 'border-box',
        whiteSpace: nowrap ? 'nowrap' : undefined,
      }}
    >
      {items.map((item) => {
        const active = value === item.key;
        return (
          <button
            key={item.key}
            type="button"
            role="tab"
            aria-selected={active}
            onClick={() => onChange(item.key)}
            style={{
              display: 'inline-flex',
              alignItems: 'center',
              gap: 6,
              padding: '4px 12px',
              borderRadius: 6,
              border: 'none',
              cursor: 'pointer',
              fontSize: 13,
              fontWeight: active ? 600 : 500,
              color: active ? '#1677ff' : '#475569',
              background: active ? '#ffffff' : 'transparent',
              boxShadow: active ? '0 1px 3px rgba(15, 23, 42, 0.08)' : 'none',
              transition: 'all 0.15s ease',
              lineHeight: '20px',
              height: 28,
              whiteSpace: 'nowrap',
            }}
          >
            {item.icon}
            <span>{item.label}</span>
            {showCounts && item.count !== undefined && (
              <span
                style={{
                  padding: '0 6px',
                  borderRadius: 999,
                  fontSize: 11.5,
                  fontWeight: 600,
                  fontVariantNumeric: 'tabular-nums',
                  color: active ? '#1677ff' : '#64748b',
                  background: active ? '#eff6ff' : 'rgba(15, 23, 42, 0.06)',
                }}
              >
                {item.count.toLocaleString()}
              </span>
            )}
          </button>
        );
      })}
    </div>
  );
}
