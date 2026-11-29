#!/usr/bin/env node
/**
 * 本机 Web 运行环境共享逻辑：数据目录、访问令牌、health 检查、API/Vite 启停。
 */
import { spawn, spawnSync } from 'node:child_process';
import { chmodSync, existsSync, mkdirSync, readFileSync, renameSync, rmSync, writeFileSync } from 'node:fs';
import { createHash, randomBytes } from 'node:crypto';
import { createRequire } from 'node:module';
import { homedir } from 'node:os';
import { createServer } from 'node:net';
import { get } from 'node:http';
import { parseEnv } from 'node:util';
import { dirname, isAbsolute, join, normalize, resolve } from 'node:path';
import { fileURLToPath, pathToFileURL } from 'node:url';
import { recordWebProcess } from './web-processes.mjs';
import { buildGoApi } from './go-build.mjs';

export const APP_IDENTIFIER = 'com.azhuo.workbench';
export const VITE_PORT = 5173;
export const PORT_MIN = 3000;
export const PORT_MAX = 3099;

const scriptDir = dirname(fileURLToPath(import.meta.url));

export function getWorkspaceRoot() {
  return join(scriptDir, '../../..');
}

/** 所有 CLI 从唯一的根依赖清单解析。 */
export function resolveCli(workspaceRoot, packageName, binName) {
  try {
    const require = createRequire(join(workspaceRoot, 'package.json'));
    const manifestPath = require.resolve(`${packageName}/package.json`);
    const manifest = JSON.parse(readFileSync(manifestPath, 'utf8'));
    const bin = typeof manifest.bin === 'string' ? manifest.bin : manifest.bin?.[binName];
    if (!bin) throw new Error('CLI 未声明');
    const cli = join(dirname(manifestPath), bin);
    if (!existsSync(cli)) throw new Error('CLI 文件不存在');
    return cli;
  } catch (error) {
    throw new Error(
      `无法加载 ${packageName} 启动依赖。请在项目根目录运行 pnpm install --frozen-lockfile --prod=false 后重试。`,
      { cause: error },
    );
  }
}

/** 用户数据目录：与历史桌面版保持一致，升级后数据不迁移 */
export function resolveAppDataDir() {
  const home = homedir();
  if (process.platform === 'darwin') {
    return join(home, 'Library', 'Application Support', APP_IDENTIFIER);
  }
  if (process.platform === 'win32') {
    const appData = process.env.APPDATA || join(home, 'AppData', 'Roaming');
    return join(appData, APP_IDENTIFIER);
  }
  return join(home, '.local', 'share', APP_IDENTIFIER);
}

export function depthEnvironmentPython(appDataDir) {
  return join(appDataDir, 'depth-runtime', process.platform === 'win32' ? 'Scripts/python.exe' : 'bin/python');
}

export function ocrEnvironmentPython(appDataDir) {
  return join(appDataDir, 'ocr-runtime', process.platform === 'win32' ? 'Scripts/python.exe' : 'bin/python');
}

export function resolveDepthPython(appDataDir = process.env.AZHUO_DATA_DIR || resolveAppDataDir(), environment = process.env) {
  const configured = environment.DEPTH_VIDEO_PYTHON?.trim();
  if (configured) return configured;
  const managed = depthEnvironmentPython(appDataDir);
  return existsSync(managed) ? managed : 'python3';
}

/** Service CLI defaults never load the repository's legacy development .env. */
export function loadAppDataEnv() {
  if (typeof process.loadEnvFile !== 'function') return;
  const configured = process.env.AZHUO_DATA_DIR;
  const serviceHome = process.platform === 'linux' && existsSync(join(homedir(), 'storage')) ? homedir() : null;
  const file = configured ? resolve(getWorkspaceRoot(), configured, '.env') : serviceHome ? join(serviceHome, '.env') : null;
  if (!file) return;
  try { process.loadEnvFile(file); } catch (error) {
    if (error.code !== 'ENOENT') throw error;
  }
}

/** Model installers share development model settings without importing legacy DB defaults. */
export function loadLocalModelEnv(workspaceRoot = getWorkspaceRoot()) {
  loadAppDataEnv();
  if (process.env.AZHUO_DATA_DIR || process.env.NODE_ENV === 'production') return;
  const defaults = readDevApiDefaults(workspaceRoot, false);
  for (const key of ['BEIKE_MODELS_DIR', 'DEPTH_VIDEO_PYTHON', 'DEPTH_SETUP_PYTHON', 'OCR_PYTHON', 'OCR_SETUP_PYTHON']) {
    if (process.env[key] === undefined && defaults[key] !== undefined) process.env[key] = defaults[key];
  }
}

