/** Inspect/import installed models without downloading packages or deleting shared caches. */
import { spawnSync } from 'node:child_process';
import { existsSync } from 'node:fs';
import path from 'node:path';
import { getWorkspaceRoot, loadLocalModelEnv, ocrEnvironmentPython, resolveAppDataDir, resolveDepthPython } from '../web/web-shared.mjs';

loadLocalModelEnv();
const root = path.resolve(getWorkspaceRoot());
const appData = path.resolve(root, process.env.AZHUO_DATA_DIR || resolveAppDataDir());
const args = process.argv.slice(2);
if (args.length !== 1 || !['--status', '--migrate'].includes(args[0])) {
  throw new Error('用法：pnpm models:status 或 pnpm models:migrate');
}
function run(python, flags) {
  const result = spawnSync(python, ['tools/scripts/common/local_models.py', ...flags], { cwd: root, stdio: 'inherit' });
  if (result.error) throw result.error;
  if (result.status !== 0) throw new Error(`模型目录处理失败（退出码 ${result.status}）`);
}

const ocr = process.env.OCR_PYTHON?.trim() || ocrEnvironmentPython(appData);
const depth = resolveDepthPython(appData);
const python = existsSync(ocr) ? ocr : depth === 'python3' && process.platform === 'win32' ? 'python' : depth;
if (args[0] === '--migrate') {
  run(python, ['--import-cache']);
  if (process.env.OCR_PYTHON?.trim() || existsSync(ocr)) run(ocr, ['--prepare-ocr']);
  else console.log('[models] 未安装 OCR 环境，需要时运行 pnpm setup:ocr。');
}
run(python, ['--status']);
