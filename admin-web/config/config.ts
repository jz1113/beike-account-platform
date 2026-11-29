import { join } from 'node:path';
import { defineConfig } from '@umijs/max';
import defaultSettings from './defaultSettings';
import proxy from './proxy';
import routes from './routes';

const { UMI_ENV = 'dev' } = process.env;
const PUBLIC_PATH: string = '/manage/';

export default defineConfig({
  alias: {
    '@root': join(__dirname, '..'),
  },
  base: '/manage/',
  outputPath:
    process.env.NODE_ENV === 'development' ? '.runtime/umi-dev' : 'dist',
  hash: true,
  publicPath: PUBLIC_PATH,
  routes,
  ignoreMomentLocale: true,
  proxy: proxy[UMI_ENV as keyof typeof proxy],
  fastRefresh: true,
  // 开发态禁用 routePrefetch / manifest，避免 Umi 一次并发预拉 200+ 个 .async.js 打爆本地代理队列
  ...(process.env.NODE_ENV === 'production'
    ? { routePrefetch: {}, manifest: {} }
    : {}),
  model: {},
  initialState: {},
  title: '贝壳AGI',
  metas: [{ name: 'google', content: 'notranslate' }],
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
    module: {
      rules: {
        '*.md': {
          loaders: [{ loader: join(__dirname, 'md-raw-loader.cjs') }],
          as: '*.js',
        },
      },
    },
    devServer: {
      dynamicHmrChunkLists: true,
      lazyDynamicImports: false,
    },
  },
  exportStatic: {},
  define: {
    'process.env.CI': process.env.CI,
    'process.env.COMMIT_HASH': '',
    __APP_VERSION__: require('./../package.json').version,
    __UMI_VERSION__: require('@umijs/max/package.json').version,
    __UTOO_VERSION__: require('@utoo/pack/package.json').version,
  },
});
