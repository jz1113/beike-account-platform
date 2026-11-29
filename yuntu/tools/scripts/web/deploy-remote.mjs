#!/usr/bin/env node
/**
 * 本地直接一键部署与算力目录加密同步脚本：
 * - pnpm deploy:remote       全量部署（本地预编译 UI + 增量同步 + 远端编译 Go API + 迁移预演 + 原子切换 + 同步本机算力渠道/模型目录）
 * - pnpm deploy:sync-relay   仅通过 SSH 加密管道同步本机算力渠道、密钥、模型映射与广场定价到线上
 * - pnpm deploy:remote --code-only  仅部署代码与构建产物
 */
import { execSync, spawnSync } from 'node:child_process';
import { existsSync, mkdirSync, readFileSync, statSync } from 'node:fs';
import { dirname, isAbsolute, join, resolve } from 'node:path';
import {
  buildApiEnv,
  getWorkspaceRoot,
  readApiPort,
  readDevApiDefaults,
  resolveAccessToken,
  resolveAppDataDir,
} from './web-shared.mjs';

function parseArgs(argv) {
  const opts = { relayOnly: false, codeOnly: false, host: '', sshKey: '', publicOrigin: '' };
  for (let i = 0; i < argv.length; i += 1) {
    const arg = argv[i];
    if (arg === '--relay-only') opts.relayOnly = true;
    else if (arg === '--code-only') opts.codeOnly = true;
    else if (arg === '--host' && argv[i + 1]) opts.host = argv[++i];
    else if (arg === '--key' && argv[i + 1]) opts.sshKey = argv[++i];
    else if (arg === '--public-origin' && argv[i + 1]) opts.publicOrigin = argv[++i];
  }
  if (opts.relayOnly && opts.codeOnly) {
    throw new Error('--relay-only 与 --code-only 不能同时指定');
  }
  return opts;
}

function loadDeployConfig(root, opts) {
  const localFile = join(root, '.local', 'deploy.json');
  let saved = {};
  if (existsSync(localFile)) {
    try {
      saved = JSON.parse(readFileSync(localFile, 'utf8'));
    } catch (error) {
      throw new Error(`无法解析 ${localFile}: ${error.message}`, { cause: error });
    }
  }
  const host = (opts.host || process.env.BEIKE_DEPLOY_HOST || saved.host || '').trim();
  const rawKey = (opts.sshKey || process.env.BEIKE_DEPLOY_KEY || saved.sshKey || '.local/beike-deploy-key').trim();
  const publicOrigin = (opts.publicOrigin || process.env.BEIKE_DEPLOY_PUBLIC_ORIGIN || saved.publicOrigin || '')
    .trim()
    .replace(/\/+$/, '');
  const releasesRoot = (process.env.BEIKE_DEPLOY_RELEASES_DIR || saved.releasesRoot || '/srv/beike-platform/beike-cloud-graph-releases').trim();
  const appLink = (process.env.BEIKE_DEPLOY_APP_LINK || saved.appLink || '/opt/beike').trim();
  const dataDir = (process.env.BEIKE_DEPLOY_DATA_DIR || saved.dataDir || '/var/lib/beike').trim();
  const siteUser = (process.env.BEIKE_DEPLOY_SITE_USER || saved.siteUser || 'beike').trim();
  const serviceName = (process.env.BEIKE_DEPLOY_SERVICE || saved.serviceName || 'beike').trim();

  if (!host) {
    throw new Error(
      '未配置目标服务器地址。请先创建 .local/deploy.json（或传入 --host <user@ip> / 设置 BEIKE_DEPLOY_HOST）。',
    );
  }
  const sshKey = rawKey ? (isAbsolute(rawKey) ? rawKey : resolve(root, rawKey)) : '';
  if (sshKey && !existsSync(sshKey)) {
    throw new Error(`找不到 SSH 私钥文件：${sshKey}`);
  }
  return { host, sshKey, publicOrigin, releasesRoot, appLink, dataDir, siteUser, serviceName };
}

function sshBaseArgs(cfg) {
  const args = ['-o', 'BatchMode=yes', '-o', 'ConnectTimeout=10'];
  if (cfg.sshKey) args.push('-i', cfg.sshKey);
  return args;
}

function runLocal(cmd, args, cwd, extraEnv = {}) {
  const res = spawnSync(cmd, args, {
    cwd,
    stdio: 'inherit',
    env: { ...process.env, ...extraEnv },
  });
  if (res.status !== 0) {
    throw new Error(`命令执行失败：${cmd} ${args.join(' ')}`);
  }
}

function runRemoteScript(cfg, scriptText, envVars = {}) {
  const assignments = Object.entries(envVars)
    .map(([k, v]) => `${k}=${JSON.stringify(String(v))}`)
    .join(' ');
  const res = spawnSync('ssh', [...sshBaseArgs(cfg), cfg.host, `${assignments} bash -se`], {
    input: scriptText,
    stdio: ['pipe', 'inherit', 'inherit'],
  });
  if (res.status !== 0) {
    throw new Error('远端部署脚本执行失败，请查看上方输出');
  }
}

