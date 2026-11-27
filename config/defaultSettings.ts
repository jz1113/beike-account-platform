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
  siderWidth: 224,
  colorWeak: false,
  title: '贝壳AIGC内容管理平台',
  logo: '/logo.png',
  iconfontUrl: '',
  token: {
    header: {
      colorBgHeader: '#eef2f6',
      heightLayoutHeader: 50,
    },
  },
};

export default Settings;