/** Launch and maintenance share one SQLite selection; isolated development always uses its own directory. */
export function resolveDatabaseFile({ workspaceRoot = getWorkspaceRoot(), appDataDir = process.env.AZHUO_DATA_DIR || resolveAppDataDir(), environment = process.env, isolated = false } = {}) {
  const url = isolated ? '' : environment.DATABASE_URL?.trim();
  if (!url) return resolve(workspaceRoot, appDataDir, 'azhuo.db');
  if (!url.startsWith('file:')) throw new Error('仅支持 SQLite file: URL');
  let raw = url.slice('file:'.length).split('?', 1)[0];
  if (url.startsWith('file://')) {
    const parsed = new URL(url);
    raw = decodeURIComponent(parsed.pathname);
    if (parsed.hostname && parsed.hostname !== 'localhost') raw = `//${parsed.hostname}${raw}`;
    if (/^\/[A-Za-z]:/.test(raw)) raw = raw.slice(1);
  }
  if (!raw) throw new Error('DATABASE_URL 缺少 SQLite 文件路径');
  return isAbsolute(raw) || /^[A-Za-z]:[\\/]/.test(raw) ? normalize(raw) : resolve(workspaceRoot, raw);
}

export function ensureAppDatabase(workspaceRoot, appDataDir, databaseFile = resolveDatabaseFile({ workspaceRoot, appDataDir })) {
  mkdirSync(appDataDir, { recursive: true });
  mkdirSync(join(appDataDir, 'storage'), { recursive: true });
  mkdirSync(dirname(databaseFile), { recursive: true });
  // New databases are initialized by the API's versioned migration runner.
  // Never copy a live SQLite main file without its WAL or overwrite user data.
}

export function resolveAccessToken(root, appDataDir, { isolated = false } = {}) {
  const tokenFile = join(appDataDir, 'access.token');
  const legacyTokenPath = join(root, '.local-api-token');
  let token = '';

  for (const file of isolated ? [tokenFile] : [tokenFile, legacyTokenPath]) {
    if (token || !existsSync(file)) continue;
    try {
      token = readFileSync(file, 'utf8').trim();
    } catch { throw new Error('本地访问令牌读取失败，请检查数据目录权限'); }
  }
  if (!token) token = randomBytes(32).toString('hex');

  mkdirSync(appDataDir, { recursive: true });
  const temporary = `${tokenFile}.${process.pid}.${randomBytes(6).toString('hex')}.tmp`;
  try {
    writeFileSync(temporary, `${token}\n`, { mode: 0o600, flag: 'wx' });
    renameSync(temporary, tokenFile);
    chmodSync(tokenFile, 0o600);
  } finally { rmSync(temporary, { force: true }); }

  return token;
}

const PORT_FILE = '.local/api-port';
const LEGACY_PORT_FILE = '.local-api-port';

export function readApiPort(root, { isolated = false } = {}) {
  try {
    let file;
    if (isolated) {
      file = join(root, '.local', 'isolated-api-port');
    } else {
      // Try new path first, then legacy path for backwards compatibility
      const newPath = join(root, PORT_FILE);
      if (existsSync(newPath)) {
        file = newPath;
      } else {
        file = join(root, LEGACY_PORT_FILE);
      }
    }
    const n = Number.parseInt(readFileSync(file, 'utf8').trim(), 10);
    if (Number.isInteger(n) && n >= PORT_MIN && n <= PORT_MAX) return n;
  } catch {
    /* use default */
  }
  return isolated ? PORT_MIN + 1 : PORT_MIN;
}

export function writeApiPort(root, port, { isolated = false } = {}) {
  if (isolated) {
    mkdirSync(join(root, '.local'), { recursive: true });
    writeFileSync(join(root, '.local', 'isolated-api-port'), String(port), 'utf8');
  } else {
    mkdirSync(join(root, '.local'), { recursive: true });
    writeFileSync(join(root, PORT_FILE), String(port), 'utf8');
  }
}

export const newLaunchProbe = () => randomBytes(32).toString('hex');

export function healthOk(port, launchProbe) {
  return new Promise((resolve) => {
    const headers = launchProbe ? { 'x-beike-launch-probe': launchProbe } : {};
    const req = get(`http://127.0.0.1:${port}/api/health`, { headers }, (res) => {
      res.resume();
      resolve(res.statusCode === 200 && (!launchProbe || res.headers['x-beike-launch-ready'] === '1'));
    });
    req.on('error', () => resolve(false));
    req.setTimeout(800, () => {
      req.destroy();
      resolve(false);
    });
  });
}

export function portFree(port) {
  return new Promise((resolve) => {
    const server = createServer();
    server.once('error', () => resolve(false));
    server.once('listening', () => server.close(() => resolve(true)));
    server.listen(port, '127.0.0.1');
  });
}

export async function viteOk(vitePort = VITE_PORT) {
  try {
    const res = await fetch(`http://127.0.0.1:${vitePort}/`);
    return res.ok;
  } catch {
    return false;
  }
}

export async function waitFor(fn, label, timeoutMs = 60000, child = null) {
  const start = Date.now();
  while (Date.now() - start < timeoutMs) {
    if (child && (child.exitCode !== null || child.signalCode !== null || !child.pid)) {
      console.error(`✗ ${label} 启动进程已退出，请查看上方错误或运行日志`);
      return false;
    }
    if (await fn()) {
      console.log(`✓ ${label}（${((Date.now() - start) / 1000).toFixed(1)} 秒）`);
      return true;
    }
    await new Promise((r) => setTimeout(r, 300));
  }
  console.error(`✗ ${label} 启动超时`);
  return false;
}