function gitShortRevision(root) {
  try {
    return execSync('git rev-parse --short=8 HEAD', { cwd: root, encoding: 'utf8' }).trim() || 'release';
  } catch {
    return 'release';
  }
}

function formatStamp() {
  const d = new Date();
  const p = (n) => String(n).padStart(2, '0');
  return `${d.getFullYear()}${p(d.getMonth() + 1)}${p(d.getDate())}-${p(d.getHours())}${p(d.getMinutes())}${p(d.getSeconds())}`;
}

function deployCode(root, cfg) {
  const started = Date.now();
  console.log('→ [1/5] 正在本机预编译前端 UI 与本地工具链…');
  runLocal('pnpm', ['run', 'build:ui'], root);
  runLocal('pnpm', ['run', 'build:api'], root);

  const releaseId = `${gitShortRevision(root)}-${formatStamp()}`;
  const releaseDir = `${cfg.releasesRoot}/${releaseId}`;
  console.log(`→ [2/5] 正在准备远端发布目录 ${releaseId}（硬链接复用 node_modules）…`);
  runRemoteScript(cfg, `
    set -euo pipefail
    mkdir -p "$RELEASE_DIR"
    if [ -d "$APP_LINK/node_modules" ] && [ ! -d "$RELEASE_DIR/node_modules" ]; then
      cp -al "$APP_LINK/node_modules" "$RELEASE_DIR/node_modules"
    fi
  `, { RELEASE_DIR: releaseDir, APP_LINK: cfg.appLink });

  console.log('→ [3/5] 正在同步源码与预编译前端产物至服务器…');
  const sshTransport = ['ssh', ...sshBaseArgs(cfg)].join(' ');
  const rsyncArgs = [
    '-az',
    '--delete',
    '-e',
    sshTransport,
    '--exclude=/.git/',
    '--exclude=/.local/',
    '--exclude=/.local-api-port',
    '--exclude=/.pnpm-store/',
    '--exclude=.DS_Store',
    '--exclude=/.env',
    '--exclude=/.env.*',
    '--exclude=/node_modules/',
    '--exclude=/tools/build/beike-api',
    '--exclude=/tools/build/beike-api.exe',
    '--exclude=/models/huggingface/',
    '--exclude=/models/ocr/',
    '--exclude=/database/',
    '--exclude=*.db',
    '--exclude=*.db-*',
    '--exclude=/storage/',
    './',
    `${cfg.host}:${releaseDir}/`,
  ];
  runLocal('rsync', rsyncArgs, root);

  console.log('→ [4/5] 正在远端编译 Linux Go API、预演迁移并原子切换版本…');
  runRemoteScript(cfg, `
    set -euo pipefail
    chown -R "$SITE_USER:$SITE_USER" "$RELEASE_DIR"
    sudo -u "$SITE_USER" -H env \
      PATH="/usr/local/go/bin:/usr/local/bin:/usr/bin:/bin" \
      HOME="$DATA_DIR" \
      GOCACHE="$DATA_DIR/go/cache" \
      GOMODCACHE="$DATA_DIR/go/pkg/mod" \
      /bin/bash -c 'set -euo pipefail && cd "$1" && (pnpm install --frozen-lockfile --offline --store-dir "$2/.pnpm-store" || pnpm install --frozen-lockfile --store-dir "$2/.pnpm-store") && pnpm run build:api' _ "$RELEASE_DIR" "$RELEASES_ROOT"

    printf '%s\n' "$RELEASE_ID" > "$RELEASE_DIR/.release-revision"
    chown "$SITE_USER:$SITE_USER" "$RELEASE_DIR/.release-revision"
    chmod 640 "$RELEASE_DIR/.release-revision"

    DRY_DIR="/tmp/beike-mig-dryrun-$$"
    trap 'rm -rf "$DRY_DIR"' EXIT
    SNAP_LINE="$(sudo -u "$SITE_USER" -H env PATH="/usr/local/go/bin:/usr/local/bin:/usr/bin:/bin" AZHUO_DATA_DIR="$DATA_DIR" /bin/bash -c 'cd "$1" && node tools/scripts/db-maintenance/backup-sqlite.mjs' _ "$RELEASE_DIR")"
    echo "$SNAP_LINE"
    SNAP_FILE="$(printf '%s\n' "$SNAP_LINE" | grep -oE '/[^ ]+\\.db' | tail -n 1)"
    test -f "$SNAP_FILE"
    mkdir -p "$DRY_DIR"
    cp "$SNAP_FILE" "$DRY_DIR/azhuo.db"
    chown -R "$SITE_USER:$SITE_USER" "$DRY_DIR"
    sudo -u "$SITE_USER" -H env PATH="/usr/local/go/bin:/usr/local/bin:/usr/bin:/bin" DATABASE_URL="file:$DRY_DIR/azhuo.db" AZHUO_DATA_DIR="$DRY_DIR" \
      /bin/bash -c 'set -euo pipefail && cd "$1" && node tools/scripts/db-maintenance/migrate-sqlite.mjs' _ "$RELEASE_DIR"
    rm -rf "$DRY_DIR"

    systemctl stop "$SERVICE_NAME"
    FINAL_SNAP="$(sudo -u "$SITE_USER" -H env PATH="/usr/local/go/bin:/usr/local/bin:/usr/bin:/bin" AZHUO_DATA_DIR="$DATA_DIR" /bin/bash -c 'cd "$1" && node tools/scripts/db-maintenance/backup-sqlite.mjs' _ "$RELEASE_DIR")"
    echo "$FINAL_SNAP"
    ln -sfn "$RELEASE_DIR" "$APP_LINK"
    systemctl start "$SERVICE_NAME"
    nginx -t && systemctl reload nginx

    for i in $(seq 1 30); do
      if curl -fsS http://127.0.0.1:3000/api/health >/dev/null 2>&1; then
        echo "✓ 远端服务健康检查通过（版本：$RELEASE_ID）"
        exit 0
      fi
      sleep 1
    done
    echo "✗ 远端服务启动超时" >&2
    exit 1
  `, {
    RELEASE_ID: releaseId,
    RELEASE_DIR: releaseDir,
    RELEASES_ROOT: cfg.releasesRoot,
    APP_LINK: cfg.appLink,
    DATA_DIR: cfg.dataDir,
    SITE_USER: cfg.siteUser,
    SERVICE_NAME: cfg.serviceName,
  });

  console.log(`✓ 代码部署与服务切换完成（耗时 ${((Date.now() - started) / 1000).toFixed(1)} 秒）`);
}

