import { spawnSync } from 'node:child_process';
import { mkdtempSync, rmSync, writeFileSync } from 'node:fs';
import { tmpdir } from 'node:os';
import path from 'node:path';
import { fileURLToPath, pathToFileURL } from 'node:url';
import { expect, it, vi } from 'vitest';
import { setupOCR } from './setup-ocr.mjs';
import { ocrEnvironmentPython } from '../web/web-shared.mjs';

it('creates an isolated OCR environment and prepares explicit model paths before checking the engine', async () => {
  const runCommand = vi.fn(async () => '1');
  const directory = path.resolve('/fixture/ocr-data');
  const python = await setupOCR({ environment: { AZHUO_DATA_DIR: directory }, fileExists: () => false, runCommand });
  expect(python).toBe(ocrEnvironmentPython(directory));
  expect(runCommand.mock.calls[0][1]).toEqual(['-m', 'venv', path.join(directory, 'ocr-runtime')]);
  expect(runCommand.mock.calls.at(-2)).toEqual([python, ['tools/scripts/common/local_models.py', '--prepare-ocr', '--status']]);
  expect(runCommand.mock.calls.at(-1)).toEqual([python, ['tools/scripts/ocr/recognize.py', '--check-env']]);
});

it('rejects a system Python override before pip can install into it', async () => {
  const runCommand = vi.fn(async () => '0');
  await expect(setupOCR({ environment: { OCR_PYTHON: '/fixture/python' }, runCommand })).rejects.toThrow('独立 venv/Conda');
  expect(runCommand).toHaveBeenCalledTimes(1);
});

it('stops before preparing OCR weights when dependency validation fails', async () => {
  const runCommand = vi.fn(async (_command: string, args: string[]) => {
    if (args.includes('check')) throw new Error('dependency conflict');
    return '1';
  });
  await expect(setupOCR({ environment: { OCR_PYTHON: '/fixture/venv/python' }, runCommand }))
    .rejects.toThrow('dependency conflict');
  expect(runCommand.mock.calls.some(([, args]) => args.includes('--prepare-ocr'))).toBe(false);
});

it('loads service configuration and preserves an explicit interpreter override', () => {
  const directory = mkdtempSync(path.join(tmpdir(), 'beike-ocr-cli-'));
  try {
    const configured = path.join(directory, 'venv', 'python');
    writeFileSync(path.join(directory, '.env'), `OCR_PYTHON="${configured}"\n`);
    const preload = path.join(directory, 'capture.mjs');
    writeFileSync(preload, `
      import childProcess from 'node:child_process';
      import { syncBuiltinESMExports } from 'node:module';
      childProcess.spawn = command => { process.stdout.write(JSON.stringify(command)); process.exit(0); };
      syncBuiltinESMExports();
    `);
    for (const override of ['', path.join(directory, 'override', 'python')]) {
      const env = { ...process.env, AZHUO_DATA_DIR: directory };
      delete env.NODE_OPTIONS;
      delete env.OCR_PYTHON;
      if (override) env.OCR_PYTHON = override;
      const result = spawnSync(process.execPath, ['--import', pathToFileURL(preload).href,
        fileURLToPath(new URL('setup-ocr.mjs', import.meta.url))], { env, encoding: 'utf8', timeout: 10000 });
      expect(result.status, result.stderr).toBe(0);
      expect(result.stdout).toBe(JSON.stringify(override || configured));
    }
  } finally {
    rmSync(directory, { recursive: true, force: true });
  }
});
