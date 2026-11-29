import { ConfigProvider } from 'antd';
import type { CSSProperties, PropsWithChildren } from 'react';
import { manageThemes } from '@/theme/manageThemes';

// 使用纸张自己的主题渲染内部控件与弹层，避免平台深色时浅色稿纸上的占位字消失。
export function NovelPaperSurface({
  appearance,
  children,
  style,
}: PropsWithChildren<{
  appearance: 'platform' | 'light' | 'dark';
  style: CSSProperties;
}>) {
  return (
    <ConfigProvider
      theme={appearance === 'platform' ? undefined : manageThemes[appearance]}
    >
      <div
        style={{
          ...style,
          colorScheme: appearance === 'platform' ? 'inherit' : appearance,
        }}
      >
        {children}
      </div>
    </ConfigProvider>
  );
}

export const platformPaper = {
  label: '跟随平台',
  swatch: 'linear-gradient(135deg, #fafafa 50%, #262626 50%)',
  text: 'var(--ant-color-text)',
  subText: 'var(--ant-color-text-secondary)',
  border: 'var(--ant-color-border-secondary)',
};
