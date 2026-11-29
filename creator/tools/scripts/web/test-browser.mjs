import { spawn } from 'node:child_process';
import { closeSync, mkdtempSync, openSync, rmSync, writeSync } from 'node:fs';
import { createRequire } from 'node:module';
import { tmpdir } from 'node:os';
import { delimiter, dirname, join } from 'node:path';
import { fileURLToPath } from 'node:url';
import { buildGoApi } from './go-build.mjs';

const require = createRequire(import.meta.url);
const mediaPaths = [];
for (const pkg of ['@ffmpeg-installer/ffmpeg', '@ffprobe-installer/ffprobe']) {
  try { mediaPaths.push(dirname(require(pkg).path)); } catch { /* fallback to system PATH */ }
}
const envPath = [...mediaPaths, process.env.PATH].filter(Boolean).join(delimiter);

function run(args, env, logPath) {
  const log = openSync(logPath, 'w');
  return new Promise((resolve, reject) => {
    const child = spawn(process.execPath, args, { env, stdio: ['inherit', 'pipe', 'pipe'] });
    for (const [source, destination] of [[child.stdout, process.stdout], [child.stderr, process.stderr]]) {
      source.on('data', chunk => {
        writeSync(log, chunk);
        destination.write(chunk);
      });
    }
    child.on('error', reject);
    child.on('close', (code, signal) => {
      closeSync(log);
      if (signal) console.error('Browser test command stopped by ' + signal);
      resolve(code ?? 1);
    });
  });
}

const dir = mkdtempSync(join(tmpdir(), 'beike-browser-'));
try {
  const results = mkdtempSync(join(tmpdir(), 'beike-browser-results-'));
  const ui = join(dir, 'ui');
  const api = join(dir, process.platform === 'win32' ? 'beike-api.exe' : 'beike-api');
  // Browser verification must use this checkout, even when tools/build is stale
  // or another build is running concurrently. Keep its executable isolated too.
  buildGoApi(fileURLToPath(new URL('../../..', import.meta.url)), api);
  const environment = Object.fromEntries(Object.entries(process.env).filter(([key]) => !key.startsWith('VITE_')));
  const env = {
    ...environment,
    PATH: envPath,
    BEIKE_BROWSER_DATA_DIR: dir,
    BEIKE_BROWSER_API: api,
    BEIKE_BROWSER_WEB_DIST: ui,
    BEIKE_BROWSER_RESULTS: join(results, 'artifacts'),
  };
  console.log('Browser test results and logs: ' + results);
  const vite = join(dirname(require.resolve('vite/package.json')), 'bin', 'vite.js');
  process.exitCode = await run(
    [vite, 'build', '--config', 'tools/configs/vite.config.ts', '--outDir', ui],
    env,
    join(results, 'build.log'),
  );
  if (process.exitCode === 0) {
    const cli = fileURLToPath(import.meta.resolve('@playwright/test/cli'));
    process.exitCode = await run(
      [cli, 'test', '--config', 'tools/configs/playwright.config.ts', ...process.argv.slice(2)],
      env,
      join(results, 'playwright.log'),
    );
  }
} finally {
  rmSync(dir, { recursive: true, force: true, maxRetries: 3 });
}
