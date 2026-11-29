import { theme, type ThemeConfig } from 'antd';

function createManageTheme(
  algorithm: typeof theme.defaultAlgorithm,
): ThemeConfig {
  const palette = theme.getDesignToken({ algorithm });
  return {
    algorithm,
    token: {
      fontSize: 14,
      fontFamily:
        '-apple-system, BlinkMacSystemFont, "PingFang SC", "Hiragino Sans GB", "Microsoft YaHei", "Segoe UI", Roboto, sans-serif',
      // 小字号的表格操作和弹窗链接使用同色系中对比度更高的色阶。
      colorLink: palette.blue8,
      colorLinkHover: palette.blue7,
      colorLinkActive: palette.blue9,
    },
  };
}

export const manageThemes = {
  light: createManageTheme(theme.defaultAlgorithm),
  dark: createManageTheme(theme.darkAlgorithm),
};
