import { defineConfig } from 'vite';
import react from '@vitejs/plugin-react';
import tailwindcss from '@tailwindcss/vite';
import { dirname, resolve } from 'node:path';
import { fileURLToPath } from 'node:url';
import { existsSync, readFileSync } from 'node:fs';

import { Agent as HttpAgent, type ServerResponse } from 'node:http';

const manageProxyAgent = new HttpAgent({
  keepAlive: true,
  maxSockets: 64,
  keepAliveMsecs: 30_000,
});
const apiProxyAgent = new HttpAgent({
  keepAlive: true,
  maxSockets: 64,
  keepAliveMsecs: 30_000,
});

const scriptDir = dirname(fileURLToPath(import.meta.url));
const workspaceRoot = resolve(scriptDir, '../..');
const clientRoot = resolve(workspaceRoot, 'src/client');

// 开发启动器把实际 API 端口写在 `.local/api-port`（兼容旧根目录 `.local-api-port`）。
// API 跑在 3001–3099 时仍读死 3000，整批生图会在提交前直接收到 502。
const portFilePaths = [
  resolve(workspaceRoot, '.local/api-port'),
  resolve(workspaceRoot, '.local-api-port'),
];
const launchPort = Number(process.env.BEIKE_DEV_API_PORT);
const hasLaunchPort = Number.isInteger(launchPort) && launchPort > 0 && launchPort <= 65535;
let apiPort = hasLaunchPort ? launchPort : 8080;
try {
  for (const portFilePath of portFilePaths) {
    if (hasLaunchPort || !existsSync(portFilePath)) continue;
    const n = Number.parseInt(readFileSync(portFilePath, 'utf8').trim(), 10);
    if (Number.isFinite(n) && n > 0) {
      apiPort = n;
      break;
    }
  }
} catch {
  /* default */
}

