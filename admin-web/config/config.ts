import { join } from 'node:path';
import { defineConfig } from '@umijs/max';
import defaultSettings from './defaultSettings';
import proxy from './proxy';
import routes from './routes';

const { UMI_ENV = 'dev' } = process.env;
const PUBLIC_PATH: string = '/manage/';

export default defineConfig({
  alias: {
    '@shell/warmWorkspaceAssets': join(
      __dirname,
      '../../creator/src/client/shared/browser/warmWorkspaceAssets.ts',
    ),
    '@shell': join(__dirname, '../../creator/src/shared/domain/shell'),
  },
  base: '/manage',
  outputPath:
    process.env.NODE_ENV === 'development' ? '.runtime/umi-dev' : 'dist',
  hash: true,
  publicPath: PUBLIC_PATH,
  // 两个前端共用图标原图，管理端保持已发布的静态地址。
  copy: [
    { from: '../creator/src/client/public/brands', to: 'brands' },
    { from: '../creator/src/client/assets/model-logos', to: 'model-logos' },
  ],
  routes,
  ignoreMomentLocale: true,
  proxy: proxy[UMI_ENV as keyof typeof proxy],
  fastRefresh: true,
  // 菜单只在用户停留或键盘聚焦时准备目标路由，初次展开菜单不会并发下载各业务。
  routePrefetch: { defaultPrefetch: 'none' },
  ...(process.env.NODE_ENV === 'production' ? { manifest: {} } : {}),
  model: {},
  initialState: {},
  title: '贝壳AGI',
  metas: [
    { name: 'google', content: 'notranslate' },
    { name: 'theme-color', content: '#f8fafc' },
  ],
  layout: {
    locale: false,
    ...defaultSettings,
  },
  moment2dayjs: {
    preset: 'antd',
    plugins: ['duration', 'relativeTime'],
  },
  locale: {
    default: 'zh-CN',
    antd: true,
    baseNavigator: false,
  },
  antd: {
    appConfig: {},
    configProvider: {
      variant: 'filled',
      modal: {
        centered: true,
      },
      theme: {
        token: {
          fontFamily:
            '-apple-system, BlinkMacSystemFont, "PingFang SC", "Hiragino Sans GB", "Microsoft YaHei", "Segoe UI", Roboto, sans-serif',
        },
      },
    },
  },
  request: {},
  reactQuery: {},
  access: {},
  // theme-init 必须在 head 中同步执行；loading.js 紧随 #root 确定性注入静默壳层底板，防止闪烁
  headScripts: [{ src: `${PUBLIC_PATH}scripts/theme-init.js` }],
  scripts: [{ src: `${PUBLIC_PATH}scripts/loading.js` }],
  tailwindcss: {},
  mock: false,
  utoopack: {
    root: '..',
    // 缓存对应包含共享导航源码的仓库根，与旧版仅管理目录的模块图隔离。
    cacheDirectory: '.runtime/utoo-workspace-cache',
    devServer: {
      dynamicHmrChunkLists: true,
      lazyDynamicImports: false,
    },
  },
  exportStatic: {},
});
