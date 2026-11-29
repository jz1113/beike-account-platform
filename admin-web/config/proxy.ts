/**
 * 本地开发反向代理配置：将管理 API 与美团 5 大拉取接口全部代理至本地 Go 后端 (:8080)
 */
export default {
  dev: {
    '/api/': {
      target: 'http://127.0.0.1:8080',
      changeOrigin: true,
    },
    '/sign/': {
      target: 'http://127.0.0.1:8080',
      changeOrigin: true,
    },
    '/book/': {
      target: 'http://127.0.0.1:8080',
      changeOrigin: true,
    },
    '/volume/': {
      target: 'http://127.0.0.1:8080',
      changeOrigin: true,
    },
    '/chapter/': {
      target: 'http://127.0.0.1:8080',
      changeOrigin: true,
    },
  },
  test: {
    '/api/': {
      target: 'http://127.0.0.1:8080',
      changeOrigin: true,
    },
  },
  pre: {
    '/api/': {
      target: 'http://127.0.0.1:8080',
      changeOrigin: true,
    },
  },
};
