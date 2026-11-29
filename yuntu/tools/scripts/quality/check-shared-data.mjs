#!/usr/bin/env node
/** Keep Go-readable JSON snapshots aligned with the TypeScript catalogs. */
import fs from 'node:fs';
import path from 'node:path';
import { fileURLToPath } from 'node:url';
import { OPENAI_TOOLS } from '../../../src/shared/domain/assistant/tools/defs.ts';

const root = path.resolve(path.dirname(fileURLToPath(import.meta.url)), '../../..');
const textCapabilities = JSON.parse(fs.readFileSync(path.join(root, 'src/shared/domain/models/textModelCapabilities.json'), 'utf8'));
const catalog = JSON.parse(fs.readFileSync(path.join(root, 'src/shared/data/modelCatalog.json'), 'utf8'));
const files = {
  'src/backend/internal/gateway/client/modelCatalog.json': catalog,
  'src/backend/internal/gateway/textModelCapabilities.json': textCapabilities,
  'src/backend/internal/assistant/assistantTools.json': OPENAI_TOOLS,
};
const write = process.argv.includes('--write');
// The seed export command owns this file. Validate it in both modes.
const recipes = JSON.parse(fs.readFileSync(path.join(root, 'src/shared/data/officialMasterRecipes.json'), 'utf8'));
if (!Array.isArray(recipes) || recipes.some(recipe => !recipe.id || !recipe.name || !recipe.promptSnippet)
  || new Set(recipes.map(recipe => recipe.id)).size !== recipes.length) {
  throw new Error('[shared-data] 官方架构种子须有唯一 id、名称和提示词正文');
}
const normalizeLf = (s) => s.replace(/\r\n/g, '\n');
for (const [relative, value] of Object.entries(files)) {
  const target = path.join(root, relative);
  const rendered = `${JSON.stringify(value, null, 2)}\n`;
  if (write) {
    fs.writeFileSync(target, rendered);
    continue;
  }
  if (!fs.existsSync(target) || normalizeLf(fs.readFileSync(target, 'utf8')) !== normalizeLf(rendered)) {
    console.error(`[shared-data] ${relative} 与当前目录不一致。运行 pnpm run sync:shared-data`);
    process.exit(1);
  }
}
console.log('[shared-data] OK');