export default defineConfig({
  root: clientRoot,
  // Browser tests also start a Vite middleware server. Its optimizer must never
  // replace the dependency files used by a running workbench.
  cacheDir: process.env.BEIKE_BROWSER_DATA_DIR
    ? resolve(process.env.BEIKE_BROWSER_DATA_DIR, 'vite-cache')
    : resolve(workspaceRoot, 'node_modules/.vite', process.env.BEIKE_ISOLATED_DEV === '1' ? 'isolated' : 'workbench'),
  envDir: process.env.BEIKE_BROWSER_DATA_DIR || workspaceRoot,
  plugins: [
    react(),
    tailwindcss(),
    {
      name: 'builtin-model-license',
      apply: 'build',
      generateBundle() {
        this.emitFile({
          type: 'asset',
          fileName: 'licenses/face-detection.txt',
          source: readFileSync(resolve(workspaceRoot, 'models/builtin/face-detection/LICENSE.txt')),
        });
      },
    },
  ],
  publicDir: resolve(clientRoot, 'public'),
  resolve: {
    alias: {
      '@client': clientRoot,
      '@shared': resolve(workspaceRoot, 'src/shared'),
    },
  },
  server: {
    host: '127.0.0.1',
    port: 5173,
    strictPort: true,
    fs: {
      allow: [workspaceRoot],
    },
    // Backend hot restarts must not refresh the browser and interrupt local drafts.
    // Shared rules and client code remain watched; generated/data files do not.
    watch: {
      ignored: ['**/database/**', '**/docs/**', '**/.local/**', '**/tools/build/**',
        '**/models/huggingface/**', '**/models/ocr/**', '**/models/torch/**'],
    },
    headers: {
      // 防御性响应头：仅开发服务器配置，允许同源 /manage 嵌入 ?embed=manage，生产由部署网关负责
      'X-Content-Type-Options': 'nosniff',
      'Referrer-Policy': 'no-referrer',
      'X-Frame-Options': 'SAMEORIGIN',
    },
    proxy: {
      '/manage': {
        target: 'http://127.0.0.1:5174',
        changeOrigin: true,
        agent: manageProxyAgent,
      },
      '/turbopack-hmr': {
        target: 'http://127.0.0.1:5174',
        changeOrigin: true,
        ws: true,
        configure: (proxy) => {
          proxy.on('error', () => {});
          proxy.on('proxyReqWs', (_proxyReq, _req, socket) => {
            socket.on('error', () => {});
          });
        },
      },
      '/__umi_ping': {
        target: 'http://127.0.0.1:5174',
        changeOrigin: true,
        agent: manageProxyAgent,
      },
      '/__umi': {
        target: 'http://127.0.0.1:5174',
        changeOrigin: true,
        agent: manageProxyAgent,
      },
      '/sign': {
        target: `http://127.0.0.1:${apiPort}`,
        changeOrigin: true,
        agent: apiProxyAgent,
      },
      '/book': {
        target: `http://127.0.0.1:${apiPort}`,
        changeOrigin: true,
        agent: apiProxyAgent,
      },
      '/volume': {
        target: `http://127.0.0.1:${apiPort}`,
        changeOrigin: true,
        agent: apiProxyAgent,
      },
      '/chapter': {
        target: `http://127.0.0.1:${apiPort}`,
        changeOrigin: true,
        agent: apiProxyAgent,
      },
      '/logo.png': {
        target: `http://127.0.0.1:${apiPort}`,
        changeOrigin: true,
        agent: apiProxyAgent,
      },
      '/model-logos': {
        target: 'http://127.0.0.1:5174',
        changeOrigin: true,
        agent: manageProxyAgent,
      },
      '/platforms': {
        target: 'http://127.0.0.1:5174',
        changeOrigin: true,
        agent: manageProxyAgent,
      },
      '/api': {
        target: `http://127.0.0.1:${apiPort}`,
        changeOrigin: true,
        agent: apiProxyAgent,
        configure: (proxy) => {
          proxy.on('error', (_err, _req, res) => {
            const serverRes = res as ServerResponse | undefined;
            if (serverRes && 'writeHead' in serverRes && !serverRes.headersSent) {
              serverRes.writeHead(502, { 'Content-Type': 'application/json; charset=utf-8' });
              serverRes.end(
                JSON.stringify({
                  success: false,
                  error: `本地后台服务未连接 (127.0.0.1:${apiPort})，请确认后台服务正常运行`,
                }),
              );
            }
          });
        },
      },
      '/storage': {
        target: `http://127.0.0.1:${apiPort}`,
        changeOrigin: true,
        agent: apiProxyAgent,
      },
    },
  },
  build: {
    outDir: resolve(workspaceRoot, 'tools/build/ui'),
    emptyOutDir: true,
    sourcemap: false, // 生产构建不输出 source map，避免源码泄露
    chunkSizeWarningLimit: 800,
    rollupOptions: {
      output: {
        manualChunks(id) {
          // The builtin skill catalog changes independently of the application shell.
          if (id.endsWith('/assistant/skills/compiledSkillPackages.json')) return 'builtin-skills';
          if (id.includes('node_modules/motion/') || id.includes('node_modules/framer-motion/') ||
              id.includes('node_modules/motion-dom/') || id.includes('node_modules/motion-utils/')) {
            return 'vendor-motion';
          }
          if (id.includes('node_modules/zod/')) return 'vendor-validation';
          if (id.includes('node_modules/react/') || id.includes('node_modules/react-dom/') || id.includes('node_modules/zustand/')) {
            return 'vendor-react';
          }
          if (id.includes('node_modules/@tanstack/')) {
            return 'vendor-query';
          }
          if (id.includes('node_modules/gsap/')) {
            return 'vendor-gsap';
          }
          if (id.includes('node_modules/jszip/')) return 'vendor-jszip';
          if (id.includes('node_modules/lucide-react/')) return 'vendor-icons';
        },
      },
    },
  },
});