export function webProcessOptions({ apiPort, appDataDir, accessToken }) {
  return { apiPort, appDataDir: resolve(appDataDir), tokenFingerprint: createHash('sha256').update(accessToken).digest('hex') };
}

export function readDevApiDefaults(workspaceRoot, isolated) {
  if (isolated) return {};
  try {
    return parseEnv(readFileSync(join(workspaceRoot, '.env'), 'utf8'));
  } catch (error) {
    if (error.code === 'ENOENT') return {};
    throw new Error('无法读取开发 .env，请检查文件和权限', { cause: error });
  }
}

export function buildApiEnv({ apiPort, appDataDir, accessToken, defaults = {}, extra = {}, workspaceRoot = getWorkspaceRoot(), isolated = false }) {
  // Root development defaults may include a historical database URL; only an explicit process/launcher setting selects it.
  const databaseFile = resolveDatabaseFile({ workspaceRoot, appDataDir, environment: { ...process.env, ...extra }, isolated });
  return {
    ...defaults,
    ...process.env,
    PORT: String(apiPort),
    HOSTNAME: '127.0.0.1',
    AZHUO_DATA_DIR: appDataDir,
    LOCAL_ACCESS_TOKEN: accessToken,
    BEIKE_WEB_LAUNCH: '1',
    ...extra,
    // Serialize the resolved file itself. A literal '?' or '%' in its name must
    // survive the Go launcher's URI parsing without becoming a query or escape.
    DATABASE_URL: pathToFileURL(databaseFile, /^[A-Za-z]:[\\/]/.test(databaseFile) ? { windows: true } : undefined).href,
    DEPTH_VIDEO_PYTHON: resolveDepthPython(appDataDir, { ...defaults, ...process.env, ...extra }),
  };
}

export function gatewayBinary(workspaceRoot) {
  const binary = process.platform === 'win32' ? 'beike-api.exe' : 'beike-api';
  return join(workspaceRoot, 'tools/build', binary);
}

export function buildGateway(workspaceRoot) {
  const skills = spawnSync(process.execPath, ['--import', 'tsx', 'tools/scripts/skills/build-skill-packages.mjs'], { cwd: workspaceRoot, stdio: 'inherit' });
  if (skills.status !== 0) throw new Error('技能规则与运行资源不同步，请先执行 pnpm skills:build');
  const out = gatewayBinary(workspaceRoot);
  mkdirSync(dirname(out), { recursive: true });
  buildGoApi(workspaceRoot, out);
  return out;
}

export function startGateway({ workspaceRoot, apiPort, appDataDir, accessToken, extraEnv, envDefaults, isolated = false, record = true, build = true }) {
  const binary = build ? buildGateway(workspaceRoot) : gatewayBinary(workspaceRoot);
  const child = spawn(binary, [], {
    cwd: workspaceRoot,
    stdio: ['ignore', 'inherit', 'inherit'],
    env: buildApiEnv({
      apiPort,
      appDataDir,
      accessToken,
      defaults: envDefaults,
      extra: extraEnv,
      workspaceRoot,
      isolated,
    }),
  });
  child.on('error', error => console.error(`Go API 启动失败：${error.message}`));
  if (record) recordWebProcess(workspaceRoot, 'gateway', child, webProcessOptions({ apiPort, appDataDir, accessToken }), isolated);
  return child;
}

export function startViteServer({ workspaceRoot, accessToken, apiPort, appDataDir, vitePort = VITE_PORT, isolated = false }) {
  const viteCli = resolveCli(workspaceRoot, 'vite', 'vite');
  const child = spawn(process.execPath, [viteCli, '--config', join(workspaceRoot, 'tools/configs/vite.config.ts'), '--strictPort', '--host', '127.0.0.1', '--port', String(vitePort)], {
    cwd: workspaceRoot,
    stdio: ['ignore', 'inherit', 'inherit'],
    env: {
      ...process.env,
      VITE_APP_ACCESS_TOKEN: accessToken,
      BEIKE_DEV_API_PORT: String(apiPort),
    },
  });
  recordWebProcess(workspaceRoot, 'vite', child, {
    ...webProcessOptions({ apiPort, appDataDir, accessToken }),
    vitePort,
    viteConfig: 'tools/configs/vite.config.ts',
  }, isolated);
  return child;
}

export function openBrowser(url) {
  const cmd =
    process.platform === 'darwin' ? 'open' : process.platform === 'win32' ? 'cmd.exe' : 'xdg-open';
  const args = process.platform === 'win32' ? ['/c', 'start', '', url] : [url];
  try {
    spawn(cmd, args, { stdio: 'ignore', detached: true }).unref();
  } catch {
    /* 用户可手动打开 */
  }
}

export function killChild(child) {
  if (!child || child.killed || !child.pid) return;
  try {
    if (process.platform === 'win32') {
      spawnSync('taskkill', ['/F', '/T', '/PID', String(child.pid)], { stdio: 'ignore' });
    } else {
      child.kill('SIGTERM');
    }
  } catch {
    /* ignore */
  }
}
