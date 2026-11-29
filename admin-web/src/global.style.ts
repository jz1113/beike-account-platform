import { createStyles } from 'antd-style';

const useStyles = createStyles(() => {
  return {
    colorWeak: {
      filter: 'invert(80%)',
    },
    'ant-layout': {
      minHeight: '100vh',
    },
    'ant-pro-sider.ant-layout-sider.ant-pro-sider-fixed': {
      left: 'unset',
    },
    '.ant-pro-sider-collapsed .ant-pro-sider-link span:not([role="img"])': {
      display: 'none',
    },
    '.ant-pro-sider .ant-menu-light .ant-menu-item': {
      position: 'relative',
      borderRadius: 8,
      transition: 'background-color 0.15s ease, color 0.15s ease',
    },
    '.ant-pro-sider .ant-menu-light .ant-menu-item-selected': {
      fontWeight: 600,
      backgroundColor: '#eff6ff',
      color: '#1d4ed8',
    },
    '.ant-pro-sider .ant-menu-light .ant-menu-item-selected::before': {
      content: '""',
      position: 'absolute',
      insetInlineStart: 0,
      insetBlock: 7,
      width: 3,
      borderRadius: 999,
      backgroundColor: '#1d4ed8',
    },
    '.ant-pro-sider .ant-menu-light .ant-menu-submenu-selected > .ant-menu-submenu-title':
      {
        fontWeight: 600,
        color: '#1d4ed8',
      },
    canvas: {
      display: 'block',
    },
    body: {
      textRendering: 'optimizeLegibility',
      WebkitFontSmoothing: 'antialiased',
      MozOsxFontSmoothing: 'grayscale',
    },
    'ul,ol': {
      listStyle: 'none',
    },
    '@media(max-width: 768px)': {
      'ant-table': {
        width: '100%',
        overflowX: 'auto',
        '&-thead > tr,    &-tbody > tr': {
          '> th,      > td': {
            whiteSpace: 'pre',
            '> span': {
              display: 'block',
            },
          },
        },
      },
    },
  };
});

export default useStyles;
