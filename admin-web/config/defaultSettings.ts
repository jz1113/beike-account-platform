import type { ProLayoutProps } from '@ant-design/pro-components';

const Settings: ProLayoutProps & {
  logo?: string;
} = {
  navTheme: 'light',
  colorPrimary: '#1677ff',
  layout: 'mix',
  contentWidth: 'Fluid',
  fixedHeader: false,
  fixSiderbar: true,
  // 默认侧栏宽度 240px，对齐 global.less 的 --shell-sidebar-w；
  // 运行时由 app.tsx 按视口断点（240/250/266/282）覆写，折叠态读写 localStorage 键 beike.sidebar.collapsed
  siderWidth: 240,
  colorWeak: false,
  title: '贝壳AGI',
  logo: '/manage/logo.png',
  iconfontUrl: '',
  token: {
    header: {
      colorBgHeader: '#eef2f6',
      heightLayoutHeader: 52,
    },
  },
};

export default Settings;
