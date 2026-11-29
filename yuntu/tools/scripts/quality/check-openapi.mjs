#!/usr/bin/env node
/** Keep the shared OpenAPI contract and generated client types aligned with the Go routes. */
import { spawnSync } from 'node:child_process';
import fs from 'node:fs';
import os from 'node:os';
import path from 'node:path';
import { fileURLToPath } from 'node:url';
import { collectRoutes, renderOpenApi } from './openapi-routes.mjs';

const root = path.resolve(path.dirname(fileURLToPath(import.meta.url)), '../../..');
const normalizeLf = (text) => text.replace(/\r\n/g, '\n');
const target = path.join(root, 'src/shared/contracts/openapi.yaml');
const rendered = renderOpenApi(collectRoutes(root), fs.existsSync(target) ? fs.readFileSync(target, 'utf8') : '');

if (process.argv.includes('--write')) {
  fs.mkdirSync(path.dirname(target), { recursive: true });
  fs.writeFileSync(target, rendered);
  console.log(`[openapi] wrote ${collectRoutes(root).length} routes`);
} else if (!fs.existsSync(target) || normalizeLf(fs.readFileSync(target, 'utf8')) !== normalizeLf(rendered)) {
  console.error('[openapi] src/shared/contracts/openapi.yaml 与当前路由不一致。运行 node tools/scripts/quality/check-openapi.mjs --write');
  process.exit(1);
} else {
  console.log(`[openapi] OK ${collectRoutes(root).length} routes`);
}

const typesPath = path.join(root, 'src/client/shared/api/openapi-types.ts');
const tempDir = fs.mkdtempSync(path.join(os.tmpdir(), 'beike-openapi-'));
try {
  const generatedTypes = path.join(tempDir, 'beike-openapi-types.ts');
  const cliPath = path.join(root, 'node_modules/openapi-typescript/bin/cli.js');
  const generated = spawnSync(process.execPath, [cliPath, 'src/shared/contracts/openapi.yaml', '-o', generatedTypes], {
    cwd: root,
    encoding: 'utf8',
  });
  if (generated.status !== 0) {
    console.error(generated.stderr || generated.stdout || '[openapi] 类型生成失败');
    process.exit(1);
  }
  const freshTypes = fs.readFileSync(generatedTypes, 'utf8');
  if (process.argv.includes('--write')) {
    fs.writeFileSync(typesPath, freshTypes);
    console.log('[openapi] wrote client types');
  } else if (!fs.existsSync(typesPath) || normalizeLf(fs.readFileSync(typesPath, 'utf8')) !== normalizeLf(freshTypes)) {
    console.error('[openapi] src/client/shared/api/openapi-types.ts 已过期。运行 pnpm openapi:write');
    process.exit(1);
  } else {
    console.log('[openapi] client types OK');
  }
} finally {
  fs.rmSync(tempDir, { recursive: true, force: true });
}
