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
  routePrefetch: {},
  manifest: {},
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
  headScripts: [{ src: `${PUBLIC_PATH}scripts/loading.js`, async: true }],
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
