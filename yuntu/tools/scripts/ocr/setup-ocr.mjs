import { spawn } from 'node:child_process';
import { existsSync } from 'node:fs';
import path from 'node:path';
import { fileURLToPath } from 'node:url';
import { loadLocalModelEnv, ocrEnvironmentPython, resolveAppDataDir } from '../web/web-shared.mjs';

const root = path.resolve(path.dirname(fileURLToPath(import.meta.url)), '../../..');
function run(command, args, capture = false) {
  return new Promise((resolve, reject) => {
    const child = spawn(command, args, { cwd: root, stdio: capture ? ['ignore', 'pipe', 'inherit'] : 'inherit' });
    let output = '';
    child.stdout?.on('data', data => { output += data; });
    child.on('error', reject);
    child.on('close', code => code === 0 ? resolve(output.trim()) : reject(new Error(`OCR 环境准备失败（退出码 ${code}）`)));
  });
}

export async function setupOCR({ environment = process.env, runCommand = run, fileExists = existsSync } = {}) {
  const appDataDir = path.resolve(root, environment.AZHUO_DATA_DIR || resolveAppDataDir());
  const configured = environment.OCR_PYTHON?.trim();
  const python = configured || ocrEnvironmentPython(appDataDir);
  if (!configured && !fileExists(python)) {
    await runCommand(environment.OCR_SETUP_PYTHON?.trim() || (process.platform === 'win32' ? 'python' : 'python3'),
      ['-m', 'venv', path.join(appDataDir, 'ocr-runtime')]);
  }
  const isolated = await runCommand(python, ['-c', 'import os, sys; print(int(sys.prefix != sys.base_prefix or os.path.isdir(os.path.join(sys.prefix, "conda-meta"))))'], true);
  if (isolated !== '1') {
    throw new Error('OCR 依赖只安装到独立 venv/Conda 环境。请将 OCR_PYTHON 指向该环境，或取消此变量以创建专用环境；选择基础解释器请使用 OCR_SETUP_PYTHON。');
  }
  await runCommand(python, ['-m', 'pip', 'install', '-r', 'tools/scripts/ocr/requirements.txt']);
  await runCommand(python, ['-m', 'pip', 'check']);
  await runCommand(python, ['tools/scripts/common/local_models.py', '--prepare-ocr', '--status']);
  await runCommand(python, ['tools/scripts/ocr/recognize.py', '--check-env']);
  console.log('[ocr] 中文识别环境已就绪，模型已归集到上面的 modelsDirectory。');
  return python;
}

if (process.argv[1] && path.resolve(process.argv[1]) === fileURLToPath(import.meta.url)) {
  Promise.resolve().then(() => {
    loadLocalModelEnv();
    return setupOCR();
  }).catch(error => {
    console.error('[ocr]', error.message);
    process.exitCode = 1;
  });
}