function syncRelayBundle(root, cfg, ensureLocalApi) {
  if (ensureLocalApi) {
    console.log('→ 正在构建本机导出工具…');
    runLocal('pnpm', ['run', 'build:api'], root);
  }
  const binary = join(root, 'tools/build', process.platform === 'win32' ? 'beike-api.exe' : 'beike-api');
  if (!existsSync(binary) || !statSync(binary).isFile()) {
    throw new Error(`找不到本机 CLI：${binary}`);
  }
  const appDataDir = resolve(process.env.AZHUO_DATA_DIR || resolveAppDataDir());
  const envDefaults = readDevApiDefaults(root, false);
  const accessToken = resolveAccessToken(root, appDataDir);
  const apiEnv = buildApiEnv({
    apiPort: readApiPort(root),
    appDataDir,
    accessToken,
    defaults: envDefaults,
    workspaceRoot: root,
  });

  console.log('→ [5/5] 正在经 SSH 加密管道同步本机算力渠道、凭据、绑定与广场定价…');
  const exported = spawnSync(binary, ['export-relay-bundle', '-'], {
    cwd: root,
    env: apiEnv,
    stdio: ['ignore', 'pipe', 'inherit'],
    maxBuffer: 16 * 1024 * 1024,
  });
  if (exported.status !== 0 || !exported.stdout?.length) {
    throw new Error('导出本机算力配置快照失败');
  }

  const remoteCmd = `sudo -u ${JSON.stringify(cfg.siteUser)} -H /bin/bash -c 'set -euo pipefail; set -a; . "$1/.env"; set +a; cd "$2" && ./tools/build/beike-api import-relay-bundle -' _ ${JSON.stringify(cfg.dataDir)} ${JSON.stringify(cfg.appLink)}`;
  const imported = spawnSync('ssh', [...sshBaseArgs(cfg), cfg.host, remoteCmd], {
    input: exported.stdout,
    stdio: ['pipe', 'inherit', 'inherit'],
  });
  if (imported.status !== 0) {
    throw new Error('向远端导入算力配置失败');
  }
}

async function verifyPublicCatalog(publicOrigin) {
  if (!publicOrigin) return;
  const res = await fetch(`${publicOrigin}/api/relay/catalog`, { signal: AbortSignal.timeout(10000) });
  if (!res.ok) throw new Error(`线上目录验收返回 HTTP ${res.status}`);
  const data = await res.json();
  const byModality = {};
  for (const item of data.items || []) {
    byModality[item.modality] = (byModality[item.modality] || 0) + 1;
  }
  console.log(`✓ 公网验收通过 (${publicOrigin}/api/relay/catalog)：共 ${(data.items || []).length} 个可用模型`, byModality);
}

const root = getWorkspaceRoot();
const opts = parseArgs(process.argv.slice(2));
const cfg = loadDeployConfig(root, opts);
mkdirSync(dirname(join(root, '.local/deploy.json')), { recursive: true });

if (!opts.relayOnly) {
  deployCode(root, cfg);
}
if (!opts.codeOnly) {
  syncRelayBundle(root, cfg, opts.relayOnly);
}
await verifyPublicCatalog(cfg.publicOrigin);
