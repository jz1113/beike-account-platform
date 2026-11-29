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
